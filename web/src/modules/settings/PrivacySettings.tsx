import { IconLock, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";

import { ApiError } from "@/api/client";
import {
  useCreatePrivacyDeletion,
  usePrivacyDeletions,
  useRetryPrivacyDeletion,
  type DeletionRequest,
} from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { EmptyState, Pennant, type Status } from "@/components/pennant/kit";
import { Section } from "@/components/status";

function statusTone(status: string): Status {
  if (status === "completed" || status === "done") return "up";
  if (status === "failed") return "down";
  if (status === "partial" || status === "pending") return "warn";
  return "off";
}

function when(iso: string | undefined): string {
  if (!iso) return "-";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function RequestCard({ request, onRetry, retrying }: { request: DeletionRequest; onRetry: (id: string) => void; retrying: boolean }) {
  return (
    <article className="rounded-lg border border-line bg-background/60 p-4">
      <header className="mb-3 flex flex-wrap items-center gap-2">
        <span className={`pill ${statusTone(request.status) === "off" ? "" : statusTone(request.status)}`}>
          <Pennant status={statusTone(request.status)} size={11} />
          {request.status}
        </span>
        <strong className="font-mono text-[13px]">{request.distinctId}</strong>
        <span className="sub">requested by {request.requestedBy || "-"} at {when(request.createdAt)}</span>
        <span className="grow" />
        {(request.status === "partial" || request.status === "failed" || request.status === "pending") && (
          <Button size="sm" variant="outline" disabled={retrying} onClick={() => onRetry(request.id)}>
            <IconRefresh size={13} /> Retry failed stores
          </Button>
        )}
      </header>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <th scope="col">Store</th>
              <th scope="col">Status</th>
              <th scope="col" className="r">Deleted</th>
              <th scope="col">Detail</th>
            </tr>
          </thead>
          <tbody>
            {request.stores.map((store) => (
              <tr key={store.store}>
                <th scope="row" className="capitalize">{store.store}</th>
                <td>
                  <span className={`pill ${statusTone(store.status) === "off" ? "" : statusTone(store.status)}`}>
                    <Pennant status={statusTone(store.status)} size={11} />
                    {store.status}
                  </span>
                </td>
                <td className="r tabular-nums">{store.deleted}</td>
                <td>
                  {store.detail || "-"}
                  {store.error ? <span className="block text-danger-foreground">{store.error}</span> : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </article>
  );
}

export function PrivacySettings() {
  const query = usePrivacyDeletions(true);
  const create = useCreatePrivacyDeletion();
  const retry = useRetryPrivacyDeletion();
  const [distinctId, setDistinctId] = useState("");
  const forbidden = query.error instanceof ApiError && query.error.status === 403;
  const requests = query.data ?? [];

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    const value = distinctId.trim();
    if (!value) return;
    try {
      await create.mutateAsync(value);
      setDistinctId("");
    } catch {
      // Mutation error renders below.
    }
  };

  return (
    <Section
      title="Privacy deletions"
      description="Delete one distinct ID across Postgres, ClickHouse, the TSDB and blobs. Stores run independently and show their own result; failed stores can be retried."
    >
      <form className="mb-4 flex flex-wrap items-end gap-2" onSubmit={(e) => void submit(e)}>
        <label className="grid flex-1 gap-1.5 text-[13px] font-medium" style={{ minWidth: 220 }}>
          Distinct ID
          <Input
            value={distinctId}
            onChange={(event) => setDistinctId(event.target.value)}
            placeholder="user_123"
            maxLength={200}
            className="font-mono"
          />
        </label>
        <Button type="submit" disabled={!distinctId.trim() || create.isPending}>
          <IconTrash size={14} /> {create.isPending ? "Deleting" : "Delete across stores"}
        </Button>
      </form>
      {create.error && (
        <p role="alert" className="mb-3 text-[13px] text-danger-foreground">
          {create.error instanceof Error ? create.error.message : "Could not create the deletion request."}
        </p>
      )}

      {query.isPending ? (
        <p className="empty-line" role="status">Loading deletion requests...</p>
      ) : forbidden ? (
        <EmptyState icon={IconLock} title="Admin access required">
          Only owners and admins can run privacy deletions for this project.
        </EmptyState>
      ) : query.error ? (
        <div className="callout down" role="alert">
          <p style={{ margin: "0 0 8px" }}>
            {query.error instanceof Error ? query.error.message : "Could not load deletion requests."}
          </p>
          <Button type="button" size="sm" variant="outline" onClick={() => void query.refetch()}>
            <IconRefresh size={14} /> Try again
          </Button>
        </div>
      ) : requests.length === 0 ? (
        <p className="empty-line">No deletion requests yet for this project.</p>
      ) : (
        <div className="grid gap-3">
          {requests.map((req) => (
            <RequestCard
              key={req.id}
              request={req}
              retrying={retry.isPending}
              onRetry={(id) => retry.mutate(id)}
            />
          ))}
        </div>
      )}
    </Section>
  );
}
