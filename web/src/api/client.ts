import createClient from "openapi-fetch";

import type { components, paths } from "@/api/schema";

export type Schema<Name extends keyof components["schemas"]> = components["schemas"][Name];

export const api = createClient<paths>({
  baseUrl: import.meta.env.VITE_API_URL ?? "/api/v1",
  credentials: "include",
});

const cookieValue = (name: string) =>
  document.cookie
    .split(";")
    .map((part) => part.trim())
    .find((part) => part.startsWith(`${name}=`))
    ?.slice(name.length + 1);

api.use({
  onRequest({ request }) {
    if (["GET", "HEAD", "OPTIONS"].includes(request.method)) return;
    const csrf = cookieValue("crowsnest_csrf");
    if (csrf) request.headers.set("X-Crowsnest-CSRF", decodeURIComponent(csrf));
  },
});

export class ApiError extends Error {
  code: string;
  requestId: string;
  status: number;

  constructor(status: number, error: unknown) {
    // SAFETY: the server contract wraps failures as ErrorResponse; unknown network errors are narrowed below.
    const body = error as { error?: { code?: string; message?: string; request_id?: string } } | undefined;
    super(body?.error?.message ?? `Request failed with HTTP ${status}`);
    this.code = body?.error?.code ?? "request_failed";
    this.requestId = body?.error?.request_id ?? "";
    this.status = status;
  }
}

export function throwOnError(error: unknown, response: Response) {
  if (error) throw new ApiError(response.status, error);
}

export function dateOrNull(value: string | null | undefined) {
  return value ? new Date(value) : null;
}
