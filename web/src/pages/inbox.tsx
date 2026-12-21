import {
  IconAlertTriangle,
  IconApi,
  IconBrandSentry,
  IconBug,
  IconCheck,
  IconClick,
  IconFile,
  IconFlame,
  IconMail,
  IconMessageCircle,
  IconPlayerPlay,
  IconRoute,
  IconSearch,
  IconSend,
  IconUserCheck,
  IconWorldUpload,
} from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";

import { Av, Seg, type Status } from "@/components/pennant/kit";
import { SampleNote } from "@/components/pennant/sample";
import { useApp } from "@/components/pennant/state";
import { conversations as seed, replies, type Channel, type Conversation, type Moment } from "@/sample/inbox";

const ME = "Ana Novak";
const channelIcon: Record<Channel, typeof IconMail> = { widget: IconMessageCircle, email: IconMail, sentry: IconBrandSentry, api: IconApi };
const channelName: Record<Channel, string> = { widget: "In-app report", email: "Email", sentry: "Sentry feedback", api: "API" };
const momentIcon: Record<Moment["kind"], typeof IconClick> = { page: IconFile, click: IconClick, error: IconBug, request: IconWorldUpload, rage: IconAlertTriangle };

type View = "mine" | "unassigned" | "all";

function target(c: Conversation): { status: Status; text: string } | null {
  if (c.replyIn == null || c.status !== "open") return null;
  if (c.replyIn < 0) return { status: "down", text: `Reply overdue ${-c.replyIn} min` };
  if (c.replyIn < 30) return { status: "warn", text: `Reply in ${c.replyIn} min` };
  return { status: "up", text: c.replyIn >= 90 ? `Reply in ${Math.round(c.replyIn / 60)} h` : `Reply in ${c.replyIn} min` };
}

/** Inbox: conversations with customers. Each report arrives with what the customer saw and links to its issue and incident. */
export function InboxPage() {
  const app = useApp();
  const [list, setList] = useState(seed);
  const [view, setView] = useState<View>("all");
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(seed[0]!.id);

  const shown = useMemo(
    () =>
      list.filter(
        (c) =>
          (view === "all" || (view === "mine" ? c.assignee === ME : !c.assignee)) &&
          (!q || `${c.subject} ${c.customer.name} ${c.customer.email} ${c.label ?? ""}`.toLowerCase().includes(q.toLowerCase())),
      ),
    [list, view, q],
  );
  const current = list.find((c) => c.id === sel) ?? shown[0];
  const open = list.filter((c) => c.status !== "resolved");
  const linked = open.filter((c) => c.issue).length;

  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea") || document.querySelector("dialog[open], [role=dialog]")) return;
      if (e.key !== "j" && e.key !== "k") return;
      const i = shown.findIndex((c) => c.id === current?.id);
      const next = shown[Math.max(0, Math.min(shown.length - 1, i + (e.key === "j" ? 1 : -1)))];
      if (next) setSel(next.id);
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [shown, current]);

  const update = (id: string, patch: Partial<Conversation>) => setList((l) => l.map((c) => (c.id === id ? { ...c, ...patch } : c)));

  return (
    <div className="page">
      <SampleNote module="inbox" />
      <div className="ph">
        <div>
          <h1>Inbox</h1>
          <p>
            {open.length} open conversations. {linked} of them point at the same bug, issue E-2041, and arrived during incident 142; the rest are ordinary support.
          </p>
        </div>
      </div>

      <div className="ibx">
        <section className="card ibx-q" aria-label="Conversations">
          <div className="toolbar">
            <Seg size="sm" label="Show" items={[{ value: "all", label: "All" }, { value: "mine", label: "Mine" }, { value: "unassigned", label: "Unassigned" }]} value={view} onChange={setView} />
          </div>
          <label className="input ibx-search">
            <IconSearch size={15} />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search customers and subjects" aria-label="Search conversations" />
          </label>
          <ul className="ibx-list">
            {shown.map((c) => {
              const tg = target(c);
              const Ch = channelIcon[c.channel];
              return (
                <li key={c.id}>
                  <button type="button" className="ibx-row" aria-current={c.id === current?.id || undefined} data-done={c.status === "resolved" || undefined} onClick={() => setSel(c.id)}>
                    <Av n={c.customer.name} />
                    <span className="ibx-row-m">
                      <span className="ibx-row-top">
                        <b>{c.customer.name}</b>
                        <span className="muted">{c.at}</span>
                      </span>
                      <span className="ibx-subj">{c.subject}</span>
                      <span className="ibx-row-meta">
                        <Ch size={13} aria-label={channelName[c.channel]} />
                        {tg && <span className="sla" data-s={tg.status}>{tg.text}</span>}
                        {c.status === "waiting" && <span className="sla" data-s="off">Waiting on customer</span>}
                        {c.status === "resolved" && <span className="sla" data-s="off">Resolved</span>}
                        {c.issue && <span className="link-chip">{c.issue.id}</span>}
                      </span>
                    </span>
                  </button>
                </li>
              );
            })}
            {shown.length === 0 && <li className="empty-line">Nothing here. Conversations assigned to you appear under Mine.</li>}
          </ul>
        </section>

        {current && <Thread key={current.id} c={current} onUpdate={(p) => update(current.id, p)} toast={app.toast} />}
        {current && <Context c={current} />}
      </div>
    </div>
  );
}

function Thread({ c, onUpdate, toast }: { c: Conversation; onUpdate: (p: Partial<Conversation>) => void; toast: ReturnType<typeof useApp>["toast"] }) {
  const [text, setText] = useState("");
  const send = () => {
    const body = text.trim();
    if (!body) return;
    onUpdate({ messages: [...c.messages, { kind: "member", at: "14:46", who: ME, text: body }], replyIn: undefined, status: "waiting" });
    setText("");
    toast(`Reply sent to ${c.customer.name} by ${channelName[c.channel].toLowerCase()}`);
  };
  return (
    <section className="card ibx-t" aria-label="Conversation">
      <header className="ibx-th">
        <div style={{ minWidth: 0 }}>
          <h2>{c.subject}</h2>
          <div className="sub">
            {c.customer.name}
            {c.customer.company ? `, ${c.customer.company}` : ""} via {channelName[c.channel].toLowerCase()}
            {c.team ? `. Team ${c.team}` : ""}
          </div>
        </div>
        <span className="grow" />
        {c.assignee !== ME && c.status !== "resolved" && (
          <button type="button" className="btn sm" onClick={() => (onUpdate({ assignee: ME }), toast("Assigned to you"))}>
            <IconUserCheck size={14} />
            Assign to me
          </button>
        )}
        {c.status !== "resolved" ? (
          <button
            type="button"
            className="btn sm"
            onClick={() => {
              const prev = c.status;
              onUpdate({ status: "resolved" });
              toast("Conversation resolved", { action: { label: "Undo", run: () => onUpdate({ status: prev }) } });
            }}
          >
            <IconCheck size={14} />
            Resolve
          </button>
        ) : (
          <button type="button" className="btn sm" onClick={() => onUpdate({ status: "open" })}>
            Reopen
          </button>
        )}
      </header>
      <ol className="msgs">
        {c.messages.map((m, i) =>
          m.kind === "system" ? (
            <li key={i} className="msg-sys">
              <span>{m.text}</span>
              <span className="muted">{m.at}</span>
            </li>
          ) : (
            <li key={i} className={m.kind === "member" ? "msg me" : "msg"}>
              <Av n={m.kind === "member" ? m.who : c.customer.name} tint={m.kind === "member" ? "var(--green-hi)" : undefined} />
              <div className="msg-b">
                <div className="msg-h">
                  <b>{m.kind === "member" ? m.who : c.customer.name}</b>
                  <span className="muted">{m.at}</span>
                </div>
                <p>{m.text}</p>
              </div>
            </li>
          ),
        )}
      </ol>
      <div className="reply">
        <div className="reply-chips">
          {replies.map((r) => (
            <button key={r.label} type="button" className="chip" onClick={() => setText(r.text)}>
              {r.label}
            </button>
          ))}
        </div>
        <textarea value={text} onChange={(e) => setText(e.target.value)} rows={3} placeholder={`Reply to ${c.customer.name.split(" ")[0]} by ${channelName[c.channel].toLowerCase()}`} aria-label="Reply" />
        <div className="reply-foot">
          <span className="sub">
            {c.issue ? `When ${c.issue.id} ships, everyone in its ${c.sameIssue ?? 1} linked conversations gets a prepared update.` : "Ctrl Enter to send."}
          </span>
          <button type="button" className="btn pri sm" disabled={!text.trim()} onClick={send}>
            <IconSend size={14} />
            Send reply
          </button>
        </div>
      </div>
    </section>
  );
}

function Context({ c }: { c: Conversation }) {
  return (
    <aside className="ibx-c" aria-label="What they saw">
      <section className="card ibx-card">
        <div className="who">
          <Av n={c.customer.name} lg />
          <div style={{ minWidth: 0 }}>
            <b>{c.customer.name}</b>
            <span className="sub">{c.customer.email}</span>
          </div>
        </div>
        <dl className="facts compact">
          <div>
            <dt>Plan</dt>
            <dd>{c.customer.plan}</dd>
          </div>
          <div>
            <dt>Customer since</dt>
            <dd>{c.customer.since}</dd>
          </div>
          <div>
            <dt>Earlier conversations</dt>
            <dd>{c.customer.earlier}</dd>
          </div>
        </dl>
      </section>

      {c.session ? (
        <section className="card ibx-card">
          <div className="ibx-card-h">
            <b>What they saw</b>
            <Link to="/sessions" className="btn sm ghost">
              <IconPlayerPlay size={14} />
              Replay
            </Link>
          </div>
          <SessionTrack moments={c.session.moments} />
          <ul className="moments" aria-label="Session events">
            {c.session.moments.map((m) => {
              const I = momentIcon[m.kind];
              return (
                <li key={m.t + m.label} data-bad>
                  <I size={14} />
                  <span>{m.label}</span>
                  <span className="muted">{m.t} s before</span>
                </li>
              );
            })}
          </ul>
          <div className="sub" style={{ marginTop: 8 }}>
            {c.session.device}, {c.session.release}
          </div>
        </section>
      ) : (
        <section className="card ibx-card">
          <b>No session</b>
          <p className="sub" style={{ margin: "4px 0 0" }}>This came by email from someone without an app session today, so there is nothing to attach. Reports from the app arrive with the last five minutes.</p>
        </section>
      )}

      {(c.issue || c.incident) && (
        <section className="card ibx-card">
          <b style={{ display: "block", marginBottom: 8 }}>Linked</b>
          {c.issue && (
            <Link to="/issues" className="linked">
              <IconBug size={15} />
              <span style={{ minWidth: 0 }}>
                <b>{c.issue.id}</b>
                <span>{c.issue.title}</span>
              </span>
              <span className="linked-n">
                {c.issue.people} people
                <br />
                {c.sameIssue} reports
              </span>
            </Link>
          )}
          {c.incident && (
            <Link to="/incidents" className="linked">
              <IconFlame size={15} />
              <span style={{ minWidth: 0 }}>
                <b>Incident {c.incident.id}</b>
                <span>{c.incident.title}</span>
              </span>
            </Link>
          )}
        </section>
      )}

      {c.failed && c.failed.length > 0 && (
        <section className="card ibx-card">
          <b style={{ display: "block", marginBottom: 8 }}>Failed and slow requests</b>
          <ul className="reqs">
            {c.failed.map((r) => (
              <li key={r.trace}>
                <span className="mono">
                  {r.method} {r.path}
                </span>
                <span className={r.status >= 500 ? "down" : "warn"}>{r.status}</span>
                <span className="muted">{r.ms >= 1000 ? `${(r.ms / 1000).toFixed(1)} s` : `${r.ms} ms`}</span>
                <Link to="/traces" aria-label={`Open trace ${r.trace}`} className="icon-btn">
                  <IconRoute size={14} />
                </Link>
              </li>
            ))}
          </ul>
        </section>
      )}
    </aside>
  );
}

/** The last five minutes of a session as one track: what they did in grey, what went wrong in colour. */
function SessionTrack({ moments }: { moments: Moment[] }) {
  const span = 300;
  return (
    <div className="track" aria-hidden="true">
      <div className="track-line" />
      {moments.map((m) => (
        <span
          key={m.t + m.label}
          className="track-m"
          data-kind={m.kind}
          data-bad={m.bad || undefined}
          style={{ left: `${(1 - m.t / span) * 100}%` }}
        />
      ))}
      <span className="track-end" />
      <div className="track-ax">
        <span>5 min before</span>
        <span>report</span>
      </div>
    </div>
  );
}
