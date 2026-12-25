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
  IconSitemap,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router";

import { useMe, useCaptureScreenshot, useDeleteScreenshot, useScreenshots, useDomain, useDiscoverSubdomains, usePatchDomain, useRefreshDomain, useVerifyDomain, type DomainReport as DomainReportData } from "@/api/hooks";
import { UptimeStrip } from "@/components/charts";
import { QueryState } from "@/components/query-state";
import {
  Favicon,
  HealthBadge,
  KeyValue,
  monitorTone,
  Section,
  StatusDot,
  ToneText,
  type Tone,
} from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/pennant/kit";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { daysUntil, formatDate, parseDate, pct, relativeDays } from "@/lib/format";
import type { Bar } from "@/lib/types";
import { cn } from "@/lib/utils";
import { NotFound } from "@/pages/not-found";
import { useTranslate } from "@/lib/i18n";

const SECTIONS = [
  { id: "registration", labelKey: "domainReport.sectionRegistration", icon: IconListDetails },
  { id: "dns", labelKey: "domainReport.sectionDNS", icon: IconSitemap },
  { id: "subdomains", labelKey: "domainReport.sectionSubdomains", icon: IconNetwork },
  { id: "certificates", labelKey: "domainReport.sectionCertificates", icon: IconCertificate },
  { id: "hosting", labelKey: "domainReport.sectionHosting", icon: IconServer2 },
  { id: "headers", labelKey: "domainReport.sectionHeaders", icon: IconShieldCheck },
  { id: "seo", labelKey: "domainReport.sectionSEO", icon: IconSearch },
  { id: "screenshots", labelKey: "domainReport.sectionScreenshots", icon: IconCamera },
  { id: "monitors", labelKey: "domainReport.sectionMonitors", icon: IconHeartbeat },
  { id: "changes", labelKey: "domainReport.sectionChanges", icon: IconGitCompare },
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
  if (ttl < 86400) return `${Math.round(ttl / 3600)} h`;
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
  const { t } = useTranslate();
  const [done, setDone] = useState(false);
  return (
    <Button
      variant="ghost"
      size="icon-xs"
      className="text-muted-foreground"
      aria-label={t("domainReport.copyValue", { value })}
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
  const { t } = useTranslate();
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
    <nav aria-label={t("domainReport.sectionNav")} className="sticky top-[60px] z-10 -mx-7 mb-4 border-b border-line bg-background/85 px-7 backdrop-blur max-[860px]:-mx-3.5 max-[860px]:px-3.5">
      <div className="flex h-12 items-center gap-1 overflow-x-auto">
        {SECTIONS.map(({ id, labelKey, icon: Icon }) => (
          <a key={id} href={`#${id}`} aria-current={active === id ? "true" : undefined} className="inline-flex shrink-0 items-center gap-1.5 rounded-[7px] border border-transparent px-2.5 py-1.5 text-[13px] text-text-3 transition-colors hover:bg-raise hover:text-foreground aria-[current]:border-line-2 aria-[current]:bg-raise-2 aria-[current]:font-medium aria-[current]:text-foreground">
            <Icon className="size-4" aria-hidden />
            {t(labelKey)}
          </a>
        ))}
      </div>
    </nav>
  );
}

function Verification({ report }: { report: DomainReportData }) {
  const { t } = useTranslate();
  const verify = useVerifyDomain();
  const token = report.domain.verificationToken;
  const methods = [
    { key: "dns-txt" as const, labelKey: "verification.dnsTxt", hint: (n: string) => t("verification.dnsTxtHint", { domain: n }), value: `crowsnest-verify=${token}` },
    { key: "html-file" as const, labelKey: "verification.htmlFile", hint: (n: string) => t("verification.htmlFileHint", { domain: n }), value: token },
    { key: "meta-tag" as const, labelKey: "verification.metaTag", hint: () => t("verification.metaTagHint"), value: `<meta name="crowsnest-verify" content="${token}">` },
  ];
  return (
    <Section title={t("verification.verifyOwnership")} description={t("verification.verifyDesc")} className="mb-6">
      <div className="grid gap-2 md:grid-cols-3">
        {methods.map((m) => (
          <div key={m.labelKey} className="rounded-lg border bg-background/60 p-4">
            <div className="font-medium">{t(m.labelKey)}</div>
            <div className="mt-1 text-xs text-muted-foreground">{m.hint(report.domain.name)}</div>
            <div className="mt-3 flex items-center gap-1 rounded-md bg-muted px-2.5 py-1.5 font-mono text-xs">
              <span className="min-w-0 flex-1 truncate">{m.value}</span>
              <CopyButton value={m.value} />
            </div>
            <Button className="mt-3 w-full" size="sm" variant="outline" disabled={verify.isPending} onClick={() => verify.mutate({ name: report.domain.name, method: m.key })}>
              <IconRefresh /> {t("verification.check", { label: t(m.labelKey) })}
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
  const { t } = useTranslate();
  return (
    <div>
      <div className="mb-2 flex items-center gap-2 text-xs text-text-3">
        {type} <span className="rounded-full bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">{records.length}</span>
      </div>
      <div className="divide-y rounded-lg border bg-background/60">
        {records.map((r, i) => (
          <div key={i} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
            {r.priority != null && r.priority > 0 && <span className="tag">{r.priority}</span>}
            <div className="min-w-0 flex-1">
              <div className="truncate font-mono">{type === "MX" && r.value === "." ? t("dns.noMail") : r.value}</div>
              {r.name.includes(".") && r.name.split(".").length > 2 && <div className="truncate font-mono text-xs text-muted-foreground">{r.name}</div>}
            </div>
            <span className="tag mono" title={t("dns.ttl")}>{formatTTL(r.ttl)}</span>
            <CopyButton value={type === "MX" && r.value === "." ? t("dns.noMail") : r.value} />
          </div>
        ))}
      </div>
    </div>
  );
}

function CertRow({ name, issuer, from, to, leaf }: { name: string; issuer: string; from: Date; to: Date; leaf?: boolean }) {
  const { t } = useTranslate();
  const total = Math.max(1, to.getTime() - from.getTime());
  const used = Math.min(1, Math.max(0, (Date.now() - from.getTime()) / total));
  const tone = expiryTone(to);
  const nowUsed = Math.min(1, Math.max(0, 1 - daysUntil(to) / (total / 86_400_000)));
  return (
    <div className="rounded-lg border bg-background/60 p-4">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-[13px] font-medium">{name}</span>
        {leaf && <span className="tag">{t("cert.leaf")}</span>}
        <span className="ml-auto text-xs text-muted-foreground">{t("cert.issuedBy", { issuer })}</span>
      </div>
      <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-muted" role="meter" aria-valuenow={Math.round(nowUsed * 100)} aria-valuemin={0} aria-valuemax={100} aria-label={t("domainReport.lifetimeUsed")}>
        <div className={cn("h-full rounded-full", tone === "red" ? "bg-down" : tone === "orange" ? "bg-warn" : "bg-up")} style={{ width: `${(leaf ? nowUsed : used) * 100}%` }} />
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
  const { t } = useTranslate();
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
          <DialogTitle>{t("thresholds.title")}</DialogTitle>
          <DialogDescription>{t("thresholds.desc")}</DialogDescription>
        </DialogHeader>
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1.5 text-[13px] font-medium">{t("thresholds.domainDays")}<Input value={domainText} onChange={(e) => setDomainText(e.target.value)} placeholder="30, 14, 7, 1" className="font-mono" /></label>
          <label className="grid gap-1.5 text-[13px] font-medium">{t("thresholds.certDays")}<Input value={certText} onChange={(e) => setCertText(e.target.value)} placeholder="14, 7, 3, 1" className="font-mono" /></label>
        </div>
        {!valid && <p className="text-[13px] text-danger-foreground">{t("thresholds.invalid")}</p>}
        {patch.error && <p className="text-[13px] text-danger-foreground">{patch.error.message}</p>}
        <DialogFooter><Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button><Button disabled={!valid || patch.isPending} onClick={() => void submit()}>{t("thresholds.save")}</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function RawDialog({ title, value, open, onOpenChange }: { title: string; value: unknown; open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[85vh] overflow-auto sm:max-w-3xl">
        <DialogHeader><DialogTitle>{title}</DialogTitle></DialogHeader>
        <pre className="overflow-auto rounded-md bg-muted p-4 font-mono text-xs whitespace-pre-wrap" role="region" aria-label={`${title} raw data`} tabIndex={0}>{JSON.stringify(value, null, 2)}</pre>
      </DialogContent>
    </Dialog>
  );
}

function SocialPreview({ seo }: { seo: Obj }) {
  const { t } = useTranslate();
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
      <figcaption className="text-xs font-medium text-muted-foreground">{t("social.preview")}</figcaption>
      {title && <div className="break-words font-medium">{title}</div>}
      {description && <p className="break-words text-sm text-muted-foreground">{description}</p>}
      {image && (
        <a className="inline-flex items-center gap-1 text-sm underline underline-offset-4" href={image.href} target="_blank" rel="noreferrer">
          {t("social.openPreviewImage")} <IconExternalLink className="size-3.5" aria-hidden />
        </a>
      )}
    </figure>
  );
}

function HostingMap({ hosting }: { hosting: Obj }) {
  const { t } = useTranslate();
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
    <figure className="mt-4 overflow-hidden rounded-lg border bg-background/60" aria-label={t("domainReport.hostingLocations")}>
      <div className="relative aspect-[2/1] bg-muted/40">
        <img src="/maps/crowsnest-land-light.svg" alt="" width={720} height={360} className="absolute inset-0 size-full dark:hidden" />
        <img src="/maps/crowsnest-land-dark.svg" alt="" width={720} height={360} className="absolute inset-0 hidden size-full dark:block" />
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
  const { t } = useTranslate();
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
    <Section id="screenshots" title={t("domainReport.sectionScreenshots")} actions={canCapture && (
      <Button variant="outline" size="sm" disabled={capture.isPending} onClick={() => { remove.reset(); capture.mutate(); }}>
        <IconCamera /> {capture.isPending ? t("common.creating") : t("screenshots.captureHomepage")}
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
                    {canWrite && <Button variant="ghost" size="xs" disabled={remove.isPending} aria-label={t("domainReport.deleteScreenshot", { captured })} onClick={() => { capture.reset(); remove.mutate(shot.id); }}>{t("common.delete")}</Button>}
                  </figcaption>
                </figure>
              );
            })}
          </div>
        ) : (
          <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">
            {report.screenshotCaptureEnabled ? t("screenshots.noScreenshots") : t("screenshots.disabled")}
          </p>
        )}
      </QueryState>
    </Section>
  );
}

export function DomainReport() {
  const { t } = useTranslate();
  const { name } = useParams();
  const reportQuery = useDomain(name);
  const refresh = useRefreshDomain();
  const discover = useDiscoverSubdomains();
  const [rawOpen, setRawOpen] = useState(false);
  const [thresholdsOpen, setThresholdsOpen] = useState(false);

  if (reportQuery.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">Domain report</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (reportQuery.error) {
    if ((reportQuery.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">Domain report</h1>
        <QueryState loading={false} error={reportQuery.error}>{null}</QueryState>
      </div>
    );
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
    { label: t("seo.titleTag"), ok: !!str(seo.title), value: str(seo.title) },
    { label: t("seo.metaDescription"), ok: !!str(seo.description), value: str(seo.description) },
    { label: t("seo.canonicalUrl"), ok: !!str(seo.canonical), value: str(seo.canonical) },
    { label: t("seo.ogTitle"), ok: !!str(seo.ogTitle), value: str(seo.ogTitle) },
    { label: t("seo.ogImage"), ok: !!str(seo.ogImage), value: str(seo.ogImage) },
    { label: t("seo.robotsMeta"), ok: !!str(seo.robotsMeta), value: str(seo.robotsMeta) },
    { label: t("seo.robotsTxt"), ok: num(seo.robotsStatus) === 200, value: num(seo.robotsStatus) ? `HTTP ${num(seo.robotsStatus)}` : null },
    { label: t("seo.sitemap"), ok: num(seo.sitemapStatus) === 200 && seo.sitemapValid !== false,
      value: num(seo.sitemapStatus) === 200
        ? seo.sitemapValid === false ? t("seo.invalidSitemap") : seo.sitemapIsIndex ? t("seo.sitemapIndex", { count: num(seo.sitemapUrls) ?? 0 }) : t("seo.sitemapUrls", { count: num(seo.sitemapUrls) ?? 0 })
        : num(seo.sitemapStatus) ? `HTTP ${num(seo.sitemapStatus)}` : null },
    { label: t("seo.langAttribute"), ok: !!str(seo.lang), value: str(seo.lang) },
    { label: t("seo.singleH1"), ok: num(seo.h1Count) === 1, value: num(seo.h1Count) != null ? `${num(seo.h1Count)} found` : null },
  ];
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
    <div className="page">
      <Link to="/domains" className="mb-4 inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
        <IconArrowLeft className="size-4" aria-hidden /> {t("common.domains")}
      </Link>
      <Card pad={false} className="overflow-hidden px-5 py-5 md:px-6">
        <header className="ph">
          <Favicon domain={d.name} className="size-12 rounded-lg text-lg" />
          <div className="min-w-0 flex-1">
            <h1 className="truncate font-mono text-2xl font-semibold tracking-tight">{d.name}</h1>
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
              <HealthBadge health={h} />
              {d.tags.map((tag) => <span key={tag} className="tag">{tag}</span>)}
              <span className="text-xs text-muted-foreground">{t("domainReport.checked", { date: checked ? relativeDays(new Date(checked)) : t("common.never") })}</span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" render={<a href={`https://${d.name}`} target="_blank" rel="noreferrer" />} nativeButton={false}>
              <IconExternalLink /> {t("domainReport.visit")}
            </Button>
            <Button variant="outline" size="sm" render={<Link to={`/entities/ent_dom_${encodeURIComponent(d.id)}`} />} nativeButton={false}>
              <IconGitCompare /> Entity &amp; changes
            </Button>
            <Button variant="outline" size="sm" onClick={exportJSON}>
              <IconDownload /> {t("common.export")}
            </Button>
            <Button size="sm" disabled={refresh.isPending} onClick={() => refresh.mutate(d.name)}>
              <IconRefresh /> {t("domainReport.recheck")}
            </Button>
          </div>
        </header>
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
        <Section id="registration" title={t("domainReport.sectionRegistration")} description={`${str(registration.source) === "whois" ? t("registration.whoisFallback") : t("registration.rdapViaIana")}`} actions={<div className="flex gap-1"><Button variant="ghost" size="sm" onClick={() => setThresholdsOpen(true)}>{t("domainReport.thresholds")}</Button><Button variant="ghost" size="sm" onClick={() => setRawOpen(true)}>{t("domainReport.rawData")}</Button></div>}>
          <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <KeyValue label={t("registration.registrar")} value={report.providers.registrar ?? str(registration.registrar) ?? "-"} />
            <KeyValue label={t("registration.registered")} value={formatDate(registeredAt)} />
            <KeyValue label={t("domainReport.expires")} value={formatDate(expiry)} trailing={<ToneText tone={expiryTone(expiry)} className="text-xs font-medium">{relativeDays(expiry)}</ToneText>} />
            <KeyValue label={t("registration.updated")} value={formatDate(updatedAt)} />
            <KeyValue label={t("registration.autoRenew")} value={renew == null ? t("common.unknown") : renew ? t("common.on") : t("common.off")} trailing={renew === false && <ToneText tone="orange" className="text-xs">{t("registration.renewManually")}</ToneText>} />
            <KeyValue label={t("registration.dnssec")} value={dnssec ? t("registration.signed") : t("registration.unsigned")} trailing={dnssec ? <IconShieldCheck className="size-4 text-success-foreground" aria-hidden /> : null} />
            <KeyValue label={t("registration.status")} value={status.length ? status.join(", ") : "-"} mono />
            <KeyValue label={t("registration.nameservers")} value={nameservers.length ? nameservers.join(", ") : "-"} mono />
          </dl>
        </Section>

        <Section id="dns" title={t("domainReport.sectionDNS")} description={t("dns.resolver", { resolver: str(dns.resolver) ?? "configured system resolver" })}>
          {records.length === 0 ? <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">{t("dns.noSnapshot")}</p> : (
            <div className="grid gap-5 lg:grid-cols-2">{groups.map(([type, recs]) => <DnsGroup key={type} type={type} records={recs} />)}</div>
          )}
        </Section>

        <Section id="certificates" title={t("domainReport.sectionCertificates")} description={t("certificates.desc")}>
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
            {chain.length === 0 && !certExpiry && <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">{t("certificates.noSnapshot")}</p>}
          </div>
          <div className="mt-3 flex flex-wrap gap-1.5">{strArr(tls.sans).map((s) => <span key={s} className="tag mono">{s}</span>)}</div>
        </Section>

        <Section id="hosting" title={t("domainReport.sectionHosting")} description={t("hosting.desc")}>
          <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
            <KeyValue label={t("hosting.ipAddress")} value={firstIP} mono trailing={firstIP !== "-" && <CopyButton value={firstIP} />} />
            <KeyValue label={t("hosting.network")} value={network} />
            <KeyValue label={t("hosting.location")} value={location} />
            <KeyValue label={t("hosting.hosting")} value={report.providers.hosting ?? str(hosting.provider) ?? "-"} />
            <KeyValue label={t("hosting.dnsProvider")} value={report.providers.dns ?? "-"} />
            <KeyValue label={t("hosting.email")} value={report.providers.email ?? "-"} />
          </dl>
          <HostingMap hosting={hosting} />
        </Section>

        <Section id="headers" title={t("domainReport.sectionHeaders")} description={t("headers.desc", { url: str(headers.url) ?? `https://${d.name}` })}>
          <div className="grid gap-4 md:grid-cols-[10rem_1fr]">
            <div className="flex flex-col items-center justify-center rounded-lg border bg-background/60 p-5">
              <div className="text-5xl font-semibold tracking-tight">{grade}</div>
              <div className="mt-1 text-xs text-muted-foreground">{t("headers.securityGrade")}</div>
            </div>
            <div className="divide-y rounded-lg border bg-background/60">
              {Object.keys(securityHeaders).length === 0 ? (
                <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">{t("headers.noSnapshot")}</p>
              ) : (
                Object.entries(securityHeaders).map(([header, present]) => (
                  <div key={header} className="flex items-center gap-3 px-4 py-2.5 text-[13px]">
                    {present ? <IconCheck className="size-4 shrink-0 text-success-foreground" aria-label={t("domainReport.present")} /> : <IconX className="size-4 shrink-0 text-danger-foreground" aria-label={t("domainReport.missing")} />}
                    <span className="w-52 shrink-0 font-mono">{header}</span>
                    <span className={cn("min-w-0 truncate font-mono text-xs", present ? "text-muted-foreground" : "text-danger-foreground")}>{present ? str(responseHeaders[header]) ?? t("domainReport.present") : t("domainReport.missing")}</span>
                  </div>
                ))
              )}
            </div>
          </div>
        </Section>

        <Section id="seo" title={t("domainReport.sectionSEO")} description={t("seo.desc")}>
          {report.snapshots.seo?.state === "confirmed" ? (
            <div className="space-y-4">
              <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                <KeyValue label={t("seo.title")} value={str(seo.title) ?? "-"} mono trailing={str(seo.title) ? <span className="text-xs text-muted-foreground">{[...(str(seo.title) ?? "")].length} {t("seo.chars")}</span> : null} />
                <KeyValue label={t("seo.description")} value={str(seo.description) ?? "-"} mono trailing={str(seo.description) ? <span className="text-xs text-muted-foreground">{[...(str(seo.description) ?? "")].length} {t("seo.chars")}</span> : null} />
                <KeyValue label={t("seo.canonical")} value={str(seo.canonical) ?? "-"} mono />
                <KeyValue label={t("seo.twitterCard")} value={str(seo.twitterCard) ?? "-"} mono />
              </dl>
              <div className="divide-y rounded-lg border bg-background/60">
                {seoChecks.map((check) => (
                  <div key={check.label} className="flex items-center gap-2 px-3 py-2 text-[13px]">
                    {check.ok ? <IconCheck className="size-4 shrink-0 text-success-foreground" aria-hidden /> : <IconX className="size-4 shrink-0 text-danger-foreground" aria-hidden />}
                    <span className="shrink-0 font-medium">{check.label}</span>
                    <span className="min-w-0 flex-1 truncate text-right font-mono text-xs text-muted-foreground" title={check.value ?? undefined}>{check.value ?? t("domainReport.missing")}</span>
                  </div>
                ))}
              </div>
              <SocialPreview seo={seo} />
              {str(seo.sitemapUrl) && <dl><KeyValue label={t("seo.sitemapUrl")} value={str(seo.sitemapUrl) ?? "-"} mono /></dl>}
              {str(seo.robotsSnippet) && (
                <pre className="max-h-40 overflow-auto rounded-lg border bg-background/60 p-3 font-mono text-xs whitespace-pre-wrap" role="region" aria-label="Robots.txt snippet" tabIndex={0}>{str(seo.robotsSnippet)}</pre>
              )}
            </div>
          ) : (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">{t("seo.noSnapshot")}</p>
          )}
        </Section>

        <Section id="subdomains" title={t("domainReport.sectionSubdomains")} description={t("subdomains.desc")} actions={<Button variant="outline" size="sm" disabled={discover.isPending} onClick={() => discover.mutate(d.name)}>{t("subdomains.discover")}</Button>}>
          {subdomains.length === 0 ? (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">{t("subdomains.none")}</p>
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

        <Section id="monitors" title={t("domainReport.sectionMonitors")} description={t("monitors.desc")} actions={<Button variant="outline" size="sm" render={<Link to="/monitors?add=1" />} nativeButton={false}>{t("domainReport.addMonitor")}</Button>}>
          {linked.length === 0 ? (
            <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">{t("monitors.noMonitorsYet")}</p>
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
                  <UptimeStrip bars={historyBars(m.history, 45)} height={24} label={(i) => `${45 - i} days ago`} />
                </Link>
              ))}
            </div>
          )}
        </Section>

        <Section id="changes" title={t("domainReport.sectionChanges")} description={t("changes.desc")}>
          <ol className="relative space-y-4 border-l pl-4">
            {domainChanges.map((c) => (
              <li key={c.id} className="relative">
                <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/50" />
                <div className="text-[13px]"><span className="tag mr-2">{c.section}</span>{c.path} {t("changes.changed")}</div>
                <div className="mt-0.5 text-xs text-muted-foreground">{formatDate(parseDate(c.confirmedAt))}</div>
              </li>
            ))}
            <li className="relative">
              <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/30" />
              <div className="text-[13px]">{t("changes.domainAdded")}</div>
              <div className="mt-0.5 text-xs text-muted-foreground">{formatDate(parseDate(d.createdAt))}</div>
            </li>
          </ol>
        </Section>
      </div>
      <RawDialog title={`${d.name} ${t("domainReport.registrationData")}`} value={rawRegistration} open={rawOpen} onOpenChange={setRawOpen} />
      <ThresholdDialog report={report} open={thresholdsOpen} onOpenChange={setThresholdsOpen} />
    </div>
  );
}
