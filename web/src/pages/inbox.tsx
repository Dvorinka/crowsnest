import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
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
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { sanitizeText } from "@/lib/issues-helpers";
import { formatWhen } from "@/lib/issues-helpers";
import { inboxEmptyLine, inboxFiltered, inboxSummaryText } from "@/lib/inbox-helpers";

const CHANNELS: Record<string, { labelKey: string; icon: typeof IconMail }> = {
  api: { labelKey: "inbox.channelApi", icon: IconApi },
  snippet: { labelKey: "inbox.channelSnippet", icon: IconMessageCircle },
  sentry_feedback: { labelKey: "inbox.channelSentry", icon: IconBrandSentry },
  email: { labelKey: "inbox.channelEmail", icon: IconMail },
};
const PRIORITIES = ["low", "normal", "high", "urgent"] as const;
type View = "all" | "mine" | "unassigned" | "waiting";

function channelOf(channel: string) {
  return CHANNELS[channel] ?? { labelKey: "inbox.channelApi", icon: IconApi };
}

const priorityKey = (priority: string) =>
  priority === "low" ? "inbox.priorityLow" : priority === "normal" ? "inbox.priorityNormal" : priority === "high" ? "inbox.priorityHigh" : priority === "urgent" ? "inbox.priorityUrgent" : "";

const statusKey = (status: string) =>
  status === "open" ? "inbox.statusOpen" : status === "waiting" ? "inbox.statusWaiting" : status === "resolved" ? "inbox.statusResolved" : "";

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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
  const filtered = inboxFiltered(search, view);
  const summary = inboxSummaryText({
    pending: convsQ.isPending,
    error: Boolean(convsQ.error),
    count: conversations.length,
    open: openCount,
    misses: misses.length,
    filtered,
  }, t);

  const showQueue = !narrow || mobilePane === "queue";
  const showThread = !narrow || mobilePane === "thread";
  const showContext = !narrow || mobilePane === "context";

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.inbox")}</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <button type="button" className="btn ghost" onClick={() => setRulesOpen(true)}>
          <IconSettings size={15} />
          {t("inbox.rulesAndTargets")}
        </button>
        <button type="button" className="btn ghost" onClick={() => setChannelsOpen(true)}>
          <IconLink size={15} />
          {t("inbox.channels")}
        </button>
      </div>

      {narrow && (
        <Seg
          label={t("inbox.pane")}
          value={mobilePane}
          onChange={setMobilePane}
          items={[{ value: "queue", label: t("inbox.paneQueue") }, { value: "thread", label: t("inbox.paneConversation") }, { value: "context", label: t("inbox.paneContext") }]}
        />
      )}

      {convsQ.error && <div role="alert" className="callout down">{convsQ.error instanceof Error ? convsQ.error.message : t("inbox.loadConversationsError")}</div>}

      <div className="ibx">
        {showQueue && (
          <section className="card ibx-q" aria-label={t("inbox.conversations")}>
            <div className="toolbar">
              <Seg
                size="sm"
                label={t("inbox.filterConversations")}
                items={[{ value: "all", label: t("inbox.filterAll") }, { value: "mine", label: t("inbox.filterMine") }, { value: "unassigned", label: t("inbox.filterUnassigned") }, { value: "waiting", label: t("inbox.filterWaiting") }]}
                value={view}
                onChange={(v) => setView(v as View)}
              />
            </div>
            <label className="input ibx-search">
              <IconSearch size={15} />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("inbox.searchPlaceholder")} aria-label={t("inbox.searchAria")} />
            </label>
            {convsQ.isPending ? (
              <p className="sub" role="status" style={{ padding: "10px 14px" }}>{t("inbox.loadingConversations")}</p>
            ) : conversations.length === 0 ? (
              <p className="empty-line" style={{ padding: "14px" }}>
                {inboxEmptyLine(filtered, t)}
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
                        <Av n={c.customer?.name || c.customer?.email || t("inbox.customer")} />
                        <span className="ibx-row-m">
                          <span className="ibx-row-top">
                            <b>{sanitizeText(c.customer?.name || c.customer?.email || t("inbox.customer"), 80)}</b>
                            <span className="muted">{formatWhen(c.lastMessageAt, Date.now(), t, locale)}</span>
                          </span>
                          <span className="ibx-subj">{sanitizeText(c.subject, 140)}</span>
                          <span className="ibx-row-meta">
                            <Ch size={13} aria-label={t(ch.labelKey)} />
                            <span className="sla" data-s={statusTone(c.status)}>{statusKey(c.status) ? t(statusKey(c.status)) : c.status}</span>
                            {replyMiss && <span className="sla" data-s="down">{t("inbox.replyOverdue", { min: replyMiss.overdueMinutes })}</span>}
                            {!replyMiss && resolveMiss && <span className="sla" data-s="warn">{t("inbox.resolveOverdue", { min: resolveMiss.overdueMinutes })}</span>}
                            {c.priority !== "normal" && <span className="sla" data-s={c.priority === "urgent" ? "down" : c.priority === "high" ? "warn" : "off"}>{priorityKey(c.priority) ? t(priorityKey(c.priority)) : c.priority}</span>}
                            {c.linkedIssueId && <span className="link-chip">{t("inbox.issueChip", { id: sanitizeText(c.linkedIssueId.slice(-6), 12) })}</span>}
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
            <section className="card ibx-t" aria-label={t("inbox.conversation")}>
              <EmptyState icon={IconMessageCircle} title={t("inbox.noConversation")}>
                {t("inbox.noConversationBody")}
              </EmptyState>
            </section>
          )
        )}

        {showContext && (
          selId ? <InboxContextPane id={selId} /> : (
            <aside className="ibx-c" aria-label={t("inbox.customerContext")}>
              <section className="card ibx-card"><p className="sub" style={{ margin: 0 }}>{t("inbox.customerContextHint")}</p></section>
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
    return <section className="card ibx-t"><p className="sub" role="status" style={{ padding: 16 }}>{t("inbox.loadingConversation")}</p></section>;
  }
  if (convQ.error || !conv) {
    return (
      <section className="card ibx-t">
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {convQ.error instanceof Error ? convQ.error.message : t("inbox.loadConversationError")}
        </div>
      </section>
    );
  }
  const ch = channelOf(conv.channel);
  const Ch = ch.icon;
  const customerName = conv.customer?.name || conv.customer?.email || t("inbox.customer");
  const messages = conv.messages ?? [];

  const patch = async (body: Record<string, unknown>, okMsg: string) => {
    try {
      await update.mutateAsync({ id, body });
      toast(okMsg, { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : t("inbox.updateConversationError"), { tone: "down" });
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
        toast(t("inbox.replyDeliveryFailed", { error: res.deliveryError }), { tone: "down" });
      } else {
        toast(res.delivered ? t("inbox.replySent") : t("inbox.replyRecorded"), { tone: "up" });
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : t("inbox.replySendError"), { tone: "down" });
    }
  };

  const doLink = async (body: Record<string, unknown>) => {
    try {
      await link.mutateAsync({ id, body });
      setLinkIssue("");
      setLinkIncident("");
      setLinkOpen(false);
      toast(t("inbox.linksUpdated"), { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : t("inbox.linkError"), { tone: "down" });
    }
  };

  return (
    <section className="card ibx-t" aria-label={t("inbox.conversation")}>
      <header className="ibx-th">
        <div style={{ minWidth: 0, flex: 1 }}>
          <h2>{sanitizeText(conv.subject, 160)}</h2>
          <div className="sub" style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
            <span>{sanitizeText(customerName, 80)}</span>
            {conv.customer?.company && <span>{sanitizeText(conv.customer.company, 60)}</span>}
            <Ch size={13} />
            <span>{t("inbox.viaChannel", { channel: t(ch.labelKey).toLowerCase() })}</span>
            {conv.team && <span>{t("inbox.team", { team: sanitizeText(conv.team, 60) })}</span>}
            <Pennant status={statusTone(conv.status)} size={12} />
            <span>{statusKey(conv.status) ? t(statusKey(conv.status)) : conv.status}</span>
          </div>
        </div>
        <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
          <Select className="mq-select" style={{ width: 120, height: 30 }} value={conv.priority} onChange={(e) => void patch({ priority: e.target.value }, t("inbox.priorityUpdated"))} aria-label={t("inbox.conversationPriority")}>
            {PRIORITIES.map((p) => <option key={p} value={p}>{t(priorityKey(p))}</option>)}
          </Select>
          {!conv.assigneeUserId && (
            <button type="button" className="btn sm" onClick={() => void patch({ assigneeUserId: "me" }, t("inbox.assigned"))}>
              <IconUserCheck size={14} />
              {t("issues.assignBtn")}
            </button>
          )}
          {conv.status !== "resolved" ? (
            <button type="button" className="btn sm" onClick={() => void patch({ status: "resolved" }, t("inbox.resolvedToast"))}>
              <IconCheck size={14} />
              {t("inbox.resolve")}
            </button>
          ) : (
            <button type="button" className="btn sm" onClick={() => void patch({ status: "open" }, t("inbox.reopenedToast"))}>{t("inbox.reopen")}</button>
          )}
          <button type="button" className="btn sm ghost" onClick={() => setLinkOpen((v) => !v)} aria-expanded={linkOpen}>
            <IconLink size={14} />
            {t("inbox.link")}
          </button>
          <button type="button" className="btn sm ghost" onClick={onShowContext}>{t("inbox.context")}</button>
        </div>
      </header>

      {linkOpen && (
        <div style={{ padding: "12px 18px", borderBottom: "1px solid var(--line)", display: "grid", gap: 8 }}>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <Select className="mq-select" style={{ maxWidth: 260 }} value={linkIssue} onChange={(e) => setLinkIssue(e.target.value)} aria-label={t("inbox.linkedIssue")}>
              <option value="">{t("inbox.chooseIssue")}</option>
              {(issuesQ.data?.issues ?? []).map((iss) => <option key={iss.id} value={iss.id}>{sanitizeText(iss.title, 60)}</option>)}
            </Select>
            <button type="button" className="btn sm" disabled={!linkIssue} onClick={() => void doLink({ issueId: linkIssue })}>{t("inbox.linkIssue")}</button>
            {conv.linkedIssueId && <button type="button" className="btn sm ghost" onClick={() => void doLink({ clearIssue: true })}>{t("inbox.clearIssue")}</button>}
            <Select className="mq-select" style={{ maxWidth: 220 }} value={linkIncident} onChange={(e) => setLinkIncident(e.target.value)} aria-label={t("inbox.linkedIncident")}>
              <option value="">{t("inbox.chooseIncident")}</option>
              {(Array.isArray(incidentsQ.data) ? incidentsQ.data : []).map((inc: { id: string; title: string }) => <option key={inc.id} value={inc.id}>{sanitizeText(inc.title, 60)}</option>)}
            </Select>
            <button type="button" className="btn sm" disabled={!linkIncident} onClick={() => void doLink({ incidentId: linkIncident })}>{t("inbox.linkIncident")}</button>
            {conv.linkedIncidentId && <button type="button" className="btn sm ghost" onClick={() => void doLink({ clearIncident: true })}>{t("inbox.clearIncident")}</button>}
          </div>
        </div>
      )}

      {conv.preparedReply && (
        <div className="callout" role="status" style={{ margin: "12px 18px 0" }}>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <span style={{ flex: 1, minWidth: 180 }}>{t("inbox.preparedReplyLine", { text: sanitizeText(conv.preparedReply, 300) })}</span>
            <button type="button" className="btn sm" onClick={() => { setText(conv.preparedReply ?? ""); textRef.current?.focus(); }}>{t("inbox.useReply")}</button>
          </div>
        </div>
      )}

      {messages.length === 0 ? (
        <p className="empty-line" style={{ padding: 18 }}>{t("inbox.noMessages")}</p>
      ) : (
        <ol className="msgs" aria-label={t("inbox.messages")}>
          {messages.map((m: InboxMessage) => m.authorKind === "system" ? (
            <li key={m.id} className="msg-sys">
              <span>{sanitizeText(m.body, 500)}</span>
              <span className="muted">{formatWhen(m.createdAt, Date.now(), t, locale)}</span>
            </li>
          ) : (
            <li key={m.id} className={m.authorKind === "member" ? "msg me" : "msg"}>
              <Av n={m.authorKind === "member" ? (m.authorName || t("inbox.member")) : customerName} tint={m.authorKind === "member" ? "var(--green-hi)" : undefined} />
              <div className="msg-b">
                <div className="msg-h">
                  <b>{sanitizeText(m.authorKind === "member" ? (m.authorName || t("inbox.member")) : customerName, 80)}</b>
                  <span className="muted">{formatWhen(m.createdAt, Date.now(), t, locale)}</span>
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
            { label: t("inbox.chipLooking"), text: t("inbox.chipLookingText") },
            { label: t("inbox.chipSteps"), text: t("inbox.chipStepsText") },
            { label: t("inbox.chipFixed"), text: t("inbox.chipFixedText") },
          ].map((chip) => (
            <button key={chip.label} type="button" className="chip" onClick={() => { setText(chip.text); textRef.current?.focus(); }}>{chip.label}</button>
          ))}
        </div>
        <textarea
          ref={textRef}
          rows={3}
          value={text}
          onChange={(e) => setText(e.target.value)}
          placeholder={t("inbox.replyPlaceholder", { name: customerName.split(" ")[0] ?? customerName, channel: t(ch.labelKey).toLowerCase() })}
          aria-label={t("inbox.replyAria")}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void submitReply();
            }
          }}
        />
        <div className="reply-foot">
          <span className="sub">
            {send.error ? (send.error instanceof Error ? send.error.message : t("inbox.sendFailed")) : t("inbox.ctrlEnterSend", { channel: t(ch.labelKey).toLowerCase() })}
          </span>
          <button type="button" className="btn pri sm" disabled={!text.trim() || send.isPending} onClick={() => void submitReply()}>
            <IconSend size={14} />
            {send.isPending ? t("inbox.sending") : t("inbox.sendReply")}
          </button>
        </div>
      </div>
    </section>
  );
}

function InboxContextPane({ id }: { id: string }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
    <aside className="ibx-c" aria-label={t("inbox.whatCustomerSaw")}>
      <section className="card ibx-card">
        <div className="who">
          <Av n={customer?.name || customer?.email || t("inbox.customer")} lg />
          <div style={{ minWidth: 0 }}>
            <b>{sanitizeText(customer?.name || t("inbox.anonymousCustomer"), 100)}</b>
            <span className="sub">{sanitizeText(customer?.email || t("inbox.noEmail"), 120)}</span>
          </div>
        </div>
        <dl className="facts compact">
          <div><dt>{t("inbox.company")}</dt><dd>{sanitizeText(customer?.company || "-", 80)}</dd></div>
          <div><dt>{t("inbox.tier")}</dt><dd>{sanitizeText(customer?.tier || "-", 60)}</dd></div>
          <div><dt>{t("inbox.externalId")}</dt><dd className="mono">{sanitizeText(customer?.externalId || "-", 60)}</dd></div>
          <div><dt>{t("inbox.firstSeen")}</dt><dd>{customer?.firstSeenAt ? formatWhen(customer.firstSeenAt, Date.now(), t, locale) : "-"}</dd></div>
        </dl>
      </section>

      <section className="card ibx-card">
        <b style={{ display: "block", marginBottom: 8 }}>{t("inbox.whatTheySaw")}</b>
        {ctxQ.isPending && !conv ? (
          <p className="sub" role="status" style={{ margin: 0 }}>{t("inbox.loadingContext")}</p>
        ) : (
          <>
            <dl className="facts compact" style={{ marginBottom: 10 }}>
              <div><dt>{t("inbox.page")}</dt><dd className="mono">{sanitizeText(String(context.url ?? "-"), 120)}</dd></div>
              <div><dt>{t("inbox.session")}</dt><dd className="mono">{sanitizeText(String(context.sessionId ?? "-"), 80)}</dd></div>
              <div><dt>{t("inbox.release")}</dt><dd>{sanitizeText(String(context.release ?? "-"), 80)}</dd></div>
              <div><dt>{t("inbox.device")}</dt><dd>{sanitizeText(String(context.device ?? "-"), 100)}</dd></div>
            </dl>
            {context.schemaNote ? <p className="sub">{sanitizeText(String(context.schemaNote), 200)}</p> : null}
            {screenshot && (
              <figure style={{ margin: "0 0 10px" }}>
                <img src={screenshot} alt={t("inbox.customerScreenshot")} style={{ maxWidth: "100%", borderRadius: 8, border: "1px solid var(--line)" }} />
              </figure>
            )}
            {consoleErrors.length > 0 && (
              <div style={{ marginBottom: 10 }}>
                <span className="sub">{t("inbox.consoleErrors")}</span>
                <ul className="reqs" style={{ marginTop: 4 }}>
                  {consoleErrors.map((err, i) => <li key={i} style={{ display: "block" }} className="mono">{sanitizeText(err, 200)}</li>)}
                </ul>
              </div>
            )}
            {failed.length > 0 && (
              <div>
                <span className="sub">{t("inbox.failedRequests")}</span>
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
              <p className="sub" style={{ margin: 0 }}>{t("inbox.noContext")}</p>
            )}
          </>
        )}
      </section>

      {(linkedIssues.length > 0 || linkedIncident) && (
        <section className="card ibx-card">
          <b style={{ display: "block", marginBottom: 8 }}>{t("inbox.linked")}</b>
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
          <b style={{ display: "block", marginBottom: 6 }}>{t("inbox.preparedReply")}</b>
          <p className="sub" style={{ margin: 0 }}>{sanitizeText(data.preparedReply, 400)}</p>
        </section>
      )}
    </aside>
  );
}

function InboxSettingsModal({ onClose }: { onClose: () => void }) {
  const { toast } = useApp();
  const { t } = useTranslate();
  const rulesQ = useInboxRoutingRules();
  const targetsQ = useInboxReplyTargets();
  const modulesQ = useProjectModules();
  const updateModule = useUpdateProjectModule();
  const inboxModule = (modulesQ.data ?? []).find((m: { module: string }) => m.module === "inbox");
  const inboxSettings = ((inboxModule as { settings?: Record<string, unknown> } | undefined)?.settings ?? {}) as Record<string, unknown>;
  const toggleSetting = (key: string, value: boolean) => {
    updateModule.mutate({ module: "inbox", settings: { ...inboxSettings, [key]: value } }, {
      onSuccess: () => toast(t("inbox.settingsSaved"), { tone: "up" }),
      onError: (err: unknown) => toast(err instanceof Error ? err.message : t("inbox.settingsSaveError"), { tone: "down" }),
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
      toast(t("inbox.ruleSaved"), { tone: "up" });
    } catch (err) {
      setRuleError(err instanceof Error ? err.message : t("inbox.ruleSaveError"));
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
      toast(t("inbox.targetSaved"), { tone: "up" });
    } catch (err) {
      setTargetError(err instanceof Error ? err.message : t("inbox.targetSaveError"));
    }
  };

  return (
    <Modal open onClose={onClose} label={t("inbox.rulesAndTargets")} className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 16, maxHeight: "80vh", overflowY: "auto" }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("inbox.rulesAndTargets")}</h2>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{t("inbox.automation")}</h3>
          <p className="sub" style={{ margin: 0 }}>{t("inbox.automationDesc")}</p>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <Checkbox checked={inboxSettings.autoSendPreparedReply === true} disabled={updateModule.isPending} onCheckedChange={(checked) => toggleSetting("autoSendPreparedReply", checked === true)} />
            {t("inbox.autoSendLabel")}
          </label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <Checkbox checked={inboxSettings.alertOnMiss === true} disabled={updateModule.isPending} onCheckedChange={(checked) => toggleSetting("alertOnMiss", checked === true)} />
            {t("inbox.alertOnMissLabel")}
          </label>
        </section>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{t("inbox.routingRules")}</h3>
          <p className="sub" style={{ margin: 0 }}>{t("inbox.routingRulesDesc")}</p>
          {(rulesQ.data ?? []).map((r: InboxRoutingRule) => (
            <div key={r.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
              <Pennant status={r.enabled ? "up" : "off"} size={12} />
              <b>{sanitizeText(r.name, 80)}</b>
              <span className="sub">#{r.position} {JSON.stringify(r.conditions)} {t("inbox.then")} {sanitizeText(JSON.stringify(r.action), 120)}</span>
              <span className="grow" />
              <button type="button" className="btn sm ghost" onClick={() => updateRule.mutate({ id: r.id, body: { enabled: !r.enabled } })}>{r.enabled ? t("monitors.pause") : t("monitors.resume")}</button>
              <button type="button" className="icon-btn" aria-label={t("inbox.deleteRule", { name: r.name })} onClick={() => deleteRule.mutate(r.id)}><IconTrash size={14} /></button>
            </div>
          ))}
          <form onSubmit={(e) => void addRule(e)} style={{ display: "grid", gap: 8 }}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(130px,1fr))", gap: 8 }}>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.fieldName")}</span><span className="input"><input value={ruleName} onChange={(e) => setRuleName(e.target.value)} required maxLength={120} aria-label={t("inbox.fieldName")} /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.position")}</span><span className="input"><input type="number" min={0} value={rulePosition} onChange={(e) => setRulePosition(e.target.value)} aria-label={t("inbox.position")} /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.keyword")}</span><span className="input"><input value={ruleKeyword} onChange={(e) => setRuleKeyword(e.target.value)} placeholder={t("inbox.keywordPlaceholder")} aria-label={t("inbox.keyword")} /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.action")}</span>
                <Select className="mq-select" value={ruleAction} onChange={(e) => setRuleAction(e.target.value)} aria-label={t("inbox.action")}>
                  <option value="set_priority">{t("inbox.actionSetPriority")}</option>
                  <option value="assign_member">{t("inbox.actionAssignMember")}</option>
                  <option value="assign_team">{t("inbox.actionAssignTeam")}</option>
                  <option value="assign_oncall">{t("inbox.actionAssignOncall")}</option>
                  <option value="add_label">{t("inbox.actionAddLabel")}</option>
                </Select>
              </label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.value")}</span><span className="input"><input value={ruleValue} onChange={(e) => setRuleValue(e.target.value)} aria-label={t("inbox.value")} /></span></label>
            </div>
            {ruleError && <p role="alert" className="callout down" style={{ margin: 0 }}>{ruleError}</p>}
            <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="submit" className="btn sm pri" disabled={!ruleName.trim() || createRule.isPending}><IconPlus size={13} /> {t("inbox.addRule")}</button></div>
          </form>
        </section>

        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{t("inbox.replyTargets")}</h3>
          {(targetsQ.data ?? []).map((target: InboxReplyTarget) => (
            <div key={target.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
              <Pennant status={target.enabled ? "up" : "off"} size={12} />
              <b>{sanitizeText(target.name, 80)}</b>
              <span className="sub">{t("inbox.targetSummary", { priority: t(priorityKey(target.priority)) || target.priority, reply: target.minutesToReply, resolve: target.minutesToResolve })}</span>
              <span className="sub">{target.businessHours && (target.businessHours as { enabled?: boolean }).enabled ? t("inbox.businessHours", { tz: (target.businessHours as { timezone?: string }).timezone ?? "UTC" }) : t("inbox.calendarTime")}</span>
              <span className="grow" />
              <button type="button" className="btn sm ghost" onClick={() => updateTarget.mutate({ id: target.id, body: { enabled: !target.enabled } })}>{target.enabled ? t("monitors.pause") : t("monitors.resume")}</button>
              <button type="button" className="icon-btn" aria-label={t("inbox.deleteTarget", { name: target.name })} onClick={() => deleteTarget.mutate(target.id)}><IconTrash size={14} /></button>
            </div>
          ))}
          <form onSubmit={(e) => void addTarget(e)} style={{ display: "grid", gap: 8 }}>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(120px,1fr))", gap: 8 }}>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.fieldName")}</span><span className="input"><input value={targetName} onChange={(e) => setTargetName(e.target.value)} required aria-label={t("inbox.fieldName")} /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.priority")}</span>
                <Select className="mq-select" value={targetPriority} onChange={(e) => setTargetPriority(e.target.value)} aria-label={t("inbox.priority")}>
                  {PRIORITIES.map((p) => <option key={p} value={p}>{t(priorityKey(p))}</option>)}
                </Select>
              </label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.replyMin")}</span><span className="input"><input type="number" min={1} value={replyMins} onChange={(e) => setReplyMins(e.target.value)} aria-label={t("inbox.replyMin")} /></span></label>
              <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.resolveMin")}</span><span className="input"><input type="number" min={1} value={resolveMins} onChange={(e) => setResolveMins(e.target.value)} aria-label={t("inbox.resolveMin")} /></span></label>
            </div>
            <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
              <Checkbox checked={bhEnabled} onCheckedChange={(checked) => setBhEnabled(checked === true)} /> {t("inbox.businessHoursLabel")}
            </label>
            {bhEnabled && (
              <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit,minmax(110px,1fr))", gap: 8 }}>
                <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.timezone")}</span><span className="input"><input value={bhTz} onChange={(e) => setBhTz(e.target.value)} aria-label={t("inbox.businessHoursTzAria")} /></span></label>
                <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.start")}</span><span className="input"><input value={bhStart} onChange={(e) => setBhStart(e.target.value)} aria-label={t("inbox.businessHoursStartAria")} /></span></label>
                <label className="grid gap-1 text-[12px] font-medium"><span>{t("inbox.end")}</span><span className="input"><input value={bhEnd} onChange={(e) => setBhEnd(e.target.value)} aria-label={t("inbox.businessHoursEndAria")} /></span></label>
              </div>
            )}
            {targetError && <p role="alert" className="callout down" style={{ margin: 0 }}>{targetError}</p>}
            <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="submit" className="btn sm pri" disabled={!targetName.trim() || createTarget.isPending}><IconPlus size={13} /> {t("inbox.addTarget")}</button></div>
          </form>
        </section>
        <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="button" className="btn" onClick={onClose}>{t("common.close")}</button></div>
      </div>
    </Modal>
  );
}

function InboxChannelsModal({ onClose, toast }: { onClose: () => void; toast: ReturnType<typeof useApp>["toast"] }) {
  const { t } = useTranslate();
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
    navigator.clipboard?.writeText(text).then(() => toast(msg)).catch(() => toast(t("connect.copyFailed")));
  };
  const addKey = async () => {
    try {
      const res = await createKey.mutateAsync({ name: t("inbox.snippetKeyName"), protocols: ["reports"] }) as { secret?: string };
      if (res.secret) setSecret(res.secret);
      toast(t("inbox.reportsKeyCreated"), { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : t("inbox.reportsKeyError"), { tone: "down" });
    }
  };
  const addAddress = async () => {
    try {
      const res = await createAddress.mutateAsync();
      setEmailToken(res.token);
      setWebhookPath(res.webhookPath);
      toast(t("inbox.addressCreated"), { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : t("inbox.addressError"), { tone: "down" });
    }
  };

  return (
    <Modal open onClose={onClose} label={t("inbox.channelsTitle")} className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 16, maxHeight: "80vh", overflowY: "auto" }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("inbox.channelsTitle")}</h2>
        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{t("inbox.browserSnippet")}</h3>
          <p className="sub" style={{ margin: 0 }}>{t("inbox.browserSnippetDesc")}</p>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            {(keysQ.data ?? []).length === 0 && <span className="sub">{t("inbox.noIngestKeys")}</span>}
            {existingReportsKey && !secret && <span className="sub">{t("inbox.existingReportsKey", { prefix: sanitizeText(String((existingReportsKey as { prefix?: string }).prefix ?? ""), 20) })}</span>}
            <button type="button" className="btn sm" onClick={() => void addKey()} disabled={createKey.isPending}>
              <IconPlus size={13} /> {createKey.isPending ? t("common.creating") : t("inbox.createReportsKey")}
            </button>
          </div>
          <div className="code">
            <pre className="mono" role="region" aria-label={t("inbox.browserSnippet")} tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{snippet}</pre>
            <button type="button" className="icon-btn" aria-label={t("inbox.copySnippet")} onClick={() => copy(snippet, t("inbox.snippetCopied"))}><IconCopy size={15} /></button>
          </div>
        </section>
        <section style={{ display: "grid", gap: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{t("inbox.inboundEmail")}</h3>
          <p className="sub" style={{ margin: 0 }}>{t("inbox.inboundEmailDesc")}</p>
          {addressQ.data ? (
            <p style={{ margin: 0 }} className="mono">{sanitizeText(addressQ.data, 120)}</p>
          ) : (
            <button type="button" className="btn sm" onClick={() => void addAddress()} disabled={createAddress.isPending}>
              <IconPlus size={13} /> {createAddress.isPending ? t("common.creating") : t("inbox.createAddress")}
            </button>
          )}
          {emailToken && (
            <div className="code">
              <pre className="mono" role="region" aria-label={t("inbox.emailWebhookUrl")} tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{`${origin}${webhookPath || "/api/v1/ingest/email/generic"}?token=${emailToken}`}</pre>
              <button type="button" className="icon-btn" aria-label={t("inbox.copyWebhookUrl")} onClick={() => copy(`${origin}${webhookPath || "/api/v1/ingest/email/generic"}?token=${emailToken}`, t("inbox.webhookUrlCopied"))}><IconCopy size={15} /></button>
            </div>
          )}
        </section>
        <div style={{ display: "flex", justifyContent: "flex-end" }}><button type="button" className="btn" onClick={onClose}>{t("common.close")}</button></div>
      </div>
    </Modal>
  );
}

