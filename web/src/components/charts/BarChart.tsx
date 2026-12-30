import { useMemo, useState } from "react";
import { IconTable } from "@tabler/icons-react";
import { useTranslate } from "@/lib/i18n";

export type BarDatum = {
  label: string;
  value: number;
  color?: string;
};

/** Hand-rolled SVG vertical bar chart with Pennant tokens, keyboard focus, and table view toggle. */
export function BarChart({
  data,
  unit = (v) => String(Math.round(v)),
  label,
  h = 180,
}: {
  data: BarDatum[];
  unit?: (v: number) => string;
  label: string;
  h?: number;
}) {
  const { t } = useTranslate();
  const [table, setTable] = useState(false);
  const [active, setActive] = useState<number | null>(null);
  const max = useMemo(() => Math.max(1, ...data.map((d) => d.value)), [data]);
  const w = 640;
  const padL = 44;
  const padR = 12;
  const padT = 16;
  const padB = 28;
  const innerW = w - padL - padR;
  const innerH = h - padT - padB;
  const step = data.length > 0 ? innerW / data.length : innerW;
  const barW = Math.max(4, Math.min(40, step * 0.68));

  if (!data.length) return <p className="empty-line">{t("components.chart.noDataRange")}</p>;

  return (
    <div>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
        <span className="sub">{active !== null && data[active] ? `${data[active].label}: ${unit(data[active].value)}` : label}</span>
        <button type="button" className="btn ghost sm" aria-pressed={table} onClick={() => setTable((v) => !v)}>
          <IconTable size={14} />
          {table ? t("components.chart.chart") : t("components.chart.table")}
        </button>
      </div>
      {table ? (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.chart.bucket")}</th>
                <th scope="col" className="r">{t("components.chart.valueColumn")}</th>
              </tr>
            </thead>
            <tbody>
              {data.map((d) => (
                <tr key={d.label}>
                  <td>{d.label}</td>
                  <td className="r mono">{unit(d.value)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <svg viewBox={`0 0 ${w} ${h}`} style={{ width: "100%", height: h, display: "block" }} role="img" aria-label={label}>
          <line x1={padL} x2={w - padR} y1={padT + innerH} y2={padT + innerH} stroke="var(--line)" />
          <line x1={padL} x2={w - padR} y1={padT} y2={padT} stroke="var(--line)" strokeDasharray="3 3" />
          <text x={padL - 8} y={padT + 4} textAnchor="end" fill="var(--text-3)" fontSize="11">{unit(max)}</text>
          <text x={padL - 8} y={padT + innerH} textAnchor="end" fill="var(--text-3)" fontSize="11">{unit(0)}</text>
          {data.map((d, i) => {
            const bh = Math.max(0, (d.value / max) * innerH);
            const x = padL + i * step + (step - barW) / 2;
            const y = padT + innerH - bh;
            return (
              <g
                key={d.label}
                tabIndex={0}
                role="graphics-symbol"
                aria-label={`${d.label}: ${unit(d.value)}`}
                onFocus={() => setActive(i)}
                onBlur={() => setActive(null)}
                onPointerEnter={() => setActive(i)}
                onPointerLeave={() => setActive(null)}
              >
                <rect x={x} y={y} width={barW} height={bh} rx="3" fill={d.color ?? "var(--d1)"} opacity={active === null || active === i ? 0.92 : 0.45} />
                {(data.length <= 12 || i % Math.ceil(data.length / 8) === 0) && (
                  <text x={x + barW / 2} y={h - 8} textAnchor="middle" fill="var(--text-3)" fontSize="11">{d.label}</text>
                )}
              </g>
            );
          })}
        </svg>
      )}
    </div>
  );
}
