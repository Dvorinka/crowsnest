import { Select } from "@/components/ui/select";
import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { useAPIKeys, useCreateAPIKey, useMe, useProjects, useRevokeAPIKey } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatDate, parseDate } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";
import { selectClass } from "./shared";

const SCOPE_CHOICES = ["domains:read", "domains:write", "monitors:read", "monitors:write", "incidents:read", "incidents:write", "calendar:read", "maintenance:read", "maintenance:write", "settings:read", "settings:write", "notifications:read", "notifications:write", "keys:read", "keys:write", "status:read", "status:write", "mcp:read", "mcp:write", "metrics:read", "metrics:write", "events:read", "events:write", "probes:write", "flags:read", "flags:write"];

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
              <Select className={selectClass} value={scopeTarget} onChange={(e) => setScopeTarget(e.target.value === "workspace" ? "workspace" : "project")}>
                <option value="project">{t("api.scopeCurrent", { name: projectName })}</option>
                <option value="workspace">{t("api.scopeWorkspace")}</option>
              </Select>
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

export function APISettings() {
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
