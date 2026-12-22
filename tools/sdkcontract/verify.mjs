import { Analytics } from '@segment/analytics-node'
import { PostHog } from 'posthog-node'

const usage = `Required environment:
  CROWSNEST_BASE_URL        example http://127.0.0.1:8080
  CROWSNEST_POSTHOG_KEY     cni_ ingest key with the events protocol
  CROWSNEST_SEGMENT_KEY     cni_ ingest key with the events protocol
  CROWSNEST_READ_TOKEN      cn_ project API key with events:read

Runs the official posthog-node and @segment/analytics-node clients against the
wire-compatible receivers, then verifies both events through the read API.
`

const env = (name) => process.env[name]?.trim() ?? ''
const base = env('CROWSNEST_BASE_URL').replace(/\/+$/, '')
const posthogKey = env('CROWSNEST_POSTHOG_KEY')
const segmentKey = env('CROWSNEST_SEGMENT_KEY')
const readToken = env('CROWSNEST_READ_TOKEN')
if (!base || !posthogKey || !segmentKey || !readToken) {
  console.error(usage)
  process.exit(2)
}

const suffix = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`
const posthogEvent = `sdk_contract_posthog_${suffix}`
const posthogAiEvent = `sdk_contract_posthog_ai_${suffix}`
const segmentEvent = `sdk_contract_segment_${suffix}`
const identity = `sdk-contract-${suffix}`

async function readEvent(name) {
  const url = `${base}/api/v1/events?name=${encodeURIComponent(name)}&limit=5`
  const res = await fetch(url, { headers: { authorization: `Bearer ${readToken}` } })
  if (!res.ok) throw new Error(`read events failed for ${name}: HTTP ${res.status} ${await res.text()}`)
  const body = await res.json()
  return body.events ?? []
}

async function waitForEvent(name, timeoutMs = 10_000) {
  const deadline = Date.now() + timeoutMs
  let lastError
  while (Date.now() < deadline) {
    try {
      const rows = await readEvent(name)
      if (rows.length > 0) return rows[0]
    } catch (err) {
      lastError = err
    }
    await new Promise((resolve) => setTimeout(resolve, 250))
  }
  if (lastError) throw lastError
  throw new Error(`timed out waiting for ${name}`)
}

const posthog = new PostHog(posthogKey, {
  host: `${base}/ingest/posthog`,
  flushAt: 1,
  flushInterval: 0,
  captureAiCompression: 'zstd',
})
posthog.capture({
  distinctId: identity,
  event: posthogEvent,
  properties: { contract: 'posthog-node', suffix },
})
posthog.captureAi({
  distinctId: identity,
  event: posthogAiEvent,
  properties: { contract: 'posthog-node-ai', suffix },
})
await posthog.flush()
await posthog.shutdown(5_000)

const segment = new Analytics({
  writeKey: segmentKey,
  host: base,
  path: '/ingest/segment/v1/batch',
  flushAt: 1,
  flushInterval: 0,
})
segment.track({
  userId: identity,
  event: segmentEvent,
  properties: { contract: '@segment/analytics-node', suffix },
})
await segment.closeAndFlush({ timeout: 5_000 })

const [ph, ai, seg] = await Promise.all([posthogEvent, posthogAiEvent, segmentEvent].map((name) => waitForEvent(name)))
if (ph.source !== 'posthog') throw new Error(`posthog event stored with wrong source: ${ph.source}`)
if (ai.source !== 'posthog' || ai.properties?.contract !== 'posthog-node-ai') throw new Error('posthog AI event did not round-trip')
if (seg.source !== 'segment') throw new Error(`segment event stored with wrong source: ${seg.source}`)
if (ph.properties?.contract !== 'posthog-node') throw new Error('posthog properties did not round-trip')
if (seg.properties?.contract !== '@segment/analytics-node') throw new Error('segment properties did not round-trip')
console.log(JSON.stringify({ ok: true, posthog: ph.name, posthogAi: ai.name, segment: seg.name }))
