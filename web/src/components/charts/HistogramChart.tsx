import { BarChart, type BarDatum } from "@/components/charts/BarChart";

export type HistogramBucket = {
  from: number;
  to: number;
  count: number;
};

/** Bucketed distribution chart built on BarChart for latency, duration, and value spreads. */
export function HistogramChart({
  buckets,
  label,
  unit = (v) => String(Math.round(v)),
  h = 180,
}: {
  buckets: HistogramBucket[];
  label: string;
  unit?: (v: number) => string;
  h?: number;
}) {
  const data: BarDatum[] = buckets.map((b) => ({
    label: `${unit(b.from)}-${unit(b.to)}`,
    value: b.count,
    color: "var(--d2)",
  }));
  return <BarChart data={data} label={label} unit={(v) => String(Math.round(v))} h={h} />;
}
