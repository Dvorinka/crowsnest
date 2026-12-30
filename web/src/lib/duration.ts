const units = { d: 86400, h: 3600, min: 60, s: 1 };

export function durationText(seconds: number) {
  for (const [unit, scale] of Object.entries(units)) {
    if (seconds % scale === 0) return `${seconds / scale} ${unit}`;
  }
  return `${seconds} s`;
}

// Bare seconds remain valid for existing configurations.
export function recheckSeconds(text: string) {
  const match = /^(\d+)\s*(d|h|min|s)?$/i.exec(text.trim());
  if (!match) return 0;
  const seconds = Number(match[1]) * units[(match[2]?.toLowerCase() ?? "s") as keyof typeof units];
  return seconds >= 300 && seconds <= 7 * 86400 ? seconds : 0;
}
