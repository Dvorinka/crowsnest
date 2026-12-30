import { IconExternalLink, IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import { useDeleteStatusPageSubscriber, useMonitors, usePublicStatus, usePutStatusPage, useStatusPageConfig, useStatusPageSubscribers, useStatusPages, type Monitor } from "@/api/hooks";
import { ApiError } from "@/api/client";
import { QueryState } from "@/components/query-state";
import { Card, Pennant, Strip, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";

const SLUG = /^[a-z0-9-]{1,63}$/;
const MAX_CSS = 20 * 1024;
const flag: Record<string, Status> = { up: "up", degraded: "warn", down: "down", paused: "off" };
const bar: Record<string, string> = { up: "u", degraded: "w", down: "d", none: "n" };

type Group = { name: string; monitorIds: string[] };

function Opener({ onOpen }: { onOpen: (slug: string) => void }) {
  const { t } = useTranslate();
  const [slug, setSlug] = useState("");
  const ok = SLUG.test(slug);
  return (
    <form
      className="sp-open"
      onSubmit={(e) => {
        e.preventDefault();
        if (ok) onOpen(slug);
      }}
    >
      <label htmlFor="sp-slug">{t("statusPages.address")}</label>
      <div className="sp-slug">
        <span className="mono">{window.location.host}/status/</span>
        <input id="sp-slug" className="mono" value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="acme" autoComplete="off" spellCheck={false} />
      </div>
      <button type="submit" className="btn pri sm" disabled={!ok}>
        {t("statusPages.openOrCreate")}
      </button>
      <p className="sub">{t("statusPages.slugHint")}</p>
    </form>
  );
}

function Editor({ slug, monitors }: { slug: string; monitors: Monitor[] }) {
  const { toast } = useApp();
  const { t } = useTranslate();
  const config = useStatusPageConfig(slug);
  const put = usePutStatusPage();
  const missing = config.error && /not exist|404|not_found/i.test(config.error.message);
  const [title, setTitle] = useState("");
  const [groups, setGroups] = useState<Group[]>([{ name: "Website", monitorIds: [] }]);
  const [customCss, setCustomCss] = useState("");
  const [privatePage, setPrivatePage] = useState(false);
  const [password, setPassword] = useState("");
  const [passwordSet, setPasswordSet] = useState(false);
  const [removePassword, setRemovePassword] = useState(false);

  useEffect(() => {
    if (!config.data) return;
    setTitle(config.data.title);
    setCustomCss(config.data.customCss ?? "");
    setPrivatePage(config.data.private ?? false);
    setPassword("");
    setPasswordSet(config.data.passwordProtected ?? false);
    setRemovePassword(false);
    const g = (config.data.groups as unknown as Group[]).map((x) => ({ name: String(x.name ?? ""), monitorIds: Array.isArray(x.monitorIds) ? x.monitorIds.map(String) : [] }));
    if (g.length) setGroups(g);
  }, [config.data]);

  if (config.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (config.error && !missing) return <QueryState loading={false} error={config.error}>{null}</QueryState>;

  const cssTooLarge = new TextEncoder().encode(customCss).length > MAX_CSS;
  const passwordTooShort = password.length > 0 && password.length < 8;
  const problem = !title.trim() ? t("statusPages.titleRequired") : groups.some((g) => !g.name.trim()) ? t("statusPages.groupNameRequired") : groups.some((g) => g.monitorIds.length === 0) ? t("statusPages.groupCheckRequired") : cssTooLarge ? t("statusPages.customCssCount", { count: new TextEncoder().encode(customCss).length }) : passwordTooShort ? t("statusPages.passwordClearHint") : null;
  const toggle = (gi: number, id: string) => setGroups((gs) => gs.map((g, i) => (i !== gi ? g : { ...g, monitorIds: g.monitorIds.includes(id) ? g.monitorIds.filter((x) => x !== id) : [...g.monitorIds, id] })));

  return (
    <Card title={missing ? t("statusPages.newPage") : t("statusPages.editPage")} action={<span className="sub">{missing ? t("statusPages.notSavedYet") : t("statusPages.savedLiveHint")}</span>}>
      <form
        className="sp-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (problem) return;
          const body: Parameters<typeof put.mutate>[0]["body"] = {
            title: title.trim(),
            groups: groups.map((g) => ({ name: g.name.trim(), monitorIds: g.monitorIds })),
            customCss,
            private: privatePage,
          };
          if (password) body.password = password;
          else if (removePassword) body.password = "";
          put.mutate(
            { slug, body },
            { onSuccess: () => toast(missing ? t("statusPages.published") : t("statusPages.saved"), { tone: "up" }), onError: (err) => toast(err.message, { tone: "down" }) },
          );
        }}
      >
        <label className="sp-field">
          <span>{t("statusPages.title")}</span>
          <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t("statusPages.titlePlaceholder")} maxLength={160} />
        </label>
        {groups.map((g, gi) => (
          <fieldset key={gi} className="sp-group">
            <div className="sp-group-h">
              <input aria-label={t("statusPages.groupNameAria", { n: gi + 1 })} value={g.name} onChange={(e) => setGroups((gs) => gs.map((x, i) => (i === gi ? { ...x, name: e.target.value } : x)))} placeholder={t("statusPages.groupNamePlaceholder")} />
              <span className="sub">{t("statusPages.checksCount", { count: g.monitorIds.length })}</span>
              {groups.length > 1 && (
                <button type="button" className="icon-btn" aria-label={t("statusPages.removeGroup", { name: g.name || String(gi + 1) })} onClick={() => setGroups((gs) => gs.filter((_, i) => i !== gi))}>
                  <IconTrash size={15} />
                </button>
              )}
            </div>
            <div className="sp-pick">
              {monitors.length === 0 && <span className="sub">{t("statusPages.noChecks")}</span>}
              {monitors.map((m) => (
                <button key={m.id} type="button" className="sp-chip" aria-pressed={g.monitorIds.includes(m.id)} onClick={() => toggle(gi, m.id)}>
                  <Pennant status={flag[m.status] ?? "off"} size={11} />
                  {m.name}
                </button>
              ))}
            </div>
          </fieldset>
        ))}
        <label className="sp-field">
          <span>{t("statusPages.customCss")}</span>
          <textarea
            className="mono"
            rows={5}
            value={customCss}
            onChange={(e) => setCustomCss(e.target.value)}
            spellCheck={false}
            placeholder="body { background: var(--sp-bg); }"
            aria-describedby="sp-css-hint"
          />
          <span className="sub" id="sp-css-hint">
            {t("statusPages.customCssHint")} <span className={cssTooLarge ? "down" : undefined}>{t("statusPages.customCssCount", { count: new TextEncoder().encode(customCss).length })}</span>
          </span>
        </label>
        <div className="sp-option">
          <Checkbox checked={privatePage} onCheckedChange={(v) => setPrivatePage(Boolean(v))} aria-label={t("statusPages.privatePage")} />
          <span>
            <b>{t("statusPages.privatePage")}</b>
            <span className="sub">{t("statusPages.privateHint")}</span>
          </span>
        </div>
        <div className="sp-field">
          <span>{t("statusPages.password")}</span>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(e) => { setPassword(e.target.value); if (e.target.value) setRemovePassword(false); }}
              placeholder={passwordSet && !removePassword ? t("statusPages.passwordSet") : t("statusPage.passwordLabel")}
              aria-label={t("statusPages.password")}
              maxLength={72}
            />
            {passwordSet && !removePassword && (
              <Button type="button" size="sm" variant="outline" onClick={() => { setRemovePassword(true); setPassword(""); }}>
                {t("statusPages.passwordRemove")}
              </Button>
            )}
            {removePassword && (
              <span className="pill warn">{t("statusPages.passwordRemove")}</span>
            )}
          </div>
          <span className="sub">{passwordSet ? t("statusPages.passwordClearHint") : t("statusPages.passwordHint")}</span>
        </div>
        <div className="sp-actions">
          <button type="button" className="btn ghost sm" onClick={() => setGroups((gs) => [...gs, { name: "", monitorIds: [] }])} disabled={groups.length >= 20}>
            <IconPlus size={14} />
            {t("statusPages.addGroup")}
          </button>
          <span className="grow" />
          {problem && <span className="sub">{problem}</span>}
          <button type="submit" className="btn pri sm" disabled={!!problem || put.isPending}>
            {missing ? t("statusPages.publishPage") : t("settings.saveChanges")}
          </button>
        </div>
      </form>
    </Card>
  );
}

function Subscribers({ slug }: { slug: string }) {
  const { t, lang } = useTranslate();
  const { toast, confirm } = useApp();
  const q = useStatusPageSubscribers(slug);
  const del = useDeleteStatusPageSubscriber();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const list = q.data ?? [];
  const pending = list.filter((s) => !s.confirmedAt).length;
  return (
    <Card title={t("statusPages.subscribers")} action={<span className="sub">{t("statusPages.subscribersCount", { count: list.length })}{pending > 0 ? `, ${t("statusPages.subscribersPendingCount", { count: pending })}` : ""}</span>} pad={false}>
      <p className="sub" style={{ padding: "10px 16px", margin: 0 }}>{t("statusPages.subscribersDesc")}</p>
      {q.isPending ? (
        <p className="empty-line">{t("common.loading")}</p>
      ) : q.error ? (
        <p className="empty-line text-danger-foreground">{q.error.message}</p>
      ) : list.length === 0 ? (
        <p className="empty-line">{t("statusPages.noSubscribers")}</p>
      ) : (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("auth.email")}</th>
                <th scope="col">{t("settings.colStatus")}</th>
                <th scope="col" className="hide-sm">{t("settings.colTime")}</th>
                <th scope="col" className="r">{t("components.queryRules.colActions")}</th>
              </tr>
            </thead>
            <tbody>
              {list.map((sub) => (
                <tr key={sub.id}>
                  <th scope="row" className="mono">{sub.email}</th>
                  <td>
                    <span className={sub.confirmedAt ? "pill up" : "pill warn"}>
                      {sub.confirmedAt ? t("statusPages.subscriberConfirmed") : t("statusPages.subscriberPending")}
                    </span>
                  </td>
                  <td className="hide-sm mono whitespace-nowrap">{new Date(sub.createdAt).toLocaleString(locale)}</td>
                  <td className="r">
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      className="text-danger-foreground"
                      aria-label={t("statusPages.deleteSubscriber", { email: sub.email })}
                      onClick={async () => {
                        if (await confirm({ title: t("statusPages.deleteSubscriberTitle", { email: sub.email }), action: t("common.delete"), danger: true })) { // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                          await del.mutateAsync({ slug, id: sub.id });
                          toast(t("statusPages.subscriberDeleted"), { tone: "up" });
                        }
                      }}
                    >
                      <IconTrash size={14} />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

/** What visitors see, from the same public endpoint they load. */
function Preview({ slug }: { slug: string }) {
  const { t } = useTranslate();
  const q = usePublicStatus(slug);
  if (q.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (q.error || !q.data) {
    const protectedPage = q.error instanceof ApiError && q.error.code === "password_required";
    return <Card title={t("statusPages.visitorsSee")}>
      <p className="sub" style={{ margin: 0 }}>{protectedPage ? t("statusPage.passwordGateTitle") : t("statusPages.publishToPreview")}</p>
    </Card>;
  }
  const p = q.data;
  const all = (p.groups ?? []).flatMap((g) => g.monitors ?? []);
  const down = all.filter((m) => m.status === "down").length;
  const slow = all.filter((m) => m.status === "degraded").length;
  const state: Status = down ? "down" : slow ? "warn" : "up";
  const open = (p.incidents ?? []).filter((i) => i.state === "open");
  return (
    <Card
      title={t("statusPages.visitorsSee")}
      action={
        <a className="btn ghost sm" href={`/status/${slug}`} target="_blank" rel="noreferrer">
          {t("statusPages.openPublicPage")}
          <IconExternalLink size={13} />
        </a>
      }
    >
      <div className="sp-prev" data-state={state}>
        <div className="sp-prev-h">
          <Pennant status={state} size={20} wave={state !== "up"} />
          <div>
            <b>{p.title}</b>
            <span>{down ? (down === 1 ? t("statusPages.partDownOne") : t("statusPages.partsDown", { count: down })) : slow ? (slow === 1 ? t("statusPages.partSlowOne") : t("statusPages.partsSlow", { count: slow })) : t("statusPages.everythingWorks")}</span>
          </div>
        </div>
        {open.map((i) => (
          <div key={i.id} className="sp-inc">
            <b>{i.monitorName ?? t("common.incident")}</b>
            <span>{i.title || t("statusPage.investigating")}</span>
          </div>
        ))}
        {(p.groups ?? []).map((g) => (
          <div key={g.name} className="sp-prev-g">
            <span className="sp-prev-gl">{g.name}</span>
            {(g.monitors ?? []).map((m) => (
              <div key={m.id} className="sp-prev-m">
                <div className="sp-prev-mh">
                  <Pennant status={flag[m.status ?? ""] ?? "off"} size={11} />
                  <span>{m.name}</span>
                  <span className="grow" />
                  <span className="sub">{m.uptime?.d90 != null ? `${m.uptime.d90.toFixed(2)}%` : t("analytics.noData")}</span>
                </div>
                <Strip cells={((m.history ?? []) as string[]).map((c) => bar[c] ?? "n").join("") || "n"} h={18} days />
              </div>
            ))}
          </div>
        ))}
      </div>
    </Card>
  );
}

/** Status pages: the public face of your checks. Incidents on the checks you pick show up there on their own. */
export function StatusPagesPage() {
  const { t } = useTranslate();
  const pagesQ = useStatusPages();
  const uptimeEnabled = useModuleEnabled("uptime");
  const monitors = useMonitors(uptimeEnabled);
  const [slug, setSlug] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  if (pagesQ.isPending || pagesQ.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("nav.statusPages")}</h1>
        <QueryState loading={pagesQ.isPending} error={pagesQ.error}>{null}</QueryState>
      </div>
    );
  }
  const known = (pagesQ.data ?? []).map((p) => p.slug);
  const current = slug && (known.includes(slug) || !adding) ? slug : (known[0] ?? null);
  const open = (s: string) => {
    setSlug(s);
    setAdding(false);
  };
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.statusPages")}</h1>
          <p>{t("statusPages.desc")}</p>
        </div>
      </div>
      {(known.length > 0 || adding) && (
        <div className="tabs" role="tablist" aria-label={t("nav.statusPages")}>
          {known.map((s) => (
            <button key={s} type="button" role="tab" aria-selected={s === current && !adding} onClick={() => open(s)}>
              /status/{s}
            </button>
          ))}
          <button type="button" role="tab" aria-selected={adding} onClick={() => setAdding(true)}>
            <IconPlus size={13} style={{ verticalAlign: -2 }} /> {t("statusPages.anotherPage")}
          </button>
        </div>
      )}
      {!current || adding ? (
        <Card title={known.length ? t("statusPages.openAnother") : t("statusPages.startPage")}>
          <Opener onOpen={open} />
        </Card>
      ) : monitors.isPending || monitors.error ? (
        <QueryState loading={monitors.isPending} error={monitors.error}>{null}</QueryState>
      ) : (
        <>
          <div className="sp-grid" key={current}>
            <Editor slug={current} monitors={monitors.data ?? []} />
            <Preview slug={current} />
          </div>
          <Subscribers slug={current} />
        </>
      )}
    </div>
  );
}
