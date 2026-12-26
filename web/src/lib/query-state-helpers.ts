// Pure copy for QueryState error callouts. No runtime imports.

export const DEFAULT_QUERY_ERROR_HELP = "Check that the server is reachable and your session has access, then try again.";

export function queryErrorCopy(error: unknown, help?: string): { message: string; help: string } {
  const message = error instanceof Error && error.message ? error.message : "Could not load this view.";
  return { message, help: help?.trim() || DEFAULT_QUERY_ERROR_HELP };
}
