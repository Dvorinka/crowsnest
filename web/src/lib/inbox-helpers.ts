// Pure helpers for Inbox empty and summary copy. No runtime imports except the
// pure translator bridge.

import { pluralCategory, tr, type Translate } from "./translate.ts";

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

export function inboxEmptyLine(filtered: boolean, t?: Translate): string {
  return filtered
    ? tr(t, "inbox.emptyFiltered", "No conversations match these filters.")
    : tr(
      t,
      "inbox.emptyNone",
      "No conversations yet. Reports from the browser snippet, Sentry feedback, email or the API arrive here.",
    );
}

export function inboxSummaryText(input: InboxSummaryInput, t?: Translate): string {
  if (input.pending) return tr(t, "inbox.loadingConversations", "Loading conversations...");
  if (input.error) return tr(t, "inbox.loadConversationsError", "Could not load conversations.");
  if (input.count === 0) return inboxEmptyLine(input.filtered, t);
  const open = input.open > 0 ? tr(t, "inbox.summaryOpen", ", {{count}} open", { count: input.open }) : "";
  let missed = "";
  if (input.misses > 0) {
    missed = input.misses === 1
      ? tr(t, "inbox.summaryMissedOne", ", 1 missed target")
      : pluralCategory(input.misses) === "few"
        ? tr(t, "inbox.summaryMissedFew", ", {{count}} missed targets", { count: input.misses })
        : tr(t, "inbox.summaryMissedMany", ", {{count}} missed targets", { count: input.misses });
  }
  const vars = { count: input.count, open, missed };
  const category = pluralCategory(input.count);
  if (category === "one") return tr(t, "inbox.summaryOne", "1 conversation{{open}}{{missed}}.", vars);
  if (category === "few") return tr(t, "inbox.summaryFew", "{{count}} conversations{{open}}{{missed}}.", vars);
  return tr(t, "inbox.summaryMany", "{{count}} conversations{{open}}{{missed}}.", vars);
}
