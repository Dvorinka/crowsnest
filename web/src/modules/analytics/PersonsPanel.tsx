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
        title="Persons"
        sub="Profiles built from identity events, with event history and replay links."
        action={
          <button type="button" className="btn sm ghost" onClick={() => void q.refetch()} disabled={q.isFetching}>
            <IconRefresh size={14} />
            Refresh
          </button>
        }
      >
        <form className="an-form" onSubmit={submit}>
          <div className="an-field an-field-grow">
            <label htmlFor="an-person-search">Search persons</label>
            <div className="input an-search-input">
              <IconSearch size={15} />
              <input
                id="an-person-search"
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                placeholder="Email, distinct ID or property value"
                autoComplete="off"
                maxLength={200}
              />
              {draft && (
                <button
                  type="button"
                  className="icon-btn"
                  aria-label="Clear person search"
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
            Search
          </button>
        </form>

        {q.isPending ? (
          <p className="sub an-status" role="status">
            Loading persons...
          </p>
        ) : q.error ? (
          <div role="alert" className="callout down">
            {errorMessage(q.error, "Could not load persons.")}
          </div>
        ) : persons.length === 0 ? (
          <p className="empty-line">{search ? `No persons match "${search}".` : "No person profiles in this project yet."}</p>
        ) : (
          <div className="tw an-persons-table">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">Person</th>
                  <th scope="col">Properties</th>
                  <th scope="col" className="r">
                    Events
                  </th>
                  <th scope="col" className="r">
                    Errors
                  </th>
                  <th scope="col">Last seen</th>
                  <th scope="col">Last event</th>
                  <th scope="col">
                    <span className="sr-only">Inspect</span>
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
                          aria-label={`Inspect person ${primary}`}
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
                      <td className="r tabular-nums">{formatCount(person.eventCount)}</td>
                      <td className="r tabular-nums">
                        <span className={person.errorCount > 0 ? "down" : "muted"}>{formatCount(person.errorCount)}</span>
                      </td>
                      <td className="nowrap">{formatRelativeTime(person.lastSeenAt)}</td>
                      <td className="mono an-ellipsis" title={person.lastEvent}>
                        {person.lastEvent || "-"}
                      </td>
                      <td className="r">
                        <button
                          type="button"
                          className="btn sm ghost"
                          onClick={() => setPersonId(person.id)}
                          aria-label={`Open person ${primary}`}
                        >
                          Inspect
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

      <Drawer open={!!personId} onClose={() => setPersonId(null)} label="Person profile">
        {personId && <PersonDetail id={personId} enabled={enabled} onClose={() => setPersonId(null)} />}
      </Drawer>
    </>
  );
}

function PersonDetail({ id, enabled, onClose }: { id: string; enabled: boolean; onClose: () => void }) {
  const { confirm, toast } = useApp();
  const detailQ = useAnalyticsPerson(id, enabled);
  const deleteMutation = useDeleteAnalyticsPerson();
  const data = detailQ.data;
  const person = data?.person;

  const startDelete = async (target: AnalyticsPerson) => {
    const distinctId = personPrimaryId(target);
    const ok = await confirm({ // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
      title: "Delete person?",
      body: `Delete ${distinctId} with their events, profile and recorded sessions? This cannot be undone.`,
      action: "Delete person",
      danger: true,
    });
    if (!ok) return;
    deleteMutation.mutate(
      { distinctId },
      {
        onSuccess: (result) => {
          toast(`Deleted ${formatCount(result.deletedEvents)} events and ${formatCount(result.deletedSessions)} sessions for ${distinctId}.`, { tone: "up" });
          onClose();
        },
        onError: (err) => toast(errorMessage(err, "Could not delete the person."), { tone: "down" }),
      },
    );
  };

  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub" style={{ flex: 1 }}>
          Person
        </span>
        <button type="button" className="icon-btn" aria-label="Close" onClick={onClose}>
          <IconX size={16} />
        </button>
      </div>

      {detailQ.isPending ? (
        <p className="sub" role="status">
          Loading person...
        </p>
      ) : detailQ.error || !data || !person ? (
        <>
          <div role="alert" className="callout down">
            {errorMessage(detailQ.error, "Could not load the person.")}
          </div>
          <button type="button" className="btn ghost" onClick={onClose}>
            Close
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
              <dt>Events</dt>
              <dd>{formatCount(person.eventCount)}</dd>
            </div>
            <div>
              <dt>Errors</dt>
              <dd className={person.errorCount > 0 ? "down" : undefined}>{formatCount(person.errorCount)}</dd>
            </div>
            <div>
              <dt>First seen</dt>
              <dd>{formatRelativeTime(person.firstSeenAt)}</dd>
            </div>
            <div>
              <dt>Last seen</dt>
              <dd>{formatRelativeTime(person.lastSeenAt)}</dd>
            </div>
            <div>
              <dt>Last event</dt>
              <dd className="mono">{person.lastEvent || "-"}</dd>
            </div>
          </dl>

          <section className="an-detail-section">
            <h3>Distinct IDs</h3>
            {person.distinctIds.length === 0 ? (
              <p className="sub">No distinct IDs.</p>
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
            <h3>Properties</h3>
            {propertyEntries(person.properties).length === 0 ? (
              <p className="sub">No properties recorded.</p>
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
            <h3>Replay sessions</h3>
            {data.sessions.length === 0 ? (
              <p className="sub">No recorded sessions for this person.</p>
            ) : (
              <ul className="an-link-list">
                {data.sessions.map((session) => (
                  <li key={session.sessionId}>
                    <Link to={`/sessions?session=${encodeURIComponent(session.sessionId)}`} onClick={onClose}>
                      <span>{formatRelativeTime(session.startedAt)}</span>
                      <span className="sub">
                        <IconPlayerPlay size={12} /> {formatReplayTime(session.durationMs)} - {session.pageCount} pages - {session.errorCount} errors
                      </span>
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </section>

          {person.errorCount > 0 && (
            <section className="an-detail-section">
              <h3>Errors</h3>
              <p className="sub">
                {formatCount(person.errorCount)} error events recorded.{" "}
                <Link to="/issues" onClick={onClose}>
                  Open Issues
                </Link>
              </p>
            </section>
          )}

          <section className="an-detail-section">
            <h3>Event history</h3>
            {data.events.length === 0 ? (
              <p className="sub">No events for this person.</p>
            ) : (
              <>
                <ol className="an-detail-list">
                  {data.events.slice(0, 50).map((event) => (
                    <li key={event.id} className="an-event-item">
                      <span className="an-event-time">{formatRelativeTime(event.timestamp)}</span>
                      <span>
                        <b>{event.event}</b>
                        <span className="sub">{summarizeProperties(event.properties, 3)}</span>
                      </span>
                    </li>
                  ))}
                </ol>
                {data.events.length > 50 && (
                  <p className="sub an-events-note">Showing newest 50 of {formatCount(data.events.length)} events.</p>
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
              {deleteMutation.isPending ? "Deleting..." : "Delete person"}
            </button>
          </div>
        </>
      )}
    </div>
  );
}
