import { Card } from "@/components/ui/card";

export function QueryState({ loading, error, children }: { loading: boolean; error: unknown; children: React.ReactNode }) {
  if (loading) {
    return (
      <div className="space-y-4" role="status" aria-live="polite" aria-label="Loading">
        <span className="sr-only">Loading…</span>
        {[0, 1, 2].map((i) => (
          <Card key={i} className="h-28 animate-pulse bg-muted/40 motion-reduce:animate-none" />
        ))}
      </div>
    );
  }
  if (error) {
    return (
      <Card role="alert" className="border-danger-border bg-danger/40 px-5 py-4 text-[13px] text-danger-foreground">
        {error instanceof Error ? error.message : "Could not load this view."}
      </Card>
    );
  }
  return <>{children}</>;
}
