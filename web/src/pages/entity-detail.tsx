import { IconArrowLeft, IconGitCommit, IconLink, IconPlus } from "@tabler/icons-react";
import { useState } from "react";
import { Link, useParams } from "react-router";

import { useCreateChangeEvent, useEntity } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NotFound } from "@/pages/not-found";

function when(iso: string) {
  const m = minutesOf(iso);
  if (Math.floor(m / 1440) === 0) return hm(m);
  return new Date(iso).toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

function MarkDeployDialog({ entityId, open, onOpenChange }: { entityId: string; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { toast } = useApp();
  const create = useCreateChangeEvent();
  const [version, setVersion] = useState("");
  const [title, setTitle] = useState("");
  const [environment, setEnvironment] = useState("production");
  const submit = async () => {
    const cleanTitle = title.trim() || (version.trim() ? `Deploy ${version.trim()}` : "");
    if (!cleanTitle) return;
    await create.mutateAsync({
      entityId,
      kind: "deploy",
      title: cleanTitle,
      version: version.trim() || undefined,
      environment: environment.trim() || undefined,
    });
    toast("Deploy marker recorded", { tone: "up" });
    setVersion("");
    setTitle("");
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Mark deploy</DialogTitle>
          <DialogDescription>Record a deploy event attached to this entity. It appears on time charts.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            Version
            <Input value={version} onChange={(e) => setVersion(e.target.value)} placeholder="v1.2.3" className="font-mono" />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            Title (optional)
            <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Roll out connection pool fix" />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            Environment
            <Input value={environment} onChange={(e) => setEnvironment(e.target.value)} placeholder="production" className="font-mono" />
          </label>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={(!title.trim() && !version.trim()) || create.isPending} onClick={() => void submit()}>
            {create.isPending ? "Saving" : "Record deploy"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Entity detail: every link and recorded change event for one tracked entity. */
export function EntityDetailPage() {
  const { id } = useParams();
  const q = useEntity(id);
  const [markOpen, setMarkOpen] = useState(false);

  if (q.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (q.error) {
    if ((q.error as { status?: number }).status === 404) return <NotFound />;
    return <QueryState loading={false} error={q.error}>{null}</QueryState>;
  }
  const { entity, links, changes } = q.data;
  const attrs = Object.entries(entity.attrs ?? {});
  const domainName = entity.kind === "domain" ? entity.key : null;
  const monitorId = entity.kind === "monitor" ? entity.key : null;

  return (
    <div className="page">
      <Link to="/entities" className="back">
        <IconArrowLeft size={15} aria-hidden /> Entities
      </Link>
      <header className="ph">
        <div className="min-w-0">
          <div className="ph-t">
            <h1 className="truncate">{entity.name}</h1>
            <span className="tag">{entity.kind}</span>
          </div>
          <p className="ph-m">
            <span className="mono">{entity.key}</span>
            <span>first seen {when(entity.firstSeenAt)}, last seen {when(entity.lastSeenAt)}</span>
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          {domainName && <Link className="btn" to={`/domains/${encodeURIComponent(domainName)}`}>Open domain</Link>}
          {monitorId && <Link className="btn" to={`/monitors/${encodeURIComponent(monitorId)}`}>Open check</Link>}
          <Button onClick={() => setMarkOpen(true)}>
            <IconPlus size={15} /> Mark deploy
          </Button>
        </div>
      </header>

      <div className="grid2">
        <Card title="Change events" pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">No change events recorded for this entity yet.</p>
          ) : (
            <ul className="rows">
              {changes.map((c) => (
                <li key={c.id} className="row" style={{ cursor: "default" }}>
                  <span className="row-ico">
                    <IconGitCommit size={14} />
                  </span>
                  <span style={{ minWidth: 0 }}>
                    <span className="row-t">{c.title}</span>
                    <span className="sub">
                      {c.kind}
                      {c.version ? `, ${c.version}` : ""}
                      {c.environment ? `, ${c.environment}` : ""}
                    </span>
                  </span>
                  <span className="row-time">{when(c.occurredAt)}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <div className="stack">
          <Card title="Links" pad={false}>
            {links.length === 0 ? (
              <p className="empty-line">No linked entities yet.</p>
            ) : (
              <ul className="rows">
                {links.map((l) => {
                  const outgoing = l.fromId === entity.id;
                  const peerId = outgoing ? l.toId : l.fromId;
                  const peerName = outgoing ? l.toName || l.toId : l.fromName || l.fromId;
                  const peerKind = outgoing ? l.toKind : l.fromKind;
                  return (
                    <li key={`${l.fromId}:${l.toId}:${l.kind}`}>
                      <Link to={`/entities/${encodeURIComponent(peerId)}`} className="row">
                        <span className="row-ico">
                          <IconLink size={14} />
                        </span>
                        <span style={{ minWidth: 0 }}>
                          <span className="row-t">{peerName}</span>
                          <span className="sub">
                            {outgoing ? l.kind : `${l.kind} (incoming)`}
                            {peerKind ? `, ${peerKind}` : ""}
                          </span>
                        </span>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}
          </Card>

          <Card title="Attributes">
            {attrs.length === 0 ? (
              <p className="sub" style={{ margin: 0 }}>No attributes recorded.</p>
            ) : (
              <dl className="rows-kv m-0">
                {attrs.map(([k, v]) => (
                  <div key={k}>
                    <dt className="mono">{k}</dt>
                    <dd className="mono">{typeof v === "string" ? v : JSON.stringify(v)}</dd>
                  </div>
                ))}
              </dl>
            )}
          </Card>
        </div>
      </div>

      <MarkDeployDialog entityId={entity.id} open={markOpen} onOpenChange={setMarkOpen} />
    </div>
  );
}
