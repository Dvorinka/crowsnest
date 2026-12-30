import { isProblem, type Entity } from "@/components/pennant/entity";
import { Pennant, type Status } from "@/components/pennant/kit";
import { byUrgency, type ProjectVitals, type ProjectWithWS } from "./helpers";

export function ProjectCard({
  project,
  isCurrent,
  vitals,
  loadError,
  loadPending,
  entities,
  status,
  t,
  onOpenProject,
}: {
  project: ProjectWithWS;
  isCurrent: boolean;
  vitals: ProjectVitals | undefined;
  /** The whole vitals query failed, so every project card shows the error, not an empty state. */
  loadError: boolean;
  loadPending: boolean;
  entities: Entity[];
  status: Status;
  t: (k: string, v?: Record<string, string | number>) => string;
  onOpenProject: (destination: string) => void;
}) {
  const bad = entities.filter(isProblem).sort(byUrgency);
  const upCount = entities.filter((e) => e.status === "up").length;
  const warnCount = entities.filter((e) => e.status === "warn").length;
  const downCount = entities.filter((e) => e.status === "down").length;
  const offCount = entities.filter((e) => e.status === "off").length;
  const total = entities.length;
  const checkCount = vitals?.monitors.length ?? 0;
  const domCount = vitals?.domains.length ?? 0;
  const hasError = Boolean(vitals?.error) || loadError;
  /** Still waiting for this project's first read: say so instead of showing an empty project. */
  const isLoading = !hasError && loadPending && !vitals;
  const disabled = vitals && !vitals.error && !vitals.uptimeOn && !vitals.domainsOn;
  const open = vitals?.incidents.filter((incident) => incident.state === "open") ?? [];
  const dest = bad[0]?.href ?? (disabled ? "/settings?tab=modules" : "/sites");
  const countLine = `${checkCount === 1 ? t("home.checkOne") : t("home.checkMany", { count: checkCount })}, ${domCount === 1 ? t("home.domainOne") : t("home.domainMany", { count: domCount })}`;
  const compParts = [
    upCount > 0 ? `${upCount} ${t("home.up")}` : null,
    warnCount > 0 ? `${warnCount} ${t("home.slow")}` : null,
    downCount > 0 ? `${downCount} ${t("home.down")}` : null,
  ].filter(Boolean);
  return (
    <div className="proj-card" data-current={isCurrent || undefined}>
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="truncate text-[15px] font-semibold">{project.name}</span>
            {isCurrent && <span className="tag">{t("home.current")}</span>}
          </div>
          <div className="truncate text-xs text-text-3">
            {total > 0 ? countLine : project.workspaceName}
          </div>
        </div>
        <Pennant status={status} size={14} />
      </div>
      {total > 0 && (
        <div className="space-y-1.5">
          <div className="proj-bar" aria-hidden="true">
            {upCount > 0 && <i style={{ flex: upCount, background: "var(--green)" }} />}
            {warnCount > 0 && <i style={{ flex: warnCount, background: "var(--amber-fill)" }} />}
            {downCount > 0 && <i style={{ flex: downCount, background: "var(--red)" }} />}
            {offCount > 0 && <i style={{ flex: offCount, background: "var(--line-3)" }} />}
          </div>
          {bad.length > 0 && compParts.length > 0 && <div className="text-[11.5px] text-text-3 tabular-nums">{compParts.join(", ")}</div>}
        </div>
      )}
      <div className="min-h-8 text-[13px] text-text-2">
        {hasError ? (
          <span className="text-danger-foreground">{t("home.projectLoadError")}</span>
        ) : isLoading ? (
          <span className="text-text-3">{t("common.loading")}</span>
        ) : open.length ? (
          open.map((incident) => (
            <button type="button" className="block text-left underline" key={incident.id}
              onClick={() => onOpenProject("/incidents/" + incident.id)}>{incident.title}</button>
          ))
        ) : disabled ? (
          <span className="text-text-3">{t("home.projectDisabled")}</span>
        ) : total === 0 ? (
          <span className="text-text-3">{t("home.noChecks")}</span>
        ) : bad.length === 0 ? (
          <span className="text-text-3 tabular-nums">
            {upCount} / {total} {t("home.up")}
          </span>
        ) : (
          <div className="space-y-0.5">
            {bad.slice(0, 2).map((e) => (
              <div key={e.id} className="truncate text-[12.5px]" style={{ color: statusColor(e.status) }}>
                {e.name}
              </div>
            ))}
            {bad.length > 2 && (
              <div className="text-[12px] text-text-3">
                {bad.length - 2 === 1 ? t("home.moreProblemsOne") : t("home.moreProblems", { count: bad.length - 2 })}
              </div>
            )}
          </div>
        )}
      </div>
      <div className="mt-auto">
        <button type="button" className="btn sm" onClick={() => onOpenProject(dest)}>
          {bad.length ? t("home.openProblem") : t("home.openProject")}
        </button>
      </div>
    </div>
  );
}

function statusColor(s: Status) {
  return { up: "var(--green)", warn: "var(--amber)", down: "var(--red)", off: "var(--text-3)" }[s];
}
