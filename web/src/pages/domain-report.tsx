import {
  IconArrowLeft,
  IconCertificate,
  IconCamera,
  IconCheck,
  IconCopy,
  IconDownload,
  IconExternalLink,
  IconGitCompare,
  IconHeartbeat,
  IconListDetails,
  IconNetwork,
  IconRefresh,
  IconSearch,
  IconServer2,
  IconShieldCheck,
  IconShieldLock,
  IconSitemap,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";

import { useMe, useCaptureScreenshot, useDeleteScreenshot, useScreenshots, useDomain, useDiscoverSubdomains, usePatchDomain, useRefreshDomain, useVerifyDomain, type DomainReport as DomainReportData } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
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
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { daysUntil, formatDate, parseDate, pct, relativeDays } from "@/lib/format";
import type { Bar } from "@/lib/types";
import { cn } from "@/lib/utils";
import { NotFound } from "@/pages/not-found";

const SECTIONS = [
  { id: "registration", label: "Registration", icon: IconListDetails },
  { id: "dns", label: "DNS", icon: IconSitemap },
  { id: "subdomains", label: "Subdomains", icon: IconNetwork },
  { id: "certificates", label: "Certificates", icon: IconCertificate },
  { id: "hosting", label: "Hosting", icon: IconServer2 },
  { id: "headers", label: "Headers", icon: IconShieldCheck },
  { id: "seo", label: "SEO", icon: IconSearch },
  { id: "screenshots", label: "Screenshots", icon: IconCamera },
  { id: "monitors", label: "Monitors", icon: IconHeartbeat },
  { id: "changes", label: "Changes", icon: IconGitCompare },
] as const;

type Obj = Record<string, unknown>;
const obj = (value: unknown): Obj => (value && typeof value === "object" && !Array.isArray(value) ? (value as Obj) : {});
const str = (value: unknown) => (typeof value === "string" && value ? value : null);
const num = (value: unknown) => (typeof value === "number" ? value : null);
const bool = (value: unknown) => (typeof value === "boolean" ? value : null);
const arr = (value: unknown) => (Array.isArray(value) ? value : []);
const strArr = (value: unknown) => arr(value).filter((item): item is string => typeof item === "string");
const dateValue = (value: unknown) => parseDate(str(value));
const formatTTL = (ttl: number) => {
  if (ttl < 60) return `${ttl} s`;
  if (ttl < 3600) return `${Math.round(ttl / 60)} min`;
  if (ttl < 86400) return `${Math.round(ttl / 360)} h`;
  const days = ttl / 86400;
  return `${days >= 10 ? Math.round(days) : Math.round(days * 10) / 10} d`;
};
const historyBars = (bars: Bar[] | undefined, len: number) => {
  const out = Array.from({ length: len }, () => "none" as Bar);
  return bars?.length ? out.map((_, i) => bars[i - (len - bars.length)] ?? "none") : out;
};

const expiryTone = (d: Date | null): Tone => {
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
          <a key={id} href={`#${id}`} aria-current={active === id ? "true" : undefined} className="inline-flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[13px] text-muted-foreground transition-colors hover:text-foreground aria-[current]:bg-muted aria-[current]:font-medium aria-[current]:text-foreground">
            <Icon className="size-4" aria-hidden />
            {label}
          </a>
        ))}
      </div>
    </nav>
  );
}

function Verification({ report }: { report: DomainReportData }) {
  const verify = useVerifyDomain();
  const token = report.domain.verificationToken;
  const methods = [
    { key: "dns-txt" as const, label: "DNS TXT record", hint: `Add to ${report.domain.name}`, value: `crowsnest-verify=${token}` },
    { key: "html-file" as const, label: "HTML file", hint: `Serve at https://${report.domain.name}/.well-known/crowsnest.txt`, value: token },
    { key: "meta-tag" as const, label: "Meta tag", hint: "Add inside <head> on the home page", value: `<meta name="crowsnest-verify" content="${token}">` },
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
            <Button className="mt-3 w-full" size="sm" variant="outline" disabled={verify.isPending} onClick={() => verify.mutate({ name: report.domain.name, method: m.key })}>
              <IconRefresh /> Check {m.label}
            </Button>
          </div>
        ))}
      </div>
      {verify.data && <p className={cn("mt-4 text-[13px]", verify.data.verified ? "text-success-foreground" : "text-warning-foreground")}>{verify.data.detail}</p>}
      {verify.error && <p className="mt-4 text-[13px] text-danger-foreground">{verify.error.message}</p>}
    </Section>
  );
}

type DnsRecordView = { type: string; name: string; value: string; ttl: number; priority: number | null };
function dnsRecords(data: unknown): DnsRecordView[] {
  return arr(obj(data).records).map((item) => {
    const rec = obj(item);
    return { type: str(rec.type) ?? "?", name: str(rec.name) ?? "", value: str(rec.value) ?? "", ttl: num(rec.ttl) ?? 0, priority: num(rec.priority) };
  });
}

function DnsGroup({ type, records }: { type: string; records: DnsRecordView[] }) {
  return (
    <div>
      <div className="mb-2 flex items-center gap-2 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">
        {type} <span className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">{records.length}</span>
      </div>
      <div className="divide-y rounded-lg border bg-background/60">
        {records.map((r, i) => (
          <div key={i} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
            {r.priority != null && r.priority > 0 && <Badge variant="outline">{r.priority}</Badge>}
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono">{type === "MX" && r.value === "." ? "No mail (null MX)" : r.value}</div>
              {r.name.includes(".") && r.name.split(".").length > 2 && <div className="truncate font-mono text-xs text-muted-foreground">{r.name}</div>}
            </div>
            <Badge variant="secondary" className="font-mono text-[11px]" title="Time to live">{formatTTL(r.ttl)}</Badge>
            <CopyButton value={type === "MX" && r.value === "." ? "No mail (null MX)" : r.value} />
          </div>
        ))}
      </div>
    </div>
  );
}

function CertRow({ name, issuer, from, to, leaf }: { name: string; issuer: string; from: Date; to: Date; leaf?: boolean }) {
  const total = Math.max(1, to.getTime() - from.getTime());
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
        <ToneText tone={leaf ? tone : "slate"}>{formatDate(to)} {leaf && `(${relativeDays(to)})`}</ToneText>
      </div>
    </div>
  );
}


function parseThresholds(input: string) {
  const values = input.split(/[\s,]+/).map((part) => Number(part)).filter((n) => Number.isInteger(n));
  return [...new Set(values)].sort((a, b) => b - a);
}

function ThresholdDialog({ report, open, onOpenChange }: { report: DomainReportData; open: boolean; onOpenChange: (open: boolean) => void }) {
  const patch = usePatchDomain();
  const [domainText, setDomainText] = useState("");
  const [certText, setCertText] = useState("");
  useEffect(() => {
    if (!open) return;
    setDomainText(report.domain.domainThresholds.join(", "));
    setCertText(report.domain.certThresholds.join(", "));
  }, [open, report.domain.domainThresholds, report.domain.certThresholds]);
  const domainThresholds = parseThresholds(domainText);
  const certThresholds = parseThresholds(certText);
  const valid = domainThresholds.length > 0 && certThresholds.length > 0 && [...domainThresholds, ...certThresholds].every((n) => n >= 0 && n <= 365);
  const submit = async () => {
    await patch.mutateAsync({ name: report.domain.name, body: { domainThresholds, certThresholds } });
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Expiry alert thresholds</DialogTitle>
          <DialogDescription>Comma-separated days before expiry. Each threshold alerts once per expiry date.</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1.5 text-[13px] font-medium">Domain days<Input value={domainText} onChange={(e) => setDomainText(e.target.value)} placeholder="30, 14, 7, 1" className="font-mono" /></label>
          <label className="grid gap-1.5 text-[13px] font-medium">Certificate days<Input value={certText} onChange={(e) => setCertText(e.target.value)} placeholder="14, 7, 3, 1" className="font-mono" /></label>
        </div>
        {!valid && <p className="text-[13px] text-danger-foreground">Use whole days between 0 and 365.</p>}
        {patch.error && <p className="text-[13px] text-danger-foreground">{patch.error.message}</p>}
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button><Button disabled={!valid || patch.isPending} onClick={() => void submit()}>Save thresholds</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RawDialog({ title, value, open, onOpenChange }: { title: string; value: unknown; open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-3xl">
        <DialogHeader><DialogTitle>{title}</DialogTitle></DialogHeader>
        <pre className="overflow-auto rounded-md bg-muted p-4 font-mono text-xs whitespace-pre-wrap">{JSON.stringify(value, null, 2)}</pre>
      </DialogContent>
    </Dialog>
  );
}

function SocialPreview({ seo }: { seo: Obj }) {
  const title = str(seo.ogTitle);
  const description = str(seo.ogDescription);
  const rawImage = str(seo.ogImage);
  let image: URL | undefined;
  if (rawImage) {
    try {
      const url = new URL(rawImage);
      if (["https:", "http:"].includes(url.protocol) && !url.username && !url.password) image = url;
    } catch {
      // Older snapshots can contain unresolved image paths.
    }
  }
  if (!title && !description && !image) return null;
  return (
    <figure className="min-w-0 space-y-2 rounded-lg border bg-background/60 p-4">
      <figcaption className="text-xs font-medium text-muted-foreground">Social preview</figcaption>
      {title && <div className="break-words font-medium">{title}</div>}
      {description && <p className="break-words text-sm text-muted-foreground">{description}</p>}
      {image && (
        <a className="inline-flex items-center gap-1 text-sm underline underline-offset-4" href={image.href} target="_blank" rel="noreferrer">
          Open preview image <IconExternalLink className="size-3.5" aria-hidden />
        </a>
      )}
    </figure>
  );
}

// Basemap from Natural Earth 1:110m land data. The image and markers use equirectangular coordinates.
function HostingMap({ hosting }: { hosting: Obj }) {
  // Older snapshots omitted zero-valued coordinates, but still included the IP in locations.
  const markers = arr(hosting.locations).flatMap((value) => {
    const item = obj(value);
    const ip = str(item.ip);
    const latitude = num(item.lat);
    const longitude = num(item.lon);
    if (!ip || (latitude === null && longitude === null)) return [];
    const lat = latitude ?? 0;
    const lon = longitude ?? 0;
    if (!Number.isFinite(lat) || !Number.isFinite(lon) || Math.abs(lat) > 90 || Math.abs(lon) > 180) return [];
    const place = [str(item.city), str(item.country)].filter(Boolean).join(", ");
    return [{ ip, lat, lon, place }];
  });
  if (!markers.length) return null;

  return (
    <figure className="mt-4 overflow-hidden rounded-lg border bg-background/60" aria-label="Approximate hosting locations">
      <div className="relative aspect-[2/1] bg-muted/40">
        <img src="/maps/natural-earth-land.png" alt="" width={720} height={360} className="absolute inset-0 size-full" />
        {markers.map(({ ip, lat, lon, place }) => (
          <span
            key={ip}
            title={place ? `${ip} - ${place}` : ip}
            aria-hidden="true"
            className="absolute size-3 -translate-1/2 rounded-full border-2 border-background bg-info ring-1 ring-foreground/30"
            style={{ left: `clamp(6px, ${(lon + 180) / 3.6}%, 100% - 6px)`, top: `clamp(6px, ${(90 - lat) / 1.8}%, 100% - 6px)` }}
          />
        ))}
      </div>
      <figcaption className="border-t p-3 text-xs">
        <ul className="flex flex-wrap gap-x-4 gap-y-2">
          {markers.map(({ ip, place, lat, lon }) => (
            <li key={ip} className="min-w-0">
              <span className="font-mono break-all">{ip}</span>
              <span className="ml-2 text-muted-foreground">{place || `${lat.toFixed(2)}, ${lon.toFixed(2)}`}</span>
            </li>
          ))}
        </ul>
      </figcaption>
    </figure>
  );
}

function Screenshots({ report }: { report: DomainReportData }) {
  const { name, archived } = report.domain;
  const shots = useScreenshots(name);
  const capture = useCaptureScreenshot(name);
  const remove = useDeleteScreenshot(name);
  const role = useMe().data?.user?.role;
  const canWrite = role === "owner" || role === "admin";
  const canCapture = canWrite && report.screenshotCaptureEnabled && !archived;
  const error = capture.error ?? remove.error;
  const apiBase = import.meta.env.VITE_API_URL ?? "/api/v1";

  return (
    <Section id="screenshots" title="Screenshots" icon={IconCamera} actions={canCapture && (
      <Button variant="outline" size="sm" disabled={capture.isPending} onClick={() => { remove.reset(); capture.mutate(); }}>
        <IconCamera /> {capture.isPending ? "Capturing..." : "Capture homepage"}
      </Button>
    )}>
      {error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{error.message}</p>}
      <QueryState loading={shots.isPending} error={shots.error}>
        {shots.data?.length ? (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {shots.data.map((shot) => {
              const src = `${apiBase}/domains/${encodeURIComponent(name)}/screenshots/${encodeURIComponent(shot.id)}`;
              const captured = new Date(shot.capturedAt).toLocaleString();
              return (
                <figure key={shot.id} className="min-w-0 overflow-hidden rounded-lg border bg-background/60">
                  <a href={src} target="_blank" rel="noreferrer" className="block">
                    <img src={src} loading="lazy" width={shot.width} height={shot.height} alt={`Homepage of ${name} captured ${captured}`} className="h-auto w-full" />
                  </a>
                  <figcaption className="flex flex-wrap items-center justify-between gap-2 p-3 text-xs">
                    <time dateTime={shot.capturedAt}>{captured}</time>
                    {canWrite && <Button variant="ghost" size="xs" disabled={remove.isPending} aria-label={`Delete screenshot captured ${captured}`} onClick={() => { capture.reset(); remove.mutate(shot.id); }}>Delete</Button>}
                  </figcaption>
                </figure>
              );
            })}
          </div>
        ) : (
          <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">
            {report.screenshotCaptureEnabled ? "No screenshots captured yet." : "Screenshot capture is disabled."}
          </p>
        )}
      </QueryState>
    </Section>
  );
}

export function DomainReport() {
  const { name } = useParams();
  const reportQuery = useDomain(name);
  const refresh = useRefreshDomain();
  const discover = useDiscoverSubdomains();
  const [rawOpen, setRawOpen] = useState(false);
  const [thresholdsOpen, setThresholdsOpen] = useState(false);

  if (reportQuery.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (reportQuery.error) {
    if ((reportQuery.error as { status?: number }).status === 404) return <NotFound />;
    return <QueryState loading={false} error={reportQuery.error}>{null}</QueryState>;
  }
  const report = reportQuery.data;
  if (!report) return <NotFound />;

  const d = report.domain;
  const h = report.health;
  const linked = report.monitors;
  const domainChanges = report.changes;
  const registration = obj(report.snapshots.registration?.data);
  const dns = obj(report.snapshots.dns?.data);
  const tls = obj(report.snapshots.tls?.data);
  const hosting = obj(report.snapshots.hosting?.data);
  const headers = obj(report.snapshots.headers?.data);
  const seo = obj(report.snapshots.seo?.data);
  const subdomains = arr(report.subdomains).map((s) => obj(s));
  const seoChecks = [
    { label: "Title tag", ok: !!str(seo.title), value: str(seo.title) },
    { label: "Meta description", ok: !!str(seo.description), value: str(seo.description) },
    { label: "Canonical URL", ok: !!str(seo.canonical), value: str(seo.canonical) },
    { label: "Open Graph title", ok: !!str(seo.ogTitle), value: str(seo.ogTitle) },
    { label: "Open Graph image", ok: !!str(seo.ogImage), value: str(seo.ogImage) },
    { label: "Robots meta", ok: !!str(seo.robotsMeta), value: str(seo.robotsMeta) },
    { label: "robots.txt", ok: num(seo.robotsStatus) === 200, value: num(seo.robotsStatus) ? `HTTP ${num(seo.robotsStatus)}` : null },
    { label: "Sitemap", ok: num(seo.sitemapStatus) === 200 && seo.sitemapValid !== false,
      value: num(seo.sitemapStatus) === 200
        ? seo.sitemapValid === false ? "Invalid or oversized XML" : seo.sitemapIsIndex ? `index, ${num(seo.sitemapUrls) ?? 0} sitemaps` : `${num(seo.sitemapUrls) ?? 0} URLs`
        : num(seo.sitemapStatus) ? `HTTP ${num(seo.sitemapStatus)}` : null },
    { label: "Language attribute", ok: !!str(seo.lang), value: str(seo.lang) },
    { label: "Single H1", ok: num(seo.h1Count) === 1, value: num(seo.h1Count) != null ? `${num(seo.h1Count)} found` : null },
  ];
  const seoPassed = seoChecks.filter((c) => c.ok).length;
  const expiry = parseDate(report.expiry);
  const certExpiry = parseDate(report.certExpiry);
  const registeredAt = dateValue(registration.registeredAt);
  const updatedAt = dateValue(registration.updatedAt);
  const certIssuedAt = dateValue(tls.notBefore);
  const renew = bool(registration.autoRenew);
  const dnssec = bool(registration.dnssec) ?? bool(dns.dnssec) ?? false;
  const status = strArr(registration.status);
  const nameservers = strArr(registration.nameservers).length ? strArr(registration.nameservers) : strArr(dns.nameservers);
  const records = dnsRecords(dns);
  const groups = Object.entries(Object.groupBy(records, (r) => r.type)) as [string, DnsRecordView[]][];
  const chain = arr(tls.chain).map(obj);
  const ips = arr(hosting.ips).map(obj);
  const firstIP = str(ips[0]?.ip) ?? "-";
  const network = [str(hosting.asn), str(hosting.asOrg)].filter(Boolean).join(" ") || "-";
  const location = str(hosting.location) ?? ([str(ips[0]?.city), str(ips[0]?.country)].filter(Boolean).join(", ") || "-");
  const grade = str(headers.grade) ?? "-";
  const securityHeaders = obj(headers.securityHeaders);
  const responseHeaders = obj(headers.headers);
  const checked = Object.values(report.snapshots).map((s) => parseDate(s.fetchedAt)?.getTime() ?? 0).sort((a, b) => b - a)[0] ?? 0;
  const rawRegistration = registration.raw ?? registration;

  const exportJSON = () => {
    const blob = new Blob([JSON.stringify(report, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${d.name}-crowsnest-report.json`;
    a.click();
    URL.revokeObjectURL(url);
  };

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
              {d.tags.map((t) => <Badge key={t} variant="secondary">{t}</Badge>)}
              <span className="text-xs text-muted-foreground">Checked {checked ? relativeDays(new Date(checked)) : "never"}</span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" render={<a href={`https://${d.name}`} target="_blank" rel="noreferrer" />} nativeButton={false}>
              <IconExternalLink /> Visit
            </Button>
            <Button variant="outline" size="sm" onClick={exportJSON}>
              <IconDownload /> Export
            </Button>
            <Button size="sm" disabled={refresh.isPending} onClick={() => refresh.mutate(d.name)}>
              <IconRefresh /> Recheck
            </Button>
          </div>
        </div>
      </Card>

      <SectionNav domain={d.name} />
      {!d.verified && <Verification report={report} />}
      {Object.entries(report.snapshots)
        .filter(([, s]) => s.state === "error")
        .map(([section, s]) => (
          <p key={section} className="mb-4 rounded-lg border border-danger-border bg-danger px-4 py-3 text-[13px] text-danger-foreground">
            <span className="font-medium capitalize">{section} lookup failed:</span> {s.error ?? "unknown error"}
          </p>
        ))}

      <div className="space-y-6">
        <Section id="registration" title="Registration" description={`${str(registration.source) === "whois" ? "WHOIS fallback" : "RDAP via the IANA bootstrap"}`} icon={IconListDetails} tone={expiryTone(expiry)} actions={<div className="flex gap-1"><Button variant="ghost" size="sm" onClick={() => setThresholdsOpen(true)}>Thresholds</Button><Button variant="ghost" size="sm" onClick={() => setRawOpen(true)}>Raw data</Button></div>}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <KeyValue label="Registrar" value={report.providers.registrar ?? str(registration.registrar) ?? "-"} />
            <KeyValue label="Registered" value={formatDate(registeredAt)} />
            <KeyValue label="Expires" value={formatDate(expiry)} trailing={<ToneText tone={expiryTone(expiry)} className="text-xs font-medium">{relativeDays(expiry)}</ToneText>} />
            <KeyValue label="Updated" value={formatDate(updatedAt)} />
            <KeyValue label="Auto-renew" value={renew == null ? "Unknown" : renew ? "On" : "Off"} trailing={renew === false && <ToneText tone="orange" className="text-xs">Renew manually</ToneText>} />
            <KeyValue label="DNSSEC" value={dnssec ? "Signed" : "Unsigned"} trailing={dnssec ? <IconShieldCheck className="size-4 text-success-foreground" aria-hidden /> : null} />
            <KeyValue label="Status" value={status.length ? status.join(", ") : "-"} mono />
            <KeyValue label="Nameservers" value={nameservers.length ? nameservers.join(", ") : "-"} mono />
          </div>
        </Section>

        <Section id="dns" title="DNS records" description={`Resolver ${str(dns.resolver) ?? "configured system resolver"}`} icon={IconSitemap}>
          {records.length === 0 ? <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No confirmed DNS snapshot yet.</p> : (
            <div className="grid gap-5 lg:grid-cols-2">{groups.map(([type, recs]) => <DnsGroup key={type} type={type} records={recs} />)}</div>
          )}
        </Section>

        <Section id="certificates" title="Certificates" description="Chain served on port 443" icon={IconCertificate} tone={expiryTone(certExpiry)}>
          <div className="space-y-2">
            {chain.length === 0 && certExpiry && certIssuedAt ? (
              <CertRow name={d.name} issuer={str(tls.issuer) ?? report.providers.ca ?? "Unknown"} from={certIssuedAt} to={certExpiry} leaf />
            ) : (
              chain.map((cert, i) => {
                const from = dateValue(cert.notBefore) ?? new Date();
                const to = dateValue(cert.notAfter) ?? new Date();
                return <CertRow key={i} name={str(cert.commonName) ?? str(cert.subject) ?? d.name} issuer={str(cert.issuer) ?? "Unknown"} from={from} to={to} leaf={i === 0} />;
              })
            )}
            {chain.length === 0 && !certExpiry && <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No confirmed certificate snapshot yet.</p>}
          </div>
          <div className="mt-3 flex flex-wrap gap-1.5">{strArr(tls.sans).map((s) => <Badge key={s} variant="outline" className="font-mono">{s}</Badge>)}</div>
        </Section>

        <Section id="hosting" title="Hosting and email" description="Detected from DNS, IP ownership and the local GeoIP database" icon={IconServer2}>
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            <KeyValue label="IP address" value={firstIP} mono trailing={firstIP !== "-" && <CopyButton value={firstIP} />} />
            <KeyValue label="Network" value={network} />
            <KeyValue label="Location" value={location} />
            <KeyValue label="Hosting" value={report.providers.hosting ?? str(hosting.provider) ?? "-"} />
            <KeyValue label="DNS provider" value={report.providers.dns ?? "-"} />
            <KeyValue label="Email" value={report.providers.email ?? "-"} />
          </div>
          <HostingMap hosting={hosting} />
        </Section>

        <Section id="headers" title="HTTP headers" description={`GET ${str(headers.url) ?? `https://${d.name}`} with redirects followed`} icon={IconShieldCheck} tone={grade === "A+" || grade === "A" ? "green" : grade === "B" || grade === "C" ? "orange" : "red"}>
          <div className="grid gap-4 md:grid-cols-[10rem_1fr]">
            <div className="flex flex-col items-center justify-center rounded-lg border bg-background/60 p-5">
              <div className="text-5xl font-semibold tracking-tight">{grade}</div>
              <div className="mt-1 text-xs text-muted-foreground">Security grade</div>
            </div>
            <div className="divide-y rounded-lg border bg-background/60">
              {Object.keys(securityHeaders).length === 0 ? (
                <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">No confirmed header snapshot yet.</p>
              ) : (
                Object.entries(securityHeaders).map(([header, present]) => (
                  <div key={header} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
                    {present ? <IconCheck className="size-4 shrink-0 text-success-foreground" aria-label="Present" /> : <IconX className="size-4 shrink-0 text-danger-foreground" aria-label="Missing" />}
                    <span className="w-52 shrink-0 font-mono">{header}</span>
                    <span className={cn("min-w-0 truncate font-mono text-xs", present ? "text-muted-foreground" : "text-danger-foreground")}>{present ? str(responseHeaders[header]) ?? "Present" : "Missing"}</span>
                  </div>
                ))
              )}
            </div>
          </div>
        </Section>


        <Section id="seo" title="SEO" description="Homepage metadata, robots.txt and sitemap" icon={IconSearch} tone={seoPassed >= 8 ? "green" : seoPassed >= 5 ? "orange" : "slate"}>
          {report.snapshots.seo?.state === "confirmed" ? (
            <div className="space-y-4">
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                <KeyValue label="Title" value={str(seo.title) ?? "-"} mono trailing={str(seo.title) ? <span className="text-xs text-muted-foreground">{[...(str(seo.title) ?? "")].length} chars</span> : null} />
                <KeyValue label="Description" value={str(seo.description) ?? "-"} mono trailing={str(seo.description) ? <span className="text-xs text-muted-foreground">{[...(str(seo.description) ?? "")].length} chars</span> : null} />
                <KeyValue label="Canonical" value={str(seo.canonical) ?? "-"} mono />
                <KeyValue label="Twitter card" value={str(seo.twitterCard) ?? "-"} mono />
              </div>
              <div className="divide-y rounded-lg border bg-background/60">
                {seoChecks.map((check) => (
                  <div key={check.label} className="flex items-center gap-2 px-3 py-2 text-[13px]">
                    {check.ok ? <IconCheck className="size-4 shrink-0 text-success-foreground" aria-hidden /> : <IconX className="size-4 shrink-0 text-danger-foreground" aria-hidden />}
                    <span className="shrink-0 font-medium">{check.label}</span>
                    <span className="min-w-0 flex-1 truncate text-right font-mono text-xs text-muted-foreground" title={check.value ?? undefined}>{check.value ?? "Missing"}</span>
                  </div>
                ))}
              </div>
              <SocialPreview seo={seo} />
              {str(seo.sitemapUrl) && <KeyValue label="Sitemap URL" value={str(seo.sitemapUrl) ?? "-"} mono />}
              {str(seo.robotsSnippet) && (
                <pre className="max-h-40 overflow-auto rounded-lg border bg-background/60 p-3 font-mono text-xs whitespace-pre-wrap">{str(seo.robotsSnippet)}</pre>
              )}
            </div>
          ) : (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No confirmed SEO snapshot yet.</p>
          )}
        </Section>

        <Section id="subdomains" title="Subdomains" description="Discovered via Certificate Transparency logs and DNS enumeration" icon={IconNetwork} actions={<Button variant="outline" size="sm" disabled={discover.isPending} onClick={() => discover.mutate(d.name)}>Discover</Button>}>
          {subdomains.length === 0 ? (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No subdomains discovered yet. Run discovery to enumerate names beneath this domain.</p>
          ) : (
            <div className="divide-y rounded-lg border bg-background/60">
              {subdomains.map((s) => {
                const sub = str(s.subdomain);
                const ip = str(s.ip);
                return (
                  <div key={sub ?? ""} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
                    <span className="shrink-0 font-mono text-xs">{str(s.source) === "ct" ? "CT" : "DNS"}</span>
                    <span className="min-w-0 flex-1 font-mono">{sub ?? "-"}</span>
                    {ip ? <span className="ml-auto shrink-0 font-mono text-xs text-muted-foreground">{ip}</span> : null}
                  </div>
                );
              })}
            </div>
          )}
        </Section>

        <Screenshots key={d.name} report={report} />

        <Section id="monitors" title="Monitors" description="Uptime checks attached to this domain" icon={IconHeartbeat} tone={linked.some((m) => m.status === "down") ? "red" : linked.length ? "green" : "slate"} actions={<Button variant="outline" size="sm" render={<Link to="/monitors?add=1" />} nativeButton={false}>Add monitor</Button>}>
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
                    <ToneText tone={monitorTone[m.status]} className="ml-auto text-[13px]">{pct(m.uptime?.d30)} <span className="text-muted-foreground">30 d</span></ToneText>
                  </div>
                  <UptimeStrip bars={historyBars(m.history, 45)} height="h-6" label={(i) => `${45 - i} days ago`} />
                </Link>
              ))}
            </div>
          )}
        </Section>

        <Section id="changes" title="Change history" description="Recorded after two matching observations" icon={IconGitCompare}>
          <ol className="relative space-y-4 border-l pl-4">
            {domainChanges.map((c) => (
              <li key={c.id} className="relative">
                <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/50" />
                <div className="text-[13px]"><Badge variant="secondary" className="mr-2">{c.section}</Badge>{c.path} changed</div>
                <div className="mt-0.5 text-xs text-muted-foreground">{formatDate(parseDate(c.confirmedAt))}</div>
              </li>
            ))}
            <li className="relative">
              <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/30" />
              <div className="text-[13px]">Domain added to crowsnest, first snapshot of all sections</div>
              <div className="mt-0.5 text-xs text-muted-foreground">{formatDate(parseDate(d.createdAt))}</div>
            </li>
          </ol>
        </Section>
      </div>
      <RawDialog title={`${d.name} registration data`} value={rawRegistration} open={rawOpen} onOpenChange={setRawOpen} />
      <ThresholdDialog report={report} open={thresholdsOpen} onOpenChange={setThresholdsOpen} />
    </>
  );
}
