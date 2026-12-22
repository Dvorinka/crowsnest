import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import type { Entity } from "@/components/pennant/entity";
import type { Status } from "@/components/pennant/kit";

export type Range = "1h" | "6h" | "24h" | "7d" | "30d";
export const RANGES: Range[] = ["1h", "6h", "24h", "7d", "30d"];

export type Environment = "all" | "production" | "staging";
export const ENVIRONMENTS: Environment[] = ["all", "production", "staging"];

export type ToastT = { id: number; text: string; tone?: Status; action?: { label: string; run: () => void } };
/** A question that needs a yes before something irreversible. `action` names the result ("Delete check"). */
export type ConfirmQ = { title: string; body?: string; action: string; danger?: boolean };
type Confirming = ConfirmQ & { resolve: (ok: boolean) => void };

const isRange = (v: string | null): v is Range => v !== null && RANGES.includes(v as Range);
const isEnv = (v: string | null): v is Environment => v !== null && ENVIRONMENTS.includes(v as Environment);

type AppState = {
  range: Range;
  setRange: (r: Range) => void;
  env: Environment;
  setEnv: (e: Environment) => void;
  live: boolean;
  setLive: (v: boolean) => void;
  /** Entity id shown in the inspector panel, or null. */
  inspected: string | null;
  inspect: (id: string | null) => void;
  toasts: ToastT[];
  toast: (text: string, opts?: { tone?: Status; action?: ToastT["action"] }) => void;
  dismiss: (id: number) => void;
  /** Ask before an irreversible action: `if (await app.confirm({ title, action: "Delete" })) ...`. Never window.confirm. */
  confirm: (q: ConfirmQ) => Promise<boolean>;
  confirming: Confirming | null;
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
  /** Sample-data story only: incident 142 resolved in this session. */
  resolved: boolean;
  setResolved: (v: boolean) => void;
  /** Everything we watch: real checks and domains from the API, plus sample entities for modules not connected yet. */
  entities: Entity[];
  entityById: Map<string, Entity>;
};

const Ctx = createContext<AppState | null>(null);

export function AppProvider({ children, entities }: { children: ReactNode; entities: Entity[] }) {
  const [params, setParams] = useSearchParams();
  const setParamsRef = useRef(setParams);
  setParamsRef.current = setParams;
  const range: Range = isRange(params.get("range")) ? (params.get("range") as Range) : "6h";
  const env: Environment = isEnv(params.get("env")) ? (params.get("env") as Environment) : "all";
  const inspected = params.get("entity");

  const [live, setLive] = useState(true);
  const [toasts, setToasts] = useState<ToastT[]>([]);
  const [palette, setPalette] = useState(false);
  const [help, setHelp] = useState(false);
  const [railed, setRailedRaw] = useState(() => localStorage.getItem("cn.railed") === "1");
  const [drawer, setDrawer] = useState(false);
  const [resolved, setResolved] = useState(false);
  const [confirming, setConfirming] = useState<Confirming | null>(null);
  const seq = useRef(0);

  const patchParam = useCallback(
    (key: string, value: string | null) => {
      setParamsRef.current(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (value) next.set(key, value);
          else next.delete(key);
          return next;
        },
        { replace: true },
      );
    },
    [],
  );

  const setRange = useCallback((r: Range) => patchParam("range", r === "6h" ? null : r), [patchParam]);
  const setEnv = useCallback((e: Environment) => patchParam("env", e === "all" ? null : e), [patchParam]);
  const inspect = useCallback((id: string | null) => patchParam("entity", id), [patchParam]);

  const dismiss = useCallback((id: number) => setToasts((t) => t.filter((x) => x.id !== id)), []);
  const toast = useCallback<AppState["toast"]>(
    (text, opts) => {
      const id = ++seq.current;
      setToasts((t) => [...t.slice(-2), { id, text, ...opts }]);
      setTimeout(() => dismiss(id), opts?.action ? 6000 : 3600);
    },
    [dismiss],
  );
  const confirm = useCallback(
    (q: ConfirmQ) =>
      new Promise<boolean>((resolve) =>
        setConfirming({
          ...q,
          resolve: (ok) => {
            setConfirming(null);
            resolve(ok);
          },
        }),
      ),
    [],
  );
  const setRailed = useCallback((v: boolean) => {
    localStorage.setItem("cn.railed", v ? "1" : "0");
    setRailedRaw(v);
  }, []);

  const entityById = useMemo(() => new Map(entities.map((e) => [e.id, e])), [entities]);
  const value = useMemo(
    () => ({ range, setRange, env, setEnv, live, setLive, inspected, inspect, toasts, toast, dismiss, confirm, confirming, palette, setPalette, help, setHelp, railed, setRailed, drawer, setDrawer, resolved, setResolved, entities, entityById }),
    [range, setRange, env, setEnv, live, inspected, inspect, toasts, toast, dismiss, confirm, confirming, palette, help, railed, setRailed, drawer, resolved, entities, entityById],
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
