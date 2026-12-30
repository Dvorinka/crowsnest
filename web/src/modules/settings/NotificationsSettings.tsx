import { Select } from "@/components/ui/select";
import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import { useChannels, useCreateChannel, useCreateWebPushSubscription, useDeleteChannel, useDeleteWebPushSubscription, useTestChannelConfirmed, useUpdateChannel, useWebPushSubscriptions, useWebPushVapidKey, type NotificationChannel } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { selectClass } from "./shared";

const CHANNEL_KIND_KEYS: Record<string, string> = {
  email: "settings.kindEmail",
  webhook: "settings.kindWebhook",
  matrix: "settings.kindMatrix",
  herald: "settings.kindHerald",
  webpush: "settings.kindWebPush",
  mattermost: "settings.kindMattermost",
  googlechat: "settings.kindGoogleChat",
};

function channelKindLabel(kind: string, t: (key: string) => string): string {
  const key = CHANNEL_KIND_KEYS[kind];
  if (!key) return kind;
  const value = t(key);
  return value === key ? kind : value;
}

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
  const kindLabel = (k: string) => channelKindLabel(k, t);
  const targetLabel = kind === "email" ? t("settings.emailAddress")
    : kind === "matrix" ? t("settings.matrixHomeserver")
      : kind === "herald" ? "Herald base URL"
        : kind === "webpush" ? "Target (workspace or user ID)"
          : kind === "mattermost" ? t("settings.mattermostUrl")
            : kind === "googlechat" ? t("settings.googleChatUrl")
              : t("settings.webhookUrl");
  const targetPlaceholder = kind === "email" ? "ops@example.com"
    : kind === "matrix" ? "https://matrix.example.org"
      : kind === "herald" ? "https://mail.example.org"
        : kind === "webpush" ? "workspace"
          : kind === "mattermost" ? t("settings.mattermostPlaceholder")
            : kind === "googlechat" ? t("settings.googleChatPlaceholder")
              : providerPlaceholders[provider] ?? "https://example.com/hook";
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
                {(["email", "webhook", "matrix", "herald", "webpush", "mattermost", "googlechat"] as const).map((k) => <button key={k} type="button" role="radio" disabled={editing} aria-checked={kind === k} onClick={() => { setKind(k); if (k === "webpush" && !target) setTarget("workspace"); }} className="h-8 rounded-full border px-3 text-muted-foreground disabled:opacity-60 aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">{kindLabel(k)}</button>)}
              </div>
            </div>
            <label className="flex h-8 items-center gap-2 text-[13px] font-medium"><Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} /> {t("common.enabled")}</label>
          </div>
          {kind === "webhook" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.provider")}
              <Select className={selectClass} value={provider} onChange={(e) => setProvider(e.target.value)}>
                <option value="">Generic signed webhook</option>
                <option value="slack">Slack</option>
                <option value="discord">Discord</option>
                <option value="teams">Microsoft Teams</option>
                <option value="telegram">Telegram</option>
                <option value="ntfy">ntfy</option>
                <option value="gotify">Gotify</option>
                <option value="pushover">Pushover</option>
              </Select>
            </label>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">{targetLabel}<Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={targetPlaceholder} className="font-mono" />
            {kind === "mattermost" && <span className="text-xs font-normal text-muted-foreground">{t("settings.mattermostHint")}</span>}
            {kind === "googlechat" && <span className="text-xs font-normal text-muted-foreground">{t("settings.googleChatHint")}</span>}
          </label>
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
  const test = useTestChannelConfirmed();
  const [testResult, setTestResult] = useState<{ ok: boolean; text: string } | null>(null);
  const text = (key: string, fallback: string) => { const v = t(key); return v === key ? fallback : v; };
  const runTest = (id: string) => {
    setTestResult(null);
    test.mutate(id, {
      onSuccess: (res) => setTestResult({
        ok: Boolean(res.ok && res.delivered && res.confirmed),
        text: res.ok && res.delivered && res.confirmed
          ? text("settings.testDelivered", "Test delivered and confirmed.")
          : (res.error || text("settings.testFailed", "The test could not be delivered.")),
      }),
      onError: (err) => setTestResult({ ok: false, text: err instanceof Error ? err.message : text("settings.testFailed", "The test could not be delivered.") }),
    });
  };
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
            <span className="text-muted-foreground">{channelKindLabel(channel.kind, t)}{(channel.config as Record<string, unknown>)?.provider ? ` / ${String((channel.config as Record<string, unknown>).provider)}` : ""}</span>
            <span className="w-32 text-right">{channel.events.join(", ")}</span>
            <Button size="sm" variant="ghost" disabled={update.isPending} onClick={() => update.mutate({ id: channel.id, body: { enabled: !channel.enabled } })}>{channel.enabled ? t("monitors.pause") : t("monitors.resume")}</Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(channel)}>{t("common.edit")}</Button>
            <Button size="sm" variant="ghost" disabled={test.isPending} onClick={() => runTest(channel.id)}>{test.isPending ? t("common.loading") : t("settings.sendTest")}</Button>
            <Button size="icon-sm" variant="ghost" aria-label={`Delete ${channel.name}`} className="text-destructive" onClick={async () => {
              if (await app.confirm({ title: t("settings.deleteNamed", { name: channel.name }), action: t("common.delete"), danger: true })) del.mutate(channel.id);
            }}><IconTrash /></Button>
          </div>
        ))}
      </div>
      {testResult && (
        <p role="status" className={testResult.ok ? "mt-3 text-[13px] text-success-foreground" : "mt-3 text-[13px] text-danger-foreground"}>{testResult.text}</p>
      )}
      <BrowserPushSection />
      <AddChannelDialog open={addOpen} onOpenChange={setAddOpen} />
      <AddChannelDialog open={!!editing} channel={editing} onOpenChange={(open) => !open && setEditing(undefined)} />
    </Section>
  );
}
