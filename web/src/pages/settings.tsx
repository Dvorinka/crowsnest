import { Tabs } from "@base-ui/react/tabs";
import { IconPlus, IconTrash, IconUpload } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { useCreateProject, useCreateWebPushSubscription, useDeleteProbe, useDeleteProject, useDeleteWebPushSubscription, useProbes, useProjectModules, useProjects, useUpdateProject, useUpdateProjectModule, useWebPushSubscriptions, useWebPushVapidKey, useWorkspaces, useAPIKeys, useUsers, useCreateUser, useUpdateUserRole, useDeleteUser, useChannels, useCreateAPIKey, useCreateChannel, useCreateNotificationRule, useDeleteChannel, useDeleteNotificationRule, useDomains, useImportKuma, useMe, useAuthState, useMonitors, useNotificationRules, usePatchMyOIDC, useRevokeAPIKey, useSettings, useTestChannel, useUpdateChannel, useUpdateNotificationRule, useUpdateSettings, keys, type NotificationChannel, type NotificationRule, type KumaBackup, type Project, type ProjectModule } from "@/api/hooks";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "@/api/client";
import { QueryState } from "@/components/query-state";
import { PageHeader, Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { SQLConsoleSection, StoreStatusSection } from "@/components/pennant/SQLConsoleSection";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatDate, parseDate } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";
import { MODULES, useModules, useSetModule } from "@/lib/modules";

function Field({ label, hint, children, htmlFor }: { label: string; hint?: string; children: React.ReactNode; htmlFor?: string }) {
  return (
    <div className="grid gap-2 py-4 first:pt-0 last:pb-0 sm:grid-cols-[14rem_1fr] sm:items-start sm:gap-6">
      <div className="min-w-0">
        {htmlFor ? <label htmlFor={htmlFor} className="text-[13px] font-medium">{label}</label> : <div className="text-[13px] font-medium">{label}</div>}
        {hint && <div className="mt-0.5 text-xs text-muted-foreground">{hint}</div>}
      </div>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

function GeneralSettings() {
  const { t } = useTranslate();
  const query = useSettings();
  const me = useMe();
  const update = useUpdateSettings();
  const patchOIDC = usePatchMyOIDC();
  const state = useAuthState();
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
    <Section title={t("settings.general")}>
      <div className="divide-y">
        <Field label={t("settings.orgName")} htmlFor="orgName"><Input id="orgName" value={orgName} onChange={(e) => setOrgName(e.target.value)} className="max-w-sm" /></Field>
        <Field label={t("settings.publicUrl")} hint={t("settings.publicUrlHint")} htmlFor="publicUrl"><Input id="publicUrl" value={publicUrl} onChange={(e) => setPublicUrl(e.target.value)} className="max-w-sm font-mono" /></Field>
        <Field label={t("settings.domainRecheck")} hint={t("settings.domainRecheckHint")} htmlFor="domainRecheck">
          <div className="flex max-w-sm items-center gap-2 text-[13px]"><Input id="domainRecheck" type="number" min={300} value={recheck} onChange={(e) => setRecheck(Number(e.target.value))} /> {t("common.seconds")}</div>
        </Field>
        <Field label={t("settings.dataRetention")} hint={t("settings.dataRetentionHint")} htmlFor="dataRetention">
          <div className="flex max-w-sm items-center gap-2 text-[13px]"><Input id="dataRetention" type="number" min={1} max={3650} value={retention} onChange={(e) => setRetention(Number(e.target.value))} /> {t("common.days")}</div>
        </Field>
        <Field label={t("settings.quietHours")} hint={t("settings.quietHoursHint")}>
          <div className="max-w-xl space-y-3">
            <label className="flex items-center gap-2 text-[13px]"><Checkbox checked={quietEnabled} onCheckedChange={(checked) => setQuietEnabled(checked === true)} /> {t("settings.pauseNotifications")}</label>
            <div className="grid gap-2 sm:grid-cols-3">
              <label className="grid gap-1 text-xs text-muted-foreground">{t("settings.start")}<Input type="time" value={quietStart} disabled={!quietEnabled} onChange={(e) => setQuietStart(e.target.value)} /></label>
              <label className="grid gap-1 text-xs text-muted-foreground">{t("settings.end")}<Input type="time" value={quietEnd} disabled={!quietEnabled} onChange={(e) => setQuietEnd(e.target.value)} /></label>
              <label className="grid gap-1 text-xs text-muted-foreground">{t("settings.timezone")}<Input value={quietTimezone} disabled={!quietEnabled} onChange={(e) => setQuietTimezone(e.target.value)} className="font-mono" /></label>
            </div>
          </div>
        </Field>
      </div>
      {update.error && <p className="mt-4 text-[13px] text-danger-foreground">{update.error.message}</p>}
      {update.isSuccess && <p className="mt-4 text-[13px] text-success-foreground">{t("settings.settingsSaved")}</p>}
      {me.data && me.data.user.oidcSubject && (
        <div className="mt-6 pt-6 border-t">
          <h3 className="text-sm font-semibold mb-3">{t("settings.oidc")}</h3>
          <p className="text-xs text-muted-foreground mb-3">{t("settings.oidcLinked", { subject: me.data.user.oidcSubject })}</p>
          <Button variant="destructive" size="sm" onClick={() => void patchOIDC.mutate({ unlink: true })}>{t("settings.oidcUnlink")}</Button>
        </div>
      )}
      {me.data && !me.data.user.oidcSubject && state.data?.oidcEnabled && (
        <div className="mt-6 pt-6 border-t">
          <h3 className="text-sm font-semibold mb-3">{t("settings.oidc")}</h3>
          <p className="text-xs text-muted-foreground mb-3">{t("settings.oidcLinkHint")}</p>
        </div>
      )}
      <div className="mt-5 flex justify-end">
        <Button size="sm" disabled={update.isPending} onClick={() => update.mutate({ ...data, orgName, publicUrl, domainRecheckSeconds: recheck, retentionDays: retention, quietHours: { enabled: quietEnabled, start: quietStart, end: quietEnd, timezone: quietTimezone } })}>{t("settings.saveChanges")}</Button>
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
  const { t } = useTranslate();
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
  const [heraldApiKey, setHeraldApiKey] = useState("");
  const [heraldFrom, setHeraldFrom] = useState("");
  const [heraldTo, setHeraldTo] = useState("");
  const [heraldProject, setHeraldProject] = useState("");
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
    setHeraldApiKey("");
    setHeraldFrom(typeof cfg.from === "string" ? cfg.from : "");
    setHeraldTo(Array.isArray(cfg.to) ? cfg.to.join(", ") : "");
    setHeraldProject(typeof cfg.project === "string" ? cfg.project : "");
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
  const heraldValid = kind !== "herald" || (heraldFrom.trim() !== "" && heraldTo.split(",").some((s) => s.trim() !== "") && (heraldApiKey.trim() !== "" || editing));
  const submit = async () => {
    const config: Record<string, unknown> = { ...(channel?.config ?? {}) };
    if (kind === "webhook" && provider) config.provider = provider;
    if (kind === "webhook" && provider === "telegram") config.chatId = chatId.trim();
    if (kind === "webhook" && provider === "pushover") { config.token = pushToken.trim(); config.user = pushUser.trim(); }
    if (kind === "matrix") { config.roomId = matrixRoom.trim(); if (matrixToken.trim() !== "") config.accessToken = matrixToken.trim(); else delete config.accessToken; }
    if (kind === "herald") {
      config.from = heraldFrom.trim();
      config.to = heraldTo.split(",").map((s) => s.trim()).filter(Boolean);
      if (heraldProject.trim() !== "") config.project = heraldProject.trim(); else delete config.project;
      if (heraldApiKey.trim() !== "") config.apiKey = heraldApiKey.trim(); else delete config.apiKey;
    }
    if (kind !== "webhook" || !provider) { delete config.provider; delete config.chatId; delete config.token; delete config.user; }
    if (kind !== "matrix") { delete config.roomId; delete config.accessToken; }
    if (kind !== "herald") { delete config.from; delete config.to; delete config.project; delete config.apiKey; }
    const body = { name, target, events: [...events] as ("down" | "expiry" | "change" | "test")[], enabled, config };
    if (channel) await update.mutateAsync({ id: channel.id, body });
    else await create.mutateAsync({ ...body, kind });
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader><DialogTitle>{editing ? t("settings.editChannel") : t("settings.addChannel")}</DialogTitle><DialogDescription>{t("settings.channelDesc")}</DialogDescription></DialogHeader>
        <div className="min-h-0 space-y-3 overflow-y-auto">
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.channelName")}<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Operations email" /></label>
          <div className="flex items-end justify-between gap-3">
            <div className="grid gap-1.5 text-[13px] font-medium">{t("settings.channelKind")}
              <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label={t("settings.channelKind")}>
                {(["email", "webhook", "matrix", "herald", "webpush"] as const).map((k) => <button key={k} type="button" role="radio" disabled={editing} aria-checked={kind === k} onClick={() => { setKind(k); if (k === "webpush" && !target) setTarget("workspace"); }} className="h-8 rounded-full border px-3 text-muted-foreground disabled:opacity-60 aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">{k}</button>)}
              </div>
            </div>
            <label className="flex h-8 items-center gap-2 text-[13px] font-medium"><Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} /> {t("common.enabled")}</label>
          </div>
          {kind === "webhook" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.provider")}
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
          <label className="grid gap-1.5 text-[13px] font-medium">{kind === "email" ? t("settings.emailAddress") : kind === "matrix" ? t("settings.matrixHomeserver") : kind === "herald" ? "Herald base URL" : kind === "webpush" ? "Target (workspace or user ID)" : t("settings.webhookUrl")}<Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={kind === "email" ? "ops@example.com" : kind === "matrix" ? "https://matrix.example.org" : kind === "herald" ? "https://mail.example.org" : kind === "webpush" ? "workspace" : providerPlaceholders[provider] ?? "https://example.com/hook"} className="font-mono" /></label>
          {kind === "matrix" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Room ID<Input value={matrixRoom} onChange={(e) => setMatrixRoom(e.target.value)} placeholder="!ops:example.org" className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">Access token<Input type="password" autoComplete="off" value={matrixToken} onChange={(e) => setMatrixToken(e.target.value)} placeholder={editing ? "Blank keeps current" : ""} className="font-mono" /></label>
            </div>
          )}
          {kind === "herald" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">From address<Input value={heraldFrom} onChange={(e) => setHeraldFrom(e.target.value)} placeholder="alerts@example.org" className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">API key<Input type="password" autoComplete="off" value={heraldApiKey} onChange={(e) => setHeraldApiKey(e.target.value)} placeholder={editing ? "Blank keeps current" : "hk_..."} className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium sm:col-span-2">Recipients (comma-separated)<Input value={heraldTo} onChange={(e) => setHeraldTo(e.target.value)} placeholder="ops@example.org, oncall@example.org" className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium sm:col-span-2">Herald project (optional)<Input value={heraldProject} onChange={(e) => setHeraldProject(e.target.value)} placeholder="ops" className="font-mono" /></label>
            </div>
          )}
          {kind === "webhook" && provider === "telegram" && <label className="grid gap-1.5 text-[13px] font-medium">Chat ID<Input value={chatId} onChange={(e) => setChatId(e.target.value)} placeholder="-1001234567890" className="font-mono" /></label>}
          {kind === "webhook" && provider === "pushover" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">App token<Input value={pushToken} onChange={(e) => setPushToken(e.target.value)} className="font-mono" /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">User key<Input value={pushUser} onChange={(e) => setPushUser(e.target.value)} className="font-mono" /></label>
            </div>
          )}
          <div className="grid gap-2 text-[13px] font-medium">{t("settings.events")}
            <div className="grid grid-cols-2 gap-2">
              {["down", "expiry", "change", "test"].map((event) => <label key={event} className="flex items-center gap-2 font-normal"><Checkbox checked={events.has(event)} onCheckedChange={() => toggle(event)} /> {event}</label>)}
            </div>
          </div>
          {error && <p className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button><Button disabled={!name.trim() || !target.trim() || events.size === 0 || pending || !providerValid || !pushoverValid || !matrixValid || !heraldValid} onClick={() => void submit()}>{editing ? t("settings.saveChannel") : t("settings.addChannel")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function base64UrlToBytes(input: string): Uint8Array<ArrayBuffer> {
  const padded = input.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(input.length / 4) * 4, "=");
  const binary = atob(padded);
  const buffer = new ArrayBuffer(binary.length);
  const out = new Uint8Array(buffer);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

function BrowserPushSection() {
  const app = useApp();
  const keyQ = useWebPushVapidKey();
  const subsQ = useWebPushSubscriptions();
  const create = useCreateWebPushSubscription();
  const del = useDeleteWebPushSubscription();
  const supported = typeof window !== "undefined" && "serviceWorker" in navigator && "PushManager" in window;
  const [busy, setBusy] = useState(false);

  const subscribe = async () => {
    if (!supported || !keyQ.data?.publicKey) return;
    setBusy(true);
    try {
      const perm = await Notification.requestPermission();
      if (perm !== "granted") {
        app.toast("Browser notification permission was not granted.", { tone: "warn" });
        return;
      }
      const reg = await navigator.serviceWorker.register("/sw.js");
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: base64UrlToBytes(keyQ.data.publicKey),
      });
      const json = sub.toJSON();
      if (!json.endpoint || !json.keys?.p256dh || !json.keys?.auth) {
        throw new Error("Browser returned an incomplete push subscription.");
      }
      await create.mutateAsync({
        endpoint: json.endpoint,
        keys: { p256dh: json.keys.p256dh, auth: json.keys.auth },
      });
      app.toast("Browser push notifications enabled.", { tone: "up" });
    } catch (err) {
      app.toast(err instanceof Error ? err.message : "Could not enable browser push.", { tone: "down" });
    } finally {
      setBusy(false);
    }
  };

  const subs = subsQ.data ?? [];
  return (
    <div className="mt-4 pt-4 border-t">
      <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
        <div>
          <h3 className="text-[13px] font-medium">Browser push notifications</h3>
          <p className="text-xs text-muted-foreground">Subscribe this browser to receive Web Push alerts from channels with kind webpush.</p>
        </div>
        <Button size="sm" variant="outline" disabled={!supported || !keyQ.data?.publicKey || busy || create.isPending} onClick={() => void subscribe()}>
          {supported ? "Enable on this browser" : "Not supported in this browser"}
        </Button>
      </div>
      {subs.length > 0 && (
        <div className="divide-y rounded-lg border bg-background/60">
          {subs.map((s) => (
            <div key={s.id} className="flex items-center gap-3 px-3 py-2 text-xs">
              <div className="min-w-0 flex-1 truncate font-mono text-muted-foreground">{s.endpoint}</div>
              <Button size="sm" variant="ghost" disabled={del.isPending} onClick={() => del.mutate(s.id)}>Revoke</Button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function ChannelsSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const query = useChannels();
  const test = useTestChannel();
  const del = useDeleteChannel();
  const update = useUpdateChannel();
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<NotificationChannel | undefined>();
  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const channels = query.data ?? [];
  return (
    <Section title={t("settings.channels")} actions={<Button size="sm" variant="outline" onClick={() => setAddOpen(true)}><IconPlus /> {t("settings.addChannel")}</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {channels.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">{t("settings.noChannels")}</p> : channels.map((channel) => (
          <div key={channel.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 font-medium">{channel.name}{!channel.enabled && <span className="tag">{t("common.disabled")}</span>}</div>
              <div className="truncate font-mono text-xs text-muted-foreground">{channel.target}</div>
            </div>
            <span className="text-muted-foreground">{channel.kind}{(channel.config as Record<string, unknown>)?.provider ? ` / ${String((channel.config as Record<string, unknown>).provider)}` : ""}</span>
            <span className="w-32 text-right">{channel.events.join(", ")}</span>
            <Button size="sm" variant="ghost" disabled={update.isPending} onClick={() => update.mutate({ id: channel.id, body: { enabled: !channel.enabled } })}>{channel.enabled ? t("monitors.pause") : t("monitors.resume")}</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(channel)}>{t("common.edit")}</Button>
            <Button size="sm" variant="ghost" disabled={test.isPending} onClick={() => test.mutate(channel.id)}>{t("settings.sendTest")}</Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Delete ${channel.name}`} className="text-destructive" onClick={async () => {
              if (await app.confirm({ title: t("settings.deleteNamed", { name: channel.name }), action: t("common.delete"), danger: true })) del.mutate(channel.id);
            }}><IconTrash /></Button>
          </div>
        ))}
      </div>
      {test.isSuccess && <p className="mt-3 text-[13px] text-success-foreground">{t("settings.testQueued")}</p>}
      <BrowserPushSection />
      <AddChannelDialog open={addOpen} onOpenChange={setAddOpen} />
      <AddChannelDialog open={!!editing} channel={editing} onOpenChange={(open) => !open && setEditing(undefined)} />
    </Section>
  );
}

function NotificationRuleDialog({ open, onOpenChange, rule }: { open: boolean; onOpenChange: (open: boolean) => void; rule?: NotificationRule }) {
  const { t } = useTranslate();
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
  const [escalationMinutes, setEscalationMinutes] = useState(0);
  useEffect(() => {
    if (!open) return;
    setName(rule?.name ?? "");
    setEvent(rule?.event ?? "down");
    setMatchType(rule?.matchType ?? "all");
    setMatchValue(rule?.matchValue ?? "");
    setChannelId(rule?.channelId ?? "");
    setEnabled(rule?.enabled ?? true);
    setEscalationMinutes(rule?.escalationMinutes ?? 0);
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
      escalationMinutes,
    };
    if (rule) await update.mutateAsync({ id: rule.id, body });
    else await create.mutateAsync(body);
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader><DialogTitle>{editing ? t("settings.editRoutingRule") : t("settings.addRoutingRule")}</DialogTitle><DialogDescription>{t("settings.ruleDesc")}</DialogDescription></DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleName")}<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Product downtime" /></label>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleEvent")}
              <select className={selectClass} value={event} onChange={(e) => setEvent(e.target.value as NotificationRule["event"])}>
                <option value="down">{t("settings.eventDown")}</option>
                <option value="expiry">{t("settings.eventExpiry")}</option>
                <option value="change">{t("settings.eventChange")}</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleMatch")}
              <select className={selectClass} value={matchType} onChange={(e) => { setMatchType(e.target.value as NotificationRule["matchType"]); setMatchValue(""); }}>
                <option value="all">{t("settings.ruleAllEvents")}</option>
                <option value="tag">{t("settings.ruleTag")}</option>
                <option value="domain">{t("settings.ruleDomain")}</option>
                <option value="monitor">{t("settings.ruleMonitor")}</option>
              </select>
            </label>
          </div>
          {matchType === "tag" && <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleTag")}<Input value={matchValue} onChange={(e) => setMatchValue(e.target.value)} placeholder="product" className="font-mono" /></label>}
          {matchType === "domain" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleDomain")}
              <select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">{t("settings.ruleUnknownDomain")}</option>
                {domains.map((item) => <option key={item.domain.id} value={item.domain.id}>{item.domain.name}</option>)}
              </select>
            </label>
          )}
          {matchType === "monitor" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleMonitor")}
              <select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">{t("settings.ruleUnknownMonitor")}</option>
                {monitors.map((monitor) => <option key={monitor.id} value={monitor.id}>{monitor.name}</option>)}
              </select>
            </label>
          )}
          {matchType === "all" && <p className="rounded-md bg-muted px-3 py-2 text-[13px] text-muted-foreground">{t("settings.ruleMatchesEvery", { event })}</p>}
          <div className="flex flex-wrap items-end justify-between gap-3">
            <label className="grid min-w-52 flex-1 gap-1.5 text-[13px] font-medium">{t("settings.ruleDeliverTo")}
              <select className={selectClass} value={selectedChannel} onChange={(e) => setChannelId(e.target.value)}>
                {channels.map((channel) => <option key={channel.id} value={channel.id}>{channel.name}</option>)}
              </select>
            </label>
            <label className="flex h-9 items-center gap-2 text-[13px] font-medium"><Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} /> {t("common.enabled")}</label>
            <label className="grid min-w-48 flex-1 gap-1.5 text-[13px] font-medium">{t("settings.ruleEscalateAfter")}
              <Input type="number" value={String(escalationMinutes)} onChange={(e) => setEscalationMinutes(Math.max(0, parseInt(e.target.value) || 0))} min="0" className="font-mono" />
              <span className="text-[11px] text-muted-foreground">{t("settings.ruleEscalateAfterHint")}</span>
            </label>
          </div>
          {error && <p className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button><Button disabled={!name.trim() || !selectedChannel || !matchValid || pending} onClick={() => void submit()}>{editing ? t("settings.saveRule") : t("settings.addRule")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function RoutingRulesSettings() {
  const { t } = useTranslate();
  const app = useApp();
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
  const channelName = (id: string) => channels.find((channel) => channel.id === id)?.name ?? t("common.deletedChannel");
  const matchLabel = (rule: NotificationRule) => {
    if (rule.matchType === "all") return t("settings.ruleAllEvents");
    if (rule.matchType === "tag") return `tag ${rule.matchValue}`;
    if (rule.matchType === "domain") return `domain ${domains.find((item) => item.domain.id === rule.matchValue)?.domain.name ?? rule.matchValue}`;
    return `monitor ${monitors.find((monitor) => monitor.id === rule.matchValue)?.name ?? rule.matchValue}`;
  };
  return (
    <Section title={t("settings.routingRules")} description={t("settings.ruleDescShort")} actions={<Button size="sm" variant="outline" disabled={channels.length === 0} onClick={() => setAddOpen(true)}><IconPlus /> {t("settings.addRule")}</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {rules.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">{t("settings.noRules")}</p> : rules.map((rule) => (
          <div key={rule.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2 font-medium">{rule.name}{!rule.enabled && <span className="tag">{t("common.disabled")}</span>}</div>
              <div className="text-xs text-muted-foreground">{rule.event} · {matchLabel(rule)}</div>
            </div>
            <span className="max-w-48 truncate text-muted-foreground">{channelName(rule.channelId)}</span>
            <Button size="sm" variant="ghost" disabled={update.isPending} onClick={() => update.mutate({ id: rule.id, body: { enabled: !rule.enabled } })}>{rule.enabled ? t("monitors.pause") : t("monitors.resume")}</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(rule)}>{t("common.edit")}</Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Delete ${rule.name}`} className="text-destructive" onClick={async () => {
              if (await app.confirm({ title: t("settings.deleteNamed", { name: rule.name }), action: t("common.delete"), danger: true })) del.mutate(rule.id);
            }}><IconTrash /></Button>
          </div>
        ))}
      </div>
      <NotificationRuleDialog open={addOpen} onOpenChange={setAddOpen} />
      <NotificationRuleDialog open={!!editing} rule={editing} onOpenChange={(open) => !open && setEditing(undefined)} />
    </Section>
  );
}

const SCOPE_CHOICES = ["domains:read", "domains:write", "monitors:read", "monitors:write", "incidents:read", "incidents:write", "calendar:read", "maintenance:read", "maintenance:write", "settings:read", "settings:write", "notifications:read", "notifications:write", "keys:read", "keys:write", "status:read", "status:write", "mcp:read", "mcp:write", "metrics:read", "metrics:write", "events:read", "events:write", "probes:write"];

function NewTokenDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslate();
  const me = useMe();
  const create = useCreateAPIKey();
  const [name, setName] = useState("");
  const [scopeTarget, setScopeTarget] = useState<"project" | "workspace">("project");
  const [scopes, setScopes] = useState(new Set(["domains:read", "monitors:read", "calendar:read"]));
  const token = create.data?.token;
  const projectId = me.data?.projectId;
  const projectName = me.data?.projectName || projectId || "current project";
  const toggle = (scope: string) => setScopes((current) => {
    const next = new Set(current);
    if (next.has(scope)) next.delete(scope);
    else next.add(scope);
    return next;
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="overflow-y-auto">
        <DialogHeader><DialogTitle>{t("api.newToken")}</DialogTitle><DialogDescription>{t("api.tokenDesc")}</DialogDescription></DialogHeader>
        {token ? (
          <div className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">{token}</div>
        ) : (
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">{t("api.name")}<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Automation" /></label>
            <label className="grid gap-1.5 text-[13px] font-medium">{t("api.scopeLabel")}
              <select className={selectClass} value={scopeTarget} onChange={(e) => setScopeTarget(e.target.value === "workspace" ? "workspace" : "project")}>
                <option value="project">{t("api.scopeCurrent", { name: projectName })}</option>
                <option value="workspace">{t("api.scopeWorkspace")}</option>
              </select>
            </label>
            <div className="grid grid-cols-1 gap-2 text-[13px] sm:grid-cols-2">
              {SCOPE_CHOICES.map((scope) => <label key={scope} className="flex items-center gap-2"><Checkbox checked={scopes.has(scope)} onCheckedChange={() => toggle(scope)} /> <span className="font-mono text-xs">{scope}</span></label>)}
            </div>
          </div>
        )}
        {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.close")}</Button>{!token && <Button disabled={!name.trim() || scopes.size === 0 || create.isPending} onClick={() => create.mutate({ name, scopes: [...scopes], projectId: scopeTarget === "workspace" ? null : (projectId || undefined) })}>{t("api.createToken")}</Button>}</DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function APISettings() {
  const { t } = useTranslate();
  const app = useApp();
  const me = useMe();
  const query = useAPIKeys();
  const projects = useProjects(me.data?.workspaceId).data ?? [];
  const revoke = useRevokeAPIKey();
  const [open, setOpen] = useState(false);
  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const keys = (query.data ?? []).filter((key) => !key.revokedAt);
  const scopeLabel = (projectId: string | null | undefined) => {
    if (!projectId) return t("api.workspaceWide");
    return projects.find((p) => p.id === projectId)?.name ?? projectId;
  };
  return (
    <Section title={t("api.title")} description={t("api.desc")} actions={<Button size="sm" variant="outline" onClick={() => setOpen(true)}><IconPlus /> {t("api.newToken")}</Button>}>
      <div className="divide-y rounded-lg border bg-background/60">
        {keys.length === 0 ? <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">{t("api.noTokens")}</p> : keys.map((key) => (
          <div key={key.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2 font-medium">
                <span>{key.name}</span>
                <span className="tag">{scopeLabel(key.projectId)}</span>
              </div>
              <div className="font-mono text-xs text-muted-foreground">{key.prefix}...</div>
            </div>
            <span className="max-w-64 truncate text-muted-foreground" title={key.scopes.join(", ")}>{key.scopes.join(", ")}</span>
            <span className="w-28 text-right text-muted-foreground">{key.lastUsedAt ? `used ${formatDate(parseDate(key.lastUsedAt))}` : t("api.neverUsed")}</span>
            <Button size="icon-sm" variant="ghost" aria-label={`Revoke ${key.name}`} className="text-destructive" disabled={revoke.isPending} onClick={async () => {
              if (await app.confirm({ title: t("settings.revokeKey", { name: key.name }), body: t("settings.revokeConfirm"), action: t("api.revoke"), danger: true })) revoke.mutate(key.id);
            }}><IconTrash /></Button>
          </div>
        ))}
      </div>
      <NewTokenDialog open={open} onOpenChange={setOpen} />
    </Section>
  );
}

function ImportSettings() {
  const { t } = useTranslate();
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
      setParseError(e instanceof Error ? e.message : t("errors.requestFailed"));
    }
  };
  const result = imp.data;
  return (
    <Section title={t("settings.importTitle")} description={t("settings.importDesc")}>
      <div className="space-y-3">
        <label className="flex max-w-md cursor-pointer items-center gap-2">
          <Button size="sm" variant="outline" render={<span />} nativeButton={false}><IconUpload /> {t("settings.chooseFile")}</Button>
          <Input type="file" accept="application/json,.json" className="sr-only" aria-label={t("settings.importFile")} onChange={(e) => void onFile(e.target.files?.[0])} />
          {fileName && <span className="truncate text-[13px] text-muted-foreground">{fileName}</span>}
        </label>
        {imp.isPending && <p className="text-[13px] text-muted-foreground">{t("settings.importing")}</p>}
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
  const { t } = useTranslate();
  const create = useCreateUser();
  const [role, setRole] = useState<"viewer" | "admin">("viewer");

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("users.addUser")}</DialogTitle>
          <DialogDescription>{t("users.addUserDesc")}</DialogDescription>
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
          <label className="grid gap-1.5 text-sm">{t("auth.name")}<Input name="name" required maxLength={120} /></label>
          <label className="grid gap-1.5 text-sm">{t("auth.email")}<Input name="email" type="email" required autoComplete="off" /></label>
          <label className="grid gap-1.5 text-sm">{t("auth.password")}<Input name="password" type="password" required minLength={12} autoComplete="new-password" /></label>
          <label className="grid gap-1.5 text-sm">{t("users.role")}
            <select className={selectClass} value={role} onChange={(event) => setRole(event.target.value === "admin" ? "admin" : "viewer")}>
              <option value="viewer">{t("users.viewer")}</option>
              <option value="admin">{t("users.admin")}</option>
            </select>
          </label>
          {create.error && <p role="alert" className="text-sm text-danger-foreground">{create.error.message}</p>}
          <DialogFooter>
            <Button type="submit" disabled={create.isPending}>{t("auth.createAccount")}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function UserSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const list = useUsers();
  const update = useUpdateUserRole();
  const remove = useDeleteUser();
  const [open, setOpen] = useState(false);
  const pending = update.isPending || remove.isPending;
  const error = update.error ?? remove.error;

  return (
    <Section title={t("users.title")} actions={<Button variant="outline" size="sm" onClick={() => setOpen(true)}><IconPlus /> {t("users.addUser")}</Button>}>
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
              {person.role === "owner" ? <span className="tag">{t("users.owner")}</span> : (
                <div className="flex items-center gap-2">
                  <select className={selectClass} aria-label={`Role for ${person.email}`} value={person.role} disabled={pending} onChange={async (event) => {
                    const role = event.target.value === "admin" ? "admin" : "viewer";
                    if (await app.confirm({
                      title: t("settings.changeRole", { email: person.email, role: t(`users.${role}`) }),
                      action: t("common.save"),
                      danger: true,
                    })) {
                      remove.reset();
                      update.mutate({ id: person.id, role });
                    }
                  }}>
                    <option value="admin">{t("users.admin")}</option>
                    <option value="viewer">{t("users.viewer")}</option>
                  </select>
                  <Button size="icon-sm" variant="ghost" aria-label={`Remove ${person.email}`} disabled={pending} onClick={async () => {
                    if (await app.confirm({
                      title: t("settings.removeUser", { email: person.email }),
                      body: t("settings.removeConfirm"),
                      action: t("common.delete"),
                      danger: true,
                    })) {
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
  const { t } = useTranslate();
  const app = useApp();
  const probes = useProbes();
  const forget = useDeleteProbe();
  return (
    <Section title={t("settings.probes")}>
      <QueryState loading={probes.isPending} error={probes.error}>
        {probes.data?.enabled === false && <p className="mb-3 text-sm text-muted-foreground">{t("settings.probeDisabled")}</p>}
        {probes.data?.enabled && !probes.data.probes.length && <p className="text-sm text-muted-foreground">{t("settings.noProbes")}</p>}
        {forget.error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{forget.error.message}</p>}
        <ul className="divide-y">
          {probes.data?.probes.map((probe) => (
            <li key={probe.id} className="flex flex-wrap items-center justify-between gap-2 py-3">
              <div className="min-w-0">
                <div className="break-all font-mono text-sm">{probe.id}</div>
                <div className="text-xs text-muted-foreground">{probe.region} · Last seen {new Date(probe.lastSeenAt).toLocaleString()}</div>
              </div>
              <div className="flex items-center gap-2">
                <span className={probe.connected ? "pill up" : "pill"}>{probe.connected ? t("common.connected") : t("common.offline")}</span>
                {editable && !probe.connected && <Button variant="ghost" size="icon-sm" disabled={forget.isPending} aria-label={`Remove probe ${probe.id}`} onClick={async () => {
                  if (await app.confirm({ title: t("settings.removeProbe", { name: probe.id }), action: t("common.delete"), danger: true })) forget.mutate(probe.id);
                }}><IconTrash /></Button>}
              </div>
            </li>
          ))}
        </ul>
      </QueryState>
    </Section>
  );
}

/** Which modules this project uses. Off hides the screens and the nav entry; data already collected stays. */
function ModulesSettings() {
  const { t } = useTranslate();
  const { toast } = useApp();
  const on = useModules();
  const setModule = useSetModule();
  const modulesQ = useProjectModules();
  const update = useUpdateProjectModule();
  const rowsById = new Map((modulesQ.data ?? []).map((r) => [r.module, r]));
  const [retentionDraft, setRetentionDraft] = useState<Record<string, string>>({});

  const saveRetention = (id: ProjectModule["module"], raw: string) => {
    const days = Number(raw);
    if (!Number.isInteger(days) || days < 1 || days > 3650) {
      toast("Use retention between 1 and 3650 days.", { tone: "down" });
      return;
    }
    update.mutate(
      { module: id, retentionDays: days },
      {
        onSuccess: () => toast("Retention saved", { tone: "up" }),
        onError: (err) => toast(err.message, { tone: "down" }),
      },
    );
  };

  return (
    <>
      <StoreStatusSection />
      <Section title="Modules" description="Switch on what this project needs. Incidents, alerts and integrations are always on because every module uses them.">
      <ul className="mods">
        {MODULES.map((m) => {
          const isEvents = m.id === "events";
          const checked = on.has(m.id);
          const row = isEvents ? undefined : rowsById.get(m.id as ProjectModule["module"]);
          const retentionVal = retentionDraft[m.id] ?? (row?.retentionDays != null ? String(row.retentionDays) : "");
          return (
            <li key={m.id}>
              <div className="mods-t">
                <b>{m.label}</b>
                <span>{m.what}</span>
              </div>
              <div className="flex flex-wrap items-center justify-end gap-3">
                {!isEvents && m.live && checked && (
                  <label className="flex items-center gap-1.5 text-xs text-text-3">
                    <span>{t("settings.retentionDays")}</span>
                    <Input
                      type="number"
                      min={1}
                      max={3650}
                      className="h-7 w-20 text-xs tabular-nums"
                      aria-label={`${m.label} retention days`}
                      value={retentionVal}
                      onChange={(e) => setRetentionDraft((d) => ({ ...d, [m.id]: e.target.value }))}
                      onBlur={() => {
                        if (retentionVal && retentionVal !== String(row?.retentionDays ?? "")) {
                          saveRetention(m.id as ProjectModule["module"], retentionVal);
                        }
                      }}
                    />
                  </label>
                )}
                <span className={m.live ? "pill up" : "pill"}>{isEvents ? "Always on" : m.live ? "Connected" : `Sample data until ${m.phase}`}</span>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={checked}
                aria-label={`${m.label} module`}
                className="switch"
                disabled={isEvents}
                title={isEvents ? "Events stays enabled across projects." : undefined}
                onClick={() => setModule(m.id, !checked)}
              >
                <i />
              </button>
            </li>
          );
        })}
      </ul>
      <p className="mt-3 text-[13px] text-muted-foreground">Enablement is saved per project and applies immediately: the rail and direct routes follow it. Alerts and rules moved to <Link className="text-foreground underline underline-offset-2" to="/alerts">Alerts and on-call</Link>.</p>
    </Section>
    </>
  );
}

function ProjectDialog({ open, onOpenChange, workspaceId, project }: { open: boolean; onOpenChange: (o: boolean) => void; workspaceId: string; project?: Project }) {
  const { t } = useTranslate();
  const { toast } = useApp();
  const create = useCreateProject();
  const update = useUpdateProject();
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  useEffect(() => {
    if (!open) return;
    setName(project?.name ?? "");
    setSlug(project?.slug ?? "");
  }, [open, project]);
  const pending = create.isPending || update.isPending;
  const error = create.error ?? update.error;
  const submit = async () => {
    const cleanName = name.trim();
    const cleanSlug = slug.trim();
    if (!cleanName) return;
    if (project) {
      await update.mutateAsync({ id: project.id, body: { name: cleanName, ...(cleanSlug ? { slug: cleanSlug } : {}) } });
      toast("Project updated", { tone: "up" });
    } else {
      await create.mutateAsync({ workspaceId, body: { name: cleanName, ...(cleanSlug ? { slug: cleanSlug } : {}) } });
      toast("Project created", { tone: "up" });
    }
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{project ? t("settings.renameProject") : t("settings.newProject")}</DialogTitle>
          <DialogDescription>{t("settings.projectsDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.projectName")}
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Customer portal" maxLength={120} />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.projectSlug")}
            <Input value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="customer-portal" className="font-mono" maxLength={63} />
          </label>
          {error && <p role="alert" className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={!name.trim() || pending} onClick={() => void submit()}>{project ? t("common.save") : t("settings.createProject")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ProjectsSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const qc = useQueryClient();
  const me = useMe();
  const workspacesQ = useWorkspaces();
  const workspaceId = me.data?.workspaceId || workspacesQ.data?.[0]?.id || "";
  const projectsQ = useProjects(workspaceId || undefined);
  const del = useDeleteProject();
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<Project | undefined>();

  const switchTo = async (project: Project) => {
    try {
      const { error } = await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": project.id } } });
      if (error) throw new Error("switch failed");
      await qc.refetchQueries({ queryKey: keys.me });
      await Promise.all([
        qc.invalidateQueries({ queryKey: keys.projectModules(project.id) }),
        qc.invalidateQueries({ queryKey: ["all-project-vitals"] }),
        qc.invalidateQueries({ queryKey: keys.workspaces }),
      ]);
      app.toast(`Switched to ${project.name}`, { tone: "up" });
    } catch {
      app.toast("Could not switch project.", { tone: "down" });
    }
  };

  if (workspacesQ.isPending || projectsQ.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (workspacesQ.error || projectsQ.error) return <QueryState loading={false} error={workspacesQ.error ?? projectsQ.error}>{null}</QueryState>;
  const projects = projectsQ.data ?? [];
  const canWrite = ["owner", "admin", "member"].includes(me.data?.workspaceRole ?? me.data?.user.role ?? "");

  return (
    <Section
      title={t("settings.projectsTitle")}
      description={t("settings.projectsDesc")}
      actions={canWrite && workspaceId && <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}><IconPlus /> {t("settings.newProject")}</Button>}
    >
      <div className="divide-y rounded-lg border border-line bg-raise-2">
        {projects.map((p) => {
          const isCurrent = p.id === me.data?.projectId;
          const isDefault = p.id === "proj_default";
          return (
            <div key={p.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2 font-medium">
                  <span className="truncate">{p.name}</span>
                  {isCurrent && <span className="pill up">{t("settings.currentProject")}</span>}
                </div>
                <div className="font-mono text-xs text-text-3">{p.slug}</div>
              </div>
              {!isCurrent && <Button size="sm" variant="ghost" onClick={() => void switchTo(p)}>{t("settings.switchProject")}</Button>}
              {canWrite && <Button size="sm" variant="ghost" onClick={() => setEditing(p)}>{t("common.edit")}</Button>}
              {canWrite && !isDefault && projects.length > 1 && (
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${p.name}`}
                  className="text-danger-foreground"
                  disabled={del.isPending}
                  onClick={async () => {
                    if (await app.confirm({ title: t("settings.deleteProject", { name: p.name }), body: t("settings.deleteProjectBody"), action: t("common.delete"), danger: true })) {
                      del.mutate(p.id, {
                        onSuccess: () => {
                          void qc.invalidateQueries({ queryKey: keys.projects(workspaceId) });
                          app.toast("Project deleted", { tone: "up" });
                        },
                        onError: (err) => app.toast(err.message, { tone: "down" }),
                      });
                    }
                  }}
                >
                  <IconTrash />
                </Button>
              )}
            </div>
          );
        })}
      </div>
      {workspaceId && <ProjectDialog open={addOpen} onOpenChange={setAddOpen} workspaceId={workspaceId} />}
      {workspaceId && <ProjectDialog open={!!editing} project={editing} onOpenChange={(o) => !o && setEditing(undefined)} workspaceId={workspaceId} />}
    </Section>
  );
}

export function SettingsPage() {
  const { t } = useTranslate();
  const me = useMe();
  const isOwner = me.data?.user.role === "owner";
  const isAdmin = isOwner || me.data?.user.role === "admin";
  const [params, setParams] = useSearchParams();
  const requestedTab = params.get("tab");
  const tabs = ["projects", "modules", "api", "import", "probes", ...(isAdmin ? ["sql"] : []), ...(isOwner ? ["users"] : [])];
  const tab = requestedTab && tabs.includes(requestedTab) ? requestedTab : "general";
  return (
    <div className="page">
      <PageHeader title={t("settings.title")} description={me.data ? t("settings.signedInAs", { email: me.data.user.email, role: me.data.user.role }) : t("settings.instanceSettings")} />
      <Tabs.Root className="grid gap-4" value={tab} onValueChange={(v) => setParams(v === "general" ? {} : { tab: String(v) }, { replace: true })}>
        <Tabs.List className="tabs" aria-label={t("settings.title")}>
          <Tabs.Tab value="general">{t("settings.general")}</Tabs.Tab>
          <Tabs.Tab value="projects">{t("settings.projects")}</Tabs.Tab>
          <Tabs.Tab value="modules">{t("settings.modules")}</Tabs.Tab>
          <Tabs.Tab value="api">{t("settings.api")}</Tabs.Tab>
          <Tabs.Tab value="import">{t("settings.import")}</Tabs.Tab>
          <Tabs.Tab value="probes">{t("settings.probes")}</Tabs.Tab>
          {isAdmin && <Tabs.Tab value="sql">SQL console</Tabs.Tab>}
          {isOwner && <Tabs.Tab value="users">{t("settings.users")}</Tabs.Tab>}
        </Tabs.List>
        <Tabs.Panel value="general"><GeneralSettings /></Tabs.Panel>
        <Tabs.Panel value="projects"><ProjectsSettings /></Tabs.Panel>
        <Tabs.Panel value="modules"><ModulesSettings /></Tabs.Panel>
        <Tabs.Panel value="api"><APISettings /></Tabs.Panel>
        <Tabs.Panel value="import"><ImportSettings /></Tabs.Panel>
        <Tabs.Panel value="probes"><ProbeSettings editable={isOwner || me.data?.user.role === "admin"} /></Tabs.Panel>
        {isAdmin && <Tabs.Panel value="sql"><SQLConsoleSection /></Tabs.Panel>}
        {isOwner && <Tabs.Panel value="users"><UserSettings /></Tabs.Panel>}
      </Tabs.Root>
    </div>
  );
}
