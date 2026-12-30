import { IconBell, IconCheck, IconPlus } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import { useChannels, useDashboards, useMetricAlertRules, useSetupCover } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Checkbox } from "@/components/ui/checkbox";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";

type Props = { missing: string[]; hosts: number };

function label(t: (key: string, vars?: Record<string, string | number>) => string, key: string, fallback: string, vars?: Record<string, string | number>) {
  const v = t(key, vars);
  return v === key ? fallback.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(vars?.[k] ?? "")) : v;
}

/** The usual cover in one idempotent press: every uncovered site checked each
 *  minute, the four default host alert rules, a down notification rule when a
 *  channel exists, and ready boards for the data that exists. The server
 *  reports what is still missing (channel, permission or outgoing mail). */
export function SetupCover({ missing, hosts }: Props) {
  const { t } = useTranslate();
  const { toast, confirm } = useApp();
  const hostsEnabled = useModuleEnabled("hosts");
  const metricsEnabled = useModuleEnabled("metrics");
  const uptimeEnabled = useModuleEnabled("uptime");
  const cover = useSetupCover();
  const rules = useMetricAlertRules(hostsEnabled && metricsEnabled && hosts > 0);
  const channels = useChannels();
  const boards = useDashboards(metricsEnabled);
  const [steps, setSteps] = useState({ watchSites: true, hostRules: true, notifications: true, boards: true });
  const [leftMissing, setLeftMissing] = useState<string[]>([]);

  const hostRulesExist = (rules.data ?? []).some((rule) => String((rule.labels as Record<string, unknown> | undefined)?.kind ?? "").startsWith("host_"));
  const needWatch = missing.length > 0;
  const needRules = hostsEnabled && metricsEnabled && hosts > 0 && rules.isSuccess && !hostRulesExist;
  const needBoards = metricsEnabled && boards.isSuccess && (boards.data ?? []).length === 0 && (hosts > 0 || uptimeEnabled);
  const hasChannel = channels.isSuccess && (channels.data ?? []).length > 0;
  const needChannel = channels.isSuccess && !hasChannel;
  if (!needWatch && !needRules && !needBoards && !needChannel && leftMissing.length === 0) return null;

  const actionable = (steps.watchSites && needWatch) || (steps.hostRules && needRules) || steps.notifications || (steps.boards && needBoards);
  const run = async () => {
    if (steps.notifications && !hasChannel) {
      const ok = await confirm({ // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
        title: label(t, "daily.coverChannelTitle", "No notification channel yet"),
        body: label(t, "daily.coverChannelBody", "Crowsnest can add the checks, alert rules and boards now, but nobody will be told until a channel exists. Continue without a channel?"),
        action: label(t, "daily.coverContinue", "Continue"),
      });
      if (!ok) return;
    }
    try {
      const res = await cover.mutateAsync({
        watchSites: steps.watchSites && needWatch,
        hostRules: steps.hostRules && needRules,
        notifications: steps.notifications,
        boards: steps.boards && needBoards,
      });
      setLeftMissing(res.missing ?? []);
      const created = res.created.checks + res.created.hostAlertRules + res.created.notificationRules + res.created.boards;
      toast(
        created > 0
          ? label(t, "daily.setupDoneFull", "Checks: {{checks}}, alert rules: {{rules}}, notification rules: {{notificationRules}}, boards: {{boards}}.", {
              checks: res.created.checks, rules: res.created.hostAlertRules, notificationRules: res.created.notificationRules, boards: res.created.boards,
            })
          : label(t, "daily.setupAlready", "Everything was already covered; nothing new was created."),
        { tone: "up" },
      );
    } catch (err) {
      toast(err instanceof Error ? err.message : label(t, "daily.setupFailed", "Could not finish setup."), { tone: "down" });
    }
  };

  return (
    <Card className="daily-setup">
      <div className="setup-cover">
        <div className="setup-copy">
          <h2>{label(t, "daily.setupTitle", "Set up the usual cover")}</h2>
          <p>{label(t, "daily.setupBody", "Crowsnest can set up checks and alerts from what it already knows. You can change each part later.")}</p>
          <ul>
            {needWatch && (
              <li>
                <Checkbox checked={steps.watchSites} onCheckedChange={(c) => setSteps((s) => ({ ...s, watchSites: Boolean(c) }))} aria-label={label(t, "daily.setupWatch", "Check {{count}} sites every minute", { count: missing.length })} />
                <IconCheck size={14} />{label(t, "daily.setupWatch", "Check {{count}} sites every minute", { count: missing.length })}
              </li>
            )}
            {needRules && (
              <li>
                <Checkbox checked={steps.hostRules} onCheckedChange={(c) => setSteps((s) => ({ ...s, hostRules: Boolean(c) }))} aria-label={label(t, "daily.setupRules", "Install default host alerts for CPU, memory, disk and a silent host")} />
                <IconCheck size={14} />{label(t, "daily.setupRules", "Install default host alerts for CPU, memory, disk and a silent host")}
              </li>
            )}
            {needBoards && (
              <li>
                <Checkbox checked={steps.boards} onCheckedChange={(c) => setSteps((s) => ({ ...s, boards: Boolean(c) }))} aria-label={label(t, "daily.setupBoards", "Create ready boards for the data that exists")} />
                <IconCheck size={14} />{label(t, "daily.setupBoards", "Create ready boards for the data that exists")}
              </li>
            )}
            {(hasChannel && steps.notifications) || needChannel || leftMissing.includes("notification_channel") ? (
              <li>
                {hasChannel && (
                  <Checkbox checked={steps.notifications} onCheckedChange={(c) => setSteps((s) => ({ ...s, notifications: Boolean(c) }))} aria-label={label(t, "daily.setupNotify", "Tell me when a site is down through an existing channel")} />
                )}
                <IconBell size={14} />
                {hasChannel
                  ? label(t, "daily.setupNotify", "Tell me when a site is down through an existing channel")
                  : <Link to="/alerts?view=channels">{label(t, "daily.setupChannel", "Add a notification channel so someone is told")}</Link>}
              </li>
            ) : null}
          </ul>
          {leftMissing.includes("smtp") && (
            <p className="callout warn" role="status">
              {label(t, "daily.coverSmtp", "Outgoing mail is not configured (SMTP_URL), so e-mail tests cannot be delivered yet.")}{" "}
              <Link to="/alerts?view=channels">{label(t, "daily.messages", "Notification channels")}</Link>
            </p>
          )}
          {leftMissing.includes("notification_rule_permission") && (
            <p className="callout warn" role="status">
              {label(t, "daily.coverPermission", "A channel exists, but only a workspace owner or admin can add the notification rule.")}
            </p>
          )}
        </div>
        {actionable && (
          <button type="button" className="btn pri" disabled={cover.isPending} onClick={() => void run()}>
            <IconPlus size={15} />{cover.isPending ? t("common.loading") : label(t, "daily.setupRun", "Set up all")}
          </button>
        )}
      </div>
    </Card>
  );
}
