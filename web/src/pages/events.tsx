import { Select } from "@/components/ui/select";
import { IconBookmark, IconLock, IconPlus, IconSend, IconX } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import {
  useChangeEvents,
  useCreateSavedMeasure,
  useDeleteSavedMeasure,
  useEventMeasure,
  useEventSchema,
  useRecentEvents,
  useSavedMeasures,
  useSendEvents,
  useSetEventFieldRole,
  type EventField,
  type EventFieldRole,
  type EventMeasureInput,
  type EventSchema,
  type StoredEvent,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Copy } from "@/components/pennant/copy";
import { Card, Seg } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { SeriesChart, type Series } from "@/components/charts";
import { useApp, type Range } from "@/components/pennant/state";

type Measure = EventMeasureInput["measure"];
type Where = NonNullable<EventMeasureInput["where"]>[number];

// The app-wide range in the top bar sets the window, like every other time-based screen.
const WINDOW: Record<Range, { hours: number; word: string }> = {
  "1h": { hours: 1, word: "hour" },
  "6h": { hours: 6, word: "6 hours" },
  "24h": { hours: 24, word: "24 hours" },
  "7d": { hours: 168, word: "7 days" },
  "30d": { hours: 720, word: "30 days" },
};

// The first words of the question. Count and unique need no property.
const MEASURES: { value: Measure; label: string }[] = [
  { value: "count", label: "Count of" },
  { value: "unique", label: "Unique senders of" },
  { value: "sum", label: "Total" },
  { value: "avg", label: "Average" },
  { value: "min", label: "Lowest" },
  { value: "max", label: "Highest" },
  { value: "p50", label: "Median" },
  { value: "p95", label: "95th percentile" },
  { value: "p99", label: "99th percentile" },
];
const STEPS = [60, 300, 900, 1800, 3600, 10800, 21600, 43200, 86400];
const stepFor = (hours: number) => STEPS.find((s) => (hours * 3600) / s <= 60) ?? 86400;
const needsField = (m: Measure) => m !== "count" && m !== "unique";
const additive = (m: Measure) => m === "count" || m === "sum";
const isMeasure = (v: string | null): v is Measure => MEASURES.some((m) => m.value === v);
const PATH = /^[A-Za-z0-9_$@-]+(\.[A-Za-z0-9_$@-]+){0,4}$/;

const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
// Colour follows the value, not its rank: a provider keeps its colour while you filter, drill or reload.
// Known values (the schema's sorted examples) are seeded first; others take a free colour for the session.
const assigned = new Map<string, Map<string, string>>();
function colorsFor(group: string, keys: string[], seed: string[]) {
  let map = assigned.get(group);
  if (!map) {
    map = new Map(seed.slice(0, DATA.length).map((k, i) => [k, DATA[i]!]));
    assigned.set(group, map);
  }
  const lit = keys.filter((k) => k !== "Other" && k !== "(none)").slice(0, DATA.length);
  const out = new Map<string, string>();
  const used = new Set<string>();
  for (const k of lit) {
    const c = map.get(k);
    if (c && !used.has(c)) {
      out.set(k, c);
      used.add(c);
    }
  }
  for (const k of lit) {
    if (out.has(k)) continue;
    const c = DATA.find((d) => !used.has(d))!;
    out.set(k, c);
    used.add(c);
    map.set(k, c);
  }
  return (k: string) => out.get(k);
}

const compact = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
const full = new Intl.NumberFormat("en", { maximumFractionDigits: 2 });
const isDuration = (field: string) => /(Ms|_ms|Millis|_millis)$/.test(field);
function fmtValue(v: number, field: string, exact = false, role?: EventFieldRole["role"]) {
  if (role === "duration" || (!role && isDuration(field))) return v >= 1000 ? `${(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`;
  if (role === "money") return `${full.format(v)}`;
  return exact || Math.abs(v) < 10_000 ? full.format(v) : compact.format(v);
}
const groupWord = (k: string) => (k === "(none)" ? "not set" : k);

function when(iso: string) {
  const d = new Date(iso);
  const today = d.toDateString() === new Date().toDateString();
  const time = d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  return today ? time : `${d.toLocaleDateString("en-GB", { day: "numeric", month: "short" })} ${time}`;
}

/** The question, read back from the URL so a measure can be linked and shared. */
function useQuestion(schema: EventSchema | undefined) {
  const [params, setParams] = useSearchParams();
  const event = params.get("e") ?? schema?.events[0]?.name ?? "";
  const measure: Measure = isMeasure(params.get("m")) ? (params.get("m") as Measure) : "count";
  const field = params.get("f") ?? "";
  const group = params.get("g") ?? "";
  let where: Where[] = [];
  try {
    const raw = JSON.parse(params.get("w") ?? "[]") as unknown;
    if (Array.isArray(raw)) where = raw.filter((w): w is Where => !!w && typeof w.field === "string" && (w.op === "eq" || w.op === "neq") && typeof w.value === "string").slice(0, 5);
  } catch {
    /* a hand-edited link: ignore its filters */
  }
  const set = (patch: Partial<Record<"e" | "m" | "f" | "g", string>> & { w?: Where[] }) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        for (const [k, v] of Object.entries(patch)) {
          const s = k === "w" ? ((v as Where[]).length ? JSON.stringify(v) : "") : (v as string);
          if (s) next.set(k, s);
          else next.delete(k);
        }
        return next;
      },
      { replace: true },
    );
  return { event, measure, field, group, where, set };
}

/** A native select as wide as its chosen label, so the question reads as a sentence. */
function Word({ label, value, onChange, shown, children }: { label: string; value: string; onChange: (v: string) => void; shown: string; children: React.ReactNode }) {
  return (
    <span className="ask-pick">
      <span className="ask-ghost" aria-hidden="true">
        {shown}
      </span>
      <Select className="ask-sel" aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
        {children}
      </Select>
    </span>
  );
}

/** A select that also takes any dotted path, for properties the sample has not seen or nested ones. */
function PathPick({ value, options, onChange, none, label }: { value: string; options: EventField[]; onChange: (v: string) => void; none?: string; label: string }) {
  const [typing, setTyping] = useState(false);
  const [draft, setDraft] = useState("");
  if (typing) {
    const commit = () => {
      if (PATH.test(draft.trim())) onChange(draft.trim());
      setTyping(false);
    };
    return (
      <input
        className="ask-in mono"
        aria-label={`${label}: dotted path`}
        placeholder="usage.input_tokens"
        value={draft}
        autoFocus
        onChange={(e) => setDraft(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === "Enter") commit();
          if (e.key === "Escape") setTyping(false);
        }}
      />
    );
  }
  const known = options.some((o) => o.key === value);
  return (
    <Word
      label={label}
      value={value}
      shown={value || none || "pick a property"}
      onChange={(v) => {
        if (v === "\u0000path") {
          setDraft(value);
          setTyping(true);
        } else onChange(v);
      }}
    >
      {none !== undefined && <option value="">{none}</option>}
      {!value && none === undefined && <option value="">pick a property</option>}
      {options.map((o) => (
        <option key={o.key} value={o.key}>
          {o.key}
        </option>
      ))}
      {value && !known && <option value={value}>{value}</option>}
      <option value={"\u0000path"}>Type a path</option>
    </Word>
  );
}

function AddFilter({ fields, onAdd }: { fields: EventField[]; onAdd: (w: Where) => void }) {
  const [open, setOpen] = useState(false);
  const [field, setField] = useState("");
  const [op, setOp] = useState<Where["op"]>("eq");
  const [value, setValue] = useState("");
  const f = fields.find((x) => x.key === field);
  const examples = f && !f.sensitive ? f.examples.filter((e): e is string => e !== null) : [];
  if (!open)
    return (
      <button type="button" className="btn ghost sm" onClick={() => setOpen(true)}>
        <IconPlus size={14} />
        Filter
      </button>
    );
  return (
    <form
      className="ask-add"
      onSubmit={(e) => {
        e.preventDefault();
        if (!field || !value) return;
        onAdd({ field, op, value });
        setOpen(false);
        setField("");
        setValue("");
      }}
    >
      <PathPick value={field} options={fields} onChange={setField} label="Filter property" />
      <Word label="Comparison" value={op} shown={op === "eq" ? "is" : "is not"} onChange={(v) => setOp(v as Where["op"])}>
        <option value="eq">is</option>
        <option value="neq">is not</option>
      </Word>
      <input className="ask-in" aria-label="Value" list="ev-values" value={value} placeholder="value" onChange={(e) => setValue(e.target.value)} />
      <datalist id="ev-values">
        {examples.map((x) => (
          <option key={x} value={x} />
        ))}
      </datalist>
      <button type="submit" className="btn sm" disabled={!field || !value}>
        Add
      </button>
      <button type="button" className="icon-btn" aria-label="Cancel filter" onClick={() => setOpen(false)}>
        <IconX size={14} />
      </button>
    </form>
  );
}

const fieldsOf = (schema: EventSchema, event: string) => schema.fields.filter((f) => f.events.includes(event));
const splittable = (f: EventField) => !f.sensitive && (f.type === "string" || f.type === "boolean" || (f.type === "number" && f.distinct <= 20));

/** Custom events: anything an app sends, measured however you ask. */
export function EventsPage() {
  const { range } = useApp();
  const schemaQ = useEventSchema(WINDOW[range].hours);
  const schema = schemaQ.data;

  if (schemaQ.isPending || schemaQ.error) {
    return (
      <div className="page">
        <h1 className="sr-only">Events</h1>
        <QueryState loading={schemaQ.isPending} error={schemaQ.error}>{null}</QueryState>
      </div>
    );
  }
  return <Events schema={schema!} range={WINDOW[range]} />;
}

function Events({ schema, range }: { schema: EventSchema; range: { hours: number; word: string } }) {
  const { env, toast } = useApp();
  const q = useQuestion(schema);
  const savedQ = useSavedMeasures();
  const saveMeasure = useCreateSavedMeasure();
  const deleteMeasure = useDeleteSavedMeasure();
  const changeEventsQ = useChangeEvents(env);
  const [saveName, setSaveName] = useState("");
  const [savingOpen, setSavingOpen] = useState(false);
  const total = schema.events.reduce((a, e) => a + e.count, 0);
  const apps = [...new Set(schema.events.flatMap((e) => e.apps))];
  const fields = fieldsOf(schema, q.event);
  const numbers = fields.filter((f) => f.type === "number");
  const splits = fields.filter(splittable);
  const field = needsField(q.measure) ? q.field || numbers[0]?.key || "" : "";
  const fieldRole = fields.find((f) => f.key === field)?.role;

  const body = useMemo(
    () => (q.event && (!needsField(q.measure) || field) ? { event: q.event, measure: q.measure, field: field || undefined, groupBy: q.group || undefined, where: q.where.length ? q.where : undefined, stepSeconds: stepFor(range.hours) } : null),
    [q.event, q.measure, field, q.group, q.where, range.hours],
  );
  const result = useEventMeasure(body, range.hours);
  const [focus, setFocus] = useState<string | null>(null);

  const drill = (key: string) => {
    const where = [...q.where.filter((w) => w.field !== q.group), { field: q.group, op: "eq" as const, value: key }];
    const used = new Set(where.map((w) => w.field));
    // Next split: the property with the most values that still says something (2 to 20), not already pinned.
    const next = splits.filter((f) => !used.has(f.key) && f.distinct > 1 && f.distinct <= 20).sort((a, b) => b.distinct - a.distinct)[0];
    q.set({ w: where.slice(0, 5), g: next?.key ?? "" });
  };

  const header = (
    <div className="ph">
      <div>
        <h1>Events</h1>
        <p>
          Anything your apps send, with whatever properties they attach, measured however you ask.{" "}
          {total > 0 ? (
            <>
              {full.format(total)} events from {apps.length ? `${apps.length === 1 ? "one app" : `${apps.length} apps`} (${apps.join(", ")})` : "your apps"} in the last {range.word}.
            </>
          ) : (
            <>Nothing in the last {range.word}.</>
          )}
        </p>
      </div>
    </div>
  );

  if (schema.events.length === 0)
    return (
      <div className="page">
        {header}
        <Connect empty />
      </div>
    );

  const series = result.data?.series ?? [];
  const fieldLabel = needsField(q.measure) ? field : "";
  const seed = fields.find((f) => f.key === q.group && !f.sensitive)?.examples.filter((e): e is string => e !== null) ?? [];
  const color = colorsFor(q.group, series.map((s) => s.key), seed);
  const chart: Series[] = series.map((s) => ({
    id: s.key,
    name: q.group ? groupWord(s.key) : (MEASURES.find((m) => m.value === q.measure)?.label ?? q.measure),
    values: s.values.map((v) => (v === null ? (additive(q.measure) ? 0 : Number.NaN) : v)),
    color: q.group ? color(s.key) : DATA[0],
  }));
  const unit = (v: number) => (needsField(q.measure) ? fmtValue(v, fieldLabel, false, fieldRole) : compact.format(v));
  const deployMarks = (changeEventsQ.data ?? []).map((c) => ({ min: minutesOf(c.occurredAt), label: c.version ? `${c.kind} ${c.version}` : c.title }));
  const sum = series.reduce((a, s) => a + (s.value ?? 0), 0);
  const top = series.reduce<(typeof series)[number] | undefined>((best, s) => (s.key !== "Other" && (s.value ?? -Infinity) > (best?.value ?? -Infinity) ? s : best), undefined);
  const low = series.reduce<(typeof series)[number] | undefined>((best, s) => (s.key !== "Other" && s.value !== null && s.value < (best?.value ?? Infinity) ? s : best), undefined);
  const peak = Math.max(1, ...series.map((s) => s.value ?? 0));
  const measureWord = (MEASURES.find((m) => m.value === q.measure)?.label ?? "").toLowerCase();

  let answer: React.ReactNode = null;
  if (result.data && series.length === 0) answer = <>No {q.event} events{q.where.length ? " match these filters" : ""} in the last {range.word}.</>;
  else if (result.data && !q.group && top?.value != null)
    answer = (
      <>
        <b className="answer-v">{fmtValue(top.value, fieldLabel, true, fieldRole)}</b> {needsField(q.measure) ? `${measureWord} ${field}` : q.measure === "count" ? `${q.event} events` : "different senders"} in the last {range.word}
      </>
    );
  else if (result.data && top?.value != null)
    answer = additive(q.measure) ? (
      <>
        <b className="answer-k">{groupWord(top.key)}</b> leads with <b>{fmtValue(top.value, fieldLabel, false, fieldRole)}</b>, {sum ? Math.round((top.value / sum) * 100) : 0}% of {fmtValue(sum, fieldLabel, false, fieldRole)}
      </>
    ) : (
      <>
        <b className="answer-k">{groupWord(top.key)}</b> is highest at <b>{fmtValue(top.value, fieldLabel, false, fieldRole)}</b>
        {low && low.key !== top.key && (
          <>
            , <b className="answer-k">{groupWord(low.key)}</b> lowest at <b>{fmtValue(low.value!, fieldLabel, false, fieldRole)}</b>
          </>
        )}
      </>
    );

  const saved = savedQ.data ?? [];
  const loadSaved = (m: (typeof saved)[number]) => {
    q.set({
      e: m.event,
      m: m.measure === "count" ? "" : m.measure,
      f: m.field,
      g: m.groupBy,
      w: m.where as Where[],
    });
  };
  const submitSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = saveName.trim();
    if (!name || !q.event) return;
    await saveMeasure.mutateAsync({
      name,
      event: q.event,
      measure: q.measure,
      field,
      groupBy: q.group,
      where: q.where,
    });
    setSaveName("");
    setSavingOpen(false);
    toast("Measure saved", { tone: "up" });
  };

  return (
    <div className="page">
      {header}

      <div className="flex flex-wrap items-center gap-2">
        {saved.map((m) => (
          <span key={m.id} className="inline-flex items-center rounded-full border border-line bg-raise-2 text-[12px]">
            <button type="button" className="inline-flex items-center gap-1.5 px-2.5 py-1 hover:text-foreground" onClick={() => loadSaved(m)}>
              <IconBookmark size={12} /> {m.name}
            </button>
            <button
              type="button"
              className="px-1.5 py-1 text-text-3 hover:text-danger-foreground"
              aria-label={`Delete saved measure ${m.name}`}
              onClick={() => void deleteMeasure.mutateAsync(m.id).then(() => toast("Measure deleted", { tone: "up" }))}
            >
              <IconX size={12} />
            </button>
          </span>
        ))}
        {savingOpen ? (
          <form className="inline-flex items-center gap-1.5" onSubmit={(e) => void submitSave(e)}>
            <input className="ask-in" value={saveName} onChange={(e) => setSaveName(e.target.value)} placeholder="Measure name" maxLength={120} autoFocus />
            <button type="submit" className="btn sm" disabled={!saveName.trim() || saveMeasure.isPending}>Save</button>
            <button type="button" className="icon-btn" aria-label="Cancel save" onClick={() => setSavingOpen(false)}><IconX size={14} /></button>
          </form>
        ) : (
          <button type="button" className="btn ghost sm" onClick={() => setSavingOpen(true)}>
            <IconBookmark size={13} /> Save measure
          </button>
        )}
      </div>

      <section className="card ask" aria-label="Question">
        <div className="ask-q">
          <Word label="Measure" value={q.measure} shown={MEASURES.find((m) => m.value === q.measure)!.label} onChange={(m) => q.set({ m: m === "count" ? "" : m })}>
            {MEASURES.map((m) => (
              <option key={m.value} value={m.value}>
                {m.label}
              </option>
            ))}
          </Word>
          {needsField(q.measure) && (
            <>
              <PathPick value={field} options={numbers} onChange={(f) => q.set({ f })} label="Number to measure" />
              <span>in</span>
            </>
          )}
          <Word label="Event" value={q.event} shown={q.event} onChange={(e) => q.set({ e, f: "", g: "", w: [] })}>
            {schema.events.map((e) => (
              <option key={e.name} value={e.name}>
                {e.name}
              </option>
            ))}
            {!schema.events.some((e) => e.name === q.event) && <option value={q.event}>{q.event}</option>}
          </Word>
          <span>split by</span>
          <PathPick value={q.group} options={splits} onChange={(g) => q.set({ g })} none="nothing" label="Split by" />
        </div>
        <div className="ask-w">
          {q.where.map((w, i) => (
            <span key={`${w.field}${w.op}${w.value}`} className="chip">
              <span className="mono">{w.field}</span> {w.op === "eq" ? "is" : "is not"} <b>{w.value}</b>
              <button type="button" aria-label={`Remove filter ${w.field}`} onClick={() => q.set({ w: q.where.filter((_, j) => j !== i) })}>
                <IconX size={12} />
              </button>
            </span>
          ))}
          {q.where.length < 5 && <AddFilter fields={fields} onAdd={(w) => q.set({ w: [...q.where, w] })} />}
        </div>

        {needsField(q.measure) && !field ? (
          <p className="empty">
            {q.event} carries no numbers yet. Pick Count of, or type the path of a number your app sends.
          </p>
        ) : result.error ? (
          <p className="empty">{result.error instanceof Error ? result.error.message : "The measure failed."}</p>
        ) : (
          <>
            <p className="answer" aria-live="polite" data-stale={result.isFetching && result.isPlaceholderData ? "" : undefined}>
              {answer ?? "Measuring"}
            </p>
            <div className="ask-body" data-split={q.group && series.length > 0 ? "" : undefined}>
              <div className="ask-chart">
                {result.data && series.length > 0 && <SeriesChart series={chart} t0={minutesOf(result.data.from)} step={result.data.stepSeconds / 60} unit={unit} h={230} focus={focus} onFocus={setFocus} marks={deployMarks} status="up" />}
              </div>
              {q.group && series.length > 0 && (
                <ol className="brk" aria-label={`Split by ${q.group}`}>
                  {series.map((s) => {
                    const c = color(s.key);
                    const canDrill = s.key !== "Other" && s.key !== "(none)";
                    const row = (
                      <>
                        <span className="brk-k">
                          <i style={{ background: c ?? "var(--line-3)" }} />
                          <span>{groupWord(s.key)}</span>
                        </span>
                        <span className="brk-v">
                          {s.value === null ? "none" : fmtValue(s.value, fieldLabel)}
                          {additive(q.measure) && sum > 0 && s.value !== null && <span className="sub">{Math.round((s.value / sum) * 100)}%</span>}
                        </span>
                        <span className="brk-bar">
                          <i style={{ width: `${Math.max(1, ((s.value ?? 0) / peak) * 100)}%`, background: c ?? "var(--line-3)" }} />
                        </span>
                      </>
                    );
                    return (
                      <li key={s.key} onPointerEnter={() => setFocus(s.key)} onPointerLeave={() => setFocus(null)} data-focus={focus === s.key || undefined}>
                        {canDrill ? (
                          <button type="button" className="brk-row" onClick={() => drill(s.key)} title={`Only ${groupWord(s.key)}, then split further`}>
                            {row}
                          </button>
                        ) : (
                          <div className="brk-row">{row}</div>
                        )}
                      </li>
                    );
                  })}
                </ol>
              )}
            </div>
            {result.data?.truncated && <p className="sub ask-note">Showing the top 8 groups. Percentiles and averages cannot be folded into Other, so the rest are left out.</p>}
            {q.group && series.length > 1 && <p className="sub ask-note">Click a group to keep only it and split it further.</p>}
          </>
        )}
      </section>

      <div className="grid2 even">
        <Properties schema={schema} event={q.event} fields={fields} field={field} group={q.group} onMeasure={(f) => q.set({ f, m: needsField(q.measure) ? q.measure : "sum" })} onSplit={(g) => q.set({ g })} />
        <Stream event={q.event} />
      </div>

      <Connect />
    </div>
  );
}

function Properties({ schema, event, fields, field, group, onMeasure, onSplit }: { schema: EventSchema; event: string; fields: EventField[]; field: string; group: string; onMeasure: (f: string) => void; onSplit: (g: string) => void }) {
  const setRole = useSetEventFieldRole();
  const { toast } = useApp();
  return (
    <Card title="Properties" action={<span className="sub">Keys on {event}; values from the newest {full.format(schema.sampled)} events</span>} pad={false}>
      {fields.length === 0 ? (
        <p className="empty-line">{event} arrives without properties.</p>
      ) : (
        <div className="tw">
          <table className="t mt">
            <thead>
              <tr>
                <th scope="col">Property</th>
                <th scope="col" className="hide-sm">
                  Type
                </th>
                <th scope="col">Role</th>
                <th scope="col">Values</th>
                <th scope="col" className="r">
                  <span className="sr">Use</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {fields.map((f) => {
                const inUse = f.key === field || f.key === group;
                const role = f.role ?? "default";
                return (
                  <tr key={`${f.key}:${f.type}`}>
                    <th scope="row" className="mono">
                      {f.key}
                    </th>
                    <td className="hide-sm dim">{f.type}</td>
                    <td>
                      <Select
                        className="h-7 rounded border border-line bg-raise-2 px-1.5 text-xs text-foreground"
                        aria-label={`Role for ${f.key}`}
                        value={role}
                        onChange={(e) => {
                          const nextRole = e.target.value as EventFieldRole["role"];
                          setRole.mutate(
                            { key: f.key, role: nextRole },
                            {
                              onSuccess: () => toast(`Role for ${f.key} updated`, { tone: "up" }),
                              onError: (err) => toast(err.message, { tone: "down" }),
                            },
                          );
                        }}
                      >
                        <option value="default">Default</option>
                        <option value="personal">Personal</option>
                        <option value="money">Money</option>
                        <option value="duration">Duration</option>
                      </Select>
                    </td>
                    <td className="ev-vals">
                      {f.sensitive ? (
                        <span className="dim">
                          <IconLock size={12} /> Hidden, {role === "personal" ? "marked personal" : "looks personal"}
                        </span>
                      ) : f.type === "number" && f.min != null && f.max != null ? (
                        <span>
                          {fmtValue(f.min, f.key, false, role)} to {fmtValue(f.max, f.key, false, role)}
                        </span>
                      ) : f.type === "object" ? (
                        <span className="dim">Nested. Use a dotted path such as {f.key}.name</span>
                      ) : (
                        <span title={f.examples.join(", ")}>
                          {f.examples
                            .filter((e) => e !== null && e !== "")
                            .slice(0, 4)
                            .join(", ") || "empty"}
                          {f.distinct > 4 && <span className="dim"> and {full.format(f.distinct - 4)} more</span>}
                        </span>
                      )}
                    </td>
                    <td className="r">
                      {inUse ? (
                        <span className="pill up">In use</span>
                      ) : f.type === "number" ? (
                        <button type="button" className="btn ghost sm" onClick={() => onMeasure(f.key)}>
                          Measure
                        </button>
                      ) : splittable(f) ? (
                        <button type="button" className="btn ghost sm" onClick={() => onSplit(f.key)}>
                          Split
                        </button>
                      ) : null}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

const logfmt = (props: Record<string, unknown>) =>
  Object.entries(props)
    .slice(0, 6)
    .map(([k, v]) => `${k}=${v !== null && typeof v === "object" ? "{...}" : String(v)}`)
    .join(" ");

function Stream({ event }: { event: string }) {
  const [only, setOnly] = useState<"all" | "one">("all");
  const recent = useRecentEvents(only === "one" ? event : undefined, 30);
  return (
    <Card
      title={
        <span className="ev-live">
          <i aria-hidden="true" />
          Arriving now
        </span>
      }
      action={
        <Seg
          size="sm"
          label="Show"
          items={[
            { value: "all", label: "All events" },
            { value: "one", label: "Only this event" },
          ]}
          value={only}
          onChange={setOnly}
        />
      }
      pad={false}
    >
      {recent.isPending ? (
        <p className="empty-line">Loading</p>
      ) : recent.error ? (
        <p className="empty-line">{recent.error instanceof Error ? recent.error.message : "Could not load events."}</p>
      ) : recent.data.length === 0 ? (
        <p className="empty-line">Nothing has arrived yet.</p>
      ) : (
        <ul className="evs">
          {recent.data.map((e) => (
            <StreamRow key={e.id} e={e} />
          ))}
        </ul>
      )}
    </Card>
  );
}

function StreamRow({ e }: { e: StoredEvent }) {
  return (
    <li>
      <details>
        <summary>
          <span className="evs-t mono">{when(e.time)}</span>
          <span className="evs-n">{e.name}</span>
          <span className="evs-a">{e.app || "Signed-in user"}</span>
          <span className="evs-p mono">{logfmt(e.properties)}</span>
        </summary>
        <pre className="mono evs-json" role="region" aria-label={`Event ${e.name || "payload"} JSON`} tabIndex={0}>{JSON.stringify({ id: e.id, source: e.source, distinctId: e.distinctId, time: e.time, properties: e.properties }, null, 2)}</pre>
      </details>
    </li>
  );
}

type Way = "posthog" | "segment" | "http" | "nocode";

function snippetFor(way: Way, origin: string) {
  switch (way) {
    case "posthog":
      return `import { PostHog } from "posthog-node";\n\nconst posthog = new PostHog("cn_your_token", { host: "${origin}/ingest/posthog" });\nposthog.capture({\n  distinctId: "install_42",\n  event: "turn completed",\n  properties: { provider: "anthropic", model: "claude-sonnet-5-5", inputTokens: 5230, outputTokens: 418 },\n});`;
    case "segment":
      return `import { Analytics } from "@segment/analytics-node";\n\nconst analytics = new Analytics({\n  writeKey: "cn_your_token",\n  host: "${origin}",\n  path: "/ingest/segment/v1/batch",\n});\nanalytics.track({ userId: "cus_17", event: "checkout completed", properties: { plan: "pro", amount: 19 } });`;
    case "http":
      return `curl -X POST ${origin}/api/v1/events \\\n  -H "Authorization: Bearer cn_your_token" \\\n  -H "Content-Type: application/json" \\\n  -d '{"events":[{"name":"turn completed","distinctId":"install_42","properties":{"provider":"anthropic","inputTokens":5230}}]}'`;
    case "nocode":
      return `host  ${origin}/ingest/posthog\nkey   cn_your_token`;
  }
}

const WAYS: { value: Way; label: string; note: string }[] = [
  { value: "posthog", label: "PostHog SDK", note: "posthog-js, posthog-python, posthog-go and the rest work the same way: change the host, use a crowsnest token as the key." },
  { value: "segment", label: "Segment SDK", note: "Segment and RudderStack libraries send track, page, screen and identify calls. The token is the write key; current analytics-node also needs the explicit path shown." },
  { value: "http", label: "HTTP", note: "From any language: up to 2,000 events per request, gzip welcome. Repeating an id is ignored, so retries are safe." },
  { value: "nocode", label: "No code", note: "An app that already reports to PostHog and lets you set its host needs no change in code: point the host here and use a token as the key." },
];

function Connect({ empty = false }: { empty?: boolean }) {
  const [way, setWay] = useState<Way>("posthog");
  const send = useSendEvents();
  const { toast } = useApp();
  const origin = window.location.origin;
  const snippet = snippetFor(way, origin);
  const w = WAYS.find((x) => x.value === way)!;
  const test = () =>
    send.mutate(
      { events: [{ name: "test event", properties: { sentFrom: "crowsnest", page: "events", ok: true, durationMs: 120 } }] },
      {
        onSuccess: () => toast("Sent a test event. It is in the stream now."),
        onError: (err) => toast(err instanceof Error ? err.message : "Could not send the test event.", { tone: "down" }),
      },
    );
  return (
    <Card title={empty ? "No events yet. Connect an app" : "Send events from your app"}>
      <div className="ev-ways">
        <Seg size="sm" label="How to connect" items={WAYS} value={way} onChange={setWay} />
      </div>
      <p className="ev-note">{w.note}</p>
      <div className="code">
        <pre className="mono" role="region" aria-label="Integration code snippet" tabIndex={0}>{snippet}</pre>
        <Copy text={snippet} label="snippet" />
      </div>
      <p className="ev-note">
        Name events and properties however you like: up to 500 properties and 64 KB per event. Each app gets its own token with the events:write scope, so the stream shows which app sent what. Values under keys that look personal, such as email or phone, are kept for filters and unique counts but read back as hidden.
      </p>
      <div className="ev-act">
        <Link className="btn sm" to="/settings?tab=api">
          Make a token
        </Link>
        <button type="button" className="btn ghost sm" onClick={test} disabled={send.isPending}>
          <IconSend size={14} />
          Send a test event
        </button>
      </div>
    </Card>
  );
}
