export type IdentityCategory =
  | "database"
  | "queue"
  | "rpc"
  | "framework"
  | "language"
  | "cloud"
  | "genai"
  | "http"
  | "service";

export type CatalogEntry = {
  id: string;
  category: IdentityCategory;
  label: string;
  monogram: string;
  iconKind: "database" | "queue" | "rpc" | "code" | "cloud" | "sparkles" | "world" | "server";
  toneToken: string;
  license: string;
  trademarkStatus: string;
  aliases?: string[];
  hostPatterns?: string[];
};

/**
 * Single data-driven catalog shared by Traces waterfall, per-trace diagram,
 * and Service Map nodes. Uses Pennant CSS tokens only (never raw hex colours).
 * External logo marks are intentionally not bundled; monograms and Tabler icons
 * keep licensing clean and theme contrast deterministic.
 */
export const SPAN_IDENTITY_CATALOG: readonly CatalogEntry[] = [
  // Databases
  { id: "postgresql", category: "database", label: "PostgreSQL", monogram: "PG", iconKind: "database", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["postgres", "pgsql", "pg"] },
  { id: "mysql", category: "database", label: "MySQL", monogram: "MY", iconKind: "database", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["mariadb"] },
  { id: "redis", category: "database", label: "Redis", monogram: "RD", iconKind: "database", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["valkey", "dragonfly"] },
  { id: "sqlite", category: "database", label: "SQLite", monogram: "SQ", iconKind: "database", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "mongodb", category: "database", label: "MongoDB", monogram: "MG", iconKind: "database", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["mongo"] },
  { id: "clickhouse", category: "database", label: "ClickHouse", monogram: "CH", iconKind: "database", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "elasticsearch", category: "database", label: "Elasticsearch", monogram: "ES", iconKind: "database", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["opensearch"] },

  // Queues
  { id: "kafka", category: "queue", label: "Kafka", monogram: "KF", iconKind: "queue", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["redpanda"] },
  { id: "rabbitmq", category: "queue", label: "RabbitMQ", monogram: "RM", iconKind: "queue", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["amqp"] },
  { id: "nats", category: "queue", label: "NATS", monogram: "NT", iconKind: "queue", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "sqs", category: "queue", label: "AWS SQS", monogram: "QS", iconKind: "queue", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["aws_sqs"] },
  { id: "pubsub", category: "queue", label: "Pub/Sub", monogram: "PS", iconKind: "queue", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["gcp_pubsub"] },

  // RPC
  { id: "grpc", category: "rpc", label: "gRPC", monogram: "gR", iconKind: "rpc", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "connect", category: "rpc", label: "Connect RPC", monogram: "CN", iconKind: "rpc", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["connect_rpc"] },
  { id: "twirp", category: "rpc", label: "Twirp", monogram: "TW", iconKind: "rpc", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "jsonrpc", category: "rpc", label: "JSON-RPC", monogram: "JR", iconKind: "rpc", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "generic-protocol" },

  // Frameworks
  { id: "gin", category: "framework", label: "Gin", monogram: "GN", iconKind: "code", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "express", category: "framework", label: "Express", monogram: "EX", iconKind: "code", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "fastapi", category: "framework", label: "FastAPI", monogram: "FA", iconKind: "code", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "nextjs", category: "framework", label: "Next.js", monogram: "NX", iconKind: "code", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["next"] },
  { id: "django", category: "framework", label: "Django", monogram: "DJ", iconKind: "code", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "rails", category: "framework", label: "Rails", monogram: "RL", iconKind: "code", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "spring", category: "framework", label: "Spring", monogram: "SP", iconKind: "code", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only" },

  // Languages
  { id: "go", category: "language", label: "Go", monogram: "Go", iconKind: "code", toneToken: "var(--d4)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["golang"] },
  { id: "typescript", category: "language", label: "TypeScript", monogram: "TS", iconKind: "code", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["ts"] },
  { id: "javascript", category: "language", label: "JavaScript", monogram: "JS", iconKind: "code", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["node", "nodejs", "js"] },
  { id: "python", category: "language", label: "Python", monogram: "PY", iconKind: "code", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "rust", category: "language", label: "Rust", monogram: "RS", iconKind: "code", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "java", category: "language", label: "Java", monogram: "JV", iconKind: "code", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "dotnet", category: "language", label: ".NET", monogram: "DN", iconKind: "code", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["csharp", "c#"] },
  { id: "ruby", category: "language", label: "Ruby", monogram: "RB", iconKind: "code", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },
  { id: "php", category: "language", label: "PHP", monogram: "PH", iconKind: "code", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only" },

  // Cloud
  { id: "aws", category: "cloud", label: "AWS", monogram: "AW", iconKind: "cloud", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["amazonaws.com"] },
  { id: "gcp", category: "cloud", label: "Google Cloud", monogram: "GC", iconKind: "cloud", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["googleapis.com"] },
  { id: "azure", category: "cloud", label: "Azure", monogram: "AZ", iconKind: "cloud", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["azure.com", "windows.net"] },
  { id: "cloudflare", category: "cloud", label: "Cloudflare", monogram: "CF", iconKind: "cloud", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["cloudflare.com"] },

  // GenAI
  { id: "openai", category: "genai", label: "OpenAI", monogram: "OA", iconKind: "sparkles", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["api.openai.com", "openai.com"] },
  { id: "anthropic", category: "genai", label: "Anthropic", monogram: "AN", iconKind: "sparkles", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["api.anthropic.com", "anthropic.com"] },
  { id: "google_genai", category: "genai", label: "Google AI", monogram: "GA", iconKind: "sparkles", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["gemini", "vertex_ai"] },
  { id: "bedrock", category: "genai", label: "Bedrock", monogram: "BR", iconKind: "sparkles", toneToken: "var(--d1)", license: "original-monogram", trademarkStatus: "nominative-text-only", aliases: ["aws.bedrock"] },
  { id: "ollama", category: "genai", label: "Ollama", monogram: "OL", iconKind: "sparkles", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only" },

  // Well-known API hosts (exact or dot-suffix match only)
  { id: "stripe", category: "http", label: "Stripe", monogram: "ST", iconKind: "world", toneToken: "var(--d3)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["stripe.com"] },
  { id: "github", category: "http", label: "GitHub", monogram: "GH", iconKind: "world", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["github.com"] },
  { id: "resend", category: "http", label: "Resend", monogram: "RE", iconKind: "world", toneToken: "var(--text-2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["resend.com"] },
  { id: "slack", category: "http", label: "Slack", monogram: "SL", iconKind: "world", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["slack.com"] },
  { id: "twilio", category: "http", label: "Twilio", monogram: "TV", iconKind: "world", toneToken: "var(--d2)", license: "original-monogram", trademarkStatus: "nominative-text-only", hostPatterns: ["twilio.com"] },
];

export type ResolvedIdentity = {
  mark: CatalogEntry | null;
  category: IdentityCategory;
  label: string;
  monogram: string;
  iconKind: CatalogEntry["iconKind"];
  toneToken: string;
  operation: string;
  target: string;
  detail: string;
  fallback: boolean;
};

export function matchCatalogByKey(raw: string | undefined): CatalogEntry | null {
  const k = (raw ?? "").trim().toLowerCase();
  if (!k) return null;
  for (const entry of SPAN_IDENTITY_CATALOG) {
    if (entry.id === k || entry.label.toLowerCase() === k || entry.aliases?.includes(k)) return entry;
  }
  return null;
}

/** Matches exact host or a proper dot-prefixed subdomain suffix (rejecting spoofed prefixes like evilstripe.com). */
export function matchCatalogByHost(rawHost: string | undefined): CatalogEntry | null {
  if (!rawHost) return null;
  let host = rawHost.trim().toLowerCase();
  if (host.includes("://")) {
    try {
      host = new URL(host).hostname.toLowerCase();
    } catch {
      return null;
    }
  } else {
    host = host.split(/[/?#]/, 1)[0] ?? "";
    const at = host.lastIndexOf("@");
    if (at >= 0) host = host.slice(at + 1);
    host = host.replace(/:\d+$/, "");
  }
  host = host.replace(/\.$/, "");
  if (!host) return null;
  for (const entry of SPAN_IDENTITY_CATALOG) {
    for (const pat of entry.hostPatterns ?? []) {
      const p = pat.toLowerCase();
      if (host === p || host.endsWith("." + p)) return entry;
    }
  }
  return null;
}

/** Scrubs string/numeric literals and bounds detail text to 120 characters. */
export function scrubDetail(raw: string | undefined, maxLen = 120): string {
  if (!raw) return "";
  const cleaned = raw
    .replace(/\s+/g, " ")
    .replace(/'[^']*'/g, "'?'")
    .replace(/https?:\/\/[^@\s]+@/gi, "https://")
    .replace(/(\?|\&)[^&\s=]+=(?:[^&\s]+)/g, "$1...")
    .trim();
  return cleaned.length > maxLen ? `${cleaned.slice(0, maxLen - 3)}...` : cleaned;
}

function fallbackIcon(cat: IdentityCategory): CatalogEntry["iconKind"] {
  switch (cat) {
    case "database":
      return "database";
    case "queue":
      return "queue";
    case "rpc":
      return "rpc";
    case "cloud":
      return "cloud";
    case "genai":
      return "sparkles";
    case "http":
      return "world";
    case "framework":
    case "language":
      return "code";
    default:
      return "server";
  }
}

export type SpanIdentityInput = {
  spanName: string;
  serviceName: string;
  spanAttributes?: Record<string, string>;
  resourceAttributes?: Record<string, string>;
  dependencyType?: string;
  dependencySystem?: string;
  dependencyTarget?: string;
};

export function resolveSpanIdentity(span: SpanIdentityInput): ResolvedIdentity {
  const a = span.spanAttributes ?? {};
  const r = span.resourceAttributes ?? {};
  const pick = (...vals: (string | undefined)[]) => vals.find((v) => v && v.trim() !== "")?.trim() ?? "";

  const dbSys = pick(a["db.system"], a["db.system.name"], span.dependencyType === "database" ? span.dependencySystem : "");
  if (dbSys) {
    const entry = matchCatalogByKey(dbSys);
    const op = pick(a["db.operation.name"], a["db.operation"], span.spanName.split(/\s+/)[0]);
    const target = pick(a["db.collection.name"], a["db.sql.table"], a["db.namespace"], a["db.name"], span.dependencyTarget, dbSys);
    const detail = scrubDetail(pick(a["db.query.text"], a["db.statement"]));
    return {
      mark: entry, category: "database", label: entry?.label ?? dbSys,
      monogram: entry?.monogram ?? dbSys.slice(0, 2).toUpperCase(),
      iconKind: "database", toneToken: entry?.toneToken ?? "var(--d1)",
      operation: op, target, detail, fallback: !entry,
    };
  }

  const msgSys = pick(a["messaging.system"], span.dependencyType === "queue" ? span.dependencySystem : "");
  if (msgSys || a["messaging.destination.name"] || a["messaging.destination"]) {
    const entry = matchCatalogByKey(msgSys);
    const op = pick(a["messaging.operation.name"], a["messaging.operation"], "message");
    const target = pick(a["messaging.destination.name"], a["messaging.destination"], span.dependencyTarget, msgSys);
    return {
      mark: entry, category: "queue", label: entry?.label ?? (msgSys || "Queue"),
      monogram: entry?.monogram ?? (msgSys || "Q").slice(0, 2).toUpperCase(),
      iconKind: "queue", toneToken: entry?.toneToken ?? "var(--d3)",
      operation: op, target, detail: scrubDetail(pick(a["messaging.client_id"])), fallback: !entry,
    };
  }

  const rpcSys = pick(a["rpc.system"], span.dependencyType === "rpc" ? span.dependencySystem : "");
  if (rpcSys || a["rpc.service"]) {
    const entry = matchCatalogByKey(rpcSys);
    const op = pick(a["rpc.method"], "call");
    const target = pick(a["rpc.service"], span.dependencyTarget, rpcSys);
    return {
      mark: entry, category: "rpc", label: entry?.label ?? (rpcSys || "RPC"),
      monogram: entry?.monogram ?? (rpcSys || "RP").slice(0, 2).toUpperCase(),
      iconKind: "rpc", toneToken: entry?.toneToken ?? "var(--d4)",
      operation: op, target, detail: scrubDetail(pick(a["server.address"])), fallback: !entry,
    };
  }

  if (a["graphql.operation.type"] || a["graphql.operation.name"]) {
    const op = pick(a["graphql.operation.type"], "graphql");
    const target = pick(a["graphql.operation.name"], span.spanName);
    return {
      mark: null, category: "rpc", label: "GraphQL", monogram: "GQ",
      iconKind: "rpc", toneToken: "var(--d2)", operation: op, target,
      detail: scrubDetail(a["graphql.document"]), fallback: true,
    };
  }

  const genProvider = pick(a["gen_ai.provider.name"], a["gen_ai.system"]);
  if (genProvider || a["gen_ai.request.model"]) {
    const entry = matchCatalogByKey(genProvider) ?? matchCatalogByHost(pick(a["server.address"], a["url.full"]));
    const op = pick(a["gen_ai.operation.name"], "chat");
    const target = pick(a["gen_ai.request.model"], genProvider, span.dependencyTarget);
    return {
      mark: entry, category: "genai", label: entry?.label ?? (genProvider || "GenAI"),
      monogram: entry?.monogram ?? "AI",
      iconKind: "sparkles", toneToken: entry?.toneToken ?? "var(--d3)",
      operation: op, target, detail: scrubDetail(target), fallback: !entry,
    };
  }

  const httpMethod = pick(a["http.request.method"], a["http.method"]);
  const host = pick(a["server.address"], a["net.peer.name"], a["http.host"], a["url.full"], span.dependencyTarget);
  if (httpMethod || a["http.route"] || a["url.full"]) {
    const entry = matchCatalogByHost(host);
    const op = httpMethod || "HTTP";
    const target = pick(a["http.route"], scrubDetail(host, 60), span.spanName);
    const status = pick(a["http.response.status_code"], a["http.status_code"]);
    return {
      mark: entry, category: "http", label: entry?.label ?? "HTTP",
      monogram: entry?.monogram ?? "HT",
      iconKind: "world", toneToken: entry?.toneToken ?? "var(--d1)",
      operation: op, target, detail: status ? `HTTP ${status}` : scrubDetail(host, 60), fallback: !entry,
    };
  }

  const fw = pick(r["telemetry.framework"], a["framework"]);
  const lang = pick(r["telemetry.sdk.language"], a["code.language"]);
  const fwEntry = matchCatalogByKey(fw);
  const langEntry = matchCatalogByKey(lang);
  const entry = fwEntry ?? langEntry;
  if (entry) {
    return {
      mark: entry, category: entry.category, label: entry.label, monogram: entry.monogram,
      iconKind: entry.iconKind, toneToken: entry.toneToken,
      operation: span.spanName, target: span.serviceName, detail: scrubDetail(pick(a["code.function"])), fallback: false,
    };
  }

  return {
    mark: null, category: "service", label: span.serviceName || "Service",
    monogram: (span.serviceName || "SV").slice(0, 2).toUpperCase(),
    iconKind: fallbackIcon("service"), toneToken: "var(--text-2)",
    operation: span.spanName, target: span.serviceName, detail: "", fallback: true,
  };
}

export function resolveNodeIdentity(node: { type: string; system?: string; language?: string; name: string }): CatalogEntry | null {
  if (node.system) {
    const bySys = matchCatalogByKey(node.system);
    if (bySys) return bySys;
  }
  if (node.type === "http") {
    const byHost = matchCatalogByHost(node.name);
    if (byHost) return byHost;
  }
  if (node.language) {
    const byLang = matchCatalogByKey(node.language);
    if (byLang) return byLang;
  }
  return matchCatalogByKey(node.name);
}
