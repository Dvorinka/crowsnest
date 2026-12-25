import { IconCloud, IconCode, IconDatabase, IconMessageCircle, IconPlugConnected, IconServer2, IconSparkles, IconWorld } from "@tabler/icons-react";
import { matchCatalogByKey, resolveNodeIdentity, type CatalogEntry, type ResolvedIdentity } from "@/lib/span-identity";

export function IdentityIcon({ kind, size = 12 }: { kind: CatalogEntry["iconKind"]; size?: number }) {
  switch (kind) {
    case "database":
      return <IconDatabase size={size} aria-hidden />;
    case "queue":
      return <IconMessageCircle size={size} aria-hidden />;
    case "rpc":
      return <IconPlugConnected size={size} aria-hidden />;
    case "cloud":
      return <IconCloud size={size} aria-hidden />;
    case "sparkles":
      return <IconSparkles size={size} aria-hidden />;
    case "world":
      return <IconWorld size={size} aria-hidden />;
    case "code":
      return <IconCode size={size} aria-hidden />;
    default:
      return <IconServer2 size={size} aria-hidden />;
  }
}

export function SpanIdentityMark({ identity, size = 18 }: { identity: Pick<ResolvedIdentity, "monogram" | "iconKind" | "toneToken" | "label" | "fallback">; size?: number }) {
  return (
    <span
      className="id-mark"
      title={identity.label}
      style={{
        width: size,
        height: size,
        color: identity.toneToken,
        borderColor: `color-mix(in srgb, ${identity.toneToken} 38%, var(--line-2))`,
        background: `color-mix(in srgb, ${identity.toneToken} 12%, var(--raise-2))`,
      }}
    >
      {identity.fallback ? <IdentityIcon kind={identity.iconKind} size={Math.max(10, size - 6)} /> : <span>{identity.monogram}</span>}
    </span>
  );
}

export function NodeIdentityMark({ node, size = 20 }: { node: { type: string; system?: string; language?: string; name: string }; size?: number }) {
  const entry = resolveNodeIdentity(node) ?? matchCatalogByKey(node.system) ?? matchCatalogByKey(node.language);
  const iconKind: CatalogEntry["iconKind"] =
    entry?.iconKind ?? (node.type === "database" ? "database" : node.type === "queue" ? "queue" : node.type === "rpc" ? "rpc" : node.type === "http" ? "world" : "server");
  const toneToken = entry?.toneToken ?? (node.type === "database" ? "var(--d1)" : node.type === "queue" ? "var(--d3)" : node.type === "rpc" ? "var(--d4)" : "var(--text-2)");
  const monogram = entry?.monogram ?? node.name.slice(0, 2).toUpperCase();
  const label = entry?.label ?? node.system ?? node.language ?? node.type;
  return <SpanIdentityMark identity={{ monogram, iconKind, toneToken, label, fallback: !entry }} size={size} />;
}
