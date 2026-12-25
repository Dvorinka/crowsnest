import { IconGitCommit, IconSearch } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { useEntities } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, Seg } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { Input } from "@/components/ui/input";

const KINDS = [
  { value: "", label: "All" },
  { value: "domain", label: "Domains" },
  { value: "monitor", label: "Checks" },
  { value: "service", label: "Services" },
  { value: "host", label: "Hosts" },
  { value: "container", label: "Containers" },
];

function seenLabel(iso: string) {
  const m = minutesOf(iso);
  if (Math.floor(m / 1440) === 0) return hm(m);
  return new Date(iso).toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

/** Entities directory: every tracked domain, check, service, host, and container in the selected project. */
export function EntitiesPage() {
  const [kind, setKind] = useState("");
  const [q, setQ] = useState("");
  const query = useEntities(kind || undefined);

  const items = useMemo(() => {
    const raw = query.data ?? [];
    const term = q.trim().toLowerCase();
    if (!term) return raw;
    return raw.filter((e) => e.name.toLowerCase().includes(term) || e.key.toLowerCase().includes(term) || e.kind.toLowerCase().includes(term));
  }, [query.data, q]);

  return (
    <div className="page">
      <header className="ph">
        <div>
          <h1>Entities</h1>
          <p>Every tracked domain, check, service, host, and container in this project, linked across signals.</p>
        </div>
      </header>

      <div className="flex flex-wrap items-center gap-3">
        <Seg label="Entity kind" items={KINDS} value={kind} onChange={setKind} />
        <span className="grow" />
        <div className="relative w-full max-w-[260px]">
          <IconSearch size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-text-3" aria-hidden />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter entities" aria-label="Filter entities" className="pl-8" />
        </div>
      </div>

      <Card pad={false}>
        <QueryState loading={query.isPending} error={query.error}>
          {items.length === 0 ? (
            <p className="empty-line">No entities match this filter yet.</p>
          ) : (
            <div className="tw">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col">Name</th>
                    <th scope="col">Kind</th>
                    <th scope="col" className="hide-sm">Key</th>
                    <th scope="col" className="r hide-sm">Last seen</th>
                    <th scope="col" className="r">History</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((e) => (
                    <tr key={e.id}>
                      <th scope="row">
                        <Link to={`/entities/${encodeURIComponent(e.id)}`} className="inline-flex min-h-6 items-center font-medium hover:underline">{e.name}</Link>
                      </th>
                      <td><span className="tag">{e.kind}</span></td>
                      <td className="mono hide-sm">{e.key}</td>
                      <td className="r hide-sm">{seenLabel(e.lastSeenAt)}</td>
                      <td className="r">
                        <Link to={`/entities/${encodeURIComponent(e.id)}`} className="inline-flex min-h-6 items-center gap-1 text-[13px] text-text-3 hover:text-foreground">
                          <IconGitCommit size={14} aria-hidden />
                          Open
                        </Link>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </QueryState>
      </Card>
    </div>
  );
}
