import {
  IconDots,
  IconDownload,
  IconExternalLink,
  IconLayoutGrid,
  IconList,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconTag,
  IconTrash,
  IconX,
} from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { useArchiveDomain, useCreateDomains, useDomains, usePatchDomain, useRefreshDomain, type DomainSummary } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Favicon, GLOW, HealthBadge, healthTone, InfoRow, PageHeader, ToneText } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { daysUntil, formatDate, parseDate, relativeDays } from "@/lib/format";
import type { Health } from "@/lib/types";
import { cn } from "@/lib/utils";

const FILTERS: { key: "all" | Health | "attention"; label: string }[] = [
  { key: "all", label: "All" },
  { key: "attention", label: "Needs attention" },
  { key: "healthy", label: "Healthy" },
  { key: "unverified", label: "Unverified" },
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
  const refresh = useRefreshDomain();
  const archive = useArchiveDomain();
  const name = d.domain.name;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={`Actions for ${name}`} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem render={<a href={`https://${name}`} target="_blank" rel="noreferrer" />}>
          <IconExternalLink /> Open website
        </DropdownMenuItem>
        <DropdownMenuItem disabled={refresh.isPending} onClick={() => refresh.mutate(name)}>
          <IconRefresh /> Recheck now
        </DropdownMenuItem>
        <DropdownMenuItem onClick={onEditTags}>
          <IconTag /> Edit tags
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          onClick={() => {
            if (window.confirm(`Archive ${name}? It stops future checks and alerts.`)) archive.mutate(name);
          }}
        >
          <IconTrash /> Archive
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function GridCard({ d, selected, selecting, onSelect, onEditTags }: { d: DomainSummary; selected: boolean; selecting: boolean; onSelect: (v: boolean) => void; onEditTags: () => void }) {
  const h = d.health;
  const name = d.domain.name;
  const expiry = parseDate(d.expiry);
  const certExpiry = parseDate(d.certExpiry);
  return (
    <div className={cn("group relative h-full transition-transform duration-100", selected && "scale-[1.01]")}>
      <div aria-hidden className={cn("pointer-events-none absolute inset-0 rounded-xl transition duration-150", selected ? "ring-2 ring-primary/60 ring-offset-2 ring-offset-background" : "ring-0")} />
      <Card className="relative flex h-full flex-col gap-0 overflow-hidden py-0">
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-20 h-52", GLOW[healthTone[h]])} />
        <div className="relative flex items-center gap-3 px-5 pt-5 pb-3">
          <div className="relative size-8 shrink-0">
            <Favicon domain={name} className={cn("size-8 rounded-md text-sm", selecting ? "hidden" : "group-focus-within:hidden group-hover:hidden")} />
            <Checkbox
              checked={selected}
              onCheckedChange={onSelect}
              aria-label={`Select ${name}`}
              className={cn("absolute top-1/2 left-1/2 size-5 -translate-x-1/2 -translate-y-1/2", selecting ? "flex" : "hidden group-focus-within:flex group-hover:flex")}
            />
          </div>
          <div className="min-w-0 flex-1">
            <Link to={`/domains/${name}`} className="block truncate font-mono text-base font-semibold hover:underline">
              {name}
            </Link>
            <div className="mt-1 flex flex-wrap items-center gap-1.5">
              <HealthBadge health={h} />
              {!autoRenew(d) && d.domain.verified && (
                <Badge variant="outline" className="text-muted-foreground">
                  Auto-renew unknown
                </Badge>
              )}
            </div>
          </div>
          <RowMenu d={d} onEditTags={onEditTags} />
        </div>
        <div className="relative flex flex-1 flex-col px-5 pb-5">
          {d.domain.verified ? (
            <div className="space-y-2">
              <InfoRow label="Expires">
                <Expiry date={expiry} />
              </InfoRow>
              <InfoRow label="Certificate">
                <Expiry date={certExpiry} />
              </InfoRow>
              <InfoRow label="Registrar">{d.providers.registrar ?? "-"}</InfoRow>
              <InfoRow label="DNS">{d.providers.dns ?? "-"}</InfoRow>
              <InfoRow label="Hosting">{d.providers.hosting ?? "-"}</InfoRow>
            </div>
          ) : (
            <>
              <p className="pt-2 text-[13px] text-muted-foreground">Verify ownership to start expiry and change alerts. Add a TXT record, an HTML file or a meta tag.</p>
              <div className="min-h-4 flex-1" />
              <Button className="mt-3 w-full" render={<Link to={`/domains/${name}`} />} nativeButton={false}>
                Complete verification
              </Button>
            </>
          )}
        </div>
      </Card>
    </div>
  );
}

function AddDomainDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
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
          <DialogTitle>Add domains</DialogTitle>
          <DialogDescription>Paste one or more domains, URLs or a list. crowsnest normalises them and looks up registration, DNS, certificates and hosting.</DialogDescription>
        </DialogHeader>
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          rows={5}
          placeholder={"example.com\nhttps://shop.example.eu/path\nexample.dev, example.io"}
          className="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30"
        />
        {names.length > 0 && (
          <div className="flex flex-wrap gap-1.5">
            {names.map((n, i) => (
              <Badge key={i} variant="secondary" className="font-mono">
                {n}
              </Badge>
            ))}
          </div>
        )}
        {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        {rejected.length > 0 && (
          <div className="rounded-md border border-warning-border bg-warning px-3 py-2 text-[13px] text-warning-foreground">
            {rejected.map((r) => (
              <div key={r.input} className="font-mono">{r.input}: {r.reason}</div>
            ))}
          </div>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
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
            {create.isPending ? "Adding..." : `Add ${names.length || ""} ${names.length === 1 ? "domain" : "domains"}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function TagDialog({ item, onOpenChange }: { item: DomainSummary | null; onOpenChange: (open: boolean) => void }) {
  const patch = usePatchDomain();
  const [text, setText] = useState("");
  const open = !!item;
  const name = item?.domain.name ?? "";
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
          <DialogTitle>Edit tags</DialogTitle>
          <DialogDescription>{name}</DialogDescription>
        </DialogHeader>
        <Input
          defaultValue={item?.domain.tags.join(", ") ?? ""}
          onChange={(e) => setText(e.target.value)}
          placeholder="personal, client, production"
          onKeyDown={(e) => e.key === "Enter" && void save()}
        />
        {patch.error && <p className="text-[13px] text-danger-foreground">{patch.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={patch.isPending} onClick={() => void save()}>Save tags</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DomainsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const query = useDomains();
  const refresh = useRefreshDomain();
  const archive = useArchiveDomain();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");
  const [tag, setTag] = useState<string | null>(null);
  const [view, setView] = useState<"grid" | "table">("grid");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [tagging, setTagging] = useState<DomainSummary | null>(null);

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

  if (query.isPending || query.error) {
    return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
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
    if (!window.confirm(`Archive ${selected.size} selected domains? Future checks and alerts stop.`)) return;
    await Promise.all([...selected].map((name) => archive.mutateAsync(name)));
    setSelected(new Set());
  };

  return (
    <>
      <PageHeader
        title="Domains"
        description={`${domains.length} tracked, sorted by what expires first.`}
        actions={
          <>
            <Button variant="outline" size="sm" render={<a href="/api/v1/export?format=csv" />} nativeButton={false}>
              <IconDownload /> Export CSV
            </Button>
            <Button size="sm" onClick={() => setParams({ add: "1" })}>
              <IconPlus /> Add domain
            </Button>
          </>
        }
      />

      <div className="mb-5 flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-64">
          <IconSearch className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter domains" aria-label="Filter domains" className="h-8 pl-8" />
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="Health filter">
          {FILTERS.map((f) => (
            <button
              key={f.key}
              type="button"
              aria-pressed={filter === f.key}
              onClick={() => setFilter(f.key)}
              className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-full border px-3 text-[13px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground"
            >
              {f.label}
              <span className="text-xs opacity-70">{domains.filter((d) => matches(d, f.key)).length}</span>
            </button>
          ))}
        </div>
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button variant="outline" size="sm" className="rounded-full" />}>
            <IconTag /> {tag ?? "Tag"}
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem onClick={() => setTag(null)}>Any tag</DropdownMenuItem>
            <DropdownMenuSeparator />
            {tags.map((t) => (
              <DropdownMenuItem key={t} onClick={() => setTag(t)}>
                {t}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        <ToggleGroup value={[view]} onValueChange={(v) => v[0] && setView(v[0] as "grid" | "table")} variant="outline" size="sm" className="ml-auto" aria-label="View">
          <ToggleGroupItem value="grid" aria-label="Grid view">
            <IconLayoutGrid />
          </ToggleGroupItem>
          <ToggleGroupItem value="table" aria-label="Table view">
            <IconList />
          </ToggleGroupItem>
        </ToggleGroup>
      </div>

      {list.length === 0 ? (
        <Empty className="border">
          <EmptyHeader>
            <EmptyTitle>No domains match</EmptyTitle>
            <EmptyDescription>Clear the filters or add a domain.</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : view === "grid" ? (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {list.map((d) => (
            <GridCard key={d.domain.name} d={d} selected={selected.has(d.domain.name)} selecting={selected.size > 0} onSelect={(v) => toggle(d.domain.name, v)} onEditTags={() => setTagging(d)} />
          ))}
        </div>
      ) : (
        <Card className="overflow-x-auto py-0">
          <table className="w-full text-[13px]">
            <thead className="border-b text-left text-[10px] tracking-[0.08em] text-foreground/75 uppercase">
              <tr className="[&>th]:px-4 [&>th]:py-3 [&>th]:font-normal">
                <th className="w-10">
                  <Checkbox
                    aria-label="Select all"
                    checked={selected.size === list.length && list.length > 0}
                    indeterminate={selected.size > 0 && selected.size < list.length}
                    onCheckedChange={(v) => setSelected(v ? new Set(list.map((d) => d.domain.name)) : new Set())}
                  />
                </th>
                <th>Domain</th>
                <th>Health</th>
                <th>Expires</th>
                <th>Certificate</th>
                <th>Registrar</th>
                <th>DNS</th>
                <th>Tags</th>
                <th />
              </tr>
            </thead>
            <tbody className="divide-y">
              {list.map((d) => {
                const name = d.domain.name;
                return (
                  <tr
                    key={name}
                    onClick={(e) => (e.target as HTMLElement).closest("button,a,[role=checkbox]") || navigate(`/domains/${name}`)}
                    className={cn("cursor-pointer transition-colors hover:bg-muted/40 [&>td]:px-4 [&>td]:py-2.5", selected.has(name) && "bg-muted/60")}
                  >
                    <td>
                      <Checkbox checked={selected.has(name)} onCheckedChange={(v) => toggle(name, v)} aria-label={`Select ${name}`} />
                    </td>
                    <td>
                      <Link to={`/domains/${name}`} className="inline-flex items-center gap-2 font-mono font-medium hover:underline">
                        <Favicon domain={name} /> {name}
                      </Link>
                    </td>
                    <td>
                      <HealthBadge health={d.health} />
                    </td>
                    <td className="whitespace-nowrap">{d.domain.verified ? <Expiry date={parseDate(d.expiry)} /> : <span className="text-muted-foreground">-</span>}</td>
                    <td className="whitespace-nowrap">{d.domain.verified ? <Expiry date={parseDate(d.certExpiry)} /> : <span className="text-muted-foreground">-</span>}</td>
                    <td>{d.providers.registrar ?? "-"}</td>
                    <td>{d.providers.dns ?? "-"}</td>
                    <td>
                      <div className="flex gap-1">
                        {d.domain.tags.map((t) => (
                          <Badge key={t} variant="secondary">
                            {t}
                          </Badge>
                        ))}
                      </div>
                    </td>
                    <td className="text-right">
                      <RowMenu d={d} onEditTags={() => setTagging(d)} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </Card>
      )}

      {selected.size > 0 && (
        <div className="fixed inset-x-0 bottom-6 z-30 flex justify-center px-4">
          <div className="flex items-center gap-2 rounded-xl border bg-popover p-2 pl-4 text-[13px] shadow-lg animate-in fade-in-0 slide-in-from-bottom-2">
            <span className="mr-2 font-medium">{selected.size} selected</span>
            <Button variant="outline" size="sm" disabled={refresh.isPending} onClick={() => void bulkRecheck()}>
              <IconRefresh /> Recheck
            </Button>
            <Button variant="outline" size="sm" className="text-destructive" disabled={archive.isPending} onClick={() => void bulkArchive()}>
              <IconTrash /> Archive
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Clear selection" onClick={() => setSelected(new Set())}>
              <IconX />
            </Button>
          </div>
        </div>
      )}

      <AddDomainDialog open={addOpen} onOpenChange={(o) => !o && setParams({})} />
      <TagDialog item={tagging} onOpenChange={(open) => !open && setTagging(null)} />
    </>
  );
}
