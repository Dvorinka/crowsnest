import { IconExternalLink, IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState, useSyncExternalStore } from "react";

import { useMonitors, usePublicStatus, usePutStatusPage, useStatusPageConfig, type Monitor } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, Pennant, Strip, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";

// ponytail: the API has no list endpoint for status pages yet, so this browser remembers the slugs it opened or saved.
// Upgrade path: GET /status-pages, then drop this store.
const KEY = "crowsnest.statusPages";
const listeners = new Set<() => void>();
const read = () => localStorage.getItem(KEY) ?? "[]";
function remember(slug: string) {
  const list = JSON.parse(read()) as string[];
  if (list.includes(slug)) return;
  localStorage.setItem(KEY, JSON.stringify([...list, slug]));
  listeners.forEach((l) => l());
}
function useKnown(): string[] {
  const raw = useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    read,
  );
  return JSON.parse(raw) as string[];
}

const SLUG = /^[a-z0-9-]{1,63}$/;
const flag: Record<string, Status> = { up: "up", degraded: "warn", down: "down", paused: "off" };
const bar: Record<string, string> = { up: "u", degraded: "w", down: "d", none: "n" };

type Group = { name: string; monitorIds: string[] };

function Opener({ onOpen }: { onOpen: (slug: string) => void }) {
  const [slug, setSlug] = useState("");
  const ok = SLUG.test(slug);
  return (
    <form
      className="sp-open"
      onSubmit={(e) => {
        e.preventDefault();
        if (ok) onOpen(slug);
      }}
    >
      <label htmlFor="sp-slug">Address</label>
      <div className="sp-slug">
        <span className="mono">{window.location.host}/status/</span>
        <input id="sp-slug" className="mono" value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="acme" autoComplete="off" spellCheck={false} />
      </div>
      <button type="submit" className="btn pri sm" disabled={!ok}>
        Open or create
      </button>
      <p className="sub">Lowercase letters, digits and dashes. Pages defined in crowsnest.yaml open here too.</p>
    </form>
  );
}

function Editor({ slug, monitors }: { slug: string; monitors: Monitor[] }) {
  const { toast } = useApp();
  const config = useStatusPageConfig(slug);
  const put = usePutStatusPage();
  const missing = config.error && /not exist|404|not_found/i.test(config.error.message);
  const [title, setTitle] = useState("");
  const [groups, setGroups] = useState<Group[]>([{ name: "Website", monitorIds: [] }]);

  useEffect(() => {
    if (!config.data) return;
    setTitle(config.data.title);
    const g = (config.data.groups as unknown as Group[]).map((x) => ({ name: String(x.name ?? ""), monitorIds: Array.isArray(x.monitorIds) ? x.monitorIds.map(String) : [] }));
    if (g.length) setGroups(g);
  }, [config.data]);

  if (config.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (config.error && !missing) return <QueryState loading={false} error={config.error}>{null}</QueryState>;

  const problem = !title.trim() ? "Give the page a title." : groups.some((g) => !g.name.trim()) ? "Every group needs a name." : groups.some((g) => g.monitorIds.length === 0) ? "Every group needs at least one check." : null;
  const toggle = (gi: number, id: string) => setGroups((gs) => gs.map((g, i) => (i !== gi ? g : { ...g, monitorIds: g.monitorIds.includes(id) ? g.monitorIds.filter((x) => x !== id) : [...g.monitorIds, id] })));

  return (
    <Card title={missing ? "New page" : "Edit page"} action={<span className="sub">{missing ? "Not saved yet" : "Saved pages update for visitors within 30 seconds"}</span>}>
      <form
        className="sp-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (problem) return;
          put.mutate(
            { slug, body: { title: title.trim(), groups: groups.map((g) => ({ name: g.name.trim(), monitorIds: g.monitorIds })) } },
            { onSuccess: () => toast(missing ? "Status page published" : "Status page saved", { tone: "up" }), onError: (err) => toast(err.message, { tone: "down" }) },
          );
        }}
      >
        <label className="sp-field">
          <span>Title</span>
          <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Acme status" maxLength={160} />
        </label>
        {groups.map((g, gi) => (
          <fieldset key={gi} className="sp-group">
            <div className="sp-group-h">
              <input aria-label={`Group ${gi + 1} name`} value={g.name} onChange={(e) => setGroups((gs) => gs.map((x, i) => (i === gi ? { ...x, name: e.target.value } : x)))} placeholder="Group name" />
              <span className="sub">{g.monitorIds.length} checks</span>
              {groups.length > 1 && (
                <button type="button" className="icon-btn" aria-label={`Remove group ${g.name || gi + 1}`} onClick={() => setGroups((gs) => gs.filter((_, i) => i !== gi))}>
                  <IconTrash size={15} />
                </button>
              )}
            </div>
            <div className="sp-pick">
              {monitors.length === 0 && <span className="sub">No checks yet. Add one in Uptime first.</span>}
              {monitors.map((m) => (
                <button key={m.id} type="button" className="sp-chip" aria-pressed={g.monitorIds.includes(m.id)} onClick={() => toggle(gi, m.id)}>
                  <Pennant status={flag[m.status] ?? "off"} size={11} />
                  {m.name}
                </button>
              ))}
            </div>
          </fieldset>
        ))}
        <div className="sp-actions">
          <button type="button" className="btn ghost sm" onClick={() => setGroups((gs) => [...gs, { name: "", monitorIds: [] }])} disabled={groups.length >= 20}>
            <IconPlus size={14} />
            Add a group
          </button>
          <span className="grow" />
          {problem && <span className="sub">{problem}</span>}
          <button type="submit" className="btn pri sm" disabled={!!problem || put.isPending}>
            {missing ? "Publish page" : "Save changes"}
          </button>
        </div>
      </form>
    </Card>
  );
}

/** What visitors see, from the same public endpoint they load. */
function Preview({ slug }: { slug: string }) {
  const q = usePublicStatus(slug);
  if (q.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (q.error || !q.data) return <Card title="What visitors see">
    <p className="sub" style={{ margin: 0 }}>Publish the page to see it here.</p>
  </Card>;
  const p = q.data;
  const all = (p.groups ?? []).flatMap((g) => g.monitors ?? []);
  const down = all.filter((m) => m.status === "down").length;
  const slow = all.filter((m) => m.status === "degraded").length;
  const state: Status = down ? "down" : slow ? "warn" : "up";
  const open = (p.incidents ?? []).filter((i) => i.state === "open");
  return (
    <Card
      title="What visitors see"
      action={
        <a className="btn ghost sm" href={`/status/${slug}`} target="_blank" rel="noreferrer">
          Open public page
          <IconExternalLink size={13} />
        </a>
      }
    >
      <div className="sp-prev" data-state={state}>
        <div className="sp-prev-h">
          <Pennant status={state} size={20} wave={state !== "up"} />
          <div>
            <b>{p.title}</b>
            <span>{down ? `${down} ${down === 1 ? "part is" : "parts are"} down` : slow ? `${slow} ${slow === 1 ? "part is" : "parts are"} slow` : "Everything works"}</span>
          </div>
        </div>
        {open.map((i) => (
          <div key={i.id} className="sp-inc">
            <b>{i.monitorName ?? "Incident"}</b>
            <span>{i.title || "Investigating"}</span>
          </div>
        ))}
        {(p.groups ?? []).map((g) => (
          <div key={g.name} className="sp-prev-g">
            <span className="sp-prev-gl">{g.name}</span>
            {(g.monitors ?? []).map((m) => (
              <div key={m.id} className="sp-prev-m">
                <div className="sp-prev-mh">
                  <Pennant status={flag[m.status ?? ""] ?? "off"} size={11} />
                  <span>{m.name}</span>
                  <span className="grow" />
                  <span className="sub">{m.uptime?.d90 != null ? `${m.uptime.d90.toFixed(2)}%` : "No data"}</span>
                </div>
                <Strip cells={((m.history ?? []) as string[]).map((c) => bar[c] ?? "n").join("") || "n"} h={18} days />
              </div>
            ))}
          </div>
        ))}
      </div>
    </Card>
  );
}

/** Status pages: the public face of your checks. Incidents on the checks you pick show up there on their own. */
export function StatusPagesPage() {
  const known = useKnown();
  const monitors = useMonitors();
  const [slug, setSlug] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const current = slug ?? known[0] ?? null;
  const open = (s: string) => {
    remember(s);
    setSlug(s);
    setAdding(false);
  };
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Status pages</h1>
          <p>Public pages that tell customers which parts of your product work. Pick the checks to show; incidents on them appear and close on their own. Replies to customers who wrote in live in the Inbox.</p>
        </div>
      </div>
      {(known.length > 0 || adding) && (
        <div className="tabs" role="tablist" aria-label="Status pages">
          {known.map((s) => (
            <button key={s} type="button" role="tab" aria-selected={s === current && !adding} onClick={() => open(s)}>
              /status/{s}
            </button>
          ))}
          <button type="button" role="tab" aria-selected={adding} onClick={() => setAdding(true)}>
            <IconPlus size={13} style={{ verticalAlign: -2 }} /> Another page
          </button>
        </div>
      )}
      {!current || adding ? (
        <Card title={known.length ? "Open or create another page" : "Start a status page"}>
          <Opener onOpen={open} />
        </Card>
      ) : monitors.isPending || monitors.error ? (
        <QueryState loading={monitors.isPending} error={monitors.error}>{null}</QueryState>
      ) : (
        <div className="sp-grid" key={current}>
          <Editor slug={current} monitors={monitors.data ?? []} />
          <Preview slug={current} />
        </div>
      )}
    </div>
  );
}
