import {
  IconDots,
  IconDownload,
  IconExternalLink,
  IconLayoutGrid,
  IconLayoutSidebarRightExpand,
  IconList,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconTag,
  IconTrash,
  IconWorld,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { useArchiveDomain, useCreateDomains, useDomains, usePatchDomain, useRefreshDomain, type DomainSummary } from "@/api/hooks";
import { CloudflarePanel } from "@/components/cloudflare-panel";
import { EmptyState, Seg } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { QueryState } from "@/components/query-state";
import { Favicon, HealthBadge, InfoRow, PageHeader, ToneText } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { daysUntil, formatDate, parseDate, relativeDays } from "@/lib/format";
import type { Health } from "@/lib/types";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/lib/i18n";

const FILTERS: { key: "all" | Health | "attention"; labelKey: string }[] = [
  { key: "all", labelKey: "domains.filterAll" },
  { key: "attention", labelKey: "domains.filterAttention" },
  { key: "healthy", labelKey: "domains.filterHealthy" },
  { key: "unverified", labelKey: "domains.filterUnverified" },
];

const matches = (d: DomainSummary, f: (typeof FILTERS)[number]["key"]) =>
  f === "all" || (f === "attention" ? ["soon", "critical", "expired"].includes(d.health) : d.health === f);

const autoRenew = (d: DomainSummary) => d.snapshots.registration?.data.autoRenew === true;

function Expiry({ date }: { date: Date | null }) {
  if (!date) return <span className="text-muted-foreground">-</span>;
  const n = daysUntil(date);
  const tone = n < 0 || n <= 14 ? "red" : n <= 45 ? "orange" : null;
  return (
    <span className="inline-flex items-center gap-1.5">
      <time dateTime={date.toISOString()}>{formatDate(date)}</time>
      {tone && (
        <ToneText tone={tone} className="text-[11px]">
          {relativeDays(date)}
        </ToneText>
      )}
    </span>
  );
}

function RowMenu({ d, onEditTags }: { d: DomainSummary; onEditTags: () => void }) {
  const { t } = useTranslate();
  const app = useApp();
  const refresh = useRefreshDomain();
  const archive = useArchiveDomain();
  const name = d.domain.name;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={t("domains.actions", { name })} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onClick={() => app.inspect(`domain:${name}`)}>
          <IconLayoutSidebarRightExpand /> Quick inspect
        </DropdownMenuItem>
        <DropdownMenuItem render={<a href={`https://${name}`} target="_blank" rel="noreferrer" />}>
          <IconExternalLink /> {t("domains.openWebsite")}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={refresh.isPending} onClick={() => refresh.mutate(name)}>
          <IconRefresh /> {t("domains.recheckNow")}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onEditTags}>
          <IconTag /> {t("domains.editTags")}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          onClick={async () => {
            if (await app.confirm({ title: t("domains.archiveConfirm", { name }), action: t("common.archive"), danger: true })) archive.mutate(name);
          }}
        >
          <IconTrash /> {t("common.archive")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function GridCard({ d, selected, selecting, kbActive, onSelect, onEditTags }: { d: DomainSummary; selected: boolean; selecting: boolean; kbActive?: boolean; onSelect: (v: boolean) => void; onEditTags: () => void }) {
  const { t } = useTranslate();
  const app = useApp();
  const name = d.domain.name;
  return (
    <section className={cn("card dom-card group", selected && "picked")} data-kb-active={kbActive ? "true" : undefined}>
      <header className="dom-h">
        <span className="dom-pick">
          <Favicon domain={name} className={cn("size-5 rounded-[5px] text-[11px]", selecting ? "hidden" : "group-focus-within:hidden group-hover:hidden")} />
          <Checkbox
            checked={selected}
            onCheckedChange={onSelect}
            aria-label={t("domains.select", { name })}
            className={cn("absolute inset-0 m-auto size-[18px]", selecting ? "flex" : "hidden group-focus-within:flex group-hover:flex")}
          />
        </span>
        <div className="min-w-0 flex-1">
          <Link to={`/domains/${name}`}>{name}</Link>
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
            <HealthBadge health={d.health} />
            {!autoRenew(d) && d.domain.verified && <span className="tag">{t("domains.autoRenewUnknown")}</span>}
          </div>
        </div>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`Inspect ${name}`}
          title="Inspect (i)"
          className="text-muted-foreground"
          onClick={() => app.inspect(`domain:${name}`)}
        >
          <IconLayoutSidebarRightExpand size={15} />
        </Button>
        <RowMenu d={d} onEditTags={onEditTags} />
      </header>
      <div className="card-b">
        {d.domain.verified ? (
          <dl className="rows-kv m-0">
            <InfoRow label={t("domains.expires")}>
              <Expiry date={parseDate(d.expiry)} />
            </InfoRow>
            <InfoRow label={t("domains.certificate")}>
              <Expiry date={parseDate(d.certExpiry)} />
            </InfoRow>
            <InfoRow label={t("domains.registrar")}>{d.providers.registrar ?? "-"}</InfoRow>
            <InfoRow label={t("domains.dns")}>{d.providers.dns ?? "-"}</InfoRow>
            <InfoRow label={t("domains.hosting")}>{d.providers.hosting ?? "-"}</InfoRow>
          </dl>
        ) : (
          <>
            <p className="m-0 py-2 text-[13px] text-text-3">{t("domains.verifyOwnership")}</p>
            <Button variant="outline" className="mt-2 w-full justify-center" render={<Link to={`/domains/${name}`} />} nativeButton={false}>
              {t("domains.completeVerification")}
            </Button>
          </>
        )}
      </div>
    </section>
  );
}

function AddDomainDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslate();
  const create = useCreateDomains();
  const [text, setText] = useState("");
  const names = text
    .split(/[\s,]+/)
    .map((s) => s.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, ""))
    .filter(Boolean);
  const rejected = create.data?.rejected ?? [];
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("domains.addDomain")}</DialogTitle>
          <DialogDescription>{t("domains.pasteDomains")}</DialogDescription>
        </DialogHeader>
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          rows={5}
          aria-label={t("domains.addDomain")}
          placeholder={"example.com\nhttps://shop.example.eu/path\nexample.dev, example.io"}
          className="input-area"
        />
        {names.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {names.map((n, i) => (
              <span key={i} className="tag">
                {n}
              </span>
            ))}
          </div>
        )}
        {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        {rejected.length > 0 && (
          <div className="callout warn">
            {rejected.map((r) => (
              <div key={r.input} className="font-mono">{r.input}: {r.reason}</div>
            ))}
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={!names.length || create.isPending}
            onClick={async () => {
              const result = await create.mutateAsync({ input: text, tags: [] });
              if (!result.rejected.length) {
                setText("");
                onOpenChange(false);
              }
            }}
          >
            {create.isPending ? t("common.creating") : names.length === 1 ? t("domains.addOneDomain") : t("domains.addDomains", { count: names.length })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function TagDialog({ item, onOpenChange }: { item: DomainSummary | null; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslate();
  const patch = usePatchDomain();
  const [text, setText] = useState("");
  const open = !!item;
  const name = item?.domain.name ?? "";
  useEffect(() => {
    setText(item?.domain.tags.join(", ") ?? "");
  }, [item]);
  const save = async () => {
    if (!item) return;
    const tags = [...new Set(text.split(/[\s,]+/).map((tag) => tag.trim().toLowerCase()).filter(Boolean))].sort();
    await patch.mutateAsync({ name, body: { tags } });
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("domains.editTags")}</DialogTitle>
          <DialogDescription>{name}</DialogDescription>
        </DialogHeader>
        <label className="grid gap-1.5 text-[13px] font-medium">{t("domains.editTags")}
          <Input id="tagInput" value={text} onChange={(e) => setText(e.target.value)} placeholder="personal, client, production" onKeyDown={(e) => e.key === "Enter" && void save()} />
        </label>
        {patch.error && <p className="text-[13px] text-danger-foreground">{patch.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={patch.isPending} onClick={() => void save()}>{t("common.save")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DomainsPage() {
  const { t } = useTranslate();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const app = useApp();
  const query = useDomains();
  const refresh = useRefreshDomain();
  const archive = useArchiveDomain();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");
  const [tag, setTag] = useState<string | null>(null);
  const [view, setView] = useState<"grid" | "table">("grid");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [tagging, setTagging] = useState<DomainSummary | null>(null);
  const [kbIndex, setKbIndex] = useState<number>(-1);

  const domains = query.data ?? [];
  const tags = [...new Set(domains.flatMap((d) => d.domain.tags))].sort();
  const expiryTime = (d: DomainSummary) => Math.min(daysUntil(parseDate(d.expiry)), daysUntil(parseDate(d.certExpiry)));

  const list = useMemo(
    () =>
      domains
        .filter((d) => matches(d, filter) && (!tag || d.domain.tags.includes(tag)) && d.domain.name.includes(q.trim().toLowerCase()))
        .sort((a, b) => expiryTime(a) - expiryTime(b)),
    [domains, q, filter, tag],
  );

  useEffect(() => {
    setKbIndex((i) => (i >= list.length ? Math.max(-1, list.length - 1) : i));
  }, [list.length]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!list.length) return;
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, select, [contenteditable]") || e.ctrlKey || e.metaKey || e.altKey || document.querySelector("dialog[open], [role=dialog]")) return;
      if (e.key === "j") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? 0 : Math.min(list.length - 1, i + 1)));
      } else if (e.key === "k") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? list.length - 1 : Math.max(0, i - 1)));
      } else if (e.key === "Enter" && kbIndex >= 0 && list[kbIndex] && !el.closest("button, a")) {
        e.preventDefault();
        navigate(`/domains/${list[kbIndex].domain.name}`);
      } else if (e.key === "i" && kbIndex >= 0 && list[kbIndex]) {
        e.preventDefault();
        app.inspect(`domain:${list[kbIndex].domain.name}`);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [list, kbIndex, navigate, app]);

  if (query.isPending || query.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("domains.title")}</h1>
        <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>
      </div>
    );
  }
  const toggle = (name: string, on: boolean) =>
    setSelected((s) => {
      const n = new Set(s);
      if (on) n.add(name);
      else n.delete(name);
      return n;
    });
  const addOpen = params.get("add") === "1";

  const bulkRecheck = async () => {
    await Promise.all([...selected].map((name) => refresh.mutateAsync(name)));
    setSelected(new Set());
  };
  const bulkArchive = async () => {
    if (!(await app.confirm({ title: t("domains.archiveBulk", { count: selected.size }), action: t("common.archive"), danger: true }))) return;
    await Promise.all([...selected].map((name) => archive.mutateAsync(name)));
    setSelected(new Set());
  };

  return (
    <div className="page">
      <PageHeader
        title={t("domains.title")}
        description={t("domains.description", { count: domains.length })}
        actions={
          <>
            <Button variant="outline" render={<a href="/api/v1/export?format=csv" />} nativeButton={false}>
              <IconDownload /> {t("domains.exportCSV")}
            </Button>
            <Button onClick={() => setParams({ add: "1" })}>
              <IconPlus /> {t("domains.addDomain")}
            </Button>
          </>
        }
      />

      <CloudflarePanel />

      <div className="bar">
        <label className="input" style={{ width: 260, maxWidth: "100%" }}>
          <IconSearch size={15} aria-hidden />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("domains.filter")} aria-label={t("domains.filter")} />
        </label>
        <Seg
          label={t("domains.healthFilter")}
          value={filter}
          onChange={setFilter}
          items={FILTERS.map((f) => ({
            value: f.key,
            label: (
              <>
                {t(f.labelKey)} <span className="text-text-3">{domains.filter((d) => matches(d, f.key)).length}</span>
              </>
            ),
          }))}
        />
        {tags.length > 0 && (
          <DropdownMenu>
            <DropdownMenuTrigger render={<Button variant="outline" aria-label={t("common.tag")} />}>
              <IconTag /> {tag ?? t("common.tag")}
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem onClick={() => setTag(null)}>{t("common.any")}</DropdownMenuItem>
              <DropdownMenuSeparator />
              {tags.map((tagItem) => (
                <DropdownMenuItem key={tagItem} onClick={() => setTag(tagItem)}>
                  {tagItem}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
        <span className="grow" />
        <Seg
          label={t("common.view")}
          value={view}
          onChange={setView}
          items={[
            { value: "grid", label: <IconLayoutGrid size={15} aria-hidden />, ariaLabel: t("domains.gridView") },
            { value: "table", label: <IconList size={15} aria-hidden />, ariaLabel: t("domains.tableView") },
          ]}
        />
      </div>

      {list.length === 0 ? (
        <section className="card">
          <EmptyState
            icon={IconWorld}
            title={domains.length ? t("domains.noDomains") : t("domains.noDomainsYet")}
            action={
              domains.length ? (
                <button type="button" className="btn" onClick={() => { setQ(""); setFilter("all"); setTag(null); }}>
                  {t("domains.resetFilters")}
                </button>
              ) : (
                <button type="button" className="btn pri" onClick={() => setParams({ add: "1" })}>
                  <IconPlus size={15} /> {t("domains.addDomain")}
                </button>
              )
            }
          >
            {domains.length ? null : t("domains.noDomainsYetDesc")}
          </EmptyState>
        </section>
      ) : view === "grid" ? (
        <div className="dom-grid">
          {list.map((d, idx) => (
            <GridCard key={d.domain.name} d={d} selected={selected.has(d.domain.name)} selecting={selected.size > 0} kbActive={idx === kbIndex} onSelect={(v) => toggle(d.domain.name, v)} onEditTags={() => setTagging(d)} />
          ))}
        </div>
      ) : (
        <section className="card">
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col" style={{ width: 40 }}>
                    <Checkbox
                      aria-label={t("common.selectAll")}
                      checked={selected.size === list.length && list.length > 0}
                      indeterminate={selected.size > 0 && selected.size < list.length}
                      onCheckedChange={(v) => setSelected(v ? new Set(list.map((d) => d.domain.name)) : new Set())}
                    />
                  </th>
                  <th scope="col">{t("common.domain")}</th>
                  <th scope="col">{t("common.health")}</th>
                  <th scope="col">{t("domains.expires")}</th>
                  <th scope="col" className="hide-sm">{t("domains.certificate")}</th>
                  <th scope="col" className="hide-sm">{t("domains.registrar")}</th>
                  <th scope="col" className="hide-sm">{t("domains.dns")}</th>
                  <th scope="col" className="hide-sm">{t("common.tags")}</th>
                  <th scope="col"><span className="sr-only">{t("common.actions")}</span></th>
                </tr>
              </thead>
              <tbody>
                {list.map((d, idx) => {
                  const name = d.domain.name;
                  return (
                    <tr
                      key={name}
                      data-kb-active={idx === kbIndex ? "true" : undefined}
                      onClick={(e) => (e.target as HTMLElement).closest("button,a,[role=checkbox]") || navigate(`/domains/${name}`)}
                      className={cn("click", selected.has(name) && "picked")}
                    >
                      <td>
                        <Checkbox checked={selected.has(name)} onCheckedChange={(v) => toggle(name, v)} aria-label={t("domains.select", { name })} />
                      </td>
                      <td>
                        <Link to={`/domains/${name}`} className="cellx mono" style={{ color: "inherit", textDecoration: "none" }}>
                          <Favicon domain={name} /> <b>{name}</b>
                        </Link>
                      </td>
                      <td>
                        <HealthBadge health={d.health} />
                      </td>
                      <td className="nowrap">{d.domain.verified ? <Expiry date={parseDate(d.expiry)} /> : <span className="dim">-</span>}</td>
                      <td className="nowrap hide-sm">{d.domain.verified ? <Expiry date={parseDate(d.certExpiry)} /> : <span className="dim">-</span>}</td>
                      <td className="hide-sm">{d.providers.registrar ?? "-"}</td>
                      <td className="hide-sm">{d.providers.dns ?? "-"}</td>
                      <td className="hide-sm">
                        <div className="flex gap-1">
                          {d.domain.tags.map((tagItem) => (
                            <span key={tagItem} className="tag">
                              {tagItem}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="r">
                        <RowMenu d={d} onEditTags={() => setTagging(d)} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {selected.size > 0 && (
        <div className="selbar">
          <div>
            <span className="mr-2 font-medium">{t("domains.selected", { count: selected.size })}</span>
            <Button variant="outline" size="sm" disabled={refresh.isPending} onClick={() => void bulkRecheck()}>
              <IconRefresh /> {t("domains.recheck")}
            </Button>
            <Button variant="destructive" size="sm" disabled={archive.isPending} onClick={() => void bulkArchive()}>
              <IconTrash /> {t("common.archive")}
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("domains.clearSelection")} onClick={() => setSelected(new Set())}>
              <IconX />
            </Button>
          </div>
        </div>
      )}

      <AddDomainDialog open={addOpen} onOpenChange={(o) => !o && setParams({})} />
      <TagDialog item={tagging} onOpenChange={(open) => !open && setTagging(null)} />
    </div>
  );
}
