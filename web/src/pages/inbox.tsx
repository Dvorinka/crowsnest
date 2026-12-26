import {
  IconApi,
  IconBrandSentry,
  IconBug,
  IconCheck,
  IconCopy,
  IconFlame,
  IconLink,
  IconMail,
  IconMessageCircle,
  IconPlus,
  IconSearch,
  IconSend,
  IconSettings,
  IconTrash,
  IconUserCheck,
} from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router";

import {
  useCreateInboxAddress,
  useCreateIngestKey,
  useCreateInboxRule,
  useCreateInboxTarget,
  useDeleteInboxRule,
  useDeleteInboxTarget,
  useInboxAddress,
  useInboxContext,
  useInboxConversation,
  useInboxConversations,
  useInboxMisses,
  useInboxReplyTargets,
  useInboxRoutingRules,
  useIncidents,
  useIngestKeys,
  useIssues,
  useLinkInboxConversation,
  useProjectModules,
  useSendInboxMessage,
  useUpdateProjectModule,
  useUpdateInboxConversation,
  useUpdateInboxRule,
  useUpdateInboxTarget,
  type InboxMessage,
  type InboxMiss,
  type InboxReplyTarget,
  type InboxRoutingRule,
} from "@/api/hooks";
import { Av, EmptyState, Pennant, Seg, type Status } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useModuleEnabled } from "@/lib/modules";
import { sanitizeText } from "@/lib/issues-helpers";
import { formatWhen } from "@/lib/issues-helpers";

const CHANNELS: Record<string, { label: string; icon: typeof IconMail }> = {
  api: { label: "API", icon: IconApi },
  snippet: { label: "In-app report", icon: IconMessageCircle },
  sentry_feedback: { label: "Sentry feedback", icon: IconBrandSentry },
  email: { label: "Email", icon: IconMail },
};
const PRIORITIES = ["low", "normal", "high", "urgent"] as const;
type View = "all" | "mine" | "unassigned" | "waiting";

function channelOf(channel: string) {
  return CHANNELS[channel] ?? { label: channel || "API", icon: IconApi };
}

function statusTone(status: string): Status {
  return status === "resolved" ? "up" : status === "waiting" ? "warn" : "down";
}

function useIsNarrow() {
  const [narrow, setNarrow] = useState(() => typeof window !== "undefined" && window.matchMedia("(max-width: 700px)").matches);
  useEffect(() => {
    const mq = window.matchMedia("(max-width: 700px)");
    const on = () => setNarrow(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, []);
  return narrow;
}

export function InboxPage() {
  const app = useApp();
  const moduleOn = useModuleEnabled("inbox");
  const narrow = useIsNarrow();
  const [view, setView] = useState<View>("all");
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [selId, setSelId] = useState<string | null>(null);
  const [mobilePane, setMobilePane] = useState<"queue" | "thread" | "context">("queue");
  const [rulesOpen, setRulesOpen] = useState(false);
  const [channelsOpen, setChannelsOpen] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => setSearch(q.trim()), 250);
    return () => clearTimeout(t);
  }, [q]);

  const filters = useMemo(() => {
    if (view === "mine") return { assignee: "me", search };
    if (view === "unassigned") return { assignee: "unassigned", search };
    if (view === "waiting") return { status: "waiting", search };
    return { search };
  }, [view, search]);
  const convsQ = useInboxConversations(filters, moduleOn);
  const missesQ = useInboxMisses(moduleOn);
  const conversations = convsQ.data ?? [];
  const misses = missesQ.data ?? [];
  const missByConv = useMemo(() => {
    const m = new Map<string, InboxMiss[]>();
    for (const miss of misses) {
      const list = m.get(miss.conversation.id) ?? [];
      list.push(miss);
      m.set(miss.conversation.id, list);
    }
    return m;
  }, [misses]);

  useEffect(() => {
    if (conversations.length === 0) {
      if (selId) setSelId(null);
      return;
    }
    if (!selId || !conversations.some((c) => c.id === selId)) {
      setSelId(conversations[0]!.id);
    }
  }, [conversations, selId]);

  // j / k navigation in the queue.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea, select") || document.querySelector("dialog[open]") || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key !== "j" && e.key !== "k") return;
      if (conversations.length === 0) return;
      const i = selId ? conversations.findIndex((c) => c.id === selId) : -1;
      const next = conversations[Math.max(0, Math.min(conversations.length - 1, i + (e.key === "j" ? 1 : -1)))];
      if (next) setSelId(next.id);
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [conversations, selId]);

  const openCount = conversations.filter((c) => c.status !== "resolved").length;
  const summary = convsQ.isPending
    ? "Loading conversations..."
    : convsQ.error
      ? "Could not load conversations."
      : conversations.length === 0
        ? "No conversations yet. Reports from the browser snippet, Sentry feedback, email or the API arrive here."
        : `${conversations.length} ${conversations.length === 1 ? "conversation" : "conversations"}${openCount > 0 ? `, ${openCount} open` : ""}${misses.length ? `, ${misses.length} missed target${misses.length === 1 ? "" : "s"}` : ""}.`;

  const showQueue = !narrow || mobilePane === "queue";
  const showThread = !narrow || mobilePane === "thread";
  const showContext = !narrow || mobilePane === "context";

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Inbox</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <button type="button" className="btn ghost" onClick={() => setRulesOpen(true)}>
          <IconSettings size={15} />
          Rules and targets
        </button>
        <button type="button" className="btn ghost" onClick={() => setChannelsOpen(true)}>
          <IconLink size={15} />
          Channels
        </button>
      </div>

      {narrow && (
        <Seg
          label="Inbox pane"
          value={mobilePane}
          onChange={setMobilePane}
          items={[{ value: "queue", label: "Queue" }, { value: "thread", label: "Conversation" }, { value: "context", label: "Context" }]}
        />
      )}

      {convsQ.error && <div role="alert" className="callout down">{convsQ.error instanceof Error ? convsQ.error.message : "Could not load conversations."}</div>}

      <div className="ibx">
        {showQueue && (
          <section className="card ibx-q" aria-label="Conversations">
            <div className="toolbar">
              <Seg
                size="sm"
                label="Filter conversations"
                items={[{ value: "all", label: "All" }, { value: "mine", label: "Mine" }, { value: "unassigned", label: "Unassigned" }, { value: "waiting", label: "Waiting" }]}
                value={view}
                onChange={(v) => setView(v as View)}
              />
            </div>
            <label className="input ibx-search">
              <IconSearch size={15} />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search customers and subjects" aria-label="Search conversations" />
            </label>
            {convsQ.isPending ? (
              <p className="sub" role="status" style={{ padding: "10px 14px" }}>Loading conversations...</p>
            ) : conversations.length === 0 ? (
              <p className="empty-line" style={{ padding: "14px" }}>
                {search || view !== "all" ? "No conversations match these filters." : "New reports appear here as they arrive."}
              </p>
            ) : (
              <ul className="ibx-list">
                {conversations.map((c) => {
                  const ch = channelOf(c.channel);
                  const Ch = ch.icon;
                  const convMisses = missByConv.get(c.id) ?? [];
                  const replyMiss = convMisses.find((m) => m.kind === "reply");
                  const resolveMiss = convMisses.find((m) => m.kind === "resolve");
                  return (
                    <li key={c.id}>
                      <button
                        type="button"
                        className="ibx-row"
                        aria-current={c.id === selId || undefined}
                        data-done={c.status === "resolved" || undefined}
                        onClick={() => {
                          setSelId(c.id);
                          if (narrow) setMobilePane("thread");
                        }}
                      >
                        <Av n={c.customer?.name || c.customer?.email || "Customer"} />
                        <span className="ibx-row-m">
                          <span className="ibx-row-top">
                            <b>{sanitizeText(c.customer?.name || c.customer?.email || "Customer", 80)}</b>
                            <span className="muted">{formatWhen(c.lastMessageAt, Date.now())}</span>
                          </span>
                          <span className="ibx-subj">{sanitizeText(c.subject, 140)}</span>
                          <span className="ibx-row-meta">
                            <Ch size={13} aria-label={ch.label} />
                            <span className="sla" data-s={statusTone(c.status)}>{c.status}</span>
                            {replyMiss && <span className="sla" data-s="down">Reply overdue {replyMiss.overdueMinutes}m</span>}
                            {!replyMiss && resolveMiss && <span className="sla" data-s="warn">Resolve overdue {resolveMiss.overdueMinutes}m</span>}
                            {c.priority !== "normal" && <span className="sla" data-s={c.priority === "urgent" ? "down" : c.priority === "high" ? "warn" : "off"}>{c.priority}</span>}
                            {c.linkedIssueId && <span className="link-chip">issue {sanitizeText(c.linkedIssueId.slice(-6), 12)}</span>}
                            {(c.labels ?? []).map((l) => <span key={l} className="tag">{sanitizeText(l, 30)}</span>)}
                          </span>
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>
        )}

        {showThread && (
          selId ? (
            <ConversationPane
              key={selId}
              id={selId}
              onShowContext={() => setMobilePane("context")}
            />
          ) : (
            <section className="card ibx-t" aria-label="Conversation">
              <EmptyState icon={IconMessageCircle} title="No conversation selected">
                Choose a conversation from the queue, or connect a channel to start receiving customer reports.
              </EmptyState>
            </section>
          )
        )}

        {showContext && (
          selId ? <InboxContextPane id={selId} /> : (
            <aside className="ibx-c" aria-label="Customer context">
              <section className="card ibx-card"><p className="sub" style={{ margin: 0 }}>Customer context appears when a conversation is selected.</p></section>
            </aside>
          )
        )}
      </div>

      {rulesOpen && <InboxSettingsModal onClose={() => setRulesOpen(false)} />}
      {channelsOpen && <InboxChannelsModal onClose={() => setChannelsOpen(false)} toast={app.toast} />}
    </div>
  );
}

function ConversationPane({ id, onShowContext }: { id: string; onShowContext: () => void }) {
  const app = useApp();
  const { toast } = app;
  const convQ = useInboxConversation(id);
  const update = useUpdateInboxConversation();
  const send = useSendInboxMessage();
  const link = useLinkInboxConversation();
  const issuesQ = useIssues({ limit: 100 });
  const incidentsQ = useIncidents();
  const [text, setText] = useState("");
  const [pendingKey, setPendingKey] = useState("");
  const [linkIssue, setLinkIssue] = useState("");
  const [linkIncident, setLinkIncident] = useState("");
  const [linkOpen, setLinkOpen] = useState(false);
  const textRef = useRef<HTMLTextAreaElement | null>(null);
  const conv = convQ.data;

  if (convQ.isPending && !conv) {
    return <section className="card ibx-t"><p className="sub" role="status" style={{ padding: 16 }}>Loading conversation...</p></section>;
  }
  if (convQ.error || !conv) {
    return (
      <section className="card ibx-t">
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {convQ.error instanceof Error ? convQ.error.message : "Could not load the conversation."}
        </div>
      </section>
    );
  }
  const ch = channelOf(conv.channel);
  const Ch = ch.icon;
  const customerName = conv.customer?.name || conv.customer?.email || "Customer";
  const messages = conv.messages ?? [];

  const patch = async (body: Record<string, unknown>, okMsg: string) => {
    try {
      await update.mutateAsync({ id, body });
      toast(okMsg, { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not update the conversation.", { tone: "down" });
    }
  };

  const submitReply = async () => {
    const body = text.trim();
    if (!body || send.isPending) return;
    const key = pendingKey || (typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `msg-${Date.now()}-${Math.random().toString(36).slice(2)}`);
    setPendingKey(key);
    try {
      const res = await send.mutateAsync({ id, body, requestKey: key });
      setText("");
      setPendingKey("");
      if (res.deliveryError) {
        toast(`Reply saved, but delivery failed: ${res.deliveryError}`, { tone: "down" });
      } else {
        toast(res.delivered ? "Reply sent." : "Reply recorded.", { tone: "up" });
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not send the reply. Your text and key were kept for a retry.", { tone: "down" });
    }
  };

  const doLink = async (body: Record<string, unknown>) => {
    try {
      await link.mutateAsync({ id, body });
      setLinkIssue("");
      setLinkIncident("");
      setLinkOpen(false);
      toast("Conversation links updated.", { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not link the conversation.", { tone: "down" });
    }
  };

  return (
    <section className="card ibx-t" aria-label="Conversation">
      <header className="ibx-th">
        <div style={{ minWidth: 0, flex: 1 }}>
          <h2>{sanitizeText(conv.subject, 160)}</h2>
          <div className="sub" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
            <span>{sanitizeText(customerName, 80)}</span>
            {conv.customer?.company && <span>{sanitizeText(conv.customer.company, 60)}</span>}
            <Ch size={13} />
            <span>via {ch.label.toLowerCase()}</span>
            {conv.team && <span>team {sanitizeText(conv.team, 60)}</span>}
            <Pennant status={statusTone(conv.status)} size={12} />
            <span>{conv.status}</span>
          </div>
        </div>
        <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
          <select className="mq-select" style={{ width: 120, height: 30 }} value={conv.priority} onChange={(e) => void patch({ priority: e.target.value }, "Priority updated.")} aria-label="Conversation priority">
            {PRIORITIES.map((p) => <option key={p} value={p}>{p}</option>)}
          </select>
          {!conv.assigneeUserId && (
            <button type="button" className="btn sm" onClick={() => void patch({ assigneeUserId: "me" }, "Assigned.")}>
              <IconUserCheck size={14} />
              Assign
            </button>
          )}
          {conv.status !== "resolved" ? (
            <button type="button" className="btn sm" onClick={() => void patch({ status: "resolved" }, "Conversation resolved.")}>
              <IconCheck size={14} />
              Resolve
            </button>
          ) : (
            <button type="button" className="btn sm" onClick={() => void patch({ status: "open" }, "Conversation reopened.")}>Reopen</button>
          )}
          <button type="button" className="btn sm ghost" onClick={() => setLinkOpen((v) => !v)} aria-expanded={linkOpen}>
            <IconLink size={14} />
            Link
          </button>
          <button type="button" className="btn sm ghost" onClick={onShowContext}>Context</button>
        </div>
      </header>

      {linkOpen && (
        <div style={{ padding: "12px 18px", borderBottom: "1px solid var(--line)", display: "grid", gap: 8 }}>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <select className="mq-select" style={{ maxWidth: 260 }} value={linkIssue} onChange={(e) => setLinkIssue(e.target.value)} aria-label="Linked issue">
              <option value="">Choose issue...</option>
              {(issuesQ.data?.issues ?? []).map((iss) => <option key={iss.id} value={iss.id}>{sanitizeText(iss.title, 60)}</option>)}
            </select>
            <button type="button" className="btn sm" disabled={!linkIssue} onClick={() => void doLink({ issueId: linkIssue })}>Link issue</button>
            {conv.linkedIssueId && <button type="button" className="btn sm ghost" onClick={() => void doLink({ clearIssue: true })}>Clear issue</button>}
            <select className="mq-select" style={{ maxWidth: 220 }} value={linkIncident} onChange={(e) => setLinkIncident(e.target.value)} aria-label="Linked incident">
              <option value="">Choose incident...</option>
              {(Array.isArray(incidentsQ.data) ? incidentsQ.data : []).map((inc: { id: string; title: string }) => <option key={inc.id} value={inc.id}>{sanitizeText(inc.title, 60)}</option>)}
            </select>
            <button type="button" className="btn sm" disabled={!linkIncident} onClick={() => void doLink({ incidentId: linkIncident })}>Link incident</button>
            {conv.linkedIncidentId && <button type="button" className="btn sm ghost" onClick={() => void doLink({ clearIncident: true })}>Clear incident</button>}
          </div>
        </div>
      )}

      {conv.preparedReply && (
        <div className="callout" role="status" style={{ margin: "12px 18px 0" }}>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <span style={{ flex: 1, minWidth: 180 }}>Prepared reply: {sanitizeText(conv.preparedReply, 300)}</span>
            <button type="button" className="btn sm" onClick={() => { setText(conv.preparedReply ?? ""); textRef.current?.focus(); }}>Use reply</button>
          </div>
        </div>
      )}

      {messages.length === 0 ? (
        <p className="empty-line" style={{ padding: 18 }}>No messages stored yet.</p>
      ) : (
        <ol className="msgs" aria-label="Messages">
          {messages.map((m: InboxMessage) => m.authorKind === "system" ? (
            <li key={m.id} className="msg-sys">
              <span>{sanitizeText(m.body, 500)}</span>
              <span className="muted">{formatWhen(m.createdAt, Date.now())}</span>
            </li>
          ) : (
            <li key={m.id} className={m.authorKind === "member" ? "msg me" : "msg"}>
              <Av n={m.authorKind === "member" ? (m.authorName || "Member") : customerName} tint={m.authorKind === "member" ? "var(--green-hi)" : undefined} />
              <div className="msg-b">
                <div className="msg-h">
                  <b>{sanitizeText(m.authorKind === "member" ? (m.authorName || "Member") : customerName, 80)}</b>
                  <span className="muted">{formatWhen(m.createdAt, Date.now())}</span>
                </div>
                <p style={{ whiteSpace: "pre-wrap" }}>{sanitizeText(m.body, 4000)}</p>
              </div>
            </li>
          ))}
        </ol>
      )}

      <div className="reply">
        <div className="reply-chips">
          {[
            { label: "Looking into it", text: "Thanks for the report. We're looking into it now." },
            { label: "Need steps", text: "Could you share the steps to reproduce this so we can investigate?" },
            { label: "Fixed", text: "This is fixed and rolling out now. Thank you for reporting it." },
          ].map((chip) => (
            <button key={chip.label} type="button" className="chip" onClick={() => { setText(chip.text); textRef.current?.focus(); }}>{chip.label}</button>
          ))}
        </div>
        <textarea
          ref={textRef}
          rows={3}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={`Reply to ${customerName.split(" ")[0]} by ${ch.label.toLowerCase()}`}
          aria-label="Reply"
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void submitReply();
            }
          }}
        />
        <div className="reply-foot">
          <span className="sub">
            {send.error ? (send.error instanceof Error ? send.error.message : "Send failed. Retry reuses the same request key.") : `Ctrl Enter to send by ${ch.label.toLowerCase()}.`}
          </span>
          <button type="button" className="btn pri sm" disabled={!text.trim() || send.isPending} onClick={() => void submitReply()}>
            <IconSend size={14} />
            {send.isPending ? "Sending..." : "Send reply"}
          </button>
        </div>
      </div>
    </section>
  );
}

function InboxContextPane({ id }: { id: string }) {
  const ctxQ = useInboxContext(id);
  const convQ = useInboxConversation(id);
  const data = ctxQ.data;
  const conv = convQ.data;
  const customer = data?.customer ?? conv?.customer;
  const context = (data?.context ?? conv?.context ?? {}) as Record<string, unknown>;
  const consoleErrors = Array.isArray(context.consoleErrors) ? (context.consoleErrors as unknown[]).map(String) : [];
  const failed = Array.isArray(context.failedRequests) ? (context.failedRequests as Record<string, unknown>[]) : [];
  const screenshot = typeof context.screenshot === "string" && context.screenshot.startsWith("data:image/") ? context.screenshot : "";
  const linkedIssues = (data?.linkedIssues ?? []) as Record<string, unknown>[];
  const linkedIncident = data?.linkedIncident as Record<string, unknown> | null | undefined;

  return (
    <aside className="ibx-c" aria-label="What the customer saw">
      <section className="card ibx-card">
        <div className="who">
          <Av n={customer?.name || customer?.email || "Customer"} lg />
          <div style={{ minWidth: 0 }}>
            <b>{sanitizeText(customer?.name || "Anonymous customer", 100)}</b>
            <span className="sub">{sanitizeText(customer?.email || "No email", 120)}</span>
          </div>
        </div>
        <dl className="facts compact">
          <div><dt>Company</dt><dd>{sanitizeText(customer?.company || "-", 80)}</dd></div>
          <div><dt>Tier</dt><dd>{sanitizeText(customer?.tier || "-", 60)}</dd></div>
          <div><dt>External id</dt><dd className="mono">{sanitizeText(customer?.externalId || "-", 60)}</dd></div>
          <div><dt>First seen</dt><dd>{customer?.firstSeenAt ? formatWhen(customer.firstSeenAt, Date.now()) : "-"}</dd></div>
        </dl>
      </section>

      <section className="card ibx-card">
        <b style={{ display: "block", marginBottom: 8 }}>What they saw</b>
        {ctxQ.isPending && !conv ? (
          <p className="sub" role="status" style={{ margin: 0 }}>Loading context...</p>
        ) : (
          <>
            <dl className="facts compact" style={{ marginBottom: 10 }}>
              <div><dt>Page</dt><dd className="mono">{sanitizeText(String(context.url ?? "-"), 120)}</dd></div>
              <div><dt>Session</dt><dd className="mono">{sanitizeText(String(context.sessionId ?? "-"), 80)}</dd></div>
              <div><dt>Release</dt><dd>{sanitizeText(String(context.release ?? "-"), 80)}</dd></div>
              <div><dt>Device</dt><dd>{sanitizeText(String(context.device ?? "-"), 100)}</dd></div>
            </dl>
            {context.schemaNote ? <p className="sub">{sanitizeText(String(context.schemaNote), 200)}</p> : null}
            {screenshot && (
              <figure style={{ margin: "0 0 10px" }}>
                <img src={screenshot} alt="Customer screenshot" style={{ maxWidth: "100%", borderRadius: 8, border: "1px solid var(--line)" }} />
              </figure>
            )}
            {consoleErrors.length > 0 && (
              <div style={{ marginBottom: 10 }}>
                <span className="sub">Console errors</span>
                <ul className="reqs" style={{ marginTop: 4 }}>
                  {consoleErrors.map((err, i) => <li key={i} style={{ display: "block" }} className="mono">{sanitizeText(err, 200)}</li>)}
                </ul>
              </div>
            )}
            {failed.length > 0 && (
              <div>
                <span className="sub">Failed requests</span>
                <ul className="reqs" style={{ marginTop: 4 }}>
                  {failed.map((r, i) => (
                    <li key={i}>
                      <span className="mono">{sanitizeText(String(r.method ?? "GET"), 10)} {sanitizeText(String(r.url ?? r.path ?? "-"), 120)}</span>
                      <span className={Number(r.status) >= 500 ? "down" : "warn"}>{sanitizeText(String(r.status ?? ""), 10)}</span>
                      <span className="muted" />
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {consoleErrors.length === 0 && failed.length === 0 && !screenshot && (
              <p className="sub" style={{ margin: 0 }}>This report carried no console errors, failed requests or screenshot.</p>
            )}
          </>
        )}
      </section>

      {(linkedIssues.length > 0 || linkedIncident) && (
        <section className="card ibx-card">
          <b style={{ display: "block", marginBottom: 8 }}>Linked</b>
          {linkedIssues.map((issue) => (
            <Link key={String(issue.id)} to="/issues" className="linked">
              <IconBug size={15} />
              <span style={{ minWidth: 0 }}>
                <b>{sanitizeText(String(issue.title ?? issue.id), 100)}</b>
                <span>{sanitizeText(String(issue.status ?? ""), 40)}</span>
              </span>
            </Link>
          ))}
          {linkedIncident && (
            <Link to="/incidents" className="linked">
              <IconFlame size={15} />
              <span style={{ minWidth: 0 }}>
                <b>{sanitizeText(String(linkedIncident.title ?? linkedIncident.id), 100)}</b>
                <span>{sanitizeText(String(linkedIncident.state ?? ""), 40)}</span>
              </span>
            </Link>
          )}
        </section>
      )}

      {data?.preparedReply && (
        <section className="card ibx-card">
          <b style={{ display: "block", marginBottom: 6 }}>Prepared reply</b>
          <p className="sub" style={{ margin: 0 }}>{sanitizeText(data.preparedReply, 400)}</p>
        </section>
      )}
    </aside>
  );
}

function InboxSettingsModal({ onClose }: { onClose: () => void }) {
  const { toast } = useApp();
  const rulesQ = useInboxRoutingRules();
  const targetsQ = useInboxReplyTargets();
  const modulesQ = useProjectModules();
  const updateModule = useUpdateProjectModule();
  const inboxModule = (modulesQ.data ?? []).find((m: { module: string }) => m.module === "inbox");
  const inboxSettings = ((inboxModule as { settings?: Record<string, unknown> } | undefined)?.settings ?? {}) as Record<string, unknown>;
  const toggleSetting = (key: string, value: boolean) => {
    updateModule.mutate({ module: "inbox", settings: { ...inboxSettings, [key]: value } }, {
      onSuccess: () => toast("Inbox settings saved.", { tone: "up" }),
      onError: (err: unknown) => toast(err instanceof Error ? err.message : "Could not save inbox settings.", { tone: "down" }),
    });
  };
  const createRule = useCreateInboxRule();
  const updateRule = useUpdateInboxRule();
  const deleteRule = useDeleteInboxRule();
  const createTarget = useCreateInboxTarget();
  const updateTarget = useUpdateInboxTarget();
  const deleteTarget = useDeleteInboxTarget();
  const [ruleName, setRuleName] = useState("");
  const [rulePosition, setRulePosition] = useState("0");
  const [ruleKeyword, setRuleKeyword] = useState("");
  const [ruleAction, setRuleAction] = useState("set_priority");
  const [ruleValue, setRuleValue] = useState("high");
  const [ruleError, setRuleError] = useState("");
  const [targetName, setTargetName] = useState("");
  const [targetPriority, setTargetPriority] = useState("normal");
  const [replyMins, setReplyMins] = useState("60");
  const [resolveMins, setResolveMins] = useState("240");
  const [bhEnabled, setBhEnabled] = useState(false);
  const [bhTz, setBhTz] = useState("UTC");
  const [bhStart, setBhStart] = useState("09:00");
  const [bhEnd, setBhEnd] = useState("17:00");
  const [targetError, setTargetError] = useState("");

  const addRule = async (e: FormEvent) => {
    e.preventDefault();
    setRuleError("");
    try {
      await createRule.mutateAsync({
        name: ruleName.trim(),
        position: Number(rulePosition) || 0,
        conditions: ruleKeyword.trim() ? { keyword: ruleKeyword.trim() } : {},
        action: { type: ruleAction, value: ruleValue.trim() },
        enabled: true,
      });
      setRuleName("");
      setRuleKeyword("");
      toast("Routing rule saved.", { tone: "up" });
    } catch (err) {
      setRuleError(err instanceof Error ? err.message : "Could not save the rule.");
    }
  };
  const addTarget = async (e: FormEvent) => {
    e.preventDefault();
    setTargetError("");
    try {
      await createTarget.mutateAsync({
        name: targetName.trim(),
        priority: targetPriority,
        minutesToReply: Number(replyMins) || 60,
        minutesToResolve: Number(resolveMins) || 240,
        businessHours: bhEnabled ? { enabled: true, timezone: bhTz.trim() || "UTC", start: bhStart, end: bhEnd, days: [1, 2, 3, 4, 5] } : { enabled: false },
        enabled: true,
      });
      setTargetName("");
      toast("Reply target saved.", { tone: "up" });
    } catch (err) {
      setTargetError(err instanceof Error ? err.message : "Could not save the reply target.");
    }
  };

  return (
    <Modal open onClose={onClose} label="Inbox rules and targets" className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 16, maxHeight: "80vh", overflowY: "auto" }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Inbox rules and targets</h2>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>Automation</h3>
          <p className="sub" style={{ margin: 0 }}>Both options are off by default. Automatic replies only go out over the customer's original channel.</p>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <input type="checkbox" checked={inboxSettings.autoSendPreparedReply === true} disabled={updateModule.isPending} onChange={(e) => toggleSetting("autoSendPreparedReply", e.target.checked)} />
            Send the prepared closing reply automatically when a linked issue is fixed or an incident resolves
          </label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <input type="checkbox" checked={inboxSettings.alertOnMiss === true} disabled={updateModule.isPending} onChange={(e) => toggleSetting("alertOnMiss", e.target.checked)} />
            Alert notification channels when a reply or resolve target is missed
          </label>
        </section>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>Routing rules</h3>
          <p className="sub" style={{ margin: 0 }}>First matching rule wins. Conditions match channel, keyword, URL, service, customer tier or linked issue.</p>
          {(rulesQ.data ?? []).map((r: InboxRoutingRule) => (
            <div key={r.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
              <Pennant status={r.enabled ? "up" : "off"} size={12} />
              <b>{sanitizeText(r.name, 80)}</b>
              <span className="sub">#{r.position} {JSON.stringify(r.conditions)} then {sanitizeText(JSON.stringify(r.action), 120)}</span>
              <span className="grow" />
              <button type="button" className="btn sm ghost" onClick={() => updateRule.mutate({ id: r.id, body: { enabled: !r.enabled } })}>{r.enabled ? "Pause" : "Resume"}</button>
              <button type="button" className="icon-btn" aria-label={`Delete rule ${r.name}`} onClick={() => deleteRule.mutate(r.id)}><IconTrash size={14} /></button>
            </div>
          ))}
          <form onSubmit={(e) => void addRule(e)} style={{ display: "grid", gap: 8 }}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(130px,1fr))", gap: 8 }}>
              <label className="grid gap-1 text-[12px] font-medium"><span>Name</span><span className="input"><input value={ruleName} onChange={(e) => setRuleName(e.target.value)} required maxLength={120} aria-label="Rule name" /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Position</span><span className="input"><input type="number" min={0} value={rulePosition} onChange={(e) => setRulePosition(e.target.value)} aria-label="Rule position" /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Keyword</span><span className="input"><input value={ruleKeyword} onChange={(e) => setRuleKeyword(e.target.value)} placeholder="billing" aria-label="Rule keyword" /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Action</span>
                <select className="mq-select" value={ruleAction} onChange={(e) => setRuleAction(e.target.value)} aria-label="Rule action">
                  <option value="set_priority">Set priority</option>
                  <option value="assign_member">Assign member</option>
                  <option value="assign_team">Assign team</option>
                  <option value="assign_oncall">Assign on-call</option>
                  <option value="add_label">Add label</option>
                </select>
              </label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Value</span><span className="input"><input value={ruleValue} onChange={(e) => setRuleValue(e.target.value)} aria-label="Rule value" /></span></label>
            </div>
            {ruleError && <p role="alert" className="callout down" style={{ margin: 0 }}>{ruleError}</p>}
            <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="submit" className="btn sm pri" disabled={!ruleName.trim() || createRule.isPending}><IconPlus size={13} /> Add rule</button></div>
          </form>
        </section>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>Reply and resolve targets</h3>
          {(targetsQ.data ?? []).map((t: InboxReplyTarget) => (
            <div key={t.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
              <Pennant status={t.enabled ? "up" : "off"} size={12} />
              <b>{sanitizeText(t.name, 80)}</b>
              <span className="sub">{t.priority}: reply {t.minutesToReply}m, resolve {t.minutesToResolve}m</span>
              <span className="sub">{t.businessHours && (t.businessHours as { enabled?: boolean }).enabled ? `business hours ${(t.businessHours as { timezone?: string }).timezone ?? "UTC"}` : "calendar time"}</span>
              <span className="grow" />
              <button type="button" className="btn sm ghost" onClick={() => updateTarget.mutate({ id: t.id, body: { enabled: !t.enabled } })}>{t.enabled ? "Pause" : "Resume"}</button>
              <button type="button" className="icon-btn" aria-label={`Delete target ${t.name}`} onClick={() => deleteTarget.mutate(t.id)}><IconTrash size={14} /></button>
            </div>
          ))}
          <form onSubmit={(e) => void addTarget(e)} style={{ display: "grid", gap: 8 }}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(120px,1fr))", gap: 8 }}>
              <label className="grid gap-1 text-[12px] font-medium"><span>Name</span><span className="input"><input value={targetName} onChange={(e) => setTargetName(e.target.value)} required aria-label="Target name" /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Priority</span>
                <select className="mq-select" value={targetPriority} onChange={(e) => setTargetPriority(e.target.value)} aria-label="Target priority">
                  {PRIORITIES.map((p) => <option key={p} value={p}>{p}</option>)}
                </select>
              </label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Reply (min)</span><span className="input"><input type="number" min={1} value={replyMins} onChange={(e) => setReplyMins(e.target.value)} aria-label="Minutes to reply" /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>Resolve (min)</span><span className="input"><input type="number" min={1} value={resolveMins} onChange={(e) => setResolveMins(e.target.value)} aria-label="Minutes to resolve" /></span></label>
            </div>
            <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
              <input type="checkbox" checked={bhEnabled} onChange={(e) => setBhEnabled(e.target.checked)} /> Business hours (Mon-Fri)
            </label>
            {bhEnabled && (
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(110px,1fr))", gap: 8 }}>
                <label className="grid gap-1 text-[12px] font-medium"><span>Timezone</span><span className="input"><input value={bhTz} onChange={(e) => setBhTz(e.target.value)} aria-label="Business hours timezone" /></span></label>
                <label className="grid gap-1 text-[12px] font-medium"><span>Start</span><span className="input"><input value={bhStart} onChange={(e) => setBhStart(e.target.value)} aria-label="Business hours start" /></span></label>
                <label className="grid gap-1 text-[12px] font-medium"><span>End</span><span className="input"><input value={bhEnd} onChange={(e) => setBhEnd(e.target.value)} aria-label="Business hours end" /></span></label>
              </div>
            )}
            {targetError && <p role="alert" className="callout down" style={{ margin: 0 }}>{targetError}</p>}
            <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="submit" className="btn sm pri" disabled={!targetName.trim() || createTarget.isPending}><IconPlus size={13} /> Add target</button></div>
          </form>
        </section>
        <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="button" className="btn" onClick={onClose}>Close</button></div>
      </div>
    </Modal>
  );
}

function InboxChannelsModal({ onClose, toast }: { onClose: () => void; toast: ReturnType<typeof useApp>["toast"] }) {
  const keysQ = useIngestKeys();
  const createKey = useCreateIngestKey();
  const addressQ = useInboxAddress();
  const createAddress = useCreateInboxAddress();
  const [secret, setSecret] = useState("");
  const [emailToken, setEmailToken] = useState("");
  const [webhookPath, setWebhookPath] = useState("");
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const apiOrigin = typeof window !== "undefined" ? window.location.origin : "";
  const reportsKey = secret || "YOUR_REPORTS_INGEST_KEY";
  const snippet = `<script src="${origin}/api/v1/snippet.js" data-token="${reportsKey}" data-api="${apiOrigin}"></script>`;
  const existingReportsKey = (keysQ.data ?? []).find((k: { protocols?: string[] }) => (k.protocols ?? []).includes("reports"));

  const copy = (text: string, msg: string) => {
    navigator.clipboard?.writeText(text).then(() => toast(msg)).catch(() => toast("Could not copy automatically. Select the text and copy it."));
  };
  const addKey = async () => {
    try {
      const res = await createKey.mutateAsync({ name: "Inbox snippet", protocols: ["reports"] }) as { secret?: string };
      if (res.secret) setSecret(res.secret);
      toast("Reports ingest key created.", { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not create the ingest key.", { tone: "down" });
    }
  };
  const addAddress = async () => {
    try {
      const res = await createAddress.mutateAsync();
      setEmailToken(res.token);
      setWebhookPath(res.webhookPath);
      toast("Inbound address created.", { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not create the inbound address.", { tone: "down" });
    }
  };

  return (
    <Modal open onClose={onClose} label="Inbox channels" className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 16, maxHeight: "80vh", overflowY: "auto" }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Inbox channels</h2>
        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>Browser snippet</h3>
          <p className="sub" style={{ margin: 0 }}>The snippet posts text, page URL, session id, console errors and failed requests with your reports ingest key. Sentry feedback and the API need no snippet.</p>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            {(keysQ.data ?? []).length === 0 && <span className="sub">No ingest keys yet.</span>}
            {existingReportsKey && !secret && <span className="sub">Existing reports key <span className="mono">{sanitizeText(String((existingReportsKey as { prefix?: string }).prefix ?? ""), 20)}…</span> is ready. Rotate it in Integrations if you need a new secret.</span>}
            <button type="button" className="btn sm" onClick={() => void addKey()} disabled={createKey.isPending}>
              <IconPlus size={13} /> {createKey.isPending ? "Creating..." : "Create reports key"}
            </button>
          </div>
          <div className="code">
            <pre className="mono" role="region" aria-label="Browser snippet" tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{snippet}</pre>
            <button type="button" className="icon-btn" aria-label="Copy snippet" onClick={() => copy(snippet, "Snippet copied.")}><IconCopy size={15} /></button>
          </div>
        </section>
        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>Inbound email</h3>
          <p className="sub" style={{ margin: 0 }}>Project address for the inbound email webhook. Send the provider webhook to the URL with the token as a query parameter or X-Crowsnest-Inbox-Token header.</p>
          {addressQ.data ? (
            <p style={{ margin: 0 }} className="mono">{sanitizeText(addressQ.data, 120)}</p>
          ) : (
            <button type="button" className="btn sm" onClick={() => void addAddress()} disabled={createAddress.isPending}>
              <IconPlus size={13} /> {createAddress.isPending ? "Creating..." : "Create address and webhook token"}
            </button>
          )}
          {emailToken && (
            <div className="code">
              <pre className="mono" role="region" aria-label="Email webhook URL" tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{`${origin}${webhookPath || "/api/v1/ingest/email/generic"}?token=${emailToken}`}</pre>
              <button type="button" className="icon-btn" aria-label="Copy webhook URL" onClick={() => copy(`${origin}${webhookPath || "/api/v1/ingest/email/generic"}?token=${emailToken}`, "Webhook URL copied.")}><IconCopy size={15} /></button>
            </div>
          )}
        </section>
        <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="button" className="btn" onClick={onClose}>Close</button></div>
      </div>
    </Modal>
  );
}

