import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api, type Schema } from "@/api/client";
import { useActiveProjectId, useMe } from "@/api/hooks/core";
import { keys, request } from "@/api/hooks/shared";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { applySpacing, DEFAULT_PREFS, normalizePrefs, readLocalPrefs, writeLocalPrefs, type Prefs } from "@/lib/prefs";

type PrefsState = {
  prefs: Prefs;
  setPrefs: (next: Prefs) => void;
  update: (patch: Partial<Prefs>) => void;
  reset: () => void;
};

const Ctx = createContext<PrefsState | null>(null);

const toBody = (prefs: Prefs): Schema<"PreferencesInput"> => ({
  spacing: prefs.spacing,
  homeOrder: prefs.homeOrder,
  homeHidden: prefs.homeHidden,
  pinnedNav: prefs.pinnedNav,
  thresholds: prefs.thresholds,
});

/** Per-person layout preferences for the active project. The server stores the
 *  shape in user_preferences and follows the person across browsers; the
 *  browser keeps a mirror so the first paint never flickers. Changes are
 *  applied at once and saved with a short debounce so fast reordering produces
 *  one request. */
export function PrefsProvider({ children }: { children: ReactNode }) {
  const me = useMe();
  const projectId = useActiveProjectId();
  const { toast } = useApp();
  const { t } = useTranslate();
  const qc = useQueryClient();
  const scope = `${me.data?.user.id ?? "anon"}:${projectId || "none"}`;
  const [prefs, setPrefsRaw] = useState<Prefs>(() => readLocalPrefs(scope));
  const confirmed = useRef<Prefs>(prefs);
  const pending = useRef<Prefs | null>(null);
  const timer = useRef<number | null>(null);

  const serverQ = useQuery({
    queryKey: [...keys.preferences, projectId],
    queryFn: async () => normalizePrefs(await request(api.GET("/me/preferences"))),
    enabled: !!projectId,
    staleTime: 60_000,
  });

  useEffect(() => {
    if (!projectId) {
      const local = readLocalPrefs(scope);
      confirmed.current = local;
      setPrefsRaw(local);
      return;
    }
    if (serverQ.data) {
      confirmed.current = serverQ.data;
      setPrefsRaw(serverQ.data);
      writeLocalPrefs(scope, serverQ.data);
    } else {
      setPrefsRaw(readLocalPrefs(scope));
    }
    // Adopt the server copy only when the project or its stored value changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serverQ.data, projectId]);

  useEffect(() => {
    applySpacing(prefs.spacing);
  }, [prefs.spacing]);

  const save = useMutation({
    mutationFn: (body: Schema<"PreferencesInput">) => request(api.PUT("/me/preferences", { body })),
    onSuccess: (data) => {
      const clean = normalizePrefs(data);
      confirmed.current = clean;
      setPrefsRaw(clean);
      writeLocalPrefs(scope, clean);
      qc.setQueryData([...keys.preferences, projectId], clean);
    },
    onError: (err) => {
      const previous = confirmed.current;
      setPrefsRaw(previous);
      writeLocalPrefs(scope, previous);
      const failKey = "daily.prefsFailed";
      toast(err instanceof Error ? err.message : t(failKey), { tone: "down" });
    },
  });

  const submit = useCallback((body: Schema<"PreferencesInput">) => {
    save.mutate(body);
  }, [save]);

  const persist = useCallback((next: Prefs) => {
    const clean = normalizePrefs(next);
    setPrefsRaw(clean);
    writeLocalPrefs(scope, clean);
    pending.current = clean;
    if (timer.current !== null) return;
    timer.current = window.setTimeout(() => {
      timer.current = null;
      const latest = pending.current;
      pending.current = null;
      if (latest) submit(toBody(latest));
    }, 250);
  }, [scope, submit]);

  const setPrefs = useCallback((next: Prefs) => persist(next), [persist]);

  const update = useCallback((patch: Partial<Prefs>) => {
    persist({ ...prefs, ...patch });
  }, [persist, prefs]);

  const reset = useCallback(() => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
    }
    pending.current = null;
    const defaults = normalizePrefs(DEFAULT_PREFS);
    setPrefsRaw(defaults);
    writeLocalPrefs(scope, defaults);
    if (projectId) submit({ reset: true });
  }, [projectId, scope, submit]);

  useEffect(() => () => {
    if (timer.current !== null) {
      window.clearTimeout(timer.current);
      timer.current = null;
      const latest = pending.current;
      pending.current = null;
      if (latest && projectId) save.mutate(toBody(latest));
    }
  }, [projectId, save]);

  const value = useMemo(() => ({ prefs, setPrefs, update, reset }), [prefs, setPrefs, update, reset]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function usePrefs() {
  const v = useContext(Ctx);
  if (!v) throw new Error("usePrefs outside PrefsProvider");
  return v;
}
