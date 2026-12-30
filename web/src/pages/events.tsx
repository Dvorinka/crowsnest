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
import { useTranslate } from "@/lib/i18n";

type Measure = EventMeasureInput["measure"];
type Where = NonNullable<EventMeasureInput["where"]>[number];

// The app-wide range in the top bar sets the window, like every other time-based screen.
const WINDOW: Record<Range, { hours: number; wordKey: string }> = {
  "1h": { hours: 1, wordKey: "events.win1h" },
  "6h": { hours: 6, wordKey: "events.win6h" },
  "24h": { hours: 24, wordKey: "events.win24h" },
  "7d": { hours: 168, wordKey: "events.win7d" },
  "30d": { hours: 720, wordKey: "events.win30d" },
};

// The first words of the question. Count and unique need no property.
const MEASURES: { value: Measure; labelKey: string }[] = [
  { value: "count", labelKey: "events.measureCount" },
  { value: "unique", labelKey: "events.measureUnique" },
  { value: "sum", labelKey: "events.measureSum" },
  { value: "avg", labelKey: "events.measureAvg" },
  { value: "min", labelKey: "events.measureMin" },
  { value: "max", labelKey: "events.measureMax" },
  { value: "p50", labelKey: "events.measureP50" },
  { value: "p95", labelKey: "events.measureP95" },
  { value: "p99", labelKey: "events.measureP99" },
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

const eventFormats = new Map<string, { compact: Intl.NumberFormat; full: Intl.NumberFormat }>();
function formatsFor(locale: string) {
  let entry = eventFormats.get(locale);
  if (!entry) {
    entry = {
      compact: new Intl.NumberFormat(locale, { notation: "compact", maximumFractionDigits: 1 }),
      full: new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }),
    };
    eventFormats.set(locale, entry);
  }
  return entry;
}
const isDuration = (field: string) => /(Ms|_ms|Millis|_millis)$/.test(field);
function fmtValue(v: number, field: string, exact = false, role?: EventFieldRole["role"], locale = "en") {
  const { compact, full } = formatsFor(locale);
  if (role === "duration" || (!role && isDuration(field))) return v >= 1000 ? `${(v / 1000).toFixed(1)} s` : `${Math.round(v)} ms`;
  if (role === "money") return `${full.format(v)}`;
  return exact || Math.abs(v) < 10_000 ? full.format(v) : compact.format(v);
}
const groupWord = (k: string, t: (key: string) => string) => (k === "(none)" ? t("events.notSet") : k === "Other" ? t("events.otherGroup") : k);

function when(iso: string, locale = "en-GB") {
  const d = new Date(iso);
  const today = d.toDateString() === new Date().toDateString();
  const time = d.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  return today ? time : `${d.toLocaleDateString(locale, { day: "numeric", month: "short" })} ${time}`;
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
  const { t } = useTranslate();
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
        aria-label={t("events.dottedPathAria", { label })}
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
      shown={value || none || t("events.pickProperty")}
      onChange={(v) => {
        if (v === "\u0000path") {
          setDraft(value);
          setTyping(true);
        } else onChange(v);
      }}
    >
      {none !== undefined && <option value="">{none}</option>}
      {!value && none === undefined && <option value="">{t("events.pickProperty")}</option>}
      {options.map((o) => (
        <option key={o.key} value={o.key}>
          {o.key}
        </option>
      ))}
      {value && !known && <option value={value}>{value}</option>}
      <option value={"\u0000path"}>{t("events.typePath")}</option>
    </Word>
  );
}

function AddFilter({ fields, onAdd }: { fields: EventField[]; onAdd: (w: Where) => void }) {
  const { t } = useTranslate();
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
        {t("common.filter")}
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
      <PathPick value={field} options={fields} onChange={setField} label={t("events.filterProperty")} />
      <Word label={t("events.comparison")} value={op} shown={op === "eq" ? t("events.is") : t("events.isNot")} onChange={(v) => setOp(v as Where["op"])}>
        <option value="eq">{t("events.is")}</option>
        <option value="neq">{t("events.isNot")}</option>
      </Word>
      <input className="ask-in" aria-label={t("events.value")} list="ev-values" value={value} placeholder={t("events.valuePlaceholder")} onChange={(e) => setValue(e.target.value)} />
      <datalist id="ev-values">
        {examples.map((x) => (
          <option key={x} value={x} />
        ))}
      </datalist>
      <button type="submit" className="btn sm" disabled={!field || !value}>
        {t("common.add")}
      </button>
      <button type="button" className="icon-btn" aria-label={t("events.cancelFilter")} onClick={() => setOpen(false)}>
        <IconX size={14} />
      </button>
    </form>
  );
}

const fieldsOf = (schema: EventSchema, event: string) => schema.fields.filter((f) => f.events.includes(event));
const splittable = (f: EventField) => !f.sensitive && (f.type === "string" || f.type === "boolean" || (f.type === "number" && f.distinct <= 20));

/** Custom events: anything an app sends, measured however you ask. */
export function EventsPage() {
  const { t } = useTranslate();
  const { range } = useApp();
  const schemaQ = useEventSchema(WINDOW[range].hours);
  const schema = schemaQ.data;

  if (schemaQ.isPending || schemaQ.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("nav.events")}</h1>
        <QueryState loading={schemaQ.isPending} error={schemaQ.error}>{null}</QueryState>
      </div>
    );
  }
  return <Events schema={schema!} range={WINDOW[range]} />;
}

function Events({ schema, range }: { schema: EventSchema; range: { hours: number; wordKey: string } }) {
  const { env, toast } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const { compact, full } = formatsFor(locale);
  const rangeWord = t(range.wordKey);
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
        <h1>{t("nav.events")}</h1>
        <p>
          {t("events.desc")}{" "}
          {total > 0 ? (
            <>
              {t("events.totalLine", {
                count: full.format(total),
                apps: apps.length
                  ? `${apps.length === 1 ? t("events.oneApp") : t("events.appsCount", { count: apps.length })} (${apps.join(", ")})`
                  : t("events.yourApps"),
                range: rangeWord,
              })}
            </>
          ) : (
            <>{t("events.nothingInRange", { range: rangeWord })}</>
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
    name: q.group ? groupWord(s.key, t) : (MEASURES.find((m) => m.value === q.measure) ? t(MEASURES.find((m) => m.value === q.measure)!.labelKey) : q.measure),
    values: s.values.map((v) => (v === null ? (additive(q.measure) ? 0 : Number.NaN) : v)),
    color: q.group ? color(s.key) : DATA[0],
  }));
  const unit = (v: number) => (needsField(q.measure) ? fmtValue(v, fieldLabel, false, fieldRole, locale) : compact.format(v));
  const deployMarks = (changeEventsQ.data ?? []).map((c) => ({ min: minutesOf(c.occurredAt), label: c.version ? `${c.kind} ${c.version}` : c.title }));
  const sum = series.reduce((a, s) => a + (s.value ?? 0), 0);
  const top = series.reduce<(typeof series)[number] | undefined>((best, s) => (s.key !== "Other" && (s.value ?? -Infinity) > (best?.value ?? -Infinity) ? s : best), undefined);
  const low = series.reduce<(typeof series)[number] | undefined>((best, s) => (s.key !== "Other" && s.value !== null && s.value < (best?.value ?? Infinity) ? s : best), undefined);
  const peak = Math.max(1, ...series.map((s) => s.value ?? 0));
  const measureWord = (MEASURES.find((m) => m.value === q.measure) ? t(MEASURES.find((m) => m.value === q.measure)!.labelKey) : "").toLowerCase();

  let answer: React.ReactNode = null;
  if (result.data && series.length === 0) answer = <>{t("events.noEvents", { event: q.event, suffix: q.where.length ? t("events.matchFilters") : "", range: rangeWord })}</>;
  else if (result.data && !q.group && top?.value != null)
    answer = (
      <>
        <b className="answer-v">{fmtValue(top.value, fieldLabel, true, fieldRole, locale)}</b>{" "}
        {t("events.answerSuffix", {
          label: needsField(q.measure)
            ? t("events.measureLabel", { measure: measureWord, field })
            : q.measure === "count"
              ? t("events.eventCount", { event: q.event })
              : t("events.differentSenders"),
          range: rangeWord,
        })}
      </>
    );
  else if (result.data && top?.value != null)
    answer = additive(q.measure) ? (
      <>
        <b className="answer-k">{groupWord(top.key, t)}</b> {t("events.leadsWith")} <b>{fmtValue(top.value, fieldLabel, false, fieldRole, locale)}</b>, {t("events.percentOf", { pct: sum ? Math.round((top.value / sum) * 100) : 0, total: fmtValue(sum, fieldLabel, false, fieldRole, locale) })}
      </>
    ) : (
      <>
        <b className="answer-k">{groupWord(top.key, t)}</b> {t("events.isHighestAt")} <b>{fmtValue(top.value, fieldLabel, false, fieldRole, locale)}</b>
        {low && low.key !== top.key && (
          <>
            , <b className="answer-k">{groupWord(low.key, t)}</b> {t("events.isLowestAt")} <b>{fmtValue(low.value!, fieldLabel, false, fieldRole, locale)}</b>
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
    toast(t("events.measureSaved"), { tone: "up" });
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
              aria-label={t("events.deleteSaved", { name: m.name })}
              onClick={() => void deleteMeasure.mutateAsync(m.id).then(() => toast(t("events.measureDeleted"), { tone: "up" }))}
            >
              <IconX size={12} />
            </button>
          </span>
        ))}
        {savingOpen ? (
          <form className="inline-flex items-center gap-1.5" onSubmit={(e) => void submitSave(e)}>
            <input className="ask-in" value={saveName} onChange={(e) => setSaveName(e.target.value)} placeholder={t("events.measureName")} maxLength={120} autoFocus />
            <button type="submit" className="btn sm" disabled={!saveName.trim() || saveMeasure.isPending}>{t("common.save")}</button>
            <button type="button" className="icon-btn" aria-label={t("events.cancelSave")} onClick={() => setSavingOpen(false)}><IconX size={14} /></button>
          </form>
        ) : (
          <button type="button" className="btn ghost sm" onClick={() => setSavingOpen(true)}>
            <IconBookmark size={13} /> {t("events.saveMeasure")}
          </button>
        )}
      </div>

      <section className="card ask" aria-label={t("events.question")}>
        <div className="ask-q">
          <Word label={t("events.measure")} value={q.measure} shown={t(MEASURES.find((m) => m.value === q.measure)!.labelKey)} onChange={(m) => q.set({ m: m === "count" ? "" : m })}>
            {MEASURES.map((m) => (
              <option key={m.value} value={m.value}>
                {t(m.labelKey)}
              </option>
            ))}
          </Word>
          {needsField(q.measure) && (
            <>
              <PathPick value={field} options={numbers} onChange={(f) => q.set({ f })} label={t("events.numberToMeasure")} />
              <span>{t("events.in")}</span>
            </>
          )}
          <Word label={t("events.event")} value={q.event} shown={q.event} onChange={(e) => q.set({ e, f: "", g: "", w: [] })}>
            {schema.events.map((e) => (
              <option key={e.name} value={e.name}>
                {e.name}
              </option>
            ))}
            {!schema.events.some((e) => e.name === q.event) && <option value={q.event}>{q.event}</option>}
          </Word>
          <span>{t("events.splitBy")}</span>
          <PathPick value={q.group} options={splits} onChange={(g) => q.set({ g })} none={t("events.nothing")} label={t("events.splitByLabel")} />
        </div>
        <div className="ask-w">
          {q.where.map((w, i) => (
            <span key={`${w.field}${w.op}${w.value}`} className="chip">
              <span className="mono">{w.field}</span> {w.op === "eq" ? t("events.is") : t("events.isNot")} <b>{w.value}</b>
              <button type="button" aria-label={t("events.removeFilter", { field: w.field })} onClick={() => q.set({ w: q.where.filter((_, j) => j !== i) })}>
                <IconX size={12} />
              </button>
            </span>
          ))}
          {q.where.length < 5 && <AddFilter fields={fields} onAdd={(w) => q.set({ w: [...q.where, w] })} />}
        </div>

        {needsField(q.measure) && !field ? (
          <p className="empty">
            {t("events.noNumbers", { event: q.event })}
          </p>
        ) : result.error ? (
          <p className="empty">{result.error instanceof Error ? result.error.message : t("events.measureFailed")}</p>
        ) : (
          <>
            <p className="answer" aria-live="polite" data-stale={result.isFetching && result.isPlaceholderData ? "" : undefined}>
              {answer ?? t("events.measuring")}
            </p>
            <div className="ask-body" data-split={q.group && series.length > 0 ? "" : undefined}>
              <div className="ask-chart">
                {result.data && series.length > 0 && <SeriesChart series={chart} t0={minutesOf(result.data.from)} step={result.data.stepSeconds / 60} unit={unit} h={230} focus={focus} onFocus={setFocus} marks={deployMarks} status="up" />}
              </div>
              {q.group && series.length > 0 && (
                <ol className="brk" aria-label={t("events.splitByAria", { field: q.group })}>
                  {series.map((s) => {
                    const c = color(s.key);
                    const canDrill = s.key !== "Other" && s.key !== "(none)";
                    const row = (
                      <>
                        <span className="brk-k">
                          <i style={{ background: c ?? "var(--line-3)" }} />
                          <span>{groupWord(s.key, t)}</span>
                        </span>
                        <span className="brk-v">
                          {s.value === null ? t("events.noneValue") : fmtValue(s.value, fieldLabel, false, undefined, locale)}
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
                          <button type="button" className="brk-row" onClick={() => drill(s.key)} title={t("events.drillTitle", { group: groupWord(s.key, t) })}>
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
            {result.data?.truncated && <p className="sub ask-note">{t("events.truncatedNote")}</p>}
            {q.group && series.length > 1 && <p className="sub ask-note">{t("events.clickGroupNote")}</p>}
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const { full } = formatsFor(locale);
  return (
    <Card title={t("events.properties")} action={<span className="sub">{t("events.propertiesSub", { event, count: full.format(schema.sampled) })}</span>} pad={false}>
      {fields.length === 0 ? (
        <p className="empty-line">{t("events.noProperties", { event })}</p>
      ) : (
        <div className="tw">
          <table className="t mt">
            <thead>
              <tr>
                <th scope="col">{t("events.colProperty")}</th>
                <th scope="col" className="hide-sm">
                  {t("events.colType")}
                </th>
                <th scope="col">{t("events.colRole")}</th>
                <th scope="col">{t("events.colValues")}</th>
                <th scope="col" className="r">
                  <span className="sr">{t("events.colUse")}</span>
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
                        aria-label={t("events.roleFor", { key: f.key })}
                        value={role}
                        onChange={(e) => {
                          const nextRole = e.target.value as EventFieldRole["role"];
                          setRole.mutate(
                            { key: f.key, role: nextRole },
                            {
                              onSuccess: () => toast(t("events.roleUpdated", { key: f.key }), { tone: "up" }),
                              onError: (err) => toast(err.message, { tone: "down" }),
                            },
                          );
                        }}
                      >
                        <option value="default">{t("events.roleDefault")}</option>
                        <option value="personal">{t("events.rolePersonal")}</option>
                        <option value="money">{t("events.roleMoney")}</option>
                        <option value="duration">{t("events.roleDuration")}</option>
                      </Select>
                    </td>
                    <td className="ev-vals">
                      {f.sensitive ? (
                        <span className="dim">
                          <IconLock size={12} /> {role === "personal" ? t("events.hiddenPersonal") : t("events.hiddenLooksPersonal")}
                        </span>
                      ) : f.type === "number" && f.min != null && f.max != null ? (
                        <span>
                          {fmtValue(f.min, f.key, false, role, locale)} {t("events.to")} {fmtValue(f.max, f.key, false, role, locale)}
                        </span>
                      ) : f.type === "object" ? (
                        <span className="dim">{t("events.nestedHint", { key: f.key })}</span>
                      ) : (
                        <span title={f.examples.join(", ")}>
                          {f.examples
                            .filter((e) => e !== null && e !== "")
                            .slice(0, 4)
                            .join(", ") || t("events.emptyValue")}
                          {f.distinct > 4 && <span className="dim">{t("events.andMore", { count: full.format(f.distinct - 4) })}</span>}
                        </span>
                      )}
                    </td>
                    <td className="r">
                      {inUse ? (
                        <span className="pill up">{t("events.inUse")}</span>
                      ) : f.type === "number" ? (
                        <button type="button" className="btn ghost sm" onClick={() => onMeasure(f.key)}>
                          {t("events.measureBtn")}
                        </button>
                      ) : splittable(f) ? (
                        <button type="button" className="btn ghost sm" onClick={() => onSplit(f.key)}>
                          {t("events.splitBtn")}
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
  const { t } = useTranslate();
  const [only, setOnly] = useState<"all" | "one">("all");
  const recent = useRecentEvents(only === "one" ? event : undefined, 30);
  return (
    <Card
      title={
        <span className="ev-live">
          <i aria-hidden="true" />
          {t("events.arrivingNow")}
        </span>
      }
      action={
        <Seg
          size="sm"
          label={t("events.show")}
          items={[
            { value: "all", label: t("events.allEvents") },
            { value: "one", label: t("events.onlyThisEvent") },
          ]}
          value={only}
          onChange={setOnly}
        />
      }
      pad={false}
    >
      {recent.isPending ? (
        <p className="empty-line">{t("events.loading")}</p>
      ) : recent.error ? (
        <p className="empty-line">{recent.error instanceof Error ? recent.error.message : t("events.loadEventsError")}</p>
      ) : recent.data.length === 0 ? (
        <p className="empty-line">{t("events.nothingArrived")}</p>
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  return (
    <li>
      <details>
        <summary>
          <span className="evs-t mono">{when(e.time, locale)}</span>
          <span className="evs-n">{e.name}</span>
          <span className="evs-a">{e.app || t("events.signedInUser")}</span>
          <span className="evs-p mono">{logfmt(e.properties)}</span>
        </summary>
        <pre className="mono evs-json" role="region" aria-label={t("events.eventJsonAria", { name: e.name || "payload" })} tabIndex={0}>{JSON.stringify({ id: e.id, source: e.source, distinctId: e.distinctId, time: e.time, properties: e.properties }, null, 2)}</pre>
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

const WAYS: { value: Way; labelKey: string; noteKey: string }[] = [
  { value: "posthog", labelKey: "events.wayPosthog", noteKey: "events.wayPosthogNote" },
  { value: "segment", labelKey: "events.waySegment", noteKey: "events.waySegmentNote" },
  { value: "http", labelKey: "events.wayHttp", noteKey: "events.wayHttpNote" },
  { value: "nocode", labelKey: "events.wayNoCode", noteKey: "events.wayNoCodeNote" },
];

function Connect({ empty = false }: { empty?: boolean }) {
  const { t } = useTranslate();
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
        onSuccess: () => toast(t("events.testSent")),
        onError: (err) => toast(err instanceof Error ? err.message : t("events.testError"), { tone: "down" }),
      },
    );
  return (
    <Card title={empty ? t("events.connectEmpty") : t("events.connectTitle")}>
      <div className="ev-ways">
        <Seg size="sm" label={t("events.howToConnect")} items={WAYS.map((x) => ({ value: x.value, label: t(x.labelKey) }))} value={way} onChange={setWay} />
      </div>
      <p className="ev-note">{t(w.noteKey)}</p>
      <div className="code">
        <pre className="mono" role="region" aria-label={t("events.integrationSnippetAria")} tabIndex={0}>{snippet}</pre>
        <Copy text={snippet} label={t("events.snippetLabel")} />
      </div>
      <p className="ev-note">
        {t("events.ingestNote")}
      </p>
      <div className="ev-act">
        <Link className="btn sm" to="/settings?tab=api">
          {t("events.makeToken")}
        </Link>
        <button type="button" className="btn ghost sm" onClick={test} disabled={send.isPending}>
          <IconSend size={14} />
          {t("events.sendTestEvent")}
        </button>
      </div>
    </Card>
  );
}
