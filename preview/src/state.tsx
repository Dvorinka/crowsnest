import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import type { Status } from "./ui/kit";

export type Range = "1h" | "6h" | "24h" | "7d" | "30d";
export const RANGES: Range[] = ["1h", "6h", "24h", "7d", "30d"];

export type ToastT = { id: number; text: string; tone?: Status; action?: { label: string; run: () => void } };

type AppState = {
  range: Range;
  setRange: (r: Range) => void;
  live: boolean;
  setLive: (v: boolean) => void;
  /** Entity id shown in the inspector panel, or null. */
  inspected: string | null;
  inspect: (id: string | null) => void;
  toasts: ToastT[];
  toast: (text: string, opts?: { tone?: Status; action?: ToastT["action"] }) => void;
  dismiss: (id: number) => void;
  palette: boolean;
  setPalette: (v: boolean) => void;
  help: boolean;
  setHelp: (v: boolean) => void;
  /** Sidebar collapsed to an icon rail (desktop). */
  railed: boolean;
  setRailed: (v: boolean) => void;
  /** Sidebar open as a drawer (mobile). */
  drawer: boolean;
  setDrawer: (v: boolean) => void;
  /** Incident 142 resolved in this session; the favicon, overview and sidebar follow it. */
  resolved: boolean;
  setResolved: (v: boolean) => void;
};

const Ctx = createContext<AppState | null>(null);

export function AppProvider({ children }: { children: ReactNode }) {
  const [range, setRange] = useState<Range>("6h");
  const [live, setLive] = useState(true);
  const [inspected, inspect] = useState<string | null>(null);
  const [toasts, setToasts] = useState<ToastT[]>([]);
  const [palette, setPalette] = useState(false);
  const [help, setHelp] = useState(false);
  const [railed, setRailedRaw] = useState(() => localStorage.getItem("cn.railed") === "1");
  const [drawer, setDrawer] = useState(false);
  const [resolved, setResolved] = useState(false);
  const seq = useRef(0);

  const dismiss = useCallback((id: number) => setToasts((t) => t.filter((x) => x.id !== id)), []);
  const toast = useCallback<AppState["toast"]>(
    (text, opts) => {
      const id = ++seq.current;
      setToasts((t) => [...t.slice(-2), { id, text, ...opts }]);
      setTimeout(() => dismiss(id), opts?.action ? 6000 : 3600);
    },
    [dismiss],
  );
  const setRailed = useCallback((v: boolean) => {
    localStorage.setItem("cn.railed", v ? "1" : "0");
    setRailedRaw(v);
  }, []);

  const value = useMemo(
    () => ({ range, setRange, live, setLive, inspected, inspect, toasts, toast, dismiss, palette, setPalette, help, setHelp, railed, setRailed, drawer, setDrawer, resolved, setResolved }),
    [range, live, inspected, toasts, toast, dismiss, palette, help, railed, setRailed, drawer, resolved],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useApp() {
  const v = useContext(Ctx);
  if (!v) throw new Error("useApp outside AppProvider");
  return v;
}

/** One clock per page: hovering a time anywhere shows that time everywhere on the page. */
type Clock = { t: number | null; set: (t: number | null) => void };
const ClockCtx = createContext<Clock | null>(null);

export function ClockProvider({ children }: { children: ReactNode }) {
  const [t, set] = useState<number | null>(null);
  const v = useMemo(() => ({ t, set }), [t]);
  return <ClockCtx.Provider value={v}>{children}</ClockCtx.Provider>;
}
export const useClock = () => useContext(ClockCtx);
