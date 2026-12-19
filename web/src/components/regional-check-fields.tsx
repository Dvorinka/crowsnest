import { Input } from "@/components/ui/input";

export type RegionalChecks = {
  labels: string;
  minRegions: number;
  requiredRegions: number;
};

export const localChecks: RegionalChecks = { labels: "", minRegions: 1, requiredRegions: 1 };

export function parseRegions(labels: string) {
  return labels.trim().split(/[\s,]+/).filter(Boolean);
}

export function RegionalCheckFields({ value, onChange }: { value: RegionalChecks; onChange: (value: RegionalChecks) => void }) {
  const count = parseRegions(value.labels).length;
  return (
    <div className="space-y-3">
      <label className="grid gap-1.5 text-sm font-medium">
        Probe regions
        <Input value={value.labels} onChange={(e) => onChange({ ...value, labels: e.target.value })} placeholder="eu-west, us-east" className="font-mono" />
        <span className="text-xs font-normal text-muted-foreground">Separate labels with commas. Leave blank for local checks.</span>
      </label>
      {count > 0 && (
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1.5 text-sm font-medium">
            Minimum reports
            <Input type="number" min={1} max={count} required value={value.minRegions || ""} onChange={(e) => onChange({ ...value, minRegions: Number(e.target.value) })} />
          </label>
          <label className="grid gap-1.5 text-sm font-medium">
            Failures to mark down
            <Input type="number" min={1} max={count} required value={value.requiredRegions || ""} onChange={(e) => onChange({ ...value, requiredRegions: Number(e.target.value) })} />
          </label>
        </div>
      )}
    </div>
  );
}
