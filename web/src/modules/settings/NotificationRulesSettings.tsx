import { Select } from "@/components/ui/select";
import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import { useChannels, useCreateNotificationRule, useDeleteNotificationRule, useDomains, useMonitors, useNotificationRules, useUpdateNotificationRule, type NotificationRule } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { selectClass } from "./shared";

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
              <Select className={selectClass} value={event} onChange={(e) => setEvent(e.target.value as NotificationRule["event"])}>
                <option value="down">{t("settings.eventDown")}</option>
                <option value="expiry">{t("settings.eventExpiry")}</option>
                <option value="change">{t("settings.eventChange")}</option>
              </Select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleMatch")}
              <Select className={selectClass} value={matchType} onChange={(e) => { setMatchType(e.target.value as NotificationRule["matchType"]); setMatchValue(""); }}>
                <option value="all">{t("settings.ruleAllEvents")}</option>
                <option value="tag">{t("settings.ruleTag")}</option>
                <option value="domain">{t("settings.ruleDomain")}</option>
                <option value="monitor">{t("settings.ruleMonitor")}</option>
              </Select>
            </label>
          </div>
          {matchType === "tag" && <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleTag")}<Input value={matchValue} onChange={(e) => setMatchValue(e.target.value)} placeholder="product" className="font-mono" /></label>}
          {matchType === "domain" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleDomain")}
              <Select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">{t("settings.ruleUnknownDomain")}</option>
                {domains.map((item) => <option key={item.domain.id} value={item.domain.id}>{item.domain.name}</option>)}
              </Select>
            </label>
          )}
          {matchType === "monitor" && (
            <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.ruleMonitor")}
              <Select className={selectClass} value={matchValue} onChange={(e) => setMatchValue(e.target.value)}>
                <option value="">{t("settings.ruleUnknownMonitor")}</option>
                {monitors.map((monitor) => <option key={monitor.id} value={monitor.id}>{monitor.name}</option>)}
              </Select>
            </label>
          )}
          {matchType === "all" && <p className="rounded-md bg-muted px-3 py-2 text-[13px] text-muted-foreground">{t("settings.ruleMatchesEvery", { event })}</p>}
          <div className="flex flex-wrap items-end justify-between gap-3">
            <label className="grid min-w-52 flex-1 gap-1.5 text-[13px] font-medium">{t("settings.ruleDeliverTo")}
              <Select className={selectClass} value={selectedChannel} onChange={(e) => setChannelId(e.target.value)}>
                {channels.map((channel) => <option key={channel.id} value={channel.id}>{channel.name}</option>)}
              </Select>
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
