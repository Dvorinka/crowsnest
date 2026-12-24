// Pure helpers shared by the chart kit. No React, no DOM: unit-testable under node --test.

/** Evenly spaced row indexes for a table view of `n` points, always including the last. */
export function sampleRows(n: number, maxRows = 24): number[] {
  if (n <= 0) return [];
  const step = Math.max(1, Math.ceil(n / maxRows));
  return Array.from({ length: n }, (_, i) => i).filter((i) => i % step === 0 || i === n - 1);
}

/** Convert uptime bar states to single-character strip cells: u up, w degraded, d down, n no data. */
export function barCells(bars: string[]): string {
  return bars.map((b) => (b === "up" ? "u" : b === "degraded" ? "w" : b === "down" ? "d" : "n")).join("");
}

/** Summary counts of a strip string for the table view and aria label. */
export function stripSummary(cells: string): { up: number; warn: number; down: number; none: number; total: number } {
  let up = 0;
  let warn = 0;
  let down = 0;
  let none = 0;
  for (const c of cells) {
    if (c === "u") up++;
    else if (c === "w") warn++;
    else if (c === "d") down++;
    else none++;
  }
  return { up, warn, down, none, total: cells.length };
}

/** Human word for one strip cell, used in tooltips and table rows. */
export function cellWord(c: string): string {
  return c === "d" ? "Down" : c === "w" ? "Degraded" : c === "n" ? "No data" : "Up";
}

/** Index of the nearest data point to a minute offset, clamped to the window. */
export function nearestIndex(minute: number, t0: number, step: number, count: number): number {
  if (count <= 0) return 0;
  return Math.min(count - 1, Math.max(0, Math.round((minute - t0) / step)));
}
