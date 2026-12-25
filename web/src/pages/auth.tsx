import { IconActivityHeartbeat, IconBell, IconEye, IconEyeOff, IconMoon, IconServer2, IconShieldCheck, IconSun, IconWorld } from "@tabler/icons-react";
import { useRef, useState } from "react";
import { Navigate, useNavigate } from "react-router";

import { useAuthState, useLogin, useOIDCStart, useSetup } from "@/api/hooks/core";
import { Mark } from "@/components/status";
import { SkipLink } from "@/components/skip-link";
import { Button } from "@/components/ui/button";
import { Pennant, Spark, type Status } from "@/components/pennant/kit";
import { Input } from "@/components/ui/input";
import {
  capsLockWarning,
  entranceDelay,
  nextTabIndex,
  passwordMeetsMinimum,
  passwordToggleLabel,
  previewSeries,
  previewStripCells,
  showcaseStatus,
  showcaseTabLabel,
  themeToggleLabel,
} from "@/lib/auth-helpers";
import { useTranslate } from "@/lib/i18n";

import "@/styles/auth.css";

type ShowcaseFeature = {
  id: string;
  label: string;
  status: Status;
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

const PREVIEW_ROWS = [
  { name: "api.example.com", meta: "200 - 142 ms", seed: 11, status: "up" as Status },
  { name: "db-1.internal", meta: "CPU 41%", seed: 23, status: "up" as Status },
  { name: "cdn.example.com", meta: "Degraded - 890 ms", seed: 37, status: "warn" as Status },
];

function isDark() {
  return document.documentElement.classList.contains("dark");
}

function ThemeToggle() {
  const { t } = useTranslate();
  const [dark, setDark] = useState(isDark);
  const toggle = () => {
    const next = !dark;
    document.documentElement.classList.toggle("dark", next);
    localStorage.setItem("theme", next ? "dark" : "light");
    setDark(next);
  };
  const label = themeToggleLabel(dark, t("auth.switchToDark"), t("auth.switchToLight"));
  return (
    <button type="button" onClick={toggle} aria-label={label} title={label} className="auth-theme-toggle">
      {dark ? <IconSun size={17} /> : <IconMoon size={17} />}
    </button>
  );
}

function LivePreview({ t }: { t: (key: string, values?: Record<string, string | number>) => string }) {
  return (
    <div className="auth-preview auth-rise" style={{ animationDelay: `${entranceDelay(2)}ms` }} aria-hidden="true">
      <div className="auth-preview-bar">
        <span className="auth-preview-dot" />
        <span className="auth-preview-dot" />
        <span className="auth-preview-dot" />
        <span className="auth-preview-url">status.example.com</span>
      </div>
      <div className="auth-preview-body">
        {PREVIEW_ROWS.map((row) => (
          <div key={row.name} className="auth-preview-row">
            <Pennant status={row.status} size={14} />
            <div style={{ minWidth: 0 }}>
              <div className="auth-preview-name">{row.name}</div>
              <div className="auth-preview-strip" style={{ marginTop: 6 }}>
                {previewStripCells(row.seed, 40)
                  .split("")
                  .map((c, i) => (
                    <i key={i} className={c === "u" ? undefined : c} />
                  ))}
              </div>
            </div>
            <span className="auth-preview-meta">{row.meta}</span>
          </div>
        ))}
        <div className="auth-preview-row">
          <Pennant status="up" size={14} />
          <div style={{ minWidth: 0 }}>
            <div className="auth-preview-name">Response time, 24 h</div>
            <div style={{ marginTop: 6 }}>
              <Spark values={previewSeries(5, 32)} w={200} h={26} color="var(--d1)" fill />
            </div>
          </div>
          <span className="auth-preview-meta">p95 318 ms</span>
        </div>
      </div>
      <div className="auth-preview-foot">
        <span className="auth-preview-live">
          <i />
          {t("auth.previewLive")}
        </span>
        <span>42 checks - 6 hosts - 12 domains</span>
      </div>
    </div>
  );
}

function Showcase({ t }: { t: (key: string, values?: Record<string, string | number>) => string }) {
  const [active, setActive] = useState(0);
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const feature = SHOWCASE[active]!;
  const Icon = feature.icon;

  const onTabKeyDown = (e: React.KeyboardEvent, index: number) => {
    const next = nextTabIndex(index, e.key, SHOWCASE.length);
    if (next === null) return;
    e.preventDefault();
    setActive(next);
    tabRefs.current[next]?.focus();
  };

  return (
    <section className="auth-rise" style={{ animationDelay: `${entranceDelay(3)}ms` }} aria-label={t("auth.showcaseRegion")}>
      <div className="auth-showcase">
        <div className="auth-showcase-head">
          <div className="auth-showcase-title">
            <span className="auth-showcase-icon">
              <Icon size={17} />
            </span>
            <div style={{ minWidth: 0 }}>
              <div className="auth-showcase-name">{feature.title}</div>
              <div className="auth-showcase-label">{feature.label}</div>
            </div>
          </div>
          <Pennant status={feature.status} size={20} wave label={feature.status} />
        </div>
        <div id="auth-showcase-panel" role="tabpanel" aria-labelledby={`auth-tab-${feature.id}`} className="auth-showcase-panel">
          <p className="auth-showcase-detail">{feature.detail}</p>
          <ul className="auth-showcase-points">
            {feature.points.map((point) => (
              <li key={point}>
                <Pennant status={feature.status} size={12} />
                <span>{point}</span>
              </li>
            ))}
          </ul>
        </div>
        <div role="tablist" aria-label={t("auth.showcaseLabel")} className="auth-showcase-tabs">
          {SHOWCASE.map((item, index) => (
            <button
              key={item.id}
              ref={(el) => {
                tabRefs.current[index] = el;
              }}
              id={`auth-tab-${item.id}`}
              type="button"
              role="tab"
              aria-selected={index === active}
              aria-controls="auth-showcase-panel"
              aria-label={showcaseTabLabel(item.label, index, SHOWCASE.length)}
              tabIndex={index === active ? 0 : -1}
              onClick={() => setActive(index)}
              onKeyDown={(e) => onTabKeyDown(e, index)}
              className="auth-showcase-tab"
            >
              <Pennant status={showcaseStatus(item.status)} size={11} />
              {item.label}
            </button>
          ))}
        </div>
      </div>
      <p className="auth-foot-note" style={{ marginTop: 14 }}>
        {t("auth.previewFootNote")}
      </p>
    </section>
  );
}

function HeroColumn({ t }: { t: (key: string, values?: Record<string, string | number>) => string }) {
  return (
    <div className="auth-hero">
      <div className="auth-hero-brand auth-rise" style={{ animationDelay: `${entranceDelay(0)}ms` }}>
        <Mark className="size-9" />
        <div>
          <div className="auth-hero-word">crowsnest</div>
          <div className="auth-hero-tag">{t("app.tagline")}</div>
        </div>
      </div>
      <div className="auth-rise" style={{ animationDelay: `${entranceDelay(1)}ms` }}>
        <p className="auth-hero-sub" style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 16, fontSize: 13, fontWeight: 500, color: "var(--text-3)" }}>
          <IconShieldCheck size={15} />
          {t("auth.selfHostedBadge")}
        </p>
        <h2 className="auth-hero-headline">{t("auth.heroHeadline")}</h2>
        <p className="auth-hero-sub" style={{ marginTop: 14 }}>
          {t("auth.heroSub")}
        </p>
      </div>
      <LivePreview t={t} />
      <Showcase t={t} />
    </div>
  );
}

function AuthFrame({ title, description, children, t }: { title: string; description: string; children: React.ReactNode; t: (key: string, values?: Record<string, string | number>) => string }) {
  return (
    <>
      <SkipLink />
      <main id="main" className="auth-main">
        <ThemeToggle />
        <div className="auth-layout">
          <div className="auth-form-col auth-rise" style={{ animationDelay: `${entranceDelay(1)}ms` }}>
            <div className="auth-card">
              <div className="auth-card-brand">
                <Mark className="size-8" />
                <div>
                  <div className="auth-card-word">crowsnest</div>
                  <div className="auth-card-tag">{t("app.tagline")}</div>
                </div>
              </div>
              <div className="hairline" style={{ marginBottom: 20 }} />
              <h1 className="auth-card-title">{title}</h1>
              <p className="auth-card-desc">{description}</p>
              {children}
            </div>
            <p className="auth-foot-note">{t("auth.footerNote")}</p>
          </div>
          <div className="hidden lg:block">
            <HeroColumn t={t} />
          </div>
        </div>
        {/* Mobile: hero content below the form */}
        <div className="lg:hidden" style={{ width: "100%", maxWidth: 560, marginTop: 40 }}>
          <HeroColumn t={t} />
        </div>
      </main>
    </>
  );
}

function ErrorText({ error, t }: { error: unknown; t: (key: string, values?: Record<string, string | number>) => string }) {
  if (!error) return null;
  return (
    <p role="alert" className="auth-error">
      {error instanceof Error ? error.message : t("errors.requestFailed")}
    </p>
  );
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
  const { t } = useTranslate();
  const [show, setShow] = useState(false);
  const toggleLabel = passwordToggleLabel(show, t("auth.showPassword"), t("auth.hidePassword"));
  const warning = capsLockWarning(capsLock, t("auth.capsLockOn"));
  return (
    <div className="auth-password-wrap">
      <Input
        type={show ? "text" : "password"}
        autoComplete={autoComplete}
        minLength={minLength}
        aria-describedby={describedBy}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyUp={(e) => onCapsLock(e.getModifierState("CapsLock"))}
        onBlur={() => onCapsLock(false)}
        style={{ paddingRight: 40 }}
        required
      />
      <button type="button" onClick={() => setShow((v) => !v)} aria-label={toggleLabel} title={toggleLabel} className="auth-password-toggle">
        {show ? <IconEyeOff size={15} /> : <IconEye size={15} />}
      </button>
      {warning ? (
        <p role="status" className="auth-caps-warning">
          {warning}
        </p>
      ) : null}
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
        className="auth-form"
        onSubmit={async (e) => {
          e.preventDefault();
          await login.mutateAsync({ email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="auth-field">
          {t("auth.email")}
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="auth-field">
          {t("auth.password")}
          <PasswordInput value={password} onChange={setPassword} autoComplete="current-password" capsLock={capsLock} onCapsLock={setCapsLock} />
        </label>
        <ErrorText error={login.error} t={t} />
        <Button type="submit" className="auth-submit" disabled={login.isPending}>
          {login.isPending ? t("auth.signingIn") : t("auth.signIn")}
        </Button>
      </form>
      {state.data?.oidcEnabled && (
        <div className="auth-oidc">
          <Button type="button" variant="outline" className="auth-submit" disabled={oidcStart.isPending} onClick={() => void oidcStart.mutate("/")}>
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
        className="auth-form"
        onSubmit={async (e) => {
          e.preventDefault();
          await setup.mutateAsync({ name, email, password });
          navigate("/", { replace: true });
        }}
      >
        <label className="auth-field">
          {t("auth.name")}
          <Input autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} required />
        </label>
        <label className="auth-field">
          {t("auth.email")}
          <Input type="email" autoComplete="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
        </label>
        <label className="auth-field">
          {t("auth.password")}
          <PasswordInput
            value={password}
            onChange={setPassword}
            autoComplete="new-password"
            minLength={12}
            describedBy="setup-password-help"
            capsLock={capsLock}
            onCapsLock={setCapsLock}
          />
          <span id="setup-password-help" className="auth-field-hint" data-met={passwordMeetsMinimum(password, 12)}>
            {t("auth.atLeast12Chars")}
          </span>
        </label>
        <ErrorText error={setup.error} t={t} />
        <Button type="submit" className="auth-submit" disabled={setup.isPending}>
          {setup.isPending ? t("auth.creating") : t("auth.createAccount")}
        </Button>
      </form>
    </AuthFrame>
  );
}
