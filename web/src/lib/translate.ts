// Tiny pure translator bridge for helper modules that also run from Node tests.
// No runtime imports so `node --experimental-strip-types` can load it directly.

export type Translate = (key: string, vars?: Record<string, string | number>) => string;

export function interpolateText(text: string, vars?: Record<string, string | number>): string {
  if (!vars) return text;
  return text.replace(/\{\{(\w+)\}\}/g, (_match, key: string) => {
    const value = vars[key];
    return value === undefined ? `{{${key}}}` : String(value);
  });
}

/**
 * Use the active translator when it knows the key; otherwise fall back to the
 * English text in the helper. Tests can call helpers without a translator and
 * still see the stable English defaults.
 */
export function tr(
  t: Translate | undefined,
  key: string,
  fallback: string,
  vars?: Record<string, string | number>,
): string {
  if (!t) return interpolateText(fallback, vars);
  const value = t(key, vars);
  return value === key ? interpolateText(fallback, vars) : value;
}

/** Czech plural category for whole counts: 1, 2-4, then 5+. */
export function pluralCategory(count: number): "one" | "few" | "many" {
  const n = Math.abs(Math.trunc(count));
  if (n === 1) return "one";
  if (n >= 2 && n <= 4) return "few";
  return "many";
}
