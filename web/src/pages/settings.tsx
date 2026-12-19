import { IconBell, IconKey, IconPlus, IconSettings, IconWorld, IconTrash, IconUpload, IconUsers } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import { useDeleteProbe, useProbes, useAPIKeys, useUsers, useCreateUser, useUpdateUserRole, useDeleteUser, useChannels, useCreateAPIKey, useCreateChannel, useCreateNotificationRule, useDeleteChannel, useDeleteNotificationRule, useDomains, useImportKuma, useMe, useMonitors, useNotificationRules, useRevokeAPIKey, useSettings, useTestChannel, useUpdateChannel, useUpdateNotificationRule, useUpdateSettings, type NotificationChannel, type NotificationRule, type KumaBackup } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { PageHeader, Section } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { formatDate, parseDate } from "@/lib/format";

function Field({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-2 py-4 first:pt-0 last:pb-0 sm:grid-cols-[14rem_1fr] sm:gap-6">
      <div>
        <div className="text-[13px] font-medium">{label}</div>
        {hint && <div className="mt-0.5 text-xs text-muted-foreground">{hint}</div>}
      </div>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

function GeneralSettings() {
  const query = useSettings();
  const update = useUpdateSettings();
  const [orgName, setOrgName] = useState("");
  const [publicUrl, setPublicUrl] = useState("");
  const [recheck, setRecheck] = useState(21600);
  const [retention, setRetention] = useState(90);
  const [quietEnabled, setQuietEnabled] = useState(false);
  const [quietStart, setQuietStart] = useState("22:00");
  const [quietEnd, setQuietEnd] = useState("07:00");
  const [quietTimezone, setQuietTimezone] = useState("UTC");
  useEffect(() => {
    if (!query.data) return;
    setOrgName(query.data.orgName);
    setPublicUrl(query.data.publicUrl);
    setRecheck(query.data.domainRecheckSeconds);
    setRetention(query.data.retentionDays);
    setQuietEnabled(query.data.quietHours.enabled ?? false);
    setQuietStart(query.data.quietHours.start ?? "22:00");
    setQuietEnd(query.data.quietHours.end ?? "07:00");
    setQuietTimezone(query.data.quietHours.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone ?? "UTC");
  }, [query.data]);
  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const data = query.data;
  if (!data) return null;
  return (
    <Section title="General" icon={IconSettings}>
      <div className="divide-y">
        <Field label="Organisation name"><Input value={orgName} onChange={(e) => setOrgName(e.target.value)} className="max-w-sm" /></Field>
        <Field label="Public URL" hint="Used in alert links, webhooks and the ICS feed."><Input value={publicUrl} onChange={(e) => setPublicUrl(e.target.value)} className="max-w-sm font-mono" /></Field>
        <Field label="Domain recheck" hint="Maximum age before a section is queued again. Individual sections use their own cadence.">
          <label className="flex max-w-sm items-center gap-2 text-[13px]"><Input type="number" min={300} value={recheck} onChange={(e) => setRecheck(Number(e.target.value))} /> seconds</label>
        </Field>
        <Field label="Data retention" hint="Raw check results and completed jobs. Daily rollups are kept.">
          <label className="flex max-w-sm items-center gap-2 text-[13px]"><Input type="number" min={1} max={3650} value={retention} onChange={(e) => setRetention(Number(e.target.value))} /> days</label>
        </Field>
        <Field label="Quiet hours" hint="Notifications due in this window are delivered when it ends. Monitor state and history still update immediately.">
          <div className="max-w-xl space-y-3">
            <label className="flex items-center gap-2 text-[13px]"><Checkbox checked={quietEnabled} onCheckedChange={(checked) => setQuietEnabled(checked === true)} /> Pause notification delivery</label>
            <div className="grid gap-2 sm:grid-cols-3">
              <label className="grid gap-1 text-xs text-muted-foreground">Start<Input type="time" value={quietStart} disabled={!quietEnabled} onChange={(e) => setQuietStart(e.target.value)} /></label>
              <label className="grid gap-1 text-xs text-muted-foreground">End<Input type="time" value={quietEnd} disabled={!quietEnabled} onChange={(e) => setQuietEnd(e.target.value)} /></label>
              <label className="grid gap-1 text-xs text-muted-foreground">Timezone<Input value={quietTimezone} disabled={!quietEnabled} onChange={(e) => setQuietTimezone(e.target.value)} className="font-mono" /></label>
            </div>
          </div>
        </Field>
      </div>
      {update.error && <p className="mt-4 text-[13px] text-danger-foreground">{update.error.message}</p>}
      {update.isSuccess && <p className="mt-4 text-[13px] text-success-foreground">Settings saved.</p>}
      <div className="mt-5 flex justify-end">
        <Button size="sm" disabled={update.isPending} onClick={() => update.mutate({ ...data, orgName, publicUrl, domainRecheckSeconds: recheck, retentionDays: retention, quietHours: { enabled: quietEnabled, start: quietStart, end: quietEnd, timezone: quietTimezone } })}>Save changes</Button>
      </div>
    </Section>
  );
}

const selectClass = "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";
const providerPlaceholders: Record<string, string> = {
  slack: "https://hooks.slack.com/services/...",
  discord: "https://discord.com/api/webhooks/...",
  teams: "https://prod-00.region.logic.azure.com/workflows/...",
  telegram: "https://api.telegram.org/bot<token>/sendMessage",
  ntfy: "https://ntfy.sh/crowsnest-alerts",
  gotify: "https://gotify.example.com/message?token=...",
  pushover: "https://api.pushover.net/1/messages.json",
};

function AddChannelDialog({ open, onOpenChange, channel }: { open: boolean; onOpenChange: (open: boolean) => void; channel?: NotificationChannel }) {
  const create = useCreateChannel();
  const update = useUpdateChannel();
  const editing = !!channel;
  const [name, setName] = useState("");
  const [kind, setKind] = useState<NotificationChannel["kind"]>("email");
  const [target, setTarget] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [events, setEvents] = useState(new Set(["down", "expiry", "change"]));
  const [provider, setProvider] = useState("");
  const [chatId, setChatId] = useState("");
  const [pushToken, setPushToken] = useState("");
  const [pushUser, setPushUser] = useState("");
  const [matrixRoom, setMatrixRoom] = useState("");
  const [matrixToken, setMatrixToken] = useState("");
  useEffect(() => {
    if (!open) return;
    setName(channel?.name ?? "");
    setKind(channel?.kind ?? "email");
    setTarget(channel?.target ?? "");
    setEnabled(channel?.enabled ?? true);
    setEvents(new Set(channel?.events ?? ["down", "expiry", "change"]));
    const cfg = (channel?.config ?? {}) as Record<string, unknown>;
    setProvider(typeof cfg.provider === "string" ? cfg.provider : "");
    setChatId(typeof cfg.chatId === "string" ? cfg.chatId : "");
    setPushToken(typeof cfg.token === "string" ? cfg.token : "");
    setPushUser(typeof cfg.user === "string" ? cfg.user : "");
    setMatrixRoom(typeof cfg.roomId === "string" ? cfg.roomId : "");
    setMatrixToken(typeof cfg.accessToken === "string" ? cfg.accessToken : "");
  }, [open, channel]);
  const toggle = (event: string) => setEvents((current) => {
    const next = new Set(current);
    if (next.has(event)) next.delete(event);
    else next.add(event);
    return next;
  });
  const pending = create.isPending || update.isPending;
  const error = create.error ?? update.error;
  const providerValid = provider !== "telegram" || chatId.trim() !== "";
  const pushoverValid = provider !== "pushover" || (pushToken.trim() !== "" && pushUser.trim() !== "");
  const matrixValid = kind !== "matrix" || (matrixRoom.trim().startsWith("!") && (matrixToken.trim() !== "" || editing));
  const submit = async () => {
    const config: Record<string, unknown> = { ...(channel?.config ?? {}) };
    if (kind === "webhook" && provider) config.provider = provider;
    if (kind === "webhook" && provider === "telegram") config.chatId = chatId.trim();
    if (kind === "webhook" && provider === "pushover") { config.token = pushToken.trim(); config.user = pushUser.trim(); }
    if (kind === "matrix") { config.roomId = matrixRoom.trim(); if (matrixToken.trim() !== "") config.accessToken = matrixToken.trim(); else delete config.accessToken; }
    if (kind !== "webhook" || !provider) { delete config.provider; delete config.chatId; delete config.token; delete config.user; }
    if (kind !== "matrix") { delete config.roomId; delete config.accessToken; }
    const body = { name, target, events: [...events] as ("down" | "expiry" | "change" | "test")[], enabled, config };
    if (channel) await update.mutateAsync({ id: channel.id, body });
    else await create.mutateAsync({ ...body, kind });
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader><DialogTitle>{editing ? "Edit notification channel" : "Add notification channel"}</DialogTitle><DialogDescription>Email uses the server SMTP settings. Webhooks are signed with a per-delivery timestamp and HMAC secret. Matrix posts to one room with its access token.</DialogDescription></DialogHeader>
        <div className="min-h-0 space-y-3 overflow-y-auto">
          <label className="grid gap-1.5 text-[13px] font-medium">Name<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Operations email" /></label>
          <div className="flex items-end justify-between gap-3">
            <div className="grid gap-1.5 text-[13px] font-medium">Kind
              <div className="flex gap-1.5" role="radiogroup" aria-label="Channel kind">
                {(["email", "webhook", "matrix"] as const).map((k) => <button key={k} type="button" role="radio" disabled={editing} aria-checked={kind === k} onClick={() => setKind(k)} className="h-8 rounded-full border px-3 text-muted-foreground disabled:opacity-60 aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground">{k}</button>)}
              </div>
            </div>
            <label className="flex h-8 items-center gap-2 text-[13px] font-medium"><Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} /> Enabled</label>
          </div>
          {kind === "webhook" && (
            <label className="grid gap-1.5 text-[13px] font-medium">Provider
              <select className={selectClass} value={provider} onChange={(e) => setProvider(e.target.value)}>
                <option value="">Generic signed webhook</option>
                <option value="slack">Slack</option>
                <option value="discord">Discord</option>
                <option value="teams">Microsoft Teams</option>
                <option value="telegram">Telegram</option>
                <option value="ntfy">ntfy</option>
                <option value="gotify">Gotify</option>
                <option value="pushover">Pushover</option>
              </select>
            </label>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">{kind === "email" ? "Email address" : kind === "matrix" ? "Homeserver URL" : "Webhook URL"}<Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={kind === "email" ? "ops@example.com" : kind === "matrix" ? "https://matrix.example.org" : providerPlaceholders[provider] ?? "https://example.com/hook"} className="font-mono" /></label>
          {kind === "matrix" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Room ID<Input value={matrixRoom} onChange={(e) => setMatrixRoom(e.target.value)} placeholder="!ops:example.org" className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">Access token<Input type="password" autoComplete="off" value={matrixToken} onChange={(e) => setMatrixToken(e.target.value)} placeholder={editing ? "Blank keeps current" : ""} className="font-mono" /></label>
            </div>
          )}
          {kind === "webhook" && provider === "telegram" && <label className="grid gap-1.5 text-[13px] font-medium">Chat ID<Input value={chatId} onChange={(e) => setChatId(e.target.value)} placeholder="-1001234567890" className="font-mono" /></label>}
          {kind === "webhook" && provider === "pushover" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">App token<Input value={pushToken} onChange={(e) => setPushToken(e.target.value)} className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">User key<Input value={pushUser} onChange={(e) => setPushUser(e.target.value)} className="font-mono" /></label>
            </div>
          )}
          <div className="grid gap-2 text-[13px] font-medium">Events
            <div className="grid grid-cols-2 gap-2">
              {["down", "expiry", "change", "test"].map((event) => <label key={event} className="flex items-center gap-2 font-normal"><Checkbox checked={events.has(event)} onCheckedChange={() => toggle(event)} /> {event}</label>)}
            </div>
          </div>
          {error && <p className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button><Button disabled={!name.trim() || !target.trim() || events.size === 0 || pending || !providerValid || !pushoverValid || !matrixValid} onClick={() => void submit()}>{editing ? "Save channel" : "Add channel"}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ChannelsSettings() {
  const query = useChannels();
  const test = useTestChannel();
  const del = useDeleteChannel();
  const update = useUpdateChannel();
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<NotificationChannel | undefined>();
  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const channels = query.data ?? [];
  return (
    <Section title="Notification channels" icon={IconBell} actions={<Button size="sm" variant="outline" onClick={() => setAddOpen(true)}><IconPlus /> Add channel</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {channels.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">No channels configured.</p> : channels.map((channel) => (
          <div key={channel.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 font-medium">{channel.name}{!channel.enabled && <Badge variant="outline" className="text-muted-foreground">disabled</Badge>}</div>
              <div className="truncate font-mono text-xs text-muted-foreground">{channel.target}</div>
            </div>
            <span className="text-muted-foreground">{channel.kind}{(channel.config as Record<string, unknown>)?.provider ? ` / ${String((channel.config as Record<string, unknown>).provider)}` : ""}</span>
            <span className="w-32 text-right">{channel.events.join(", ")}</span>
            <Button size="sm" variant="ghost" disabled={update.isPending} onClick={() => update.mutate({ id: channel.id, body: { enabled: !channel.enabled } })}>{channel.enabled ? "Disable" : "Enable"}</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(channel)}>Edit</Button>
            <Button size="sm" variant="ghost" disabled={test.isPending} onClick={() => test.mutate(channel.id)}>Send test</Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Delete ${channel.name}`} className="text-destructive" onClick={() => window.confirm(`Delete ${channel.name}?`) && del.mutate(channel.id)}><IconTrash /></Button>
          </div>
        ))}
      </div>
      {test.isSuccess && <p className="mt-3 text-[13px] text-success-foreground">Test notification queued.</p>}
      <AddChannelDialog open={addOpen} onOpenChange={setAddOpen} />
      <AddChannelDialog open={!!editing} channel={editing} onOpenChange={(open) => !open && setEditing(undefined)} />
    </Section>
  );
}

function NotificationRuleDialog({ open, onOpenChange, rule }: { open: boolean; onOpenChange: (open: boolean) => void; rule?: NotificationRule }) {
  const create = useCreateNotificationRule();
  const update = useUpdateNotificationRule();
  const channels = useChannels().data ?? [];
  const domains = useDomains().data ?? [];
  const monitors = useMonitors().data ?? [];
  const editing = !!rule;
  const [name, setName] = useState("");
  const [event, setEvent] = useState<NotificationRule["event"]>("down");
  const [matchType, setMatchType] = useState<NotificationRule["matchType"]>("all");
  const [matchValue, setMatchValue] = useState("");
  const [channelId, setChannelId] = useState("");
  const [enabled, setEnabled] = useState(true);
  useEffect(() => {
    if (!open) return;
    setName(rule?.name ?? "");
    setEvent(rule?.event ?? "down");
    setMatchType(rule?.matchType ?? "all");
    setMatchValue(rule?.matchValue ?? "");
    setChannelId(rule?.channelId ?? "");
    setEnabled(rule?.enabled ?? true);
  }, [open, rule]);
  const selectedChannel = channelId || channels[0]?.id || "";
  const matchValid = matchType === "all" || matchValue.trim() !== "";
  const pending = create.isPending || update.isPending;
  const error = create.error ?? update.error;
  const submit = async () => {
    const body = {
      name: name.trim(),
      event,
      matchType,
      matchValue: matchType === "all" ? "" : matchValue.trim(),
      channelId: selectedChannel,
      enabled,
    };
    if (rule) await update.mutateAsync({ id: rule.id, body });
    else await create.mutateAsync(body);
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader><DialogTitle>{editing ? "Edit routing rule" : "Add routing rule"}</DialogTitle><DialogDescription>When at least one enabled rule matches an event, only the channels selected by matching rules receive it. Events without matching rules still use all subscribed channels.</DialogDescription></DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">Name<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Product downtime" /></label>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">Event
              <select className={selectClass} value={event} onChange={(e) => setEvent(e.target.value as NotificationRule["event"])}>
                <option value="down">Monitor down or recovered</option>
                <option value="expiry">Domain or certificate expiry</option>
                <option value="change">Domain change</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">Match
              <select className={selectClass} value={matchType} onChange={(e) => { setMatchType(e.target.value as NotificationRule["matchType"]); setMatchValue(""); }}>
                <option value="all">All events</option>
                <option value="tag">Domain tag</option>
                <option value="domain">Domain</option>
                <option value="monitor">Monitor</option>
              </select>
            </label>
          </div>
          {matchType === "tag" && <label className="grid gap-1.5 text-[13px] font-medium">Tag<Input value={matchValue} onChange={(e) => setMatchValue(e.target.value)} placeholder="product" className="font-mono" /></label>}
          {matchType === "domain" && (
            <label className="grid gap-1.5 text-[13px] font-medium">Domain
              <select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">Choose a domain</option>
                {domains.map((item) => <option key={item.domain.id} value={item.domain.id}>{item.domain.name}</option>)}
              </select>
            </label>
          )}
          {matchType === "monitor" && (
            <label className="grid gap-1.5 text-[13px] font-medium">Monitor
              <select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">Choose a monitor</option>
                {monitors.map((monitor) => <option key={monitor.id} value={monitor.id}>{monitor.name}</option>)}
              </select>
            </label>
          )}
          {matchType === "all" && <p className="rounded-md bg-muted px-3 py-2 text-[13px] text-muted-foreground">This rule matches every {event} event.</p>}
          <div className="flex flex-wrap items-end justify-between gap-3">
            <label className="grid min-w-52 flex-1 gap-1.5 text-[13px] font-medium">Deliver to
              <select className={selectClass} value={selectedChannel} onChange={(e) => setChannelId(e.target.value)}>
                {channels.map((channel) => <option key={channel.id} value={channel.id}>{channel.name}</option>)}
              </select>
            </label>
            <label className="flex h-9 items-center gap-2 text-[13px] font-medium"><Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} /> Enabled</label>
          </div>
          {error && <p className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button><Button disabled={!name.trim() || !selectedChannel || !matchValid || pending} onClick={() => void submit()}>{editing ? "Save rule" : "Add rule"}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RoutingRulesSettings() {
  const query = useNotificationRules();
  const channelsQuery = useChannels();
  const domainsQuery = useDomains();
  const monitorsQuery = useMonitors();
  const update = useUpdateNotificationRule();
  const del = useDeleteNotificationRule();
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<NotificationRule | undefined>();
  const loading = query.isPending || channelsQuery.isPending || domainsQuery.isPending || monitorsQuery.isPending;
  const error = query.error ?? channelsQuery.error ?? domainsQuery.error ?? monitorsQuery.error;
  if (loading || error) return <QueryState loading={loading} error={error}>{null}</QueryState>;
  const rules = query.data ?? [];
  const channels = channelsQuery.data ?? [];
  const domains = domainsQuery.data ?? [];
  const monitors = monitorsQuery.data ?? [];
  const channelName = (id: string) => channels.find((channel) => channel.id === id)?.name ?? "deleted channel";
  const matchLabel = (rule: NotificationRule) => {
    if (rule.matchType === "all") return "all events";
    if (rule.matchType === "tag") return `tag ${rule.matchValue}`;
    if (rule.matchType === "domain") return `domain ${domains.find((item) => item.domain.id === rule.matchValue)?.domain.name ?? rule.matchValue}`;
    return `monitor ${monitors.find((monitor) => monitor.id === rule.matchValue)?.name ?? rule.matchValue}`;
  };
  return (
    <Section title="Routing rules" icon={IconBell} description="Rules select alert recipients without changing monitor state or delivery retries." actions={<Button size="sm" variant="outline" disabled={channels.length === 0} onClick={() => setAddOpen(true)}><IconPlus /> Add rule</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {rules.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">No routing rules. Events are sent to every subscribed channel.</p> : rules.map((rule) => (
          <div key={rule.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 font-medium">{rule.name}{!rule.enabled && <Badge variant="outline" className="text-muted-foreground">disabled</Badge>}</div>
              <div className="text-xs text-muted-foreground">{rule.event} · {matchLabel(rule)}</div>
            </div>
            <span className="max-w-48 truncate text-muted-foreground">{channelName(rule.channelId)}</span>
            <Button size="sm" variant="ghost" disabled={update.isPending} onClick={() => update.mutate({ id: rule.id, body: { enabled: !rule.enabled } })}>{rule.enabled ? "Disable" : "Enable"}</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(rule)}>Edit</Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Delete ${rule.name}`} className="text-destructive" onClick={() => window.confirm(`Delete ${rule.name}?`) && del.mutate(rule.id)}><IconTrash /></Button>
          </div>
        ))}
      </div>
      <NotificationRuleDialog open={addOpen} onOpenChange={setAddOpen} />
      <NotificationRuleDialog open={!!editing} rule={editing} onOpenChange={(open) => !open && setEditing(undefined)} />
    </Section>
  );
}

const SCOPE_CHOICES = ["domains:read", "domains:write", "monitors:read", "monitors:write", "incidents:read", "incidents:write", "calendar:read", "maintenance:read", "maintenance:write", "settings:read", "settings:write", "notifications:read", "notifications:write", "keys:read", "keys:write", "status:read", "status:write", "mcp:read", "metrics:read"];

function NewTokenDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const create = useCreateAPIKey();
  const [name, setName] = useState("");
  const [scopes, setScopes] = useState(new Set(["domains:read", "monitors:read", "calendar:read"]));
  const token = create.data?.token;
  const toggle = (scope: string) => setScopes((current) => {
    const next = new Set(current);
    if (next.has(scope)) next.delete(scope);
    else next.add(scope);
    return next;
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="overflow-y-auto">
        <DialogHeader><DialogTitle>New API token</DialogTitle><DialogDescription>The complete token is shown once. Store it somewhere safe.</DialogDescription></DialogHeader>
        {token ? (
          <div className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">{token}</div>
        ) : (
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">Name<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Automation" /></label>
            <div className="grid grid-cols-1 gap-2 text-[13px] sm:grid-cols-2">
              {SCOPE_CHOICES.map((scope) => <label key={scope} className="flex items-center gap-2"><Checkbox checked={scopes.has(scope)} onCheckedChange={() => toggle(scope)} /> <span className="font-mono text-xs">{scope}</span></label>)}
            </div>
          </div>
        )}
        {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Close</Button>{!token && <Button disabled={!name.trim() || scopes.size === 0 || create.isPending} onClick={() => create.mutate({ name, scopes: [...scopes] })}>Create token</Button>}</DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function APISettings() {
  const query = useAPIKeys();
  const revoke = useRevokeAPIKey();
  const [open, setOpen] = useState(false);
  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const keys = (query.data ?? []).filter((key) => !key.revokedAt);
  return (
    <Section title="API tokens" description="Bearer tokens for the REST API and MCP endpoint. Shown once when created." icon={IconKey} actions={<Button size="sm" variant="outline" onClick={() => setOpen(true)}><IconPlus /> New token</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {keys.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">No active tokens.</p> : keys.map((key) => (
          <div key={key.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="font-medium">{key.name}</div>
              <div className="font-mono text-xs text-muted-foreground">{key.prefix}...</div>
            </div>
            <span className="max-w-64 truncate text-muted-foreground" title={key.scopes.join(", ")}>{key.scopes.join(", ")}</span>
            <span className="w-28 text-right text-muted-foreground">{key.lastUsedAt ? `used ${formatDate(parseDate(key.lastUsedAt))}` : "never used"}</span>
            <Button size="icon-sm" variant="ghost" aria-label={`Revoke ${key.name}`} className="text-destructive" onClick={() => window.confirm(`Revoke ${key.name}? Clients using it lose access immediately.`) && revoke.mutate(key.id)}><IconTrash /></Button>
          </div>
        ))}
      </div>
      <NewTokenDialog open={open} onOpenChange={setOpen} />
    </Section>
  );
}


function ImportSettings() {
  const imp = useImportKuma();
  const [fileName, setFileName] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);
  const onFile = async (file: File | undefined) => {
    setParseError(null);
    if (!file) return;
    setFileName(file.name);
    try {
      const parsed = JSON.parse(await file.text()) as KumaBackup;
      await imp.mutateAsync(parsed);
    } catch (e) {
      setParseError(e instanceof Error ? e.message : "Could not read that file.");
    }
  };
  const result = imp.data;
  return (
    <Section title="Import from Uptime Kuma" icon={IconUpload} description="Uses a Kuma backup export (Settings -> Export). HTTP, keyword, JSON query, ping, port, DNS, TLS and push monitors import; other types are reported as skipped.">
      <div className="space-y-3">
        <label className="flex max-w-md cursor-pointer items-center gap-2">
          <Button size="sm" variant="outline" render={<span />} nativeButton={false}><IconUpload /> Choose backup JSON</Button>
          <Input type="file" accept="application/json,.json" className="sr-only" aria-label="Uptime Kuma backup JSON" onChange={(e) => void onFile(e.target.files?.[0])} />
          {fileName && <span className="truncate text-[13px] text-muted-foreground">{fileName}</span>}
        </label>
        {imp.isPending && <p className="text-[13px] text-muted-foreground">Importing...</p>}
        {(parseError || imp.error) && <p className="text-[13px] text-danger-foreground">{parseError ?? imp.error?.message}</p>}
        {result && (
          <div className="space-y-2 text-[13px]">
            <p><span className="font-medium text-success-foreground">{result.imported.length} imported</span>, {result.skipped.length} skipped.</p>
            {result.imported.filter((m) => m.importNotes?.length).map((m) => (
              <p key={m.id} className="text-muted-foreground">{m.name}: {m.importNotes?.join("; ")}</p>
            ))}
            {result.skipped.length > 0 && (
              <div className="divide-y rounded-lg border bg-background/60">
                {result.skipped.map((skip, i) => (
                  <div key={i} className="flex gap-3 px-3 py-2"><span className="font-medium">{skip.name || "(unnamed)"}</span><span className="text-muted-foreground">{skip.reason}</span></div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </Section>
  );
}

function AddUserDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const create = useCreateUser();
  const [role, setRole] = useState<"viewer" | "admin">("viewer");

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add user</DialogTitle>
          <DialogDescription>Admins can change monitoring and settings. Viewers have read-only access.</DialogDescription>
        </DialogHeader>
        <form className="space-y-3" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          create.mutate({
            name: String(fields.get("name") ?? ""),
            email: String(fields.get("email") ?? ""),
            password: String(fields.get("password") ?? ""),
            role,
          }, { onSuccess: () => onOpenChange(false) });
        }}>
          <label className="grid gap-1.5 text-sm">Name<Input name="name" required maxLength={120} /></label>
          <label className="grid gap-1.5 text-sm">Email<Input name="email" type="email" required autoComplete="off" /></label>
          <label className="grid gap-1.5 text-sm">Password<Input name="password" type="password" required minLength={12} autoComplete="new-password" /></label>
          <label className="grid gap-1.5 text-sm">Role
            <select className={selectClass} value={role} onChange={(event) => setRole(event.target.value === "admin" ? "admin" : "viewer")}>
              <option value="viewer">Viewer</option>
              <option value="admin">Admin</option>
            </select>
          </label>
          {create.error && <p role="alert" className="text-sm text-danger-foreground">{create.error.message}</p>}
          <DialogFooter>
            <Button type="submit" disabled={create.isPending}>Create account</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function UserSettings() {
  const list = useUsers();
  const update = useUpdateUserRole();
  const remove = useDeleteUser();
  const [open, setOpen] = useState(false);
  const pending = update.isPending || remove.isPending;
  const error = update.error ?? remove.error;

  return (
    <Section title="Users" icon={IconUsers} actions={<Button variant="outline" size="sm" onClick={() => setOpen(true)}><IconPlus /> Add user</Button>}>
      {open && <AddUserDialog open={open} onOpenChange={setOpen} />}
      {error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{error.message}</p>}
      <QueryState loading={list.isPending} error={list.error}>
        <ul className="divide-y">
          {list.data?.map((person) => (
            <li key={person.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div className="min-w-0">
                <div className="break-words text-sm font-medium">{person.name}</div>
                <div className="break-all text-xs text-muted-foreground">{person.email}</div>
              </div>
              {person.role === "owner" ? <Badge variant="outline">Owner</Badge> : (
                <div className="flex items-center gap-2">
                  <select className={selectClass} aria-label={`Role for ${person.email}`} value={person.role} disabled={pending} onChange={(event) => {
                    const role = event.target.value === "admin" ? "admin" : "viewer";
                    if (window.confirm(`Change ${person.email} to ${role}? This revokes their sessions and API keys.`)) {
                      remove.reset();
                      update.mutate({ id: person.id, role });
                    }
                  }}>
                    <option value="admin">Admin</option>
                    <option value="viewer">Viewer</option>
                  </select>
                  <Button size="icon-sm" variant="ghost" aria-label={`Remove ${person.email}`} disabled={pending} onClick={() => {
                    if (window.confirm(`Remove ${person.email}? This revokes their sessions and API keys.`)) {
                      update.reset();
                      remove.mutate(person.id);
                    }
                  }}><IconTrash /></Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      </QueryState>
    </Section>
  );
}

function ProbeSettings({ editable }: { editable: boolean }) {
  const probes = useProbes();
  const forget = useDeleteProbe();
  return (
    <Section title="Probes" icon={IconWorld}>
      <QueryState loading={probes.isPending} error={probes.error}>
        {probes.data?.enabled === false && <p className="mb-3 text-sm text-muted-foreground">Set <code>CROWSNEST_PROBE_TOKEN</code> on the server to accept probe connections.</p>}
        {probes.data?.enabled && !probes.data.probes.length && <p className="text-sm text-muted-foreground">No probes have registered.</p>}
        {forget.error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{forget.error.message}</p>}
        <ul className="divide-y">
          {probes.data?.probes.map((probe) => (
            <li key={probe.id} className="flex flex-wrap items-center justify-between gap-2 py-3">
              <div className="min-w-0">
                <div className="break-all font-mono text-sm">{probe.id}</div>
                <div className="text-xs text-muted-foreground">{probe.region} · Last seen {new Date(probe.lastSeenAt).toLocaleString()}</div>
              </div>
              <div className="flex items-center gap-2">
                <Badge variant={probe.connected ? "secondary" : "outline"}>{probe.connected ? "Connected" : "Offline"}</Badge>
                {editable && !probe.connected && <Button variant="ghost" size="icon-sm" disabled={forget.isPending} aria-label={`Remove probe ${probe.id}`} onClick={() => {
                  if (window.confirm(`Remove probe ${probe.id}?`)) forget.mutate(probe.id);
                }}><IconTrash /></Button>}
              </div>
            </li>
          ))}
        </ul>
      </QueryState>
    </Section>
  );
}

export function SettingsPage() {
  const me = useMe();
  const isOwner = me.data?.user.role === "owner";
  return (
    <>
      <PageHeader title="Settings" description={me.data ? `Signed in as ${me.data.user.email} (${me.data.user.role}).` : "Instance settings."} />
      <Tabs defaultValue="general">
        <TabsList variant="line" className="mb-4 flex-wrap">
          <TabsTrigger value="general">General</TabsTrigger>
          <TabsTrigger value="channels">Notifications</TabsTrigger>
          <TabsTrigger value="api">API</TabsTrigger>
          <TabsTrigger value="import">Import</TabsTrigger>
          <TabsTrigger value="probes">Probes</TabsTrigger>
          {isOwner && <TabsTrigger value="users">Users</TabsTrigger>}
        </TabsList>
        <TabsContent value="general"><GeneralSettings /></TabsContent>
        <TabsContent value="channels"><div className="space-y-4"><ChannelsSettings /><RoutingRulesSettings /></div></TabsContent>
        <TabsContent value="api"><APISettings /></TabsContent>
        <TabsContent value="import"><ImportSettings /></TabsContent>
        <TabsContent value="probes"><ProbeSettings editable={isOwner || me.data?.user.role === "admin"} /></TabsContent>
        {isOwner && <TabsContent value="users"><UserSettings /></TabsContent>}
      </Tabs>
    </>
  );
}
