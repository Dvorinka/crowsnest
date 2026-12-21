# crowsnest design preview

A standalone React app showing the "Pennant" design system on every main
screen, with sample data from a fictional shop (Kestrel Supply) during one
incident. It is not part of the product: no API calls, nothing persisted.

> [!NOTE]
> Since 2026-12-20 the design lives in `web/` (tokens in
> `web/src/index.css`, components in `web/src/components/pennant/`). This
> preview is the sketch it grew from. Build new screens in `web/`, not here.

```sh
cd preview
pnpm install
pnpm dev        # http://localhost:5173
pnpm build      # static files in dist/, open dist/index.html directly
```

Screens, by URL hash: `#overview`, `#incident`, `#edge`, `#status` (the
public status page, with an incident toggle), `#hosts`, `#metrics`,
`#errors`, `#traces`, `#logs`, `#analytics`, `#brand` (the design system
sheet). The other sidebar items show their empty states.

Things to try:

- `Ctrl K` (or `/`) and type `db-1`; Enter opens it in the inspector.
- Drag across the Overview chart to zoom; double-click to reset.
- Incident: hover the timeline and the chart follows; "Resolve incident"
  turns the waterline, favicon and tab title green, with Undo.
- Metrics: switch presets; only the series that moved get colour.
- Logs: "Show those errors", drag the histogram, open a line.
- Errors: `j` / `k` to move, Resolve or Ignore with Undo.
- `?` lists every shortcut; `[` collapses the sidebar.

All data is generated in the browser from fixed seeds, so every load tells
the same story.

The system itself is written up in `../docs/design/system.md`.
