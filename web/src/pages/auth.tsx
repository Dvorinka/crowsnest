import { useState } from "react";
import { Navigate, useNavigate } from "react-router";

import { useAuthState, useLogin, useOIDCStart, useSetup } from "@/api/hooks";
import { Mark } from "@/components/status";
import { SkipLink } from "@/components/skip-link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/pennant/kit";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

function AuthFrame({ title, description, children, t }: { title: string; description: string; children: React.ReactNode; t: (key: string, values?: Record<string, string | number>) => string }) {
  return (
    <>
      <SkipLink />
      <main id="main" className="grid min-h-dvh place-items-center px-4 py-10">
        <div className="w-full max-w-[400px]">
          <Card pad={false} className="w-full gap-0 border-line-2 px-7 py-7">
            <div className="mb-5 flex items-center gap-2.5">
              <Mark className="size-8" />
              <div>
                <div className="text-lg leading-tight font-semibold tracking-[-0.045em]">crowsnest</div>
                <div className="text-xs text-text-3">{t("app.tagline")}</div>
              </div>
            </div>
            <div className="hairline mb-5" />
            <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
            <p className="mt-1 mb-5 text-[13px] text-text-3">{description}</p>
            {children}
          </Card>
          <p className="mt-4 text-center text-xs text-text-3">Self-hosted on your own Postgres. No external telemetry.</p>
        </div>
      </main>
    </>
  );
}

function ErrorText({ error, t }: { error: unknown; t: (key: string, values?: Record<string, string | number>) => string }) {
  if (!error) return null;
  return <p role="alert" className="rounded-md border border-danger-border bg-danger px-3 py-2 text-[13px] text-danger-foreground">{error instanceof Error ? error.message : t("errors.requestFailed")}</p>;
}

export function LoginPage() {
  const state = useAuthState();
  const login = useLogin();
  const oidcStart = useOIDCStart();
  const navigate = useNavigate();
  const { t } = useTranslate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  if (state.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (state.data?.authenticated) return <Navigate to="/" replace />;
  return (
    <AuthFrame title={t("auth.signIn")} description={t("auth.singleInstance")} t={t}>
      <form
        className="space-y-3.5"
        onSubmit={async (e) => {
          e.preventDefault();
          await login.mutateAsync({ email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="grid gap-1.5 text-[13px] font-medium">
          {t("auth.email")}
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {t("auth.password")}
          <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </label>
        <ErrorText error={login.error} t={t} />
        <Button type="submit" className="w-full" disabled={login.isPending}>
          {login.isPending ? t("auth.signingIn") : t("auth.signIn")}
        </Button>
      </form>
      {state.data?.oidcEnabled && (
        <div className="mt-4 flex items-center gap-2 w-full">
          <Button
            type="button"
            variant="outline"
            className="w-full"
            disabled={oidcStart.isPending}
            onClick={() => void oidcStart.mutate("/")}
          >
            {oidcStart.isPending ? t("auth.redirecting") : t("auth.signInWithOIDC")}
          </Button>
        </div>
      )}
    </AuthFrame>
  );
}

export function SetupPage() {
  const state = useAuthState();
  const setup = useSetup();
  const navigate = useNavigate();
  const { t } = useTranslate();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  if (state.data && !state.data.needsSetup) return <Navigate to={state.data.authenticated ? "/" : "/login"} replace />;
  return (
    <AuthFrame title={t("auth.ownerAccount")} description={t("auth.singleInstance")} t={t}>
      <form
        className="space-y-3.5"
        onSubmit={async (e) => {
          e.preventDefault();
          await setup.mutateAsync({ name, email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="grid gap-1.5 text-[13px] font-medium">
          {t("auth.name")}
          <Input autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {t("auth.email")}
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {t("auth.password")}
          <Input type="password" autoComplete="new-password" minLength={12} aria-describedby="setup-password-help" value={password} onChange={(e) => setPassword(e.target.value)} required />
          <span id="setup-password-help" className="text-xs font-normal text-muted-foreground">{t("auth.atLeast12Chars")}</span>
        </label>
        <ErrorText error={setup.error} t={t} />
        <Button type="submit" className="w-full" disabled={setup.isPending}>
          {setup.isPending ? t("auth.creating") : t("auth.createAccount")}
        </Button>
      </form>
    </AuthFrame>
  );
}
