/**
 * Pure helpers for the auth landing/sign-in screens.
 * Kept free of React and DOM access so they unit-test under node --test.
 */

import type { Status } from "@/components/pennant/kit";

/** Showcase tab statuses map onto Pennant states. Unknown values lower the flag. */
export function showcaseStatus(raw: string): Status {
  if (raw === "up" || raw === "warn" || raw === "down") return raw;
  return "off";
}

/** Arrow-key navigation across the showcase tablist wraps at both ends. */
export function nextTabIndex(current: number, key: string, total: number): number | null {
  if (total <= 0) return null;
  if (key === "ArrowRight" || key === "ArrowDown") return (current + 1) % total;
  if (key === "ArrowLeft" || key === "ArrowUp") return (current - 1 + total) % total;
  if (key === "Home") return 0;
  if (key === "End") return total - 1;
  return null;
}

/** Caps Lock warning text, or null when the key is off. */
export function capsLockWarning(isOn: boolean, message: string): string | null {
  return isOn ? message : null;
}

/** Password meets the minimum length for setup. */
export function passwordMeetsMinimum(value: string, minLength: number): boolean {
  return value.length >= minLength;
}

/** Accessible label for the theme toggle button. */
export function themeToggleLabel(isDark: boolean, darkLabel: string, lightLabel: string): string {
  return isDark ? lightLabel : darkLabel;
}

/** Accessible label for the password visibility toggle. */
export function passwordToggleLabel(isVisible: boolean, showLabel: string, hideLabel: string): string {
  return isVisible ? hideLabel : showLabel;
}

/** ARIA label for a showcase tab: names the feature and its position. */
export function showcaseTabLabel(label: string, index: number, total: number): string {
  return `${label}, tab ${index + 1} of ${total}`;
}

/** Staged entrance delay for the nth block, in milliseconds. Respects reduced motion via CSS. */
export function entranceDelay(index: number, stepMs: number = 90): number {
  return Math.max(0, index) * stepMs;
}

/** Deterministic uptime-strip cells for the live preview mock. */
export function previewStripCells(seed: number, length: number): string {
  const cells: string[] = [];
  let state = Math.abs(Math.floor(seed)) % 7;
  for (let i = 0; i < length; i += 1) {
    state = (state * 31 + 17) % 100;
    if (state < 82) cells.push("u");
    else if (state < 92) cells.push("w");
    else if (state < 97) cells.push("d");
    else cells.push("n");
  }
  return cells.join("");
}

/** Response-time series for the preview sparkline, deterministic per seed. */
export function previewSeries(seed: number, length: number): number[] {
  const out: number[] = [];
  let state = Math.abs(Math.floor(seed)) % 97;
  for (let i = 0; i < length; i += 1) {
    state = (state * 13 + 7) % 100;
    out.push(120 + state * 4);
  }
  return out;
}
