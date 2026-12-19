import {
  IconArrowLeft,
  IconCertificate,
  IconCheck,
  IconCopy,
  IconDownload,
  IconExternalLink,
  IconGitCompare,
  IconHeartbeat,
  IconListDetails,
  IconRefresh,
  IconServer2,
  IconShieldCheck,
  IconShieldLock,
  IconSitemap,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";

import {
  Favicon,
  GLOW,
  HealthBadge,
  healthTone,
  KeyValue,
  monitorTone,
  Section,
  StatusDot,
  ToneText,
  UptimeStrip,
  type Tone,
} from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { changes, daysUntil, domains, healthOf, monitors, type Domain } from "@/fixtures";
import { formatDate, pct, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";
import { NotFound } from "@/pages/not-found";

const SECTIONS = [
  { id: "registration", label: "Registration", icon: IconListDetails },
  { id: "dns", label: "DNS", icon: IconSitemap },
  { id: "certificates", label: "Certificates", icon: IconCertificate },
  { id: "hosting", label: "Hosting", icon: IconServer2 },
  { id: "headers", label: "Headers", icon: IconShieldCheck },
  { id: "monitors", label: "Monitors", icon: IconHeartbeat },
  { id: "changes", label: "Changes", icon: IconGitCompare },
] as const;

const expiryTone = (d: Date): Tone => {
  const n = daysUntil(d);
  return n < 0 || n <= 14 ? "red" : n <= 45 ? "orange" : "green";
};

function CopyButton({ value }: { value: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button
      variant="ghost"
      size="icon-xs"
      className="text-muted-foreground"
      aria-label={`Copy ${value}`}
      onClick={() => {
        void navigator.clipboard?.writeText(value);
        setDone(true);
        setTimeout(() => setDone(false), 1200);
      }}
    >
      {done ? <IconCheck /> : <IconCopy />}
    </Button>
  );
}

function SectionNav({ domain }: { domain: string }) {
  const [active, setActive] = useState<string>(SECTIONS[0].id);
  useEffect(() => {
    const io = new IntersectionObserver(
      (entries) => {
        const hit = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0];
        if (hit) setActive(hit.target.id);
      },
      { rootMargin: "-140px 0px -60% 0px" },
    );
    SECTIONS.forEach((s) => {
      const el = document.getElementById(s.id);
      if (el) io.observe(el);
    });
    return () => io.disconnect();
  }, [domain]);
  return (
    <nav aria-label="Section navigation" className="sticky top-16 z-30 -mx-4 mb-6 border-b bg-background/80 px-4 backdrop-blur md:-mx-6 md:px-6 max-lg:top-[105px]">
      <div className="flex h-12 items-center gap-1 overflow-x-auto">
        {SECTIONS.map(({ id, label, icon: Icon }) => (
          <a
            key={id}
            href={`#${id}`}
            aria-current={active === id ? "true" : undefined}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[13px] text-muted-foreground transition-colors hover:text-foreground aria-[current]:bg-muted aria-[current]:font-medium aria-[current]:text-foreground"
          >
            <Icon className="size-4" aria-hidden />
            {label}
          </a>
        ))}
      </div>
    </nav>
  );
}

function Verification({ d }: { d: Domain }) {
  const methods = [
    { label: "DNS TXT record", hint: `Add to ${d.name}`, value: "crowsnest-verify=7f3a9c2e41" },
    { label: "HTML file", hint: `Serve at https://${d.name}/.well-known/crowsnest.txt`, value: "7f3a9c2e41" },
    { label: "Meta tag", hint: "Add inside <head> on the home page", value: '<meta name="crowsnest-verify" content="7f3a9c2e41">' },
  ];
  return (
    <Section title="Verify ownership" description="Lookups run already. Alerts and change history start once you prove you control the domain." icon={IconShieldLock} tone="slate" className="mb-6">
      <div className="grid gap-2 md:grid-cols-3">
        {methods.map((m) => (
          <div key={m.label} className="rounded-lg border bg-background/60 p-4">
            <div className="font-medium">{m.label}</div>
            <div className="mt-1 text-xs text-muted-foreground">{m.hint}</div>
            <div className="mt-3 flex items-center gap-1 rounded-md bg-muted px-2.5 py-1.5 font-mono text-xs">
              <span className="min-w-0 flex-1 truncate">{m.value}</span>
              <CopyButton value={m.value} />
            </div>
          </div>
        ))}
      </div>
      <Button className="mt-4">
        <IconRefresh /> Check now
      </Button>
    </Section>
  );
}

function DnsGroup({ type, records }: { type: string; records: Domain["records"] }) {
  return (
    <div>
      <div className="mb-2 flex items-center gap-2 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">
        {type} <span className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">{records.length}</span>
      </div>
      <div className="divide-y rounded-lg border bg-background/60">
        {records.map((r, i) => (
          <div key={i} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
            {r.priority != null && <Badge variant="outline">{r.priority}</Badge>}
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono">{r.value}</div>
              {r.name.includes(".") && r.name.split(".").length > 2 && <div className="truncate font-mono text-xs text-muted-foreground">{r.name}</div>}
            </div>
            <Badge variant="secondary" className="font-mono text-[11px]" title="Time to live">
              {r.ttl >= 3600 ? `${r.ttl / 3600} h` : `${r.ttl / 60} min`}
            </Badge>
            <CopyButton value={r.value} />
          </div>
        ))}
      </div>
    </div>
  );
}

function CertRow({ name, issuer, from, to, leaf }: { name: string; issuer: string; from: Date; to: Date; leaf?: boolean }) {
  const total = to.getTime() - from.getTime();
  const used = Math.min(1, Math.max(0, (Date.now() - from.getTime()) / total));
  const tone = expiryTone(to);
  const nowUsed = Math.min(1, Math.max(0, 1 - daysUntil(to) / (total / 86_400_000)));
  return (
    <div className="rounded-lg border bg-background/60 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-[13px] font-medium">{name}</span>
        {leaf && <Badge variant="outline">Leaf</Badge>}
        <span className="ml-auto text-xs text-muted-foreground">Issued by {issuer}</span>
      </div>
      <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-muted" role="meter" aria-valuenow={Math.round(nowUsed * 100)} aria-valuemin={0} aria-valuemax={100} aria-label="Lifetime used">
        <div className={cn("h-full rounded-full", tone === "red" ? "bg-red-500" : tone === "orange" ? "bg-amber-500" : "bg-green-500")} style={{ width: `${(leaf ? nowUsed : used) * 100}%` }} />
      </div>
      <div className="mt-2 flex justify-between text-xs text-muted-foreground">
        <span>{formatDate(from)}</span>
        <ToneText tone={leaf ? tone : "slate"}>
          {formatDate(to)} {leaf && `(${relativeDays(to)})`}
        </ToneText>
      </div>
    </div>
  );
}

const HEADERS = [
  { name: "Strict-Transport-Security", value: "max-age=63072000; includeSubDomains; preload" },
  { name: "Content-Security-Policy", value: "default-src 'self'; img-src 'self' data:" },
  { name: "X-Content-Type-Options", value: "nosniff" },
  { name: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
  { name: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=()" },
  { name: "X-Frame-Options", value: "DENY" },
];

export function DomainReport() {
  const { name } = useParams();
  const d = domains.find((x) => x.name === name);
  if (!d) return <NotFound />;
  const h = healthOf(d);
  const linked = monitors.filter((m) => m.domain === d.name);
  const domainChanges = changes.filter((c) => c.domain === d.name);
  const missing = d.headersGrade === "A+" ? 0 : d.headersGrade === "A" ? 1 : d.headersGrade === "B" ? 2 : d.headersGrade === "C" ? 3 : 4;
  const groups = Object.entries(Object.groupBy(d.records, (r) => r.type)) as [string, Domain["records"]][];

  return (
    <>
      <Link to="/domains" className="mb-4 inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
        <IconArrowLeft className="size-4" aria-hidden /> Domains
      </Link>
      <Card className="relative mb-4 gap-0 overflow-hidden px-5 py-5 md:px-6">
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-28 h-64", GLOW[healthTone[h]])} />
        <div className="relative flex flex-wrap items-center gap-4">
          <Favicon domain={d.name} className="size-12 rounded-lg text-lg" />
          <div className="min-w-0 flex-1">
            <h1 className="truncate font-mono text-2xl font-semibold tracking-tight">{d.name}</h1>
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
              <HealthBadge health={h} />
              {d.tags.map((t) => (
                <Badge key={t} variant="secondary">
                  {t}
                </Badge>
              ))}
              <span className="text-xs text-muted-foreground">Checked 6 min ago</span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" render={<a href={`https://${d.name}`} target="_blank" rel="noreferrer" />} nativeButton={false}>
              <IconExternalLink /> Visit
            </Button>
            <Button variant="outline" size="sm">
              <IconDownload /> Export
            </Button>
            <Button size="sm">
              <IconRefresh /> Recheck
            </Button>
          </div>
        </div>
      </Card>

      <SectionNav domain={d.name} />

      {!d.verified && <Verification d={d} />}

      <div className="space-y-6">
        <Section id="registration" title="Registration" description="RDAP via the IANA bootstrap, WHOIS fallback" icon={IconListDetails} tone={expiryTone(d.expiresAt)} actions={<Button variant="ghost" size="sm">Raw RDAP</Button>}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <KeyValue label="Registrar" value={d.registrar} />
            <KeyValue label="Registered" value={formatDate(d.registeredAt)} />
            <KeyValue label="Expires" value={formatDate(d.expiresAt)} trailing={<ToneText tone={expiryTone(d.expiresAt)} className="text-xs font-medium">{relativeDays(d.expiresAt)}</ToneText>} />
            <KeyValue label="Updated" value={formatDate(d.updatedAt)} />
            <KeyValue label="Auto-renew" value={d.autoRenew ? "On" : "Off"} trailing={!d.autoRenew && <ToneText tone="orange" className="text-xs">Renew manually</ToneText>} />
            <KeyValue label="DNSSEC" value={d.dnssec ? "Signed" : "Unsigned"} trailing={d.dnssec ? <IconShieldCheck className="size-4 text-success-foreground" aria-hidden /> : null} />
            <KeyValue label="Status" value={d.status.join(", ")} mono />
            <KeyValue label="Nameservers" value={d.nameservers.join(", ")} mono />
          </div>
        </Section>

        <Section id="dns" title="DNS records" description="Authoritative answers, resolved from the domain's own nameservers" icon={IconSitemap}>
          <div className="grid gap-5 lg:grid-cols-2">
            {groups.map(([type, recs]) => (
              <DnsGroup key={type} type={type} records={recs} />
            ))}
          </div>
        </Section>

        <Section id="certificates" title="Certificates" description="Chain served on port 443" icon={IconCertificate} tone={expiryTone(d.certExpiresAt)}>
          <div className="space-y-2">
            <CertRow name={d.name} issuer={d.ca === "Let's Encrypt" ? "R11" : "WR1"} from={d.certIssuedAt} to={d.certExpiresAt} leaf />
            <CertRow name={d.ca === "Let's Encrypt" ? "R11" : "WR1"} issuer={d.ca === "Let's Encrypt" ? "ISRG Root X1" : "GTS Root R1"} from={new Date("2024-03-13")} to={new Date("2027-03-12")} />
          </div>
          <div className="mt-3 flex flex-wrap gap-1.5">
            {[d.name, `www.${d.name}`].map((s) => (
              <Badge key={s} variant="outline" className="font-mono">
                {s}
              </Badge>
            ))}
          </div>
        </Section>

        <Section id="hosting" title="Hosting and email" description="Detected from DNS, IP ownership and the local GeoIP database" icon={IconServer2}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            <KeyValue label="IP address" value={d.ips[0]} mono trailing={<CopyButton value={d.ips[0]!} />} />
            <KeyValue label="Network" value={d.asn} />
            <KeyValue label="Location" value={d.location} />
            <KeyValue label="Hosting" value={d.hosting} />
            <KeyValue label="DNS provider" value={d.dns} />
            <KeyValue label="Email" value={d.email} />
          </div>
        </Section>

        <Section id="headers" title="HTTP headers" description="GET https:// with redirects followed" icon={IconShieldCheck} tone={missing === 0 ? "green" : missing <= 2 ? "orange" : "red"}>
          <div className="grid gap-4 md:grid-cols-[10rem_1fr]">
            <div className="flex flex-col items-center justify-center rounded-lg border bg-background/60 p-5">
              <div className="text-5xl font-semibold tracking-tight">{d.headersGrade}</div>
              <div className="mt-1 text-xs text-muted-foreground">Security grade</div>
            </div>
            <div className="divide-y rounded-lg border bg-background/60">
              {HEADERS.map((hd, i) => {
                const present = i < HEADERS.length - missing;
                return (
                  <div key={hd.name} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
                    {present ? <IconCheck className="size-4 shrink-0 text-success-foreground" aria-label="Present" /> : <IconX className="size-4 shrink-0 text-danger-foreground" aria-label="Missing" />}
                    <span className="w-52 shrink-0 font-mono">{hd.name}</span>
                    <span className={cn("min-w-0 truncate font-mono text-xs", present ? "text-muted-foreground" : "text-danger-foreground")}>{present ? hd.value : "Missing"}</span>
                  </div>
                );
              })}
            </div>
          </div>
        </Section>

        <Section id="monitors" title="Monitors" description="Uptime checks attached to this domain" icon={IconHeartbeat} tone={linked.some((m) => m.status === "down") ? "red" : linked.length ? "green" : "slate"} actions={<Button variant="outline" size="sm">Add monitor</Button>}>
          {linked.length === 0 ? (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No monitors yet. Add an HTTPS check to see uptime next to the domain data.</p>
          ) : (
            <div className="space-y-2">
              {linked.map((m) => (
                <Link key={m.id} to={`/monitors/${m.id}`} className="block rounded-lg border bg-background/60 px-4 py-3 transition-colors hover:bg-muted/40">
                  <div className="mb-2 flex items-center gap-2">
                    <StatusDot status={m.status} />
                    <span className="font-medium">{m.name}</span>
                    <span className="truncate font-mono text-xs text-muted-foreground">{m.target}</span>
                    <ToneText tone={monitorTone[m.status]} className="ml-auto text-[13px]">
                      {pct(m.uptime.d30)} <span className="text-muted-foreground">30 d</span>
                    </ToneText>
                  </div>
                  <UptimeStrip bars={m.history.slice(-45)} height="h-6" label={(i) => `${45 - i} days ago`} />
                </Link>
              ))}
            </div>
          )}
        </Section>

        <Section id="changes" title="Change history" description="Recorded after two matching observations" icon={IconGitCompare}>
          <ol className="relative space-y-4 border-l pl-4">
            {domainChanges.map((c, i) => (
              <li key={i} className="relative">
                <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/50" />
                <div className="text-[13px]">
                  <Badge variant="secondary" className="mr-2">
                    {c.section}
                  </Badge>
                  {c.text}
                </div>
                <div className="mt-0.5 text-xs text-muted-foreground">{c.at}</div>
              </li>
            ))}
            <li className="relative">
              <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/30" />
              <div className="text-[13px]">Domain added to crowsnest, first snapshot of all sections</div>
              <div className="mt-0.5 text-xs text-muted-foreground">Nov 2, 2026</div>
            </li>
          </ol>
        </Section>
      </div>
    </>
  );
}
