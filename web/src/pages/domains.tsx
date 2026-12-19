import {
  IconDots,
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
import { daysUntil, domains, healthOf, type Domain, type Health } from "@/fixtures";
import { formatDate, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";

const FILTERS: { key: "all" | Health | "attention"; label: string }[] = [
  { key: "all", label: "All" },
  { key: "attention", label: "Needs attention" },
  { key: "healthy", label: "Healthy" },
  { key: "unverified", label: "Unverified" },
];

const matches = (d: Domain, f: (typeof FILTERS)[number]["key"]) =>
  f === "all" || (f === "attention" ? ["soon", "critical", "expired"].includes(healthOf(d)) : healthOf(d) === f);

function Expiry({ date }: { date: Date }) {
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

function RowMenu({ d }: { d: Domain }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={`Actions for ${d.name}`} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem render={<a href={`https://${d.name}`} target="_blank" rel="noreferrer" />}>
          <IconExternalLink /> Open website
        </DropdownMenuItem>
        <DropdownMenuItem>
          <IconRefresh /> Recheck now
        </DropdownMenuItem>
        <DropdownMenuItem>
          <IconTag /> Edit tags
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive">
          <IconTrash /> Archive
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function GridCard({ d, selected, selecting, onSelect }: { d: Domain; selected: boolean; selecting: boolean; onSelect: (v: boolean) => void }) {
  const h = healthOf(d);
  return (
    <div className={cn("group relative h-full transition-transform duration-100", selected && "scale-[1.01]")}>
      <div aria-hidden className={cn("pointer-events-none absolute inset-0 rounded-xl transition duration-150", selected ? "ring-2 ring-primary/60 ring-offset-2 ring-offset-background" : "ring-0")} />
      <Card className="relative flex h-full flex-col gap-0 overflow-hidden py-0">
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-20 h-52", GLOW[healthTone[h]])} />
        <div className="relative flex items-center gap-3 px-5 pt-5 pb-3">
          <div className="relative size-8 shrink-0">
            <Favicon domain={d.name} className={cn("size-8 rounded-md text-sm", selecting ? "hidden" : "group-focus-within:hidden group-hover:hidden")} />
            <Checkbox
              checked={selected}
              onCheckedChange={onSelect}
              aria-label={`Select ${d.name}`}
              className={cn("absolute top-1/2 left-1/2 size-5 -translate-x-1/2 -translate-y-1/2", selecting ? "flex" : "hidden group-focus-within:flex group-hover:flex")}
            />
          </div>
          <div className="min-w-0 flex-1">
            <Link to={`/domains/${d.name}`} className="block truncate font-mono text-base font-semibold hover:underline">
              {d.name}
            </Link>
            <div className="mt-1 flex flex-wrap items-center gap-1.5">
              <HealthBadge health={h} />
              {!d.autoRenew && d.verified && (
                <Badge variant="outline" className="text-muted-foreground">
                  Auto-renew off
                </Badge>
              )}
            </div>
          </div>
          <RowMenu d={d} />
        </div>
        <div className="relative flex flex-1 flex-col px-5 pb-5">
          {d.verified ? (
            <div className="space-y-2">
              <InfoRow label="Expires">
                <Expiry date={d.expiresAt} />
              </InfoRow>
              <InfoRow label="Certificate">
                <Expiry date={d.certExpiresAt} />
              </InfoRow>
              <InfoRow label="Registrar">{d.registrar}</InfoRow>
              <InfoRow label="DNS">{d.dns}</InfoRow>
              <InfoRow label="Hosting">{d.hosting}</InfoRow>
            </div>
          ) : (
            <>
              <p className="pt-2 text-[13px] text-muted-foreground">Verify ownership to start expiry and change alerts. Add a TXT record, an HTML file or a meta tag.</p>
              <div className="min-h-4 flex-1" />
              <Button className="mt-3 w-full" render={<Link to={`/domains/${d.name}`} />} nativeButton={false}>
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
  const [text, setText] = useState("");
  const names = text
    .split(/[\s,]+/)
    .map((s) => s.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, ""))
    .filter(Boolean);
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
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={!names.length} onClick={() => onOpenChange(false)}>
            Add {names.length || ""} {names.length === 1 ? "domain" : "domains"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function DomainsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");
  const [tag, setTag] = useState<string | null>(null);
  const [view, setView] = useState<"grid" | "table">("grid");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const tags = [...new Set(domains.flatMap((d) => d.tags))].sort();

  const list = useMemo(
    () =>
      domains
        .filter((d) => matches(d, filter) && (!tag || d.tags.includes(tag)) && d.name.includes(q.trim().toLowerCase()))
        .sort((a, b) => Math.min(daysUntil(a.expiresAt), daysUntil(a.certExpiresAt)) - Math.min(daysUntil(b.expiresAt), daysUntil(b.certExpiresAt))),
    [q, filter, tag],
  );
  const toggle = (name: string, on: boolean) =>
    setSelected((s) => {
      const n = new Set(s);
      if (on) n.add(name);
      else n.delete(name);
      return n;
    });
  const addOpen = params.get("add") === "1";

  return (
    <>
      <PageHeader
        title="Domains"
        description={`${domains.length} tracked, sorted by what expires first.`}
        actions={
          <Button size="sm" onClick={() => setParams({ add: "1" })}>
            <IconPlus /> Add domain
          </Button>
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
            <GridCard key={d.name} d={d} selected={selected.has(d.name)} selecting={selected.size > 0} onSelect={(v) => toggle(d.name, v)} />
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
                    checked={selected.size === list.length}
                    indeterminate={selected.size > 0 && selected.size < list.length}
                    onCheckedChange={(v) => setSelected(v ? new Set(list.map((d) => d.name)) : new Set())}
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
              {list.map((d) => (
                <tr
                  key={d.name}
                  onClick={(e) => (e.target as HTMLElement).closest("button,a,[role=checkbox]") || navigate(`/domains/${d.name}`)}
                  className={cn("cursor-pointer transition-colors hover:bg-muted/40 [&>td]:px-4 [&>td]:py-2.5", selected.has(d.name) && "bg-muted/60")}
                >
                  <td>
                    <Checkbox checked={selected.has(d.name)} onCheckedChange={(v) => toggle(d.name, v)} aria-label={`Select ${d.name}`} />
                  </td>
                  <td>
                    <Link to={`/domains/${d.name}`} className="inline-flex items-center gap-2 font-mono font-medium hover:underline">
                      <Favicon domain={d.name} /> {d.name}
                    </Link>
                  </td>
                  <td>
                    <HealthBadge health={healthOf(d)} />
                  </td>
                  <td className="whitespace-nowrap">{d.verified ? <Expiry date={d.expiresAt} /> : <span className="text-muted-foreground">-</span>}</td>
                  <td className="whitespace-nowrap">{d.verified ? <Expiry date={d.certExpiresAt} /> : <span className="text-muted-foreground">-</span>}</td>
                  <td>{d.registrar}</td>
                  <td>{d.dns}</td>
                  <td>
                    <div className="flex gap-1">
                      {d.tags.map((t) => (
                        <Badge key={t} variant="secondary">
                          {t}
                        </Badge>
                      ))}
                    </div>
                  </td>
                  <td className="text-right">
                    <RowMenu d={d} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      {selected.size > 0 && (
        <div className="fixed inset-x-0 bottom-6 z-30 flex justify-center px-4">
          <div className="flex items-center gap-2 rounded-xl border bg-popover p-2 pl-4 text-[13px] shadow-lg animate-in fade-in-0 slide-in-from-bottom-2">
            <span className="mr-2 font-medium">{selected.size} selected</span>
            <Button variant="outline" size="sm">
              <IconRefresh /> Recheck
            </Button>
            <Button variant="outline" size="sm">
              <IconTag /> Tag
            </Button>
            <Button variant="outline" size="sm" className="text-destructive">
              <IconTrash /> Archive
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Clear selection" onClick={() => setSelected(new Set())}>
              <IconX />
            </Button>
          </div>
        </div>
      )}

      <AddDomainDialog open={addOpen} onOpenChange={(o) => !o && setParams({})} />
    </>
  );
}
