import { IconArrowRight, IconBolt, IconClock, IconCornerDownLeft, IconKeyboard, IconLayoutSidebarLeftCollapse, IconSearch } from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { entities, isProblem, kinds } from "../entities";
import { fuzzy } from "../lib";
import { nav } from "../Shell";
import { RANGES, useApp } from "../state";
import { Pennant } from "./kit";
import { Modal } from "./overlay";

type Item = { id: string; group: string; label: string; sub?: string; icon: ReactNode; hint?: string; run: () => void };

/** Ctrl K: jump to any screen, open anything we watch, or run an action. */
export function Palette() {
  const { palette, setPalette } = useApp();
  return (
    <Modal open={palette} onClose={() => setPalette(false)} label="Search and jump" className="palette">
      <Body close={() => setPalette(false)} />
    </Modal>
  );
}

function Body({ close }: { close: () => void }) {
  const app = useApp();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const list = useRef<HTMLDivElement>(null);

  const all = useMemo<Item[]>(() => {
    const go = (h: string) => () => {
      location.hash = h;
    };
    const screens: Item[] = nav.flatMap((g) => g.items).map((it) => ({
      id: `go:${it.id}`,
      group: "Go to",
      label: it.label,
      sub: g(it.id),
      icon: <it.icon size={16} stroke={1.6} />,
      run: go(it.id),
    }));
    function g(id: string) {
      return nav.find((x) => x.items.some((i) => i.id === id))?.label;
    }
    const things: Item[] = entities.map((e) => ({
      id: e.id,
      group: "Things we watch",
      label: e.name,
      sub: `${kinds.find((k) => k.kind === e.kind)!.one}, ${e.value}`,
      icon: <Pennant status={e.status} size={15} />,
      hint: kinds.find((k) => k.kind === e.kind)!.one,
      run: () => app.inspect(e.id),
    }));
    const actions: Item[] = [
      { id: "a:incident", group: "Actions", label: "Open incident 142", sub: "Checkout requests time out", icon: <IconBolt size={16} />, run: go("incident") },
      ...RANGES.map((r) => ({ id: `a:range:${r}`, group: "Actions", label: `Show the last ${r}`, sub: "Time range for charts", icon: <IconClock size={16} />, run: () => app.setRange(r) })),
      { id: "a:rail", group: "Actions", label: app.railed ? "Expand the sidebar" : "Collapse the sidebar", hint: "[", icon: <IconLayoutSidebarLeftCollapse size={16} />, run: () => app.setRailed(!app.railed) },
      { id: "a:keys", group: "Actions", label: "Keyboard shortcuts", hint: "?", icon: <IconKeyboard size={16} />, run: () => app.setHelp(true) },
    ];
    return [...screens, ...things, ...actions];
  }, [app]);

  const shown = useMemo(() => {
    if (!q.trim()) {
      return [
        ...all.filter((i) => i.group === "Go to").slice(0, 5),
        ...entities.filter(isProblem).map((e) => ({ ...all.find((i) => i.id === e.id)!, group: "Needs you" })),
        ...all.filter((i) => i.group === "Actions").slice(0, 2),
      ];
    }
    const scored = all
      .map((i) => ({ i, s: Math.max(fuzzy(q, i.label), fuzzy(q, i.sub ?? "") - 30) }))
      .filter((x) => x.s >= 0)
      .sort((a, b) => b.s - a.s);
    const cap: Record<string, number> = { "Go to": 5, "Things we watch": 8, Actions: 4 };
    const out: Item[] = [];
    for (const g of Object.keys(cap)) out.push(...scored.filter((x) => x.i.group === g).slice(0, cap[g]).map((x) => x.i));
    return out;
  }, [q, all]);

  useEffect(() => setSel(0), [q]);
  useEffect(() => {
    list.current?.querySelector(`[data-i="${sel}"]`)?.scrollIntoView({ block: "nearest" });
  }, [sel]);

  const run = (i: Item | undefined) => {
    if (!i) return;
    close();
    i.run();
  };

  let last = "";
  return (
    <div className="pal">
      <div className="pal-in">
        <IconSearch size={17} className="muted" />
        <input
          autoFocus
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search screens, hosts, checks, domains..."
          aria-label="Search"
          role="combobox"
          aria-expanded="true"
          aria-controls="pal-list"
          aria-activedescendant={shown[sel] ? `pal-${sel}` : undefined}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setSel((s) => Math.min(shown.length - 1, s + 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setSel((s) => Math.max(0, s - 1));
            } else if (e.key === "Enter") {
              e.preventDefault();
              run(shown[sel]);
            }
          }}
        />
        <kbd>Esc</kbd>
      </div>
      <div className="pal-list" id="pal-list" role="listbox" ref={list}>
        {shown.length === 0 && <p className="pal-empty">Nothing matches "{q}". Try a host name, a domain or a screen.</p>}
        {shown.map((i, k) => {
          const head = i.group !== last ? i.group : null;
          last = i.group;
          return (
            <div key={`${i.group}:${i.id}`}>
              {head && <div className="pal-g">{head}</div>}
              <div id={`pal-${k}`} data-i={k} role="option" aria-selected={k === sel} className="pal-item" onPointerMove={() => setSel(k)} onClick={() => run(i)}>
                <span className="pal-ico">{i.icon}</span>
                <span style={{ minWidth: 0, flex: 1 }}>
                  <span className="pal-l">{i.label}</span>
                  {i.sub && <span className="pal-s">{i.sub}</span>}
                </span>
                {i.hint && <span className="pal-h">{i.hint}</span>}
                {k === sel && (i.group === "Go to" ? <IconArrowRight size={15} className="muted" /> : <IconCornerDownLeft size={15} className="muted" />)}
              </div>
            </div>
          );
        })}
      </div>
      <div className="pal-foot">
        <span><kbd>Up</kbd> <kbd>Down</kbd> to move</span>
        <span><kbd>Enter</kbd> to open</span>
        <span style={{ marginLeft: "auto" }}>{entities.length} things watched</span>
      </div>
    </div>
  );
}
