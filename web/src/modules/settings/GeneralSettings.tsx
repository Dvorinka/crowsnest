import { durationText, recheckSeconds } from "@/lib/duration";
import { TimeField } from "@/components/ui/date-time-field";
import { useEffect, useState } from "react";

import { useAuthState, useMe, usePatchMyOIDC, useSettings, useUpdateSettings } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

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

export function GeneralSettings() {
  const { t } = useTranslate();
  const query = useSettings();
  const me = useMe();
  const update = useUpdateSettings();
  const patchOIDC = usePatchMyOIDC();
  const state = useAuthState();
  const [orgName, setOrgName] = useState("");
  const [publicUrl, setPublicUrl] = useState("");
  const [interval, setIntervalText] = useState("6 h");
  const recheck = recheckSeconds(interval);
  const [retention, setRetention] = useState(90);
  const [quietEnabled, setQuietEnabled] = useState(false);
  const [quietStart, setQuietStart] = useState("22:00");
  const [quietEnd, setQuietEnd] = useState("07:00");
  const [quietTimezone, setQuietTimezone] = useState("UTC");
  useEffect(() => {
    if (!query.data) return;
    setOrgName(query.data.orgName);
    setPublicUrl(query.data.publicUrl);
    setIntervalText(durationText(query.data.domainRecheckSeconds));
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
    <Section title={t("settings.general")} actions={<span className="pill">{t("settings.sourceOverride")}</span>}>
      <div className="divide-y">
        <Field label={t("settings.orgName")} htmlFor="orgName"><Input id="orgName" value={orgName} onChange={(e) => setOrgName(e.target.value)} className="max-w-sm" /></Field>
        <Field label={t("settings.publicUrl")} hint={t("settings.publicUrlHint")} htmlFor="publicUrl"><Input id="publicUrl" value={publicUrl} onChange={(e) => setPublicUrl(e.target.value)} className="max-w-sm font-mono" /></Field>
        <Field label={t("settings.domainRecheck")} hint={t("settings.domainRecheckHint")} htmlFor="domainRecheck">
          <div className="flex max-w-sm items-center gap-2 text-[13px]"><Input id="domainRecheck" value={interval} onChange={(e) => setIntervalText(e.target.value)}
            aria-invalid={!recheck} aria-describedby="interval-hint" onBlur={() => recheck && setIntervalText(durationText(recheck))} />
            <span className="shrink-0" id="interval-hint">5 min - 7 d</span></div>
        </Field>
        <Field label={t("settings.dataRetention")} hint={t("settings.dataRetentionHint")} htmlFor="dataRetention">
          <div className="flex max-w-sm items-center gap-2 text-[13px]"><Input id="dataRetention" type="number" min={1} max={3650} value={retention} onChange={(e) => setRetention(Number(e.target.value))} /> {t("common.days")}</div>
        </Field>
        <Field label={t("settings.quietHours")} hint={t("settings.quietHoursHint")}>
          <div className="max-w-xl space-y-3">
            <label className="flex items-center gap-2 text-[13px]"><Checkbox checked={quietEnabled} onCheckedChange={(checked) => setQuietEnabled(checked === true)} /> {t("settings.pauseNotifications")}</label>
            <div className="grid gap-2 sm:grid-cols-3">
              <label className="grid gap-1 text-xs text-muted-foreground">{t("settings.start")}<TimeField value={quietStart} disabled={!quietEnabled} onChange={(e) => setQuietStart(e.target.value)} /></label>
              <label className="grid gap-1 text-xs text-muted-foreground">{t("settings.end")}<TimeField value={quietEnd} disabled={!quietEnabled} onChange={(e) => setQuietEnd(e.target.value)} /></label>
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
        <Button size="sm" disabled={update.isPending || !recheck} onClick={() => update.mutate({ ...data, orgName, publicUrl, domainRecheckSeconds: recheck, retentionDays: retention, quietHours: { enabled: quietEnabled, start: quietStart, end: quietEnd, timezone: quietTimezone } })}>{t("settings.saveChanges")}</Button>
      </div>
    </Section>
  );
}
