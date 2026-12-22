import { useState, type ComponentType, type ReactNode } from "react";
import { areaPath, dayLabel, extent, linePath } from "@/components/pennant/lib";

export type Status = "up" | "warn" | "down" | "off";

export const statusColor: Record<Status, string> = {
  up: "var(--green)",
  warn: "var(--amber)",
  down: "var(--red)",
  off: "var(--text-3)",
};
// Non-text pennant fills stay vivid on light paper while statusColor keeps AA contrast for text.
const flagFill: Record<Status, string> = {
  up: "var(--green)",
  warn: "var(--amber-fill)",
  down: "var(--red)",
  off: "var(--text-3)",
};
export const statusWord: Record<Status, string> = { up: "Up", warn: "Degraded", down: "Down", off: "Paused" };
// The pennant flies when all is well, dips when degraded, hangs when down.
export const angle: Record<Status, number> = { up: 0, warn: 34, down: 80, off: 80 };

/** The brand's status device: the logo's pennant on its mast. Colour and angle both carry state. */
export function Pennant({ status = "up", size = 14, wave = false, label }: { status?: Status; size?: number; wave?: boolean; label?: string }) {
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" role="img" aria-label={label ?? statusWord[status]} style={{ flex: "none", overflow: "visible" }}>
      <rect x="1.4" y="0.8" width="1.7" height="14.4" rx="0.85" fill="var(--text-3)" />
      <g className="pn-flag-rot" transform={`rotate(${angle[status]} 3.1 1.6)`}>
        <path className={wave ? "pn-wave" : undefined} d="M3.1 1.2Q8.6 0.2 14.4 3.9Q8.6 7.4 3.1 7.9Z" fill={flagFill[status]} />
      </g>
    </svg>
  );
}

export function StatusPill({ status, children }: { status: Status; children?: ReactNode }) {
  const cls = status === "off" ? "pill" : `pill ${status}`;
  return (
    <span className={cls}>
      <Pennant status={status} size={12} />
      {children ?? statusWord[status]}
    </span>
  );
}

export function Spark({ values, w = 120, h = 28, color = "var(--text-2)", fill = false, hi }: { values: number[]; w?: number; h?: number; color?: string; fill?: boolean; hi?: [number, number] }) {
  const n = values.length;
  if (n === 0) return <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} aria-hidden="true" style={{ display: "block" }} />;
  const [lo, top] = extent(values, 0.12);
  const first = values[0];
  const tail = values[n - 1];
  const hasTail = typeof tail === "number" && Number.isFinite(tail) && Number.isFinite(lo) && Number.isFinite(top) && top > lo;
  const id = `g${Math.round(typeof first === "number" && Number.isFinite(first) ? first * 1000 : 0)}${n}${w}`;
  return (
    <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} aria-hidden="true" style={{ display: "block", overflow: "visible" }}>
      {hi && n > 1 && <rect x={(hi[0] / (n - 1)) * w} y={-2} width={((hi[1] - hi[0]) / (n - 1)) * w} height={h + 4} fill="var(--red-wash)" rx="2" />}
      {fill && (
        <>
          <defs>
            <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor={color} stopOpacity="0.28" />
              <stop offset="1" stopColor={color} stopOpacity="0" />
            </linearGradient>
          </defs>
          <path d={areaPath(values, w, h, lo, top)} fill={`url(#${id})`} />
        </>
      )}
      <path d={linePath(values, w, h, lo, top)} fill="none" stroke={color} strokeWidth="1.5" strokeLinejoin="round" strokeLinecap="round" />
      {hasTail && <circle cx={w} cy={h - ((tail - lo) / (top - lo)) * h} r="2.2" fill={color} />}
    </svg>
  );
}

// Bars carry state only, not durations, so the tooltip says what happened, never how long.
const dayWord = (c: string) => (c === "d" ? "had downtime" : c === "w" ? "was slow" : c === "n" ? "no data" : "no problems");

/** One bar per interval: u up, w degraded, d down, n no data. With `days`, hover names the day. */
export function Strip({ cells, h = 26, days = false }: { cells: string; h?: number; days?: boolean }) {
  const [hi, setHi] = useState<number | null>(null);
  const len = cells.length;
  const at = hi === null ? 0 : (hi + 0.5) / len;
  return (
    <div className="strip" style={{ height: h }} onPointerLeave={() => setHi(null)} aria-hidden={!days || undefined}>
      {cells.split("").map((c, i) => (
        <i key={i} className={c === "u" ? undefined : c} data-on={hi === i || undefined} onPointerEnter={days ? () => setHi(i) : undefined} />
      ))}
      {days && hi !== null && (
        <div className="strip-tip" style={{ left: `${at * 100}%`, transform: `translateX(${-Math.min(88, Math.max(12, at * 100))}%)` }}>
          <b>{hi === len - 1 ? "Today" : dayLabel((hi - (len - 1)) * 1440)}</b>
          <span className={cells[hi] === "d" ? "down" : cells[hi] === "w" ? "warn" : "dim"}>{dayWord(cells[hi]!)}</span>
        </div>
      )}
    </div>
  );
}

export function Meter({ value, color, w }: { value: number; color?: string; w?: number }) {
  return (
    <div className="meter" style={{ width: w }}>
      <i style={{ width: `${Math.min(100, value)}%`, background: color }} />
    </div>
  );
}

export function Av({ n, lg, tint }: { n: string; lg?: boolean; tint?: string }) {
  const initials = n
    .split(" ")
    .map((p) => p[0])
    .join("")
    .slice(0, 2);
  return (
    <span className={lg ? "av lg" : "av"} title={n} style={tint ? { background: tint, borderColor: "transparent", color: "var(--series-ink)" } : undefined}>
      {initials}
    </span>
  );
}

/** The one surface. `sub` is one quiet sentence under the title; `action` sits on the right of the header. */
export function Card({ title, sub, action, children, pad = true, style, id, className }: { title?: ReactNode; sub?: ReactNode; action?: ReactNode; children: ReactNode; pad?: boolean; style?: React.CSSProperties; id?: string; className?: string }) {
  return (
    <section id={id} className={className ? `card ${className}` : "card"} style={style}>
      {title && (
        <header className="card-h">
          {sub ? (
            <div style={{ minWidth: 0 }}>
              <h2>{title}</h2>
              <p className="card-d">{sub}</p>
            </div>
          ) : (
            <h2>{title}</h2>
          )}
          <span className="grow" />
          {action}
        </header>
      )}
      {pad ? <div className="card-b">{children}</div> : children}
    </section>
  );
}

/** Nothing here yet: the area's icon over a lowered pennant, one headline, one sentence, one action. */
export function EmptyState({ icon: Icon, title, children, action, headingLevel = "h2" }: { icon: ComponentType<{ size?: number }>; title: string; children?: ReactNode; action?: ReactNode; headingLevel?: "h1" | "h2" }) {
  const Heading = headingLevel;
  return (
    <div className="empty-state">
      <span className="empty-ico" aria-hidden="true">
        <Icon size={22} />
        <Pennant status="off" size={14} />
      </span>
      <Heading>{title}</Heading>
      {children && <p>{children}</p>}
      {action}
    </div>
  );
}

export function Seg<T extends string>({ items, value, onChange, label, size }: { items: (T | { value: T; label: ReactNode; ariaLabel?: string })[]; value: T; onChange?: (v: T) => void; label?: string; size?: "sm" }) {
  return (
    <div className={size ? `seg ${size}` : "seg"} role="group" aria-label={label}>
      {items.map((it) => {
        const v = typeof it === "string" ? it : it.value;
        const ariaLabel = typeof it === "string" ? undefined : it.ariaLabel;
        return (
          <button key={v} type="button" aria-pressed={v === value} aria-label={ariaLabel} onClick={onChange ? () => onChange(v) : undefined}>
            {typeof it === "string" ? it : it.label}
          </button>
        );
      })}
    </div>
  );
}

/** The crowsnest mark: mast and basket take the text colour, the pennant is always brand green
 *  unless `status` asks it to report live state. */
export function Mark({ size = 24, status }: { size?: number; status?: Status }) {
  const fill = status ? flagFill[status] : "var(--green)";
  return (
    <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden="true" style={{ flex: "none" }}>
      <g transform={status ? `rotate(${angle[status]} 24 6)` : undefined}>
        <path d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill={fill} />
      </g>
      <rect x="21" y="3" width="6" height="41" rx="3" fill="currentColor" />
      <path d="M10 20 H38 L34.5 32 H13.5 Z" fill="currentColor" />
    </svg>
  );
}
