import { useReleases, type ReleaseHealth } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { formatCount, formatPercent, formatWhen, releaseHealthTone, sanitizeText } from "@/lib/issues-helpers";

export function ReleasesPanel({ onFilterRelease }: { onFilterRelease: (version: string) => void }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const releasesQuery = useReleases();
  const rows = releasesQuery.data?.releases ?? [];
  const now = Date.now();

  const healthText = (health: ReleaseHealth, key: "sessions" | "users") => {
    if (key === "sessions") {
      return {
        tone: releaseHealthTone(health.sessions, health.crashFreeSessions, health.totalUsers, health.crashFreeUsers),
        crashFree: health.sessions > 0 ? formatPercent(health.crashFreeSessions) : "-",
        detail: health.sessions > 0
          ? t("issues.releasesSessionsDetail", { sessions: formatCount(health.sessions, locale), crashed: formatCount(health.crashedSessions, locale) })
          : t("issues.noSessionsYet"),
      };
    }
    return {
      crashFree: health.totalUsers > 0 ? formatPercent(health.crashFreeUsers) : "-",
      detail: health.totalUsers > 0
        ? t("issues.releasesUsersDetail", { users: formatCount(health.totalUsers, locale), crashed: formatCount(health.crashedUsers, locale) })
        : t("issues.noUsersYet"),
    };
  };

  return (
    <Card
      title={t("issues.releasesTitle")}
      sub={t("issues.releasesSub")}
      pad={false}
    >
      {releasesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>{t("issues.loadingReleases")}</p>
      ) : releasesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {releasesQuery.error instanceof Error ? releasesQuery.error.message : t("issues.loadReleasesError")}
        </div>
      ) : rows.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          {t("issues.noReleases")}
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {rows.map(({ release, health }) => {
            const sessions = healthText(health, "sessions");
            const users = healthText(health, "users");
            return (
              <li
                key={release.id}
                style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 8 }}
              >
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <Pennant status={sessions.tone} size={12} />
                  <span className="mono" style={{ fontWeight: 550 }}>{sanitizeText(release.version, 80)}</span>
                  <span className="sub">{t("issues.createdAt", { when: formatWhen(release.createdAt, now, t, locale) })}</span>
                  {health.lastSessionAt && (
                    <span className="sub">{t("issues.lastSessionAt", { when: formatWhen(health.lastSessionAt, now, t, locale) })}</span>
                  )}
                  <span style={{ flex: 1 }} />
                  <button
                    type="button"
                    className="btn sm ghost"
                    onClick={() => onFilterRelease(release.version)}
                  >
                    {t("issues.viewIssues")}
                  </button>
                </div>
                <div className="stats" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))" }}>
                  <div>
                    <dt>{t("issues.crashFreeSessions")}</dt>
                    <dd>{sessions.crashFree}</dd>
                    <span className="sub">{sessions.detail}</span>
                  </div>
                  <div>
                    <dt>{t("issues.crashFreeUsers")}</dt>
                    <dd>{users.crashFree}</dd>
                    <span className="sub">{users.detail}</span>
                  </div>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}
