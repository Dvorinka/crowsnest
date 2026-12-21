import { useEffect, useState, type ReactNode } from "react";
import { Shell, labelOf } from "./Shell";
import { Analytics } from "./screens/Analytics";
import { Brand } from "./screens/Brand";
import { Edge } from "./screens/Edge";
import { Errors } from "./screens/Errors";
import { Hosts } from "./screens/Hosts";
import { Incident } from "./screens/Incident";
import { Logs } from "./screens/Logs";
import { Metrics } from "./screens/Metrics";
import { Overview } from "./screens/Overview";
import { Setup } from "./screens/Setup";
import { StatusPage } from "./screens/StatusPage";
import { Traces } from "./screens/Traces";
import { AppProvider, useApp } from "./state";
import { Inspector } from "./ui/Inspector";
import { angle, type Status } from "./ui/kit";
import { Modal, Toasts } from "./ui/overlay";
import { Palette } from "./ui/Palette";

const read = () => location.hash.replace(/^#\/?/, "") || "overview";

function useRoute() {
  const [r, setR] = useState(read);
  useEffect(() => {
    const on = () => {
      setR(read());
      window.scrollTo(0, 0);
    };
    addEventListener("hashchange", on);
    return () => removeEventListener("hashchange", on);
  }, []);
  return r;
}

/** `ranged` screens follow the time range control; the rest name the period they show. */
const screens: Record<string, { el: () => ReactNode; ranged?: boolean; scope?: string }> = {
  overview: { el: () => <Overview />, ranged: true },
  incident: { el: () => <Incident />, scope: "14:02 to now" },
  edge: { el: () => <Edge />, scope: "Last 90 days" },
  hosts: { el: () => <Hosts />, scope: "Last 6 hours" },
  metrics: { el: () => <Metrics />, ranged: true },
  errors: { el: () => <Errors />, scope: "Last 24 hours" },
  traces: { el: () => <Traces />, scope: "Last hour" },
  logs: { el: () => <Logs />, scope: "Last hour" },
  analytics: { el: () => <Analytics />, scope: "Last 30 days" },
  brand: { el: () => <Brand /> },
};

const titles: Record<string, string> = { incident: "Incident 142", brand: "Design system" };
const GO: Record<string, string> = { o: "overview", i: "incident", d: "edge", s: "status", h: "hosts", m: "metrics", e: "errors", t: "traces", l: "logs", a: "analytics", b: "brand" };

const flagHex: Record<Status, string> = { up: "#22c55e", warn: "#f7b32b", down: "#ff5a52", off: "#8a958d" };
/** The favicon flies the worst open state, like the pennant everywhere else. */
function favicon(s: Status) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><style>.i{fill:#0a0a0a}@media (prefers-color-scheme:dark){.i{fill:#fafafa}}</style><g transform="rotate(${angle[s]} 24 6)"><path d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill="${flagHex[s]}"/></g><rect x="21" y="3" width="6" height="41" rx="3" class="i"/><path d="M10 20 H38 L34.5 32 H13.5 Z" class="i"/></svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

export function App() {
  return (
    <AppProvider>
      <Root />
    </AppProvider>
  );
}

function Root() {
  const route = useRoute();
  const { setPalette, setHelp, setRailed, railed, setDrawer, inspect, resolved } = useApp();

  useEffect(() => {
    document.title = `${resolved ? "" : "(1) "}${titles[route] ?? labelOf(route)} - crowsnest`;
    const link = document.querySelector<HTMLLinkElement>("link[rel=icon]");
    if (link) link.href = favicon(resolved ? "up" : "warn");
  }, [route, resolved]);

  useEffect(() => {
    setDrawer(false);
    inspect(null);
  }, [route, setDrawer, inspect]);

  useEffect(() => {
    let g = false;
    let timer = 0;
    const on = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette(true);
        return;
      }
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, select, [contenteditable]") || e.ctrlKey || e.metaKey || e.altKey || document.querySelector("dialog[open]")) return;
      if (g) {
        g = false;
        const to = GO[e.key];
        if (to) location.hash = to;
        return;
      }
      if (e.key === "/") {
        e.preventDefault();
        setPalette(true);
      } else if (e.key === "?") setHelp(true);
      else if (e.key === "[") setRailed(!railed);
      else if (e.key === "g") {
        g = true;
        clearTimeout(timer);
        timer = window.setTimeout(() => (g = false), 900);
      }
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [setPalette, setHelp, setRailed, railed]);

  const s = screens[route];
  return (
    <>
      <a className="skip" href="#main">Skip to content</a>
      {route === "status" ? (
        <StatusPage />
      ) : (
        <Shell
          route={route}
          ranged={s?.ranged}
          scope={s?.scope}
          crumb={
            <>
              <span className="crumb-ws">Kestrel Supply</span>
              <span className="crumb-ws">/</span>
              {route === "incident" ? (
                <>
                  <span>Incidents</span>
                  <span>/</span>
                  <b>Incident 142</b>
                </>
              ) : (
                <b>{labelOf(route)}</b>
              )}
            </>
          }
        >
          {s ? s.el() : <Setup id={route} />}
        </Shell>
      )}
      <Inspector />
      <Palette />
      <Help />
      <Toasts />
    </>
  );
}

const keys: [string[], string][] = [
  [["Ctrl K", "/"], "Search and jump"],
  [["g", "o"], "Overview"],
  [["g", "i"], "Incident"],
  [["g", "h"], "Hosts"],
  [["g", "m"], "Metrics"],
  [["g", "e"], "Errors"],
  [["g", "l"], "Logs"],
  [["g", "t"], "Traces"],
  [["["], "Collapse or expand the sidebar"],
  [["j", "k"], "Next or previous issue, on Errors"],
  [["Esc"], "Close the panel or dialog"],
  [["?"], "This list"],
];

function Help() {
  const { help, setHelp } = useApp();
  return (
    <Modal open={help} onClose={() => setHelp(false)} label="Keyboard shortcuts" className="help">
      <div style={{ padding: 22 }}>
        <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Keyboard shortcuts</h2>
        <p className="sub" style={{ margin: "0 0 14px" }}>On charts, drag across to zoom and double-click to reset.</p>
        <dl className="keys">
          {keys.map(([k, v]) => (
            <div key={v}>
              <dt>
                {k.map((p, i) => (
                  <span key={p}>
                    {i > 0 && <span className="muted">{k[0] === "g" ? " then " : " or "}</span>}
                    <kbd>{p}</kbd>
                  </span>
                ))}
              </dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
        <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 16 }}>
          <button type="button" className="btn" onClick={() => setHelp(false)}>Close</button>
        </div>
      </div>
    </Modal>
  );
}
