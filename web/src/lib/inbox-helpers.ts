// Pure helpers for Inbox empty and summary copy. No runtime imports.

export type InboxSummaryInput = {
  pending: boolean;
  error: boolean;
  count: number;
  open: number;
  misses: number;
  filtered: boolean;
};

export function inboxFiltered(query: string, view: string): boolean {
  return query.trim() !== "" || view !== "all";
}

export function inboxEmptyLine(filtered: boolean): string {
  return filtered
    ? "No conversations match these filters."
    : "No conversations yet. Reports from the browser snippet, Sentry feedback, email or the API arrive here.";
}

export function inboxSummaryText(input: InboxSummaryInput): string {
  if (input.pending) return "Loading conversations...";
  if (input.error) return "Could not load conversations.";
  if (input.count === 0) return inboxEmptyLine(input.filtered);
  const open = input.open > 0 ? `, ${input.open} open` : "";
  const missed = input.misses > 0 ? `, ${input.misses} missed target${input.misses === 1 ? "" : "s"}` : "";
  return `${input.count} ${input.count === 1 ? "conversation" : "conversations"}${open}${missed}.`;
}
