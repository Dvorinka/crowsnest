import { useState } from "react";
import { Navigate, useNavigate } from "react-router";

import { useAuthState, useLogin, useSetup } from "@/api/hooks";
import { Mark } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";

function AuthFrame({ title, description, children }: { title: string; description: string; children: React.ReactNode }) {
  return (
    <main className="grid min-h-dvh place-items-center px-4 py-10">
      <Card className="w-full max-w-sm gap-0 px-6 py-6">
        <div className="mb-6 flex items-center gap-2">
          <Mark className="size-8" />
          <div>
            <div className="text-lg font-semibold tracking-[-0.045em]">crowsnest</div>
            <div className="text-xs text-muted-foreground">Domain and uptime intelligence</div>
          </div>
        </div>
        <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
        <p className="mt-1 mb-5 text-[13px] text-muted-foreground">{description}</p>
        {children}
      </Card>
    </main>
  );
}

function ErrorText({ error }: { error: unknown }) {
  if (!error) return null;
  return <p className="rounded-md border border-danger-border bg-danger px-3 py-2 text-[13px] text-danger-foreground">{error instanceof Error ? error.message : "Request failed"}</p>;
}

export function LoginPage() {
  const state = useAuthState();
  const login = useLogin();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  if (state.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (state.data?.authenticated) return <Navigate to="/" replace />;
  return (
    <AuthFrame title="Sign in" description="Use the account created during first-run setup.">
      <form
        className="space-y-3"
        onSubmit={async (e) => {
          e.preventDefault();
          await login.mutateAsync({ email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="grid gap-1.5 text-[13px] font-medium">
          Email
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          Password
          <Input type="password" autoComplete="current-password" value={password} onChange={(e) => setPassword(e.target.value)} required />
        </label>
        <ErrorText error={login.error} />
        <Button type="submit" className="w-full" disabled={login.isPending}>
          {login.isPending ? "Signing in..." : "Sign in"}
        </Button>
      </form>
    </AuthFrame>
  );
}

export function SetupPage() {
  const state = useAuthState();
  const setup = useSetup();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  if (state.data && !state.data.needsSetup) return <Navigate to={state.data.authenticated ? "/" : "/login"} replace />;
  return (
    <AuthFrame title="Create the owner account" description="This is a single-instance deployment. The first account owns all settings and API keys.">
      <form
        className="space-y-3"
        onSubmit={async (e) => {
          e.preventDefault();
          await setup.mutateAsync({ name, email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="grid gap-1.5 text-[13px] font-medium">
          Name
          <Input autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          Email
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          Password
          <Input type="password" autoComplete="new-password" minLength={12} value={password} onChange={(e) => setPassword(e.target.value)} required />
          <span className="text-xs font-normal text-muted-foreground">At least 12 characters.</span>
        </label>
        <ErrorText error={setup.error} />
        <Button type="submit" className="w-full" disabled={setup.isPending}>
          {setup.isPending ? "Creating..." : "Create account"}
        </Button>
      </form>
    </AuthFrame>
  );
}
