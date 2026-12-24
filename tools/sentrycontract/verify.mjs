// Verify that each SDK's unique exception reached crowsnest and was grouped
// into an issue, by reading the issues API with a monitors:read token.
//
// Required environment:
//   CROWSNEST_BASE_URL     example http://127.0.0.1:8080
//   CROWSNEST_READ_TOKEN   cn_ project API key with monitors:read
//   CROWSNEST_MARKER_NODE     unique message sent by send-node.mjs
//   CROWSNEST_MARKER_BROWSER  unique message sent by send-browser.mjs
//   CROWSNEST_MARKER_GO       unique message sent by the Go sender
//   CROWSNEST_MARKER_PYTHON   unique message sent by the Python sender
// Optional:
//   CROWSNEST_VERIFY_TIMEOUT_MS   default 90000

const env = (name) => process.env[name]?.trim() ?? ''
const base = env('CROWSNEST_BASE_URL').replace(/\/+$/, '')
const token = env('CROWSNEST_READ_TOKEN')
const markers = {
  node: env('CROWSNEST_MARKER_NODE'),
  browser: env('CROWSNEST_MARKER_BROWSER'),
  go: env('CROWSNEST_MARKER_GO'),
  python: env('CROWSNEST_MARKER_PYTHON'),
}
const timeoutMs = Number(env('CROWSNEST_VERIFY_TIMEOUT_MS') || 90_000)

if (!base || !token || Object.values(markers).some((m) => !m)) {
  console.error('CROWSNEST_BASE_URL, CROWSNEST_READ_TOKEN and all four CROWSNEST_MARKER_* values are required')
  process.exit(2)
}

const headers = { authorization: `Bearer ${token}` }

async function getJson(path) {
  const res = await fetch(`${base}${path}`, { headers })
  if (!res.ok) throw new Error(`GET ${path} failed: HTTP ${res.status} ${await res.text()}`)
  return res.json()
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

const found = new Map()
const checked = new Set()
let lastError = ''
const deadline = Date.now() + timeoutMs

while (Date.now() < deadline && found.size < Object.keys(markers).length) {
  try {
    const body = await getJson('/api/v1/issues?limit=100')
    const issues = body.issues ?? []
    for (const issue of issues) {
      if (checked.has(issue.id)) continue
      let detail
      try {
        detail = await getJson(`/api/v1/issues/${encodeURIComponent(issue.id)}/events`)
      } catch (err) {
        // Transient read failure; retry this issue on the next poll round.
        lastError = String(err)
        continue
      }
      checked.add(issue.id)
      const haystack = JSON.stringify({ issue, events: detail.events ?? [] })
      for (const [sdk, marker] of Object.entries(markers)) {
        if (!found.has(sdk) && haystack.includes(marker)) {
          found.set(sdk, { issueId: issue.id, title: issue.title, eventCount: issue.eventCount })
        }
      }
    }
  } catch (err) {
    lastError = String(err)
  }
  if (found.size < Object.keys(markers).length) await sleep(1000)
}

const lines = []
let failed = false
for (const [sdk, marker] of Object.entries(markers)) {
  const hit = found.get(sdk)
  if (hit) {
    lines.push(`ok   ${sdk}: issue ${hit.issueId} ("${hit.title}", ${hit.eventCount} events) contains marker ${marker}`)
  } else {
    failed = true
    lines.push(`FAIL ${sdk}: no issue contains marker ${marker}`)
  }
}

if (failed) {
  console.error(lines.join('\n'))
  try {
    const body = await getJson('/api/v1/issues?limit=100')
    const seen = (body.issues ?? []).map((i) => `${i.id} title=${JSON.stringify(i.title)} culprit=${JSON.stringify(i.culprit)} events=${i.eventCount}`)
    console.error(`diagnostics: ${seen.length} issue(s) visible: ${seen.join('; ') || '(none)'}`)
  } catch (err) {
    console.error(`diagnostics: could not list issues: ${err}`)
  }
  if (lastError) console.error(`last read error: ${lastError}`)
  console.error('hint: check the crowsnest server log for sentry drain failures; the spool drainer ticks every second')
  process.exit(1)
}

console.log(lines.join('\n'))
console.log(JSON.stringify({ ok: true, issues: Object.fromEntries(found) }))
