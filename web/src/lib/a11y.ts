// Pure accessibility helpers shared by tests and UI code. No runtime imports.

export function parseHexColor(input: string): [number, number, number] | null {
  const hex = input.trim().replace(/^#/, "");
  if (!/^[0-9a-f]{3}([0-9a-f]{3})?$/i.test(hex)) return null;
  const full = hex.length === 3 ? hex.split("").map((char) => char + char).join("") : hex;
  return [0, 2, 4].map((i) => parseInt(full.slice(i, i + 2), 16)) as [number, number, number];
}

export function relativeLuminance(hex: string): number {
  const rgb = parseHexColor(hex);
  if (!rgb) return Number.NaN;
  const [r, g, b] = rgb.map((channel) => {
    const s = channel / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrastRatio(foreground: string, background: string): number {
  const a = relativeLuminance(foreground);
  const b = relativeLuminance(background);
  if (!Number.isFinite(a) || !Number.isFinite(b)) return Number.NaN;
  const [light, dark] = a >= b ? [a, b] : [b, a];
  return (light + 0.05) / (dark + 0.05);
}

export function meetsWcagAA(foreground: string, background: string, minimum = 4.5): boolean {
  const ratio = contrastRatio(foreground, background);
  return Number.isFinite(ratio) && ratio >= minimum;
}
