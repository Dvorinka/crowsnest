import { IconFlask } from "@tabler/icons-react";
import { Link } from "react-router";
import { moduleById, type ModuleId } from "@/lib/modules";
import { useTranslate } from "@/lib/i18n";

function moduleLabel(id: ModuleId, t: (key: string) => string, fallback: string): string {
  const key =
    id === "status_pages" ? "nav.statusPages"
      : id === "uptime" ? "nav.uptime"
        : id === "domains" ? "nav.domains"
          : id === "hosts" ? "nav.hosts"
            : id === "metrics" ? "nav.metrics"
              : id === "logs" ? "nav.logs"
                : id === "traces" ? "nav.traces"
                  : id === "issues" ? "nav.issues"
                    : id === "sessions" ? "nav.sessions"
                      : id === "analytics" ? "nav.analytics"
                        : id === "inbox" ? "nav.inbox"
                          : "nav.events";
  const v = t(key);
  return v === key ? fallback : v;
}

/** Small tag on anything that comes from sample data. */
export function SampleTag() {
  const { t } = useTranslate();
  return (
    <span className="sample-tag" title={t("components.sample.tagTitle")}>
      <IconFlask size={12} />
      {t("components.sample.tag")}
    </span>
  );
}

/** One line at the top of a screen whose module is not connected yet. Honest about what you are looking at. */
export function SampleNote({ module }: { module: ModuleId }) {
  const { t } = useTranslate();
  const m = moduleById[module];
  const label = moduleLabel(module, t, m.label);
  return (
    <div className="sample-note" role="note">
      <IconFlask size={15} />
      <span>
        <b>{t("components.sample.noteTitle")}</b>{" "}
        {t("components.sample.noteBody", {
          module: label,
          phase: m.phase ? t("components.sample.notePhase", { phase: m.phase }) : "",
        })}
      </span>
      <Link to="/integrations">{t("components.sample.seeConnect")}</Link>
    </div>
  );
}
