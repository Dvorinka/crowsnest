import { IconMapPin, IconPlus, IconSearch, IconX } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { byStatus, certDefs, count, domainDefs, entities, isProblem, type Entity } from "../entities";
import { useApp } from "../state";
import { Card, Pennant, Seg, StatusPill, Strip } from "../ui/kit";
import { SortTh, useSort } from "../ui/sort";

type Tab = "checks" | "domains" | "certs";
const fact = (e: Entity, label: string) => e.facts.find((f) => f[0] === label)?.[1] ?? "";

export function Edge() {
  const [tab, setTab] = useState<Tab>("checks");
  const cc = count("check");
  const cd = count("domain");
  const ct = count("cert");
  const tabs: { id: Tab; label: string; n: number; bad: number }[] = [
    { id: "checks", label: "Checks", n: cc.total, bad: cc.problems },
    { id: "domains", label: "Domains", n: cd.total, bad: cd.problems },
    { id: "certs", label: "Certificates", n: ct.total, bad: ct.problems },
  ];
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Domains and checks</h1>
          <p>Checkout is slow from all 3 regions. kestrel.co expires in 23 days with auto-renew off, and one certificate failed to renew. Everything else answers.</p>
        </div>
        <span className="grow" />
        <button type="button" className="btn pri">
          <IconPlus size={15} />
          Add check
        </button>
      </div>
      <div className="tabs" role="tablist" aria-label="Edge">
        {tabs.map((t) => (
          <button key={t.id} type="button" role="tab" id={`tab-${t.id}`} aria-controls={`panel-${t.id}`} aria-selected={tab === t.id} onClick={() => setTab(t.id)}>
            {t.label}
            <span>{t.n}</span>
            {t.bad > 0 && <i className="tab-flag" aria-label={`${t.bad} need you`} />}
          </button>
        ))}
      </div>
      <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`}>
        {tab === "checks" && <Checks />}
        {tab === "domains" && <Domains />}
        {tab === "certs" && <Certs />}
      </div>
    </div>
  );
}

function Checks() {
  const { inspect } = useApp();
  const [q, setQ] = useState("");
  const [only, setOnly] = useState<"all" | "problems">("all");
  const [order, setOrder] = useState<"status" | "name" | "slow">("status");
  const [all, setAll] = useState(false);
  const list = useMemo(() => {
    const s = q.trim().toLowerCase();
    let l = entities.filter((e) => e.kind === "check");
    if (only === "problems") l = l.filter(isProblem);
    if (s) l = l.filter((e) => e.name.toLowerCase().includes(s) || e.sub.toLowerCase().includes(s) || fact(e, "Type").toLowerCase().includes(s));
    const rt = (e: Entity) => (e.metric === "Response time" ? e.series[e.series.length - 1]! : -1);
    return [...l].sort(order === "name" ? (a, b) => a.name.localeCompare(b.name) : order === "slow" ? (a, b) => rt(b) - rt(a) : byStatus);
  }, [q, only, order]);
  const shown = all || q ? list : list.slice(0, 8);

  return (
    <Card pad={false}>
      <div className="toolbar">
        <label className="input" style={{ width: 280, maxWidth: "100%" }}>
          <IconSearch size={15} />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a check, URL or type" aria-label="Find a check" />
          {q && (
            <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} aria-label="Clear search" onClick={() => setQ("")}>
              <IconX size={13} />
            </button>
          )}
        </label>
        <Seg size="sm" label="Show" items={[{ value: "all", label: "All" }, { value: "problems", label: "Needs you" }]} value={only} onChange={setOnly} />
        <span className="grow" />
        <Seg size="sm" label="Sort" items={[{ value: "status", label: "Worst first" }, { value: "slow", label: "Slowest" }, { value: "name", label: "A to Z" }]} value={order} onChange={setOrder} />
      </div>
      <div className="checks-head" aria-hidden="true">
        <span>Check</span>
        <span>Last 90 days</span>
        <span>Uptime</span>
        <span>Now</span>
      </div>
      <ul className="checks">
        {shown.map((e) => (
          <li key={e.id} className="check" data-status={e.status}>
            <button type="button" className="check-main" onClick={() => inspect(e.id)}>
              <Pennant status={e.status} size={16} />
              <span style={{ minWidth: 0 }}>
                <b>{e.name}</b>
                <span className="sub mono check-url">{e.sub}</span>
                <span className="check-meta">
                  <span className="tag">{fact(e, "Type")}</span>
                  <span>
                    <IconMapPin size={12} />
                    {fact(e, "Regions")}
                  </span>
                </span>
              </span>
            </button>
            <Strip cells={e.days!} days h={24} />
            <span className="check-up">{fact(e, "Uptime, 90 days")}</span>
            <span className="check-now" data-status={e.status}>{e.value}</span>
          </li>
        ))}
        {shown.length === 0 && <li className="empty">No checks match. Clear the search or show all checks.</li>}
      </ul>
      {!q && list.length > 8 && (
        <button type="button" className="more" onClick={() => setAll((v) => !v)}>
          {all ? "Show the first 8" : `Show ${list.length - 8} more, all fine`}
        </button>
      )}
    </Card>
  );
}

function Domains() {
  const { inspect } = useApp();
  const rows = domainDefs.map(([name, registrar, days, dns, status = "up"]) => ({ name, registrar, days, dns, status }));
  const { sorted, sort, toggle } = useSort(rows, { key: "days", dir: 1 }, (r, k) => (k === "days" ? r.days : (r[k as "name"] as string)));
  return (
    <Card pad={false}>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <SortTh k="name" sort={sort} toggle={toggle} first={1} style={{ width: "28%" }}>Domain</SortTh>
              <SortTh k="registrar" sort={sort} toggle={toggle} first={1} className="hide-sm">Registrar</SortTh>
              <SortTh k="dns" sort={sort} toggle={toggle} first={1} className="hide-sm">DNS</SortTh>
              <th scope="col">Auto-renew</th>
              <SortTh k="days" sort={sort} toggle={toggle} first={1} className="r">Expires in</SortTh>
            </tr>
          </thead>
          <tbody>
            {sorted.map((r) => (
              <tr key={r.name} className="click" onClick={() => inspect(`domain:${r.name}`)}>
                <th scope="row">
                  <button type="button" className="cell-btn" onClick={(e) => { e.stopPropagation(); inspect(`domain:${r.name}`); }}>
                    <span className="cellx">
                      <Pennant status={r.status} size={14} />
                      <b>{r.name}</b>
                    </span>
                  </button>
                </th>
                <td className="hide-sm">{r.registrar}</td>
                <td className="hide-sm">{r.dns}</td>
                <td>{r.status === "warn" ? <StatusPill status="warn">Off</StatusPill> : <span className="dim">On</span>}</td>
                <td className="r">
                  <span className="days" data-soon={r.days <= 30 || undefined}>
                    <b>{r.days}</b> days
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

function Certs() {
  const { inspect } = useApp();
  const rows = certDefs.map(([name, issuer, days, status = "up"]) => ({ name, issuer, days, status }));
  const { sorted, sort, toggle } = useSort(rows, { key: "days", dir: 1 }, (r, k) => (k === "days" ? r.days : (r[k as "name"] as string)));
  return (
    <Card pad={false}>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <SortTh k="name" sort={sort} toggle={toggle} first={1} style={{ width: "34%" }}>Hostname</SortTh>
              <SortTh k="issuer" sort={sort} toggle={toggle} first={1} className="hide-sm">Issuer</SortTh>
              <th scope="col">Last renewal</th>
              <SortTh k="days" sort={sort} toggle={toggle} first={1} className="r">Expires in</SortTh>
            </tr>
          </thead>
          <tbody>
            {sorted.map((r) => (
              <tr key={r.name} className="click" onClick={() => inspect(`cert:${r.name}`)}>
                <th scope="row">
                  <button type="button" className="cell-btn" onClick={(e) => { e.stopPropagation(); inspect(`cert:${r.name}`); }}>
                    <span className="cellx">
                      <Pennant status={r.status} size={14} />
                      <b>{r.name}</b>
                    </span>
                  </button>
                </th>
                <td className="hide-sm">{r.issuer}</td>
                <td>{r.status === "warn" ? <StatusPill status="warn">Failed<span className="hide-sm"> at 03:00</span></StatusPill> : <span className="dim">Succeeded</span>}</td>
                <td className="r">
                  <span className="days" data-soon={r.days <= 14 || undefined}>
                    <b>{r.days}</b> days
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}
