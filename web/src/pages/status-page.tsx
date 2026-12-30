import { IconCheck, IconCopy } from "@tabler/icons-react";
import { useState } from "react";
import { useParams } from "react-router";

import { ApiError } from "@/api/client";
import { usePublicStatus, useSubscribePublicStatus, useUnlockPublicStatus } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { SkipLink } from "@/components/skip-link";
import { UptimeStrip } from "@/components/charts";
import { Mark, StatusDot } from "@/components/status";
import type { Bar } from "@/lib/types";
import { publicMonitorStatus, publicStatusHeadline, publicStatusState } from "@/lib/browser-status";
import { Card, Pennant, StatusPill } from "@/components/pennant/kit";
import { DAY, formatDate, pct, parseDate } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";

const DEFAULT_STATUS_CSS = `:root {
  --sp-bg: var(--bg);
  --sp-panel: var(--raise);
  --sp-text: var(--text);
  --sp-muted: var(--text-3);
  --sp-accent: var(--green);
  --sp-radius: 12px;
}`;

function BadgeRow({ label, url }: { label: string; url: string }) {
  const { t } = useTranslate();
  const [copied, setCopied] = useState(false);
  const markdown = `![${label}](${url})`;
  return (
    <div className="flex flex-wrap items-center gap-3 sm:flex-nowrap">
      <img src={url} alt={label} width={160} height={20} className="h-5 shrink-0" loading="lazy" />
      <div className="intg-code min-w-0 flex-1">
        <code className="mono">{markdown}</code>
        <button type="button" aria-label={t("statusPage.copyBadgeMarkdown", { label })} className="icon-btn shrink-0" onClick={() => { void navigator.clipboard?.writeText(markdown); setCopied(true); setTimeout(() => setCopied(false), 1400); }}>
          {copied ? <IconCheck aria-hidden className="size-4 text-success-foreground" /> : <IconCopy aria-hidden className="size-4" />}
        </button>
      </div>
      <span className="sr-only" role="status" aria-live="polite">{copied ? t("common.copied") : ""}</span>
    </div>
  );
}

function PasswordGate({ slug }: { slug: string | undefined }) {
  const { t } = useTranslate();
  const unlock = useUnlockPublicStatus(slug);
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  return (
    <main id="main" tabIndex={-1} className="mx-auto flex min-h-dvh max-w-md items-center px-4">
      <section className="card sp-hero w-full px-6 py-7">
        <div className="mb-4 flex items-center gap-3">
          <Mark className="size-8 shrink-0" />
          <h1 className="text-lg font-semibold">{t("statusPage.passwordGateTitle")}</h1>
        </div>
        <p className="mb-4 text-[13.5px] text-text-3">{t("statusPage.passwordGateBody")}</p>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            setError("");
            unlock.mutate(password, {
              onSuccess: () => { setError(""); },
              onError: (err) => setError(err instanceof ApiError && err.code === "invalid_password" ? t("statusPage.wrongPassword") : t("statusPage.subscribeFailed")),
            });
          }}
        >
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("statusPage.passwordLabel")}
            <input value={password} onChange={(e) => setPassword(e.target.value)} type="password" autoComplete="current-password" className="h-9 rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30" />
          </label>
          {error && <p role="alert" className="text-[13px] text-danger-foreground">{error}</p>}
          <button type="submit" className="btn pri" disabled={!password || unlock.isPending}>
            {unlock.isPending ? t("statusPage.unlocking") : t("statusPage.unlock")}
          </button>
        </form>
      </section>
    </main>
  );
}

function SubscribeCard({ slug }: { slug: string | undefined }) {
  const { t } = useTranslate();
  const subscribe = useSubscribePublicStatus(slug);
  const [email, setEmail] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  return (
    <Card pad={false} className="grid grid-cols-1 gap-3 px-6 py-5">
      <div>
        <h2 className="text-sm font-semibold text-text-2">{t("statusPage.subscribeTitle")}</h2>
        <p className="mt-0.5 text-[12.5px] text-text-3">{t("statusPage.subscribeDesc")}</p>
      </div>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          setError("");
          setMessage("");
          subscribe.mutate(email, {
            onSuccess: (res) => {
              setEmail("");
              setMessage(res.confirmationRequired ? t("statusPage.subscribeConfirmSent") : t("statusPage.subscribed"));
            },
            onError: (err) => {
              setError(err instanceof ApiError && err.code === "invalid_email" ? t("statusPage.subscribeInvalid") : t("statusPage.subscribeFailed"));
            },
          });
        }}
      >
        <input
          type="email"
          required
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          placeholder={t("statusPage.subscribePlaceholder")}
          aria-label={t("statusPage.subscribeTitle")}
          className="h-9 min-w-[220px] flex-1 rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30"
        />
        <button type="submit" className="btn pri" disabled={!email.trim() || subscribe.isPending}>
          {subscribe.isPending ? t("statusPage.subscribing") : t("statusPage.subscribeButton")}
        </button>
      </form>
      {message && <p role="status" className="text-[13px] text-success-foreground">{message}</p>}
      {error && <p role="alert" className="text-[13px] text-danger-foreground">{error}</p>}
    </Card>
  );
}

export function StatusPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const { slug } = useParams();
  const query = usePublicStatus(slug);
  if (query.error instanceof ApiError && query.error.code === "password_required") {
    return (
      <div className="min-h-dvh">
        <SkipLink />
        <h1 className="sr-only">{t("statusPage.passwordGateTitle")}</h1>
        <PasswordGate slug={slug} />
      </div>
    );
  }
  if (query.isPending || query.error) {
    return (
      <main id="main" tabIndex={-1} className="flex min-h-dvh items-center justify-center px-4">
        <h1 className="sr-only">{t("statusPage.serviceStatus")}</h1>
        <div className="w-full max-w-md"><QueryState loading={query.isPending} error={query.error}>{null}</QueryState></div>
      </main>
    );
  }
  const page = query.data;
  if (!page) return null;
  const dayLabel = (i: number) => formatDate(new Date(Date.now() - (89 - i) * DAY), locale).replace(/, \d{4}$/, "");
  const groups = page.groups ?? [];
  const shown = groups.flatMap((group) => group.monitors ?? []);
  const state = publicStatusState(shown);
  const headline = t(publicStatusHeadline(shown));
  const incidents = page.incidents ?? [];
  const active = incidents.filter((incident) => incident.state === "open");
  const resolved = incidents.filter((incident) => incident.state === "resolved");
  const updated = parseDate(page.updatedAt);
  const customCss = page.customCss ?? "";

  return (
    <div className="min-h-dvh sp-public">
      <style>{`${DEFAULT_STATUS_CSS}\n${customCss}`}</style>
      <SkipLink />
      <header className="mx-auto flex max-w-3xl items-center gap-3 px-4 pt-10 pb-6">
        <Mark className="size-9 shrink-0" />
        <div className="flex-1">
          <div className="font-semibold">{page.title}</div>
          <div className="text-[13px] text-muted-foreground">{t("statusPage.serviceStatus")}</div>
        </div>
      </header>

      <main id="main" tabIndex={-1} className="mx-auto max-w-3xl space-y-6 px-4 pb-16">
        <section className="card sp-hero px-6 py-7" data-state={state}>
          <div className="flex flex-wrap items-center gap-5">
            <span aria-hidden="true"><Pennant status={state} size={44} wave={state !== "up"} /></span>
            <div className="min-w-0 flex-1">
              <h1 className="sp-h">{headline}</h1>
              <p className="mt-1.5 text-[13.5px] text-text-3">{t("statusPage.updated", { time: updated?.toISOString().slice(11, 16) ?? "--:--" })}</p>
            </div>
            <StatusPill status={state}>{shown.length > 0 ? t("statusPage.ratioUp", { up: shown.filter((m) => publicMonitorStatus(m.status) === "up").length, total: shown.length }) : t("statusPage.serviceStatus")}</StatusPill>
          </div>
        </section>

        {active.length > 0 && (
          <Card pad={false} className="grid grid-cols-1 gap-3 px-6 py-5">
            <h2 className="text-sm font-semibold text-text-2">{t("statusPage.activeIncidents")}</h2>
            {active.map((incident) => (
              <div key={incident.id}>
                <div className="font-medium">{incident.title}</div>
                <p className="mt-1 text-[13px] text-muted-foreground"><StatusPill status="warn">{t("statusPage.investigating")}</StatusPill> - {t("statusPage.started")} {formatDate(parseDate(incident.startedAt), locale)}.</p>
              </div>
            ))}
          </Card>
        )}

        {groups.map((group) => {
          const groupMons = group.monitors ?? [];
          const d90Vals = groupMons.map((m) => m.uptime?.d90).filter((v): v is number => typeof v === "number");
          const avg90 = d90Vals.length ? d90Vals.reduce((a, b) => a + b, 0) / d90Vals.length : undefined;
          return (
          <Card pad={false} key={group.name} className="gap-0 divide-y overflow-hidden py-0">
            <div className="flex items-center justify-between gap-2 px-6 py-3">
              <h2 className="text-sm font-semibold text-text-2">{group.name}</h2>
              {avg90 !== undefined && <span className="font-mono text-xs text-text-3 tabular-nums">{pct(avg90)}</span>}
            </div>
            {groupMons.map((monitor, index) => {
              const bars = (monitor.history ?? []) as Bar[];
              return (
                <div key={monitor.id ?? `${group.name}-${index}`} className="px-6 py-4">
                  <div className="mb-2 flex items-center gap-2.5">
                    <StatusDot status={publicMonitorStatus(monitor.status)} />
                    <span className="flex-1 truncate font-medium">{monitor.name}</span>
                    {monitor.maintenance && <StatusPill status="off">{t("statusPage.maintenance")}</StatusPill>}
                    <span className="text-[13px] text-muted-foreground">{pct(monitor.uptime?.d90)} {t("statusPage.uptime")}</span>
                  </div>
                  <UptimeStrip bars={bars} height={32} label={dayLabel} />
                </div>
              );
            })}
          </Card>
          );
        })}
        {groups.length > 0 && <div className="-mt-3 flex justify-between px-1 text-xs text-muted-foreground"><span>{t("statusPage.ninetyDaysAgo")}</span><span>{t("statusPage.today")}</span></div>}

        <Card pad={false} className="grid grid-cols-1 gap-4 px-6 py-5">
          <h2 className="text-sm font-semibold text-text-2">{t("statusPage.pastIncidents")}</h2>
          {resolved.map((incident) => (
            <div key={incident.id} className="rounded-lg border border-line-2 bg-raise-2 px-3 py-2">
              <div className="flex items-center gap-2">
                <Pennant status="up" size={14} label={t("statusPage.resolved")} />
                <div className="font-medium">{incident.title}</div>
              </div>
              <p className="mt-0.5 text-[13px] text-muted-foreground">{incident.resolvedAt ? `${t("statusPage.resolved")} ${formatDate(parseDate(incident.resolvedAt), locale)}.` : t("statusPage.resolvedDot")} {t("statusPage.started")} {formatDate(parseDate(incident.startedAt), locale)}.</p>
            </div>
          ))}
          {resolved.length === 0 && <p className="text-[13px] text-muted-foreground">{t("statusPage.noIncidents90Days")}</p>}
        </Card>

        <SubscribeCard slug={slug} />

        <Card pad={false} className="grid grid-cols-1 gap-3 px-6 py-5">
          <div>
            <h2 className="text-sm font-semibold text-text-2">{t("statusPage.badges")}</h2>
            <p className="mt-0.5 text-[12.5px] text-text-3">{t("statusPage.badgesDesc")}</p>
          </div>
          <BadgeRow label="status" url={`${window.location.origin}/api/v1/public/badge/status/${page.slug}.svg`} />
          {shown.map((monitor) => monitor.id && <BadgeRow key={monitor.id} label={`${monitor.name} uptime`} url={`${window.location.origin}/api/v1/public/badge/monitor/${monitor.id}.svg`} />)}
        </Card>

        <footer className="flex items-center justify-center gap-1.5 pt-4 text-xs text-muted-foreground">
          {t("statusPage.poweredBy")}
          <a href="https://github.com/Dvorinka/crowsnest" className="inline-flex items-center gap-1 font-medium text-foreground/80 hover:text-foreground"><Mark className="size-3.5" /> crowsnest</a>
        </footer>
      </main>
    </div>
  );
}
