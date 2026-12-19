import { IconBell, IconCalendarDue, IconKey, IconPlus, IconSettings, IconTrash, IconUsers } from "@tabler/icons-react";
import { useState } from "react";

import { PageHeader, Section } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { channels } from "@/fixtures";

const members = [
  { name: "Tomas Dvorak", email: "info@tdvorak.dev", role: "Owner", you: true },
  { name: "Jana Novakova", email: "jana@elxtech.cz", role: "Admin" },
  { name: "Support desk", email: "support@elxtech.cz", role: "Viewer" },
];
const tokens = [
  { name: "Terraform", prefix: "cn_live_7f3a", scope: "Read and write", used: "2 h ago" },
  { name: "Grafana", prefix: "cn_live_b21c", scope: "Read only", used: "1 min ago" },
];
const THRESHOLDS = [90, 60, 30, 14, 7, 3, 1];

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

function Chips({ values, selected, onToggle, fmt }: { values: number[]; selected: Set<number>; onToggle: (v: number) => void; fmt: (v: number) => string }) {
  return (
    <div className="flex flex-wrap gap-1.5">
      {values.map((v) => (
        <button
          key={v}
          type="button"
          aria-pressed={selected.has(v)}
          onClick={() => onToggle(v)}
          className="inline-flex h-8 cursor-pointer items-center rounded-full border px-3 text-[13px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground"
        >
          {fmt(v)}
        </button>
      ))}
    </div>
  );
}

function useSet<T>(init: T[]) {
  const [s, set] = useState(new Set(init));
  const toggle = (v: T) =>
    set((p) => {
      const n = new Set(p);
      if (n.has(v)) n.delete(v);
      else n.add(v);
      return n;
    });
  return [s, toggle] as const;
}

export function SettingsPage() {
  const [domainDays, toggleDomain] = useSet([60, 30, 14, 7, 1]);
  const [certDays, toggleCert] = useSet([14, 7, 3, 1]);

  return (
    <>
      <PageHeader title="Settings" description="One organisation, shared by everyone on this server." />
      <Tabs defaultValue="general">
        <TabsList variant="line" className="mb-4">
          <TabsTrigger value="general">General</TabsTrigger>
          <TabsTrigger value="alerts">Expiry alerts</TabsTrigger>
          <TabsTrigger value="channels">Notifications</TabsTrigger>
          <TabsTrigger value="team">Team</TabsTrigger>
          <TabsTrigger value="api">API</TabsTrigger>
        </TabsList>

        <TabsContent value="general">
          <Section title="General" icon={IconSettings}>
            <div className="divide-y">
              <Field label="Organisation name">
                <Input defaultValue="TDvorak" className="max-w-sm" />
              </Field>
              <Field label="Public URL" hint="Used in alert links and the ICS feed.">
                <Input defaultValue="https://crowsnest.tdvorak.dev" className="max-w-sm font-mono" />
              </Field>
              <Field label="Domain recheck" hint="Registration, DNS, certificates, hosting and headers.">
                <div className="text-[13px]">Every 6 hours, plus on demand</div>
              </Field>
              <Field label="Data retention" hint="Raw check results. Daily rollups are kept forever.">
                <div className="text-[13px]">90 days</div>
              </Field>
            </div>
            <div className="mt-5 flex justify-end">
              <Button size="sm">Save changes</Button>
            </div>
          </Section>
        </TabsContent>

        <TabsContent value="alerts">
          <Section title="Expiry alerts" description="Sent once per threshold, to every notification channel that wants expiry events." icon={IconCalendarDue}>
            <div className="divide-y">
              <Field label="Domain registration" hint="Days before the registry expiry date.">
                <Chips values={THRESHOLDS} selected={domainDays} onToggle={toggleDomain} fmt={(v) => `${v} d`} />
              </Field>
              <Field label="TLS certificates" hint="Days before notAfter on the served leaf.">
                <Chips values={THRESHOLDS} selected={certDays} onToggle={toggleCert} fmt={(v) => `${v} d`} />
              </Field>
              <Field label="Change alerts" hint="Recorded after two matching observations, so flapping DNS stays quiet.">
                <div className="grid gap-2.5 text-[13px]">
                  {["Nameserver changes", "A / AAAA records", "MX records", "Registrar or status changes", "Certificate issuer changes", "Security header grade drops"].map((l, i) => (
                    <label key={l} className="flex items-center gap-2">
                      <Checkbox defaultChecked={i !== 1} /> {l}
                    </label>
                  ))}
                </div>
              </Field>
            </div>
          </Section>
        </TabsContent>

        <TabsContent value="channels">
          <Section
            title="Notification channels"
            icon={IconBell}
            actions={
              <Button size="sm" variant="outline">
                <IconPlus /> Add channel
              </Button>
            }
          >
            <div className="divide-y rounded-lg border bg-background/60">
              {channels.map((c) => (
                <div key={c.name} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2 font-medium">
                      {c.name}
                      {c.soon && (
                        <Badge variant="outline" className="text-muted-foreground">
                          v0.3
                        </Badge>
                      )}
                    </div>
                    <div className="truncate font-mono text-xs text-muted-foreground">{c.target}</div>
                  </div>
                  <span className="text-muted-foreground">{c.kind}</span>
                  <span className="w-24 text-right">{c.events}</span>
                  <Button size="sm" variant="ghost">
                    Send test
                  </Button>
                </div>
              ))}
            </div>
          </Section>
        </TabsContent>

        <TabsContent value="team">
          <Section
            title="Team"
            description="Owners manage the server, admins manage domains and monitors, viewers read."
            icon={IconUsers}
            actions={
              <Button size="sm" variant="outline">
                <IconPlus /> Invite
              </Button>
            }
          >
            <div className="divide-y rounded-lg border bg-background/60">
              {members.map((u) => (
                <div key={u.email} className="flex items-center gap-3 px-4 py-3 text-[13px]">
                  <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-semibold">
                    {u.name
                      .split(" ")
                      .map((p) => p[0])
                      .join("")}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="font-medium">
                      {u.name} {u.you && <span className="font-normal text-muted-foreground">(you)</span>}
                    </div>
                    <div className="truncate text-xs text-muted-foreground">{u.email}</div>
                  </div>
                  <Badge variant="secondary">{u.role}</Badge>
                </div>
              ))}
            </div>
          </Section>
        </TabsContent>

        <TabsContent value="api">
          <Section
            title="API tokens"
            description="Bearer tokens for the REST API. Shown once when created."
            icon={IconKey}
            actions={
              <Button size="sm" variant="outline">
                <IconPlus /> New token
              </Button>
            }
          >
            <div className="divide-y rounded-lg border bg-background/60">
              {tokens.map((t) => (
                <div key={t.prefix} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-[13px]">
                  <div className="min-w-0 flex-1">
                    <div className="font-medium">{t.name}</div>
                    <div className="font-mono text-xs text-muted-foreground">{t.prefix}...</div>
                  </div>
                  <span className="text-muted-foreground">{t.scope}</span>
                  <span className="w-24 text-right text-muted-foreground">used {t.used}</span>
                  <Button size="icon-sm" variant="ghost" aria-label={`Revoke ${t.name}`} className="text-destructive">
                    <IconTrash />
                  </Button>
                </div>
              ))}
            </div>
          </Section>
        </TabsContent>
      </Tabs>
    </>
  );
}
