import { IconPlayerPlay, IconRefresh, IconSearch, IconTrash, IconX } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";

import {
  useAnalyticsPerson,
  useAnalyticsPersons,
  useDeleteAnalyticsPerson,
  type AnalyticsPerson,
} from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { Drawer } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import {
  errorMessage,
  formatCount,
  formatRelativeTime,
  personLabel,
  personPrimaryId,
  propertyEntries,
  summarizeProperties,
} from "@/modules/analytics/helpers";
import { formatReplayTime } from "@/modules/sessions/helpers";

export function PersonsPanel({ enabled }: { enabled: boolean }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const [draft, setDraft] = useState("");
  const [search, setSearch] = useState("");
  const [personId, setPersonId] = useState<string | null>(null);
  const q = useAnalyticsPersons(search, enabled);
  const persons = q.data ?? [];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setSearch(draft.trim());
  };

  return (
    <>
      <Card
        title={t("analytics.personsTitle")}
        sub={t("analytics.personsSub")}
        action={
          <button type="button" className="btn sm ghost" onClick={() => void q.refetch()} disabled={q.isFetching}>
            <IconRefresh size={14} />
            {t("domains.refresh")}
          </button>
        }
      >
        <form className="an-form" onSubmit={submit}>
          <div className="an-field an-field-grow">
            <label htmlFor="an-person-search">{t("analytics.searchPersons")}</label>
            <div className="input an-search-input">
              <IconSearch size={15} />
              <input
                id="an-person-search"
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                placeholder={t("analytics.personSearchPlaceholder")}
                autoComplete="off"
                maxLength={200}
              />
              {draft && (
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={t("analytics.clearPersonSearch")}
                  onClick={() => {
                    setDraft("");
                    setSearch("");
                  }}
                >
                  <IconX size={14} />
                </button>
              )}
            </div>
          </div>
          <button type="submit" className="btn">
            {t("common.search")}
          </button>
        </form>

        {q.isPending ? (
          <p className="sub an-status" role="status">
            {t("analytics.loadingPersons")}
          </p>
        ) : q.error ? (
          <div role="alert" className="callout down">
            {errorMessage(q.error, t("analytics.loadPersonsError"))}
          </div>
        ) : persons.length === 0 ? (
          <p className="empty-line">{search ? t("analytics.noPersonsMatch", { search }) : t("analytics.noPersonProfiles")}</p>
        ) : (
          <div className="tw an-persons-table">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("analytics.colPerson")}</th>
                  <th scope="col">{t("analytics.colProperties")}</th>
                  <th scope="col" className="r">
                    {t("analytics.colEvents")}
                  </th>
                  <th scope="col" className="r">
                    {t("analytics.colErrors")}
                  </th>
                  <th scope="col">{t("analytics.colLastSeen")}</th>
                  <th scope="col">{t("analytics.colLastEvent")}</th>
                  <th scope="col">
                    <span className="sr-only">{t("analytics.colInspect")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {persons.map((person) => {
                  const primary = personPrimaryId(person);
                  return (
                    <tr key={person.id}>
                      <th scope="row">
                        <button
                          type="button"
                          className="t-cell-btn an-person-link"
                          onClick={() => setPersonId(person.id)}
                          aria-label={t("analytics.inspectPerson", { id: primary })}
                        >
                          {personLabel(person)}
                        </button>
                        <span className="sub mono an-ellipsis" title={primary}>
                          {primary}
                        </span>
                      </th>
                      <td>
                        <span className="an-props-cell" title={summarizeProperties(person.properties, 6)}>
                          {summarizeProperties(person.properties, 2)}
                        </span>
                      </td>
                      <td className="r tabular-nums">{formatCount(person.eventCount, locale)}</td>
                      <td className="r tabular-nums">
                        <span className={person.errorCount > 0 ? "down" : "muted"}>{formatCount(person.errorCount, locale)}</span>
                      </td>
                      <td className="nowrap">{formatRelativeTime(person.lastSeenAt, Date.now(), t, locale)}</td>
                      <td className="mono an-ellipsis" title={person.lastEvent}>
                        {person.lastEvent || "-"}
                      </td>
                      <td className="r">
                        <button
                          type="button"
                          className="btn sm ghost"
                          onClick={() => setPersonId(person.id)}
                          aria-label={t("analytics.openPerson", { id: primary })}
                        >
                          {t("analytics.inspectBtn")}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Drawer open={!!personId} onClose={() => setPersonId(null)} label={t("analytics.personProfile")}>
        {personId && <PersonDetail id={personId} enabled={enabled} onClose={() => setPersonId(null)} />}
      </Drawer>
    </>
  );
}

function PersonDetail({ id, enabled, onClose }: { id: string; enabled: boolean; onClose: () => void }) {
  const { confirm, toast } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const detailQ = useAnalyticsPerson(id, enabled);
  const deleteMutation = useDeleteAnalyticsPerson();
  const data = detailQ.data;
  const person = data?.person;

  const startDelete = async (target: AnalyticsPerson) => {
    const distinctId = personPrimaryId(target);
    const ok = await confirm({ // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
      title: t("analytics.deletePersonTitle"),
      body: t("analytics.deletePersonBody", { id: distinctId }),
      action: t("analytics.deletePersonAction"),
      danger: true,
    });
    if (!ok) return;
    deleteMutation.mutate(
      { distinctId },
      {
        onSuccess: (result) => {
          toast(t("analytics.deletedPerson", { events: formatCount(result.deletedEvents, locale), sessions: formatCount(result.deletedSessions, locale), id: distinctId }), { tone: "up" });
          onClose();
        },
        onError: (err) => toast(errorMessage(err, t("analytics.deletePersonError")), { tone: "down" }),
      },
    );
  };

  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub" style={{ flex: 1 }}>
          {t("analytics.person")}
        </span>
        <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
          <IconX size={16} />
        </button>
      </div>

      {detailQ.isPending ? (
        <p className="sub" role="status">
          {t("analytics.loadingPerson")}
        </p>
      ) : detailQ.error || !data || !person ? (
        <>
          <div role="alert" className="callout down">
            {errorMessage(detailQ.error, t("analytics.loadPersonError"))}
          </div>
          <button type="button" className="btn ghost" onClick={onClose}>
            {t("common.close")}
          </button>
        </>
      ) : (
        <>
          <div>
            <h2 className="insp-name">{personLabel(person)}</h2>
            <p className="dim mono an-ellipsis" title={personPrimaryId(person)}>
              {personPrimaryId(person)}
            </p>
          </div>

          <dl className="facts">
            <div>
              <dt>{t("analytics.colEvents")}</dt>
              <dd>{formatCount(person.eventCount, locale)}</dd>
            </div>
            <div>
              <dt>{t("analytics.colErrors")}</dt>
              <dd className={person.errorCount > 0 ? "down" : undefined}>{formatCount(person.errorCount, locale)}</dd>
            </div>
            <div>
              <dt>{t("analytics.firstSeen")}</dt>
              <dd>{formatRelativeTime(person.firstSeenAt, Date.now(), t, locale)}</dd>
            </div>
            <div>
              <dt>{t("analytics.colLastSeen")}</dt>
              <dd>{formatRelativeTime(person.lastSeenAt, Date.now(), t, locale)}</dd>
            </div>
            <div>
              <dt>{t("analytics.colLastEvent")}</dt>
              <dd className="mono">{person.lastEvent || "-"}</dd>
            </div>
          </dl>

          <section className="an-detail-section">
            <h3>{t("analytics.distinctIds")}</h3>
            {person.distinctIds.length === 0 ? (
              <p className="sub">{t("analytics.noDistinctIds")}</p>
            ) : (
              <div className="an-props">
                {person.distinctIds.map((distinctId) => (
                  <span key={distinctId} className="an-prop-chip mono" title={distinctId}>
                    {distinctId}
                  </span>
                ))}
              </div>
            )}
          </section>

          <section className="an-detail-section">
            <h3>{t("analytics.colProperties")}</h3>
            {propertyEntries(person.properties).length === 0 ? (
              <p className="sub">{t("analytics.noProperties")}</p>
            ) : (
              <dl className="facts">
                {propertyEntries(person.properties).map((entry) => (
                  <div key={entry.key}>
                    <dt className="mono">{entry.key}</dt>
                    <dd className="an-prop-value">{entry.value}</dd>
                  </div>
                ))}
              </dl>
            )}
          </section>

          <section className="an-detail-section">
            <h3>{t("analytics.replaySessions")}</h3>
            {data.sessions.length === 0 ? (
              <p className="sub">{t("analytics.noSessions")}</p>
            ) : (
              <ul className="an-link-list">
                {data.sessions.map((session) => (
                  <li key={session.sessionId}>
                    <Link to={`/sessions?session=${encodeURIComponent(session.sessionId)}`} onClick={onClose}>
                      <span>{formatRelativeTime(session.startedAt, Date.now(), t, locale)}</span>
                      <span className="sub">
                        <IconPlayerPlay size={12} /> {formatReplayTime(session.durationMs)} - {t("analytics.pagesErrors", { pages: session.pageCount, errors: session.errorCount })}
                      </span>
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </section>

          {person.errorCount > 0 && (
            <section className="an-detail-section">
              <h3>{t("analytics.colErrors")}</h3>
              <p className="sub">
                {t("analytics.recordedErrorEvents", { count: formatCount(person.errorCount, locale) })}{" "}
                <Link to="/issues" onClick={onClose}>
                  {t("analytics.openIssues")}
                </Link>
              </p>
            </section>
          )}

          <section className="an-detail-section">
            <h3>{t("analytics.eventHistory")}</h3>
            {data.events.length === 0 ? (
              <p className="sub">{t("analytics.noEventsPerson")}</p>
            ) : (
              <>
                <ol className="an-detail-list">
                  {data.events.slice(0, 50).map((event) => (
                    <li key={event.id} className="an-event-item">
                      <span className="an-event-time">{formatRelativeTime(event.timestamp, Date.now(), t, locale)}</span>
                      <span>
                        <b>{event.event}</b>
                        <span className="sub">{summarizeProperties(event.properties, 3)}</span>
                      </span>
                    </li>
                  ))}
                </ol>
                {data.events.length > 50 && (
                  <p className="sub an-events-note">{t("analytics.showingNewest", { count: formatCount(data.events.length, locale) })}</p>
                )}
              </>
            )}
          </section>

          <div className="an-person-actions">
            <button
              type="button"
              className="btn danger"
              onClick={() => void startDelete(person)}
              disabled={deleteMutation.isPending}
            >
              <IconTrash size={15} />
              {deleteMutation.isPending ? t("analytics.deleting") : t("analytics.deletePersonAction")}
            </button>
          </div>
        </>
      )}
    </div>
  );
}
