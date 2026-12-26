import { useReleases, type ReleaseHealth } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { formatCount, formatPercent, formatWhen, releaseHealthTone, sanitizeText } from "@/lib/issues-helpers";

export function ReleasesPanel({ onFilterRelease }: { onFilterRelease: (version: string) => void }) {
  const releasesQuery = useReleases();
  const rows = releasesQuery.data?.releases ?? [];
  const now = Date.now();

  const healthText = (health: ReleaseHealth, key: "sessions" | "users") => {
    if (key === "sessions") {
      return {
        tone: releaseHealthTone(health.sessions, health.crashFreeSessions, health.totalUsers, health.crashFreeUsers),
        crashFree: health.sessions > 0 ? formatPercent(health.crashFreeSessions) : "-",
        detail: health.sessions > 0
          ? `${formatCount(health.sessions)} sessions, ${formatCount(health.crashedSessions)} crashed`
          : "No sessions yet",
      };
    }
    return {
      crashFree: health.totalUsers > 0 ? formatPercent(health.crashFreeUsers) : "-",
      detail: health.totalUsers > 0
        ? `${formatCount(health.totalUsers)} users, ${formatCount(health.crashedUsers)} crashed`
        : "No users yet",
    };
  };

  return (
    <Card
      title="Releases"
      sub="Crash-free sessions and users from Sentry session items. Pick a release to filter issues."
      pad={false}
    >
      {releasesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading releases...</p>
      ) : releasesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {releasesQuery.error instanceof Error ? releasesQuery.error.message : "Could not load releases."}
        </div>
      ) : rows.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          No releases yet. Send an event or session with a release name to see release health here.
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
                  <span className="sub">created {formatWhen(release.createdAt, now)}</span>
                  {health.lastSessionAt && (
                    <span className="sub">last session {formatWhen(health.lastSessionAt, now)}</span>
                  )}
                  <span style={{ flex: 1 }} />
                  <button
                    type="button"
                    className="btn sm ghost"
                    onClick={() => onFilterRelease(release.version)}
                  >
                    View issues
                  </button>
                </div>
                <div className="stats" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))" }}>
                  <div>
                    <dt>Crash-free sessions</dt>
                    <dd>{sessions.crashFree}</dd>
                    <span className="sub">{sessions.detail}</span>
                  </div>
                  <div>
                    <dt>Crash-free users</dt>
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
