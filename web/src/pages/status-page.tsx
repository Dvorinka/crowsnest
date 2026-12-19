import { IconCircleCheck, IconAlertTriangle, IconCheck, IconRss } from "@tabler/icons-react";
import { useState } from "react";

import { GLOW, Mark, StatusDot, ToneText, UptimeStrip, type Tone } from "@/components/status";
import { Card } from "@/components/ui/card";
import { incidents, monitors, NOW } from "@/fixtures";
import { formatShort, pct } from "@/lib/format";
import { cn } from "@/lib/utils";

// Public page: only monitors the owner chose to publish, grouped, with friendly names.
const GROUPS = [
  { name: "Websites", ids: ["m1", "m10", "m6"] },
  { name: "Products", ids: ["m3", "m4", "m2"] },
  { name: "Email", ids: ["m5", "m8"] },
];

const dayLabel = (i: number) => formatShort(new Date(NOW.getTime() - (89 - i) * 86_400_000));

function SubscribeButton() {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      className="inline-flex cursor-pointer items-center gap-1.5 text-[13px] text-muted-foreground hover:text-foreground"
      onClick={() => {
        void navigator.clipboard?.writeText("https://crowsnest.example/api/v1/status/tdvorak.rss?token=rss_9fQ2xK7m");
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
    >
      {done ? <IconCheck className="size-4" aria-hidden /> : <IconRss className="size-4" aria-hidden />} {done ? "Feed URL copied" : "Subscribe"}
    </button>
  );
}

export function StatusPage() {
  const shown = GROUPS.flatMap((g) => g.ids).map((id) => monitors.find((m) => m.id === id)!);
  const down = shown.filter((m) => m.status === "down").length;
  const degraded = shown.filter((m) => m.status === "degraded").length;
  const tone: Tone = down ? "red" : degraded ? "orange" : "green";
  const headline = down ? "Partial outage" : degraded ? "Degraded performance" : "All systems operational";
  const shownIds = new Set(shown.map((m) => m.id));
  const posts = incidents.filter((i) => shownIds.has(i.monitorId));

  return (
    <div className="min-h-dvh">
      <header className="mx-auto flex max-w-3xl items-center gap-3 px-4 pt-10 pb-6">
        <span className="inline-flex size-9 items-center justify-center rounded-lg bg-foreground text-sm font-semibold text-background">TD</span>
        <div className="flex-1">
          <div className="font-semibold">TDvorak</div>
          <div className="text-[13px] text-muted-foreground">Service status</div>
        </div>
        <SubscribeButton />
      </header>

      <main className="mx-auto max-w-3xl space-y-6 px-4 pb-16">
        <Card className="relative gap-0 overflow-hidden px-6 py-6">
          <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-28 h-64", GLOW[tone])} />
          <div className="relative flex items-center gap-3">
            {tone === "green" ? <IconCircleCheck className="size-7 text-success-foreground" aria-hidden /> : <IconAlertTriangle className={cn("size-7", tone === "red" ? "text-danger-foreground" : "text-warning-foreground")} aria-hidden />}
            <div>
              <h1 className="text-xl font-semibold tracking-tight">{headline}</h1>
              <p className="text-[13px] text-muted-foreground">Updated {NOW.toISOString().slice(11, 16)} UTC, checks every minute</p>
            </div>
          </div>
        </Card>

        {posts.some((i) => i.state === "open") && (
          <Card className="gap-3 px-6 py-5">
            <h2 className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">Active incidents</h2>
            {posts
              .filter((i) => i.state === "open")
              .map((i) => (
                <div key={i.id}>
                  <div className="font-medium">{i.title}</div>
                  <p className="mt-1 text-[13px] text-muted-foreground">
                    <ToneText tone="orange" className="font-medium">
                      Investigating
                    </ToneText>{" "}
                    - We are aware of the issue and are looking into it. Started {i.startedAt.toLowerCase()}.
                  </p>
                </div>
              ))}
          </Card>
        )}

        {GROUPS.map((g) => (
          <Card key={g.name} className="gap-0 divide-y overflow-hidden py-0">
            <h2 className="px-6 py-3 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{g.name}</h2>
            {g.ids.map((id) => {
              const m = monitors.find((x) => x.id === id)!;
              return (
                <div key={id} className="px-6 py-4">
                  <div className="mb-2 flex items-center gap-2.5">
                    <StatusDot status={m.status} />
                    <span className="flex-1 truncate font-medium">{m.name}</span>
                    <span className="text-[13px] text-muted-foreground">{pct(m.uptime.d90)} uptime</span>
                  </div>
                  <UptimeStrip bars={m.history} height="h-8" label={dayLabel} />
                </div>
              );
            })}
          </Card>
        ))}
        <div className="-mt-3 flex justify-between px-1 text-xs text-muted-foreground">
          <span>90 days ago</span>
          <span>Today</span>
        </div>

        <Card className="gap-4 px-6 py-5">
          <h2 className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">Past incidents</h2>
          {posts
            .filter((i) => i.state === "resolved")
            .map((i) => (
              <div key={i.id} className="border-l-2 border-success-border pl-3">
                <div className="font-medium">{i.title}</div>
                <p className="mt-0.5 text-[13px] text-muted-foreground">
                  Resolved after {i.duration}. {i.startedAt}.
                </p>
              </div>
            ))}
          <p className="text-[13px] text-muted-foreground">No other incidents in the last 90 days.</p>
        </Card>

        <footer className="flex items-center justify-center gap-1.5 pt-4 text-xs text-muted-foreground">
          Powered by
          <a href="https://github.com/Dvorinka/crowsnest" className="inline-flex items-center gap-1 font-medium text-foreground/80 hover:text-foreground">
            <Mark className="size-3.5" /> crowsnest
          </a>
        </footer>
      </main>
    </div>
  );
}
