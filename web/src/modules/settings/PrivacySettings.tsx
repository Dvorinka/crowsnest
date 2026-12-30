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
import { useTranslate } from "@/lib/i18n";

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

function statusLabel(status: string, t: (key: string) => string) {
  switch (status) {
    case "completed":
      return t("settings.privacyStatusCompleted");
    case "done":
      return t("settings.privacyStatusDone");
    case "failed":
      return t("settings.privacyStatusFailed");
    case "partial":
      return t("settings.privacyStatusPartial");
    case "pending":
      return t("settings.privacyStatusPending");
    default:
      return status;
  }
}

function RequestCard({ request, onRetry, retrying }: { request: DeletionRequest; onRetry: (id: string) => void; retrying: boolean }) {
  const { t } = useTranslate();
  return (
    <article className="rounded-lg border border-line bg-background/60 p-4">
      <header className="mb-3 flex flex-wrap items-center gap-2">
        <span className={`pill ${statusTone(request.status) === "off" ? "" : statusTone(request.status)}`}>
          <Pennant status={statusTone(request.status)} size={11} />
          {statusLabel(request.status, t)}
        </span>
        <strong className="font-mono text-[13px]">{request.distinctId}</strong>
        <span className="sub">{t("settings.privacyRequestedBy", { by: request.requestedBy || "-", time: when(request.createdAt) })}</span>
        <span className="grow" />
        {(request.status === "partial" || request.status === "failed" || request.status === "pending") && (
          <Button size="sm" variant="outline" disabled={retrying} onClick={() => onRetry(request.id)}>
            <IconRefresh size={13} /> {t("settings.privacyRetry")}
          </Button>
        )}
      </header>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <th scope="col">{t("settings.privacyColStore")}</th>
              <th scope="col">{t("settings.privacyColStatus")}</th>
              <th scope="col" className="r">{t("settings.privacyColDeleted")}</th>
              <th scope="col">{t("settings.privacyColDetail")}</th>
            </tr>
          </thead>
          <tbody>
            {request.stores.map((store) => (
              <tr key={store.store}>
                <th scope="row" className="capitalize">{store.store}</th>
                <td>
                  <span className={`pill ${statusTone(store.status) === "off" ? "" : statusTone(store.status)}`}>
                    <Pennant status={statusTone(store.status)} size={11} />
                    {statusLabel(store.status, t)}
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
  const { t } = useTranslate();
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
      title={t("settings.privacyTitle")}
      description={t("settings.privacyDesc")}
    >
      <form className="mb-4 flex flex-wrap items-end gap-2" onSubmit={(e) => void submit(e)}>
        <label className="grid flex-1 gap-1.5 text-[13px] font-medium" style={{ minWidth: 220 }}>
          {t("settings.privacyDistinctId")}
          <Input
            value={distinctId}
            onChange={(event) => setDistinctId(event.target.value)}
            placeholder="user_123"
            maxLength={200}
            className="font-mono"
          />
        </label>
        <Button type="submit" disabled={!distinctId.trim() || create.isPending}>
          <IconTrash size={14} /> {create.isPending ? t("settings.privacyDeleting") : t("settings.privacyDelete")}
        </Button>
      </form>
      {create.error && (
        <p role="alert" className="mb-3 text-[13px] text-danger-foreground">
          {create.error instanceof Error ? create.error.message : t("settings.privacyCreateError")}
        </p>
      )}

      {query.isPending ? (
        <p className="empty-line" role="status">{t("settings.privacyLoading")}</p>
      ) : forbidden ? (
        <EmptyState icon={IconLock} title={t("settings.adminRequired")}>
          {t("settings.privacyAdminBody")}
        </EmptyState>
      ) : query.error ? (
        <div className="callout down" role="alert">
          <p style={{ margin: "0 0 8px" }}>
            {query.error instanceof Error ? query.error.message : t("settings.privacyLoadError")}
          </p>
          <Button type="button" size="sm" variant="outline" onClick={() => void query.refetch()}>
            <IconRefresh size={14} /> {t("common.tryAgain")}
          </Button>
        </div>
      ) : requests.length === 0 ? (
        <p className="empty-line">{t("settings.privacyEmpty")}</p>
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
