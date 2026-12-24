import { IconActivityHeartbeat, IconBell, IconEye, IconEyeOff, IconMoon, IconServer2, IconShieldCheck, IconSun, IconWorld } from "@tabler/icons-react";
import { useState } from "react";
import { Navigate, useNavigate } from "react-router";

import { useAuthState, useLogin, useOIDCStart, useSetup } from "@/api/hooks";
import { Mark } from "@/components/status";
import { SkipLink } from "@/components/skip-link";
import { Button } from "@/components/ui/button";
import { Card, Pennant } from "@/components/pennant/kit";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

type ShowcaseFeature = {
  id: string;
  label: string;
  status: "up" | "warn" | "down";
  title: string;
  detail: string;
  points: string[];
  icon: typeof IconActivityHeartbeat;
};

const SHOWCASE: ShowcaseFeature[] = [
  {
    id: "uptime",
    label: "Uptime",
    status: "up",
    title: "Know before your customers do",
    detail: "HTTP, keyword, TCP, DNS, ping and push checks run from regional probes with quorum confirmation, so one flaky route does not page anyone.",
    points: ["Regional probes and quorum", "Confirmed incidents with one timeline", "Status pages and badges from the same state"],
    icon: IconActivityHeartbeat,
  },
  {
    id: "domains",
    label: "Domains",
    status: "warn",
    title: "Expiry and change watch",
    detail: "Registration, DNS, TLS, hosting and security headers stay on one record. Changes need two matching observations before they count.",
    points: ["Renewal warnings before the last minute", "DNS, certificate and header diffs", "Uptime Kuma and Beszel imports"],
    icon: IconWorld,
  },
  {
    id: "hosts",
    label: "Hosts",
    status: "up",
    title: "One agent, every machine",
    detail: "A scoped token enrolls each host with one command. Heartbeats, containers, machine facts and regional checks share the same clock.",
    points: ["Per-host tokens with rotation and revoke", "Containers, disks, network and IO wait", "Default rules when a host goes silent"],
    icon: IconServer2,
  },
  {
    id: "incidents",
    label: "On call",
    status: "down",
    title: "A calm answer at 03:00",
    detail: "Home sorts what needs a person first. Alerts follow your channels and maintenance windows, with evidence attached for the handoff.",
    points: ["Worst-first home across projects", "Routes, escalations and quiet hours", "One notification per incident state"],
    icon: IconBell,
  },
];

function isDark() {
  return document.documentElement.classList.contains("dark");
}

function ThemeToggle() {
  const [dark, setDark] = useState(isDark);
  const toggle = () => {
    const next = !dark;
    document.documentElement.classList.toggle("dark", next);
    localStorage.setItem("theme", next ? "dark" : "light");
    setDark(next);
  };
  return (
    <button
      type="button"
      onClick={toggle}
      aria-label={dark ? "Switch to light theme" : "Switch to dark theme"}
      title={dark ? "Light theme" : "Dark theme"}
      className="absolute top-4 right-4 inline-flex size-9 items-center justify-center rounded-[8px] border border-line-2 bg-raise text-text-2 transition-colors hover:border-line-3 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
    >
      {dark ? <IconSun size={17} /> : <IconMoon size={17} />}
    </button>
  );
}

function Showcase() {
  const [active, setActive] = useState(0);
  const feature = SHOWCASE[active]!;
  const Icon = feature.icon;
  return (
    <section className="hidden min-w-0 lg:order-2 lg:block" aria-label="What crowsnest watches">
      <div className="mb-5 flex items-center gap-2 text-xs font-medium text-text-3">
        <IconShieldCheck size={15} />
        Self-hosted monitoring platform
      </div>
      <div className="card overflow-hidden p-0" style={{ background: "var(--raise)" }}>
        <div className="flex items-center justify-between gap-3 border-b border-line px-5 py-4">
          <div className="flex items-center gap-2.5">
            <span className="inline-flex size-8 items-center justify-center rounded-[8px] border border-line-2 bg-raise-2 text-text-2">
              <Icon size={16} />
            </span>
            <div>
              <div className="text-sm font-semibold tracking-tight">{feature.title}</div>
              <div className="text-xs text-text-3">{feature.label}</div>
            </div>
          </div>
          <Pennant status={feature.status} size={20} wave label={feature.status} />
        </div>
        <div id="auth-showcase-panel" role="tabpanel" className="px-5 py-5">
          <p className="m-0 min-h-[4.5rem] text-[13px] leading-relaxed text-text-2">{feature.detail}</p>
          <ul className="mt-4 grid gap-2.5">
            {feature.points.map((point) => (
              <li key={point} className="flex items-start gap-2.5 text-[13px] text-text-2">
                <Pennant status={feature.status} size={12} />
                <span>{point}</span>
              </li>
            ))}
          </ul>
        </div>
        <div role="tablist" aria-label="Product areas" className="grid grid-cols-4 border-t border-line bg-raise-2">
          {SHOWCASE.map((item, index) => (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={index === active}
              aria-controls="auth-showcase-panel"
              onClick={() => setActive(index)}
              className={`flex items-center justify-center gap-1.5 border-r border-line px-2 py-3 text-xs font-medium transition-colors last:border-r-0 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring ${
                index === active ? "bg-raise text-foreground" : "text-text-3 hover:bg-raise hover:text-text-2"
              }`}
            >
              <Pennant status={item.status} size={11} />
              {item.label}
            </button>
          ))}
        </div>
      </div>
      <p className="mt-4 text-center text-xs text-text-3">
        Postgres control plane, embedded metrics and optional ClickHouse. No external telemetry.
      </p>
    </section>
  );
}

function AuthFrame({ title, description, children, t }: { title: string; description: string; children: React.ReactNode; t: (key: string, values?: Record<string, string | number>) => string }) {
  return (
    <>
      <SkipLink />
      <main id="main" className="relative grid min-h-dvh place-items-center overflow-hidden px-4 py-10 lg:px-8">
        <ThemeToggle />
        <div className="grid w-full max-w-5xl items-center gap-10 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)] lg:gap-14">
          <div className="w-full max-w-[420px] justify-self-center lg:justify-self-end">
            <Card pad={false} className="w-full gap-0 border-line-2 px-6 py-7 sm:px-7">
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
          <Showcase />
        </div>
      </main>
    </>
  );
}

function ErrorText({ error, t }: { error: unknown; t: (key: string, values?: Record<string, string | number>) => string }) {
  if (!error) return null;
  return <p role="alert" className="rounded-md border border-danger-border bg-danger px-3 py-2 text-[13px] text-danger-foreground">{error instanceof Error ? error.message : t("errors.requestFailed")}</p>;
}

function PasswordInput({
  value,
  onChange,
  autoComplete,
  minLength,
  describedBy,
  capsLock,
  onCapsLock,
}: {
  value: string;
  onChange: (value: string) => void;
  autoComplete: string;
  minLength?: number;
  describedBy?: string;
  capsLock: boolean;
  onCapsLock: (on: boolean) => void;
}) {
  const [show, setShow] = useState(false);
  return (
    <div className="relative">
      <Input
        type={show ? "text" : "password"}
        autoComplete={autoComplete}
        minLength={minLength}
        aria-describedby={describedBy}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyUp={(e) => onCapsLock(e.getModifierState("CapsLock"))}
        onBlur={() => onCapsLock(false)}
        className="pr-10"
        required
      />
      <button
        type="button"
        onClick={() => setShow((v) => !v)}
        aria-label={show ? "Hide password" : "Show password"}
        title={show ? "Hide password" : "Show password"}
        className="absolute top-1/2 right-1.5 inline-flex size-7 -translate-y-1/2 items-center justify-center rounded-[6px] text-text-3 transition-colors hover:bg-raise-3 hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring"
      >
        {show ? <IconEyeOff size={15} /> : <IconEye size={15} />}
      </button>
      {capsLock ? <p role="status" className="mt-1.5 text-xs text-warn">Caps Lock is on.</p> : null}
    </div>
  );
}

export function LoginPage() {
  const state = useAuthState();
  const login = useLogin();
  const oidcStart = useOIDCStart();
  const navigate = useNavigate();
  const { t } = useTranslate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [capsLock, setCapsLock] = useState(false);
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
          <PasswordInput value={password} onChange={setPassword} autoComplete="current-password" capsLock={capsLock} onCapsLock={setCapsLock} />
        </label>
        <ErrorText error={login.error} t={t} />
        <Button type="submit" className="w-full" disabled={login.isPending}>
          {login.isPending ? t("auth.signingIn") : t("auth.signIn")}
        </Button>
      </form>
      {state.data?.oidcEnabled && (
        <div className="mt-4 flex w-full items-center gap-2">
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
  const [capsLock, setCapsLock] = useState(false);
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
          <PasswordInput value={password} onChange={setPassword} autoComplete="new-password" minLength={12} describedBy="setup-password-help" capsLock={capsLock} onCapsLock={setCapsLock} />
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
