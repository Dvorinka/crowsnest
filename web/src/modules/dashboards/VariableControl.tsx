import { Select } from "@/components/ui/select";
import { useMemo } from "react";

import { useEntities, useLabelValuesWithMatch, type DashboardVariable } from "@/api/hooks";
import { parseLabelValues } from "@/lib/dashboard-helpers";
import { useTranslate } from "@/lib/i18n";
import { sanitizeText } from "@/lib/issues-helpers";

export function VariableControl({ variable, value, onChange }: { variable: DashboardVariable; value: string; onChange: (v: string) => void }) {
  const { t } = useTranslate();
  const lv = variable.type === "query" ? parseLabelValues(variable.query ?? "") : null;
  const valuesQ = useLabelValuesWithMatch(lv?.label ?? "", lv?.match || undefined, variable.type === "query" && !!lv);
  const entitiesQ = useEntities(variable.entity, variable.type === "entity");
  const options = useMemo(() => {
    if (variable.type === "query") return valuesQ.data ?? [];
    if (variable.type === "entity") {
      const list = entitiesQ.data ?? [];
      return list.map((e) => e.id);
    }
    return variable.options ?? [];
  }, [variable, valuesQ.data, entitiesQ.data]);
  const label = variable.label || variable.name;
  if (variable.type === "constant") {
    return (
      <label className="input" style={{ minWidth: 110 }}>
        <span className="sub">{sanitizeText(label, 40)}</span>
        <input value={value} onChange={(e) => onChange(e.target.value)} maxLength={200} aria-label={label} style={{ width: 110 }} />
      </label>
    );
  }
  const allOptions = value && !options.includes(value) ? [value, ...options] : options;
  return (
    <label className="input" style={{ minWidth: 130 }}>
      <span className="sub">{sanitizeText(label, 40)}</span>
      <Select
        className="mq-select"
        style={{ height: 28, border: 0, background: "transparent", paddingLeft: 0 }}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-label={label}
      >
        {variable.type === "entity" && allOptions.length === 0 && <option value="">{t("dashboard.noEntities")}</option>}
        {variable.type === "query" && valuesQ.isPending && <option value={value}>{value || t("common.loading")}</option>}
        {allOptions.map((opt) => (
          <option key={opt} value={opt}>{variable.type === "entity" ? sanitizeText(opt, 80) : sanitizeText(opt, 80)}</option>
        ))}
      </Select>
    </label>
  );
}
