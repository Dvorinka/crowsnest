/** Palette for on-call timeline shifts and the schedule helpers shared with silences. */
export const TINTS = ["var(--d1)", "var(--d3)", "var(--d4)", "var(--d2)"];

export function fmtShort(iso: string, locale = "en") {
  return new Date(iso).toLocaleString(locale, { weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false });
}

export function parseMembers(raw: string) {
  return raw
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .map((line) => {
      const [namePart, emailPart] = line.split(",").map((s) => s.trim());
      return { name: namePart || emailPart || "Responder", email: emailPart || "" };
    });
}

export function remainingLabel(endsAt: string, expiredAt?: string) {
  if (expiredAt) return "Expired";
  const diff = Date.parse(endsAt) - Date.now();
  if (diff <= 0) return "Expired";
  const mins = Math.ceil(diff / 60_000);
  if (mins < 60) return `${mins}m left`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 48) return `${hrs}h ${mins % 60}m left`;
  return `${Math.ceil(hrs / 24)}d left`;
}
