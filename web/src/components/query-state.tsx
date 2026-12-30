import { IconRefresh } from "@tabler/icons-react";

import { Button } from "@/components/ui/button";
import { useTranslate } from "@/lib/i18n";
import { DEFAULT_QUERY_ERROR_HELP, queryErrorCopy } from "@/lib/query-state-helpers";

export function QueryState({
  loading,
  error,
  onRetry,
  help,
  retryLabel,
  children,
}: {
  loading: boolean;
  error: unknown;
  onRetry?: () => void;
  help?: string;
  retryLabel?: string;
  children: React.ReactNode;
}) {
  const { t } = useTranslate();
  if (loading) {
    return (
      <div className="page skel-page w-full min-w-0" role="status" aria-live="polite" aria-label={t("components.queryState.loading")}>
        <span className="sr-only">{t("components.queryState.loadingText")}</span>
        <div className="space-y-2">
          <div className="skel-bar h-7 w-48 max-w-full" />
          <div className="skel-bar h-4 w-80 max-w-full" />
        </div>
        <section className="card overflow-hidden" aria-hidden="true">
          <div className="flex items-start gap-4 px-5 py-6 sm:px-7">
            <div className="skel-bar size-14 shrink-0 rounded-[14px]" />
            <div className="min-w-0 flex-1 space-y-2.5 pt-1">
              <div className="skel-bar h-8 w-72 max-w-full" />
              <div className="skel-bar h-4 w-96 max-w-full" />
              <div className="flex flex-wrap gap-2 pt-2">
                <div className="skel-bar h-8 w-32 max-w-full rounded-[8px]" />
                <div className="skel-bar h-8 w-28 max-w-full rounded-[8px]" />
              </div>
            </div>
          </div>
          <div className="vitals-strip">
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className="vital-cell gap-2">
                <div className="skel-bar h-3 w-16" />
                <div className="skel-bar h-5 w-14" />
                <div className="skel-bar h-3 w-20" />
              </div>
            ))}
          </div>
        </section>
        <section className="card overflow-hidden" aria-hidden="true">
          <div className="flex items-center justify-between border-b border-line px-4 py-3.5">
            <div className="skel-bar h-4 w-36" />
            <div className="skel-bar h-7 w-24 rounded-[8px]" />
          </div>
          <div className="divide-y divide-line">
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className="flex items-center gap-4 px-4 py-3.5">
                <div className="skel-bar size-4 shrink-0 rounded-[4px]" />
                <div className="skel-bar h-4 w-44 max-w-[40%]" />
                <div className="skel-bar ml-auto h-5 flex-1 max-w-md rounded-[4px]" />
                <div className="skel-bar h-4 w-12 shrink-0" />
              </div>
            ))}
          </div>
        </section>
      </div>
    );
  }
  if (error) {
    const copy = queryErrorCopy(error, help);
    const localized = {
      message: copy.message === "Could not load this view." ? t("components.queryState.couldNotLoad") : copy.message,
      help: copy.help === DEFAULT_QUERY_ERROR_HELP ? t("components.queryState.defaultHelp") : copy.help,
    };
    return (
      <div role="alert" className="callout down">
        <div className="grid gap-1.5">
          <strong className="font-medium">{localized.message}</strong>
          <p className="text-[13px] text-text-2">{localized.help}</p>
          {onRetry && (
            <div>
              <Button type="button" variant="outline" size="sm" onClick={onRetry}>
                <IconRefresh size={14} /> {retryLabel ?? t("components.queryState.retry")}
              </Button>
            </div>
          )}
        </div>
      </div>
    );
  }
  return <>{children}</>;
}
