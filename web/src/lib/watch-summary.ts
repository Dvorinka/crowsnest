// Pure helpers for the sidebar On watch summary. No DOM or runtime imports.

export type WatchSummaryCounts = {
  checks: number;
  domains: number;
  certificates: number;
  hosts: number;
};

export type Translate = (key: string, vars?: Record<string, string | number>) => string;

/** Count domains and certificates separately so the sidebar agrees with the Overview hero. */
export function watchSummaryText(counts: WatchSummaryCounts, t: Translate): string {
  const parts = [
    counts.checks ? (counts.checks === 1 ? t("home.checkOne") : t("home.checkMany", { count: counts.checks })) : "",
    counts.domains ? (counts.domains === 1 ? t("home.domainOne") : t("home.domainMany", { count: counts.domains })) : "",
    counts.certificates ? (counts.certificates === 1 ? t("home.certOne") : t("home.certMany", { count: counts.certificates })) : "",
    counts.hosts ? (counts.hosts === 1 ? t("home.hostOne") : t("home.hostMany", { count: counts.hosts })) : "",
  ].filter(Boolean);
  return parts.join(", ") || t("home.noChecks");
}
