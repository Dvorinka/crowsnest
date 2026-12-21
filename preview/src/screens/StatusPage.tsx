import { useState } from "react";
import { rng } from "../lib";
import { useApp } from "../state";
import { Mark, Pennant, Strip, type Status } from "../ui/kit";

function cells(seed: number, today: string, bad = 0.012) {
  const r = rng(seed);
  let s = "";
  for (let i = 0; i < 89; i++) {
    const x = r();
    s += x < bad / 3 ? "d" : x < bad ? "w" : "u";
  }
  return s + today;
}

const comps = (deg: boolean): { name: string; note?: string; s: Status; up: string; c: string }[] => [
  { name: "Storefront", s: "up", up: "99.99%", c: cells(2, "u") },
  { name: "Checkout", note: deg ? "Slower than usual" : undefined, s: deg ? "warn" : "up", up: "99.91%", c: cells(4, deg ? "w" : "u") },
  { name: "Payments", s: "up", up: "99.98%", c: cells(6, "u") },
  { name: "Search", s: "up", up: "100%", c: cells(8, "u", 0) },
  { name: "Accounts and sign-in", s: "up", up: "99.99%", c: cells(10, "u") },
  { name: "Public API", s: "up", up: "99.97%", c: cells(12, "u") },
];

export function StatusPage() {
  const { resolved } = useApp();
  const [deg, setDeg] = useState(!resolved);
  const [sub, setSub] = useState<"closed" | "open" | "sent">("closed");
  const [email, setEmail] = useState("");
  const s: Status = deg ? "warn" : "up";
  return (
    <div style={{ minHeight: "100%", background: "var(--void)", position: "relative", overflow: "hidden" }}>
      <div
        aria-hidden="true"
        style={{
          position: "absolute",
          left: "50%",
          top: -260,
          width: 1100,
          height: 640,
          transform: "translateX(-50%)",
          background: `radial-gradient(closest-side, ${deg ? "rgb(247 179 43 / 0.16)" : "rgb(34 197 94 / 0.2)"}, transparent)`,
          pointerEvents: "none",
        }}
      />
      <div style={{ display: "flex", justifyContent: "center", gap: 10, padding: "10px 16px", borderBottom: "1px solid var(--line)", background: "var(--bg)", position: "relative", flexWrap: "wrap", alignItems: "center" }}>
        <a href="#overview" className="btn sm ghost">Back to the app</a>
        <span className="sub">Public status page preview. Show it</span>
        <div className="seg" role="group" aria-label="Status page state">
          <button type="button" aria-pressed={!deg} onClick={() => setDeg(false)}>All clear</button>
          <button type="button" aria-pressed={deg} onClick={() => setDeg(true)}>During an incident</button>
        </div>
      </div>

      <div style={{ maxWidth: 880, margin: "0 auto", padding: "28px 20px 64px", position: "relative" }}>
        <header style={{ display: "flex", alignItems: "center", gap: 12 }}>
          <span style={{ width: 34, height: 34, borderRadius: 9, display: "grid", placeItems: "center", background: "#f0f4f1", color: "#0a0d0b", fontWeight: 700 }}>K</span>
          <b style={{ fontSize: 17, fontWeight: 600, letterSpacing: "-0.02em" }}>Kestrel Supply</b>
          <span className="grow" style={{ flex: 1 }} />
          {sub === "closed" && (
            <button type="button" className="btn" onClick={() => setSub("open")}>
              Get updates by email
            </button>
          )}
        </header>
        {sub !== "closed" && (
          <form
            className="card subscribe"
            onSubmit={(e) => {
              e.preventDefault();
              if (/.+@.+\..+/.test(email)) setSub("sent");
            }}
          >
            {sub === "sent" ? (
              <p style={{ margin: 0 }}>
                Check <b>{email}</b> for a link to confirm. We only write when something changes.
              </p>
            ) : (
              <>
                <label className="input" style={{ flex: 1 }}>
                  <span className="sr">Email address</span>
                  <input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} placeholder="you@example.com" autoFocus />
                </label>
                <button type="submit" className="btn pri">Subscribe</button>
                <button type="button" className="btn ghost" onClick={() => setSub("closed")}>Cancel</button>
              </>
            )}
          </form>
        )}

        <section style={{ textAlign: "center", padding: "72px 0 56px" }}>
          <div style={{ display: "inline-grid", placeItems: "center", width: 112, height: 112, borderRadius: 30, background: deg ? "var(--amber-wash)" : "var(--green-wash)", border: `1px solid ${deg ? "rgb(247 179 43 / 0.3)" : "rgb(34 197 94 / 0.3)"}` }}>
            <Pennant status={s} size={64} wave />
          </div>
          <h1 style={{ margin: "28px 0 0", fontSize: 52, lineHeight: 1.04, fontWeight: 600, letterSpacing: "-0.045em" }}>
            {deg ? "Checkout is slower than usual" : "Everything is working"}
          </h1>
          <p style={{ margin: "14px auto 0", maxWidth: 560, fontSize: 17, color: "var(--text-2)" }}>
            {deg
              ? "Placing an order can take up to 20 seconds. Browsing, search and accounts work normally. Next update by 15:00."
              : "Checked every 30 seconds from Frankfurt, Virginia and Singapore. Last check 14 seconds ago."}
          </p>
        </section>

        {deg && (
          <section className="card" style={{ padding: 20, marginBottom: 20, borderColor: "rgb(247 179 43 / 0.35)" }}>
            <div style={{ display: "flex", gap: 10, alignItems: "center" }}>
              <span className="pill warn"><Pennant status="warn" size={12} />Investigating</span>
              <span className="sub">Updated 14:09</span>
            </div>
            <p style={{ margin: "12px 0 0", fontSize: 15 }}>
              We found the cause: a database change in this afternoon's release makes order lookups slow. We are restoring it now. No orders or payments are lost; slow orders complete.
            </p>
          </section>
        )}

        <section className="card" style={{ overflow: "hidden" }}>
          {comps(deg).map((c, i) => (
            <div key={c.name} className="sp-row" style={{ display: "grid", gridTemplateColumns: "minmax(0, 220px) minmax(0,1fr) 64px", gap: 20, alignItems: "center", padding: "16px 20px", borderTop: i ? "1px solid var(--line)" : undefined }}>
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <Pennant status={c.s} size={15} />
                <span>
                  <b style={{ fontWeight: 550, display: "block" }}>{c.name}</b>
                  {c.note && <span className="sub warn">{c.note}</span>}
                </span>
              </div>
              <Strip cells={c.c} h={28} days />
              <span style={{ textAlign: "right", fontWeight: 550 }}>{c.up}</span>
            </div>
          ))}
          <div className="sub" style={{ display: "flex", justifyContent: "space-between", padding: "10px 20px", borderTop: "1px solid var(--line)" }}>
            <span>90 days ago</span>
            <span>Uptime over 90 days</span>
            <span>Today</span>
          </div>
        </section>

        <section style={{ marginTop: 44 }}>
          <h2 style={{ margin: "0 0 14px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Past incidents</h2>
          {[
            { d: "December 2", t: "Card payments failed for some customers", body: "From 09:12 to 09:40. Our payment provider rejected requests after a certificate change on their side. We now check their endpoint every minute." },
            { d: "November 14", t: "Search results were out of date", body: "From 16:05 to 17:30. The search index stopped updating after a restart. Results caught up by 17:30." },
          ].map((p) => (
            <article className="split" key={p.d} style={{ display: "grid", gridTemplateColumns: "140px minmax(0,1fr)", gap: 20, padding: "16px 0", borderTop: "1px solid var(--line)" }}>
              <span className="muted">{p.d}</span>
              <span>
                <b style={{ fontWeight: 550, display: "flex", alignItems: "center", gap: 8 }}>{p.t}<span className="pill up" style={{ height: 20 }}>Resolved</span></b>
                <span className="dim" style={{ display: "block", marginTop: 4 }}>{p.body}</span>
              </span>
            </article>
          ))}
        </section>

        <footer style={{ marginTop: 56, display: "flex", alignItems: "center", justifyContent: "center", gap: 8, color: "var(--text-3)", fontSize: 13 }}>
          <Mark size={18} />
          Status page by crowsnest
        </footer>
      </div>
    </div>
  );
}
