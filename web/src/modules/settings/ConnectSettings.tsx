import { Select } from "@/components/ui/select";
import { IconCopy, IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";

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

const READ_SCOPES = [
  "mcp:read",
  "domains:read",
  "monitors:read",
  "incidents:read",
  "calendar:read",
  "maintenance:read",
  "settings:read",
  "notifications:read",
  "status:read",
  "metrics:read",
  "events:read",
  "flags:read",
  "flags:write",
  "logs:read",
  "traces:read",
  "hosts:read",
];

const WRITE_SCOPES = ["mcp:write", "incidents:write", "notifications:write"];

type ClientKind = "claude" | "codex" | "cursor" | "opencode" | "vscode";

const CLIENTS: { id: ClientKind; label: string; install: string }[] = [
  { id: "claude", label: "Claude Code", install: "claude" },
  { id: "codex", label: "Codex", install: "codex" },
  { id: "cursor", label: "Cursor", install: "cursor" },
  { id: "opencode", label: "OpenCode", install: "opencode" },
  { id: "vscode", label: "VS Code", install: "vscode" },
];

function clientSnippet(client: ClientKind, origin: string, token: string) {
  const endpoint = `${origin}/api/v1/mcp`;
  const auth = `Bearer ${token}`;
  switch (client) {
    case "claude":
    case "cursor":
      return JSON.stringify({ mcpServers: { crowsnest: { type: "http", url: endpoint, headers: { Authorization: auth } } } }, null, 2);
    case "vscode":
      return JSON.stringify({ servers: { crowsnest: { type: "http", url: endpoint, headers: { Authorization: auth } } } }, null, 2);
    case "opencode":
      return JSON.stringify({ mcp: { crowsnest: { type: "remote", url: endpoint, headers: { Authorization: auth }, enabled: true } } }, null, 2);
    case "codex":
      return `[mcp_servers.crowsnest]\ncommand = "crowsnest"\nargs = ["mcp", "stdio", "--server", ${JSON.stringify(origin)}]\nenv = { CROWSNEST_TOKEN = ${JSON.stringify(token)} }`;
  }
}

function AgentTokenDialog({
  open,
  onOpenChange,
  onIssued,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onIssued: (token: string) => void;
}) {
  const { t } = useTranslate();
  const me = useMe();
  const create = useCreateAPIKey();
  const [name, setName] = useState("");
  const [allowWrites, setAllowWrites] = useState(false);
  const [scopeTarget, setScopeTarget] = useState<"project" | "workspace">("project");
  const scopes = allowWrites ? [...READ_SCOPES, ...WRITE_SCOPES] : READ_SCOPES;
  const token = create.data?.token;
  const projectId = me.data?.projectId;
  const projectName = me.data?.projectName || projectId || t("connect.currentProject");

  useEffect(() => {
    if (token) onIssued(token);
  }, [token, onIssued]);

  const close = (next: boolean) => {
    if (!next) create.reset();
    onOpenChange(next);
  };

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t("connect.newAgentToken")}</DialogTitle>
          <DialogDescription>{t("connect.tokenDesc")}</DialogDescription>
        </DialogHeader>
        {token ? (
          <div className="space-y-2">
            <div className="rounded-md bg-muted px-3 py-2 font-mono text-xs break-all">{token}</div>
            <p className="text-[13px] text-muted-foreground">{t("connect.tokenShownOnce")}</p>
          </div>
        ) : (
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("connect.tokenName")}
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("connect.tokenNamePlaceholder")} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("connect.projectScope")}
              <Select className={selectClass} value={scopeTarget} onChange={(e) => setScopeTarget(e.target.value === "workspace" ? "workspace" : "project")}>
                <option value="project">{t("connect.scopeProject", { name: projectName })}</option>
                <option value="workspace">{t("connect.scopeWorkspace")}</option>
              </Select>
            </label>
            <label className="flex items-start gap-2 text-[13px]">
              <Checkbox checked={allowWrites} onCheckedChange={() => setAllowWrites((value) => !value)} />
              <span>
                <span className="font-medium">{t("connect.allowWrites")}</span>
                <span className="block text-muted-foreground">{t("connect.allowWritesHint")}</span>
              </span>
            </label>
            <div className="space-y-1.5">
              <div className="text-[13px] font-medium">{t("connect.scopes")}</div>
              <div className="flex flex-wrap gap-1.5">
                {scopes.map((scope) => (
                  <span key={scope} className="tag font-mono text-[11px]">{scope}</span>
                ))}
              </div>
            </div>
          </div>
        )}
        {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={() => close(false)}>{t("common.close")}</Button>
          {!token && (
            <Button
              disabled={!name.trim() || create.isPending}
              onClick={() =>
                create.mutate({
                  name,
                  scopes,
                  projectId: scopeTarget === "workspace" ? null : (projectId || undefined),
                })
              }
            >
              {create.isPending ? t("connect.creating") : t("connect.createAgentToken")}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ConnectSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const me = useMe();
  const query = useAPIKeys();
  const projects = useProjects(me.data?.workspaceId).data ?? [];
  const revoke = useRevokeAPIKey();
  const [dialogOpen, setDialogOpen] = useState(false);
  const [issuedToken, setIssuedToken] = useState("");
  const [client, setClient] = useState<ClientKind>("claude");
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const snippet = clientSnippet(client, origin, issuedToken || "<api-key>");
  const activeClient = CLIENTS.find((item) => item.id === client) ?? { id: "claude" as const, label: "Claude Code", install: "claude" };

  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
  const agentKeys = (query.data ?? []).filter((key) => !key.revokedAt && key.scopes.some((scope) => scope === "mcp:read" || scope === "mcp:write"));
  const scopeLabel = (projectId: string | null | undefined) => {
    if (!projectId) return t("api.workspaceWide");
    return projects.find((project) => project.id === projectId)?.name ?? projectId;
  };
  const copy = (text: string, label: string) => {
    void navigator.clipboard?.writeText(text).then(
      () => app.toast(t("connect.copied", { label })),
      () => app.toast(t("connect.copyFailed"), { tone: "warn" }),
    );
  };

  return (
    <div className="grid gap-4">
      <Section
        title={t("connect.title")}
        description={t("connect.desc")}
        actions={
          <Button size="sm" variant="outline" onClick={() => setDialogOpen(true)}>
            <IconPlus /> {t("connect.newAgentToken")}
          </Button>
        }
      >
        <div className="space-y-4">
          <ol className="connect-steps">
            <li>
              <span className="connect-step">{t("connect.stepOne")}</span>
              <p>{t("connect.stepOneBody")}</p>
            </li>
            <li>
              <span className="connect-step">{t("connect.stepTwo")}</span>
              <p>{t("connect.stepTwoBody")}</p>
            </li>
            <li>
              <span className="connect-step">{t("connect.stepThree")}</span>
              <p>{t("connect.stepThreeBody")}</p>
            </li>
          </ol>
          <div className="rounded-lg border bg-background/60 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-[13px] font-medium">{t("connect.mcpEndpoint")}</span>
              <code className="min-w-0 flex-1 font-mono text-xs break-all">{origin}/api/v1/mcp</code>
              <button type="button" className="icon-btn" aria-label={t("connect.copyEndpoint")} onClick={() => copy(`${origin}/api/v1/mcp`, t("connect.endpointLabel"))}>
                <IconCopy size={15} />
              </button>
            </div>
            <p className="mt-1 text-[13px] text-muted-foreground">{t("connect.mcpEndpointHint")}</p>
          </div>
        </div>
      </Section>

      <Section title={t("connect.snippetsTitle")} description={t("connect.snippetsDesc")}>
        <div className="space-y-3">
          <div className="tabs connect-client-tabs" role="tablist" aria-label={t("connect.snippetsTitle")}>
            {CLIENTS.map((item) => (
              <button
                key={item.id}
                type="button"
                role="tab"
                aria-selected={client === item.id}
                className="tab"
                onClick={() => setClient(item.id)}
              >
                {item.label}
              </button>
            ))}
          </div>
          <div className="rounded-lg border bg-background/60">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2">
              <span className="text-[13px] font-medium">{t("connect.snippetFor", { client: activeClient.label })}</span>
              <button type="button" className="icon-btn" aria-label={t("connect.copySnippet")} onClick={() => copy(snippet, t("connect.snippetLabel"))}>
                <IconCopy size={15} />
              </button>
            </div>
            <pre className="whitespace-pre-wrap break-all p-3 font-mono text-xs text-foreground">{snippet}</pre>
          </div>
          <div className="rounded-lg border bg-background/60 p-3">
            <p className="text-[13px] font-medium">{t("connect.installTitle")}</p>
            <p className="text-[13px] text-muted-foreground">{t("connect.installDesc", { client: activeClient.install })}</p>
            <div className="mt-2 flex flex-wrap items-center gap-2 rounded-md bg-muted px-3 py-2">
              <code className="min-w-0 flex-1 break-all font-mono text-xs">crowsnest mcp install {activeClient.install}</code>
              <button type="button" className="icon-btn" aria-label={t("connect.copyInstall")} onClick={() => copy(`crowsnest mcp install ${activeClient.install}`, t("connect.installLabel"))}>
                <IconCopy size={15} />
              </button>
            </div>
            {!issuedToken && <p className="mt-2 text-[13px] text-muted-foreground">{t("connect.snippetTokenHint")}</p>}
          </div>
        </div>
      </Section>

      <Section title={t("connect.agentsTitle")} description={t("connect.agentsDesc")}>
        <div className="divide-y rounded-lg border bg-background/60">
          {agentKeys.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">{t("connect.noAgents")}</p>
          ) : (
            agentKeys.map((key) => (
              <div key={key.id} className="grid gap-2 px-4 py-3 text-[13px] sm:grid-cols-[minmax(0,1fr)_minmax(0,12rem)_auto_auto] sm:items-center sm:gap-x-4">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2 font-medium">
                    <span className="break-words">{key.name}</span>
                    <span className="tag">{scopeLabel(key.projectId)}</span>
                  </div>
                  <div className="font-mono text-xs break-all text-muted-foreground">{key.prefix}...</div>
                </div>
                <span className="min-w-0 break-words text-xs text-muted-foreground sm:truncate" title={key.scopes.join(", ")}>{key.scopes.join(", ")}</span>
                <span className="whitespace-nowrap text-xs text-muted-foreground sm:text-right">
                  {key.lastUsedAt ? t("connect.lastConnected", { time: formatDate(parseDate(key.lastUsedAt)) }) : t("connect.neverConnected")}
                </span>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t("connect.revokeLabel", { name: key.name })}
                  className="justify-self-start text-destructive sm:justify-self-end"
                  disabled={revoke.isPending}
                  onClick={async () => {
                    if (await app.confirm({ title: t("settings.revokeKey", { name: key.name }), body: t("settings.revokeConfirm"), action: t("api.revoke"), danger: true })) revoke.mutate(key.id);
                  }}
                >
                  <IconTrash />
                </Button>
              </div>
            ))
          )}
        </div>
      </Section>

      <AgentTokenDialog open={dialogOpen} onOpenChange={setDialogOpen} onIssued={setIssuedToken} />
    </div>
  );
}
