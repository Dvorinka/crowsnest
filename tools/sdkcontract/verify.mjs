import { Analytics } from '@segment/analytics-node'
import { PostHog } from 'posthog-node'

import { posthogLz64Capture, posthogLz64Event } from './posthog-fixtures.mjs'

const usage = `Required environment:
  CROWSNEST_BASE_URL        example http://127.0.0.1:8080
  CROWSNEST_POSTHOG_KEY     cni_ ingest key with the events protocol
  CROWSNEST_SEGMENT_KEY     cni_ ingest key with the events protocol
  CROWSNEST_READ_TOKEN      cn_ project API key with events:read

Runs the official posthog-node and @segment/analytics-node clients against the
wire-compatible receivers, exercises PostHog root capture paths and lz64 with
pinned fixtures, verifies every stored event through the read API, and fails if
any SDK request leaves the configured crowsnest host for a PostHog domain.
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

const baseUrl = new URL(base)
const outbound = []
const realFetch = globalThis.fetch
globalThis.fetch = async (input, init) => {
  const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
  const target = new URL(raw)
  outbound.push({ host: target.host, pathname: target.pathname, url: target.href })
  if (target.host !== baseUrl.host) {
    throw new Error(`SDK attempted external request to ${target.href}; only ${baseUrl.host} is allowed`)
  }
  return realFetch(input, init)
}

function assertNoPostHogDomain() {
  const posthog = outbound.filter((request) => {
    const hostname = request.host.split(':')[0].toLowerCase()
    return hostname === 'posthog.com' || hostname.endsWith('.posthog.com') || hostname.endsWith('.posthog.dev')
  })
  if (posthog.length > 0) {
    throw new Error(`requests left for a PostHog domain: ${posthog.map((r) => r.url).join(', ')}`)
  }
  const foreign = outbound.filter((request) => request.host !== baseUrl.host)
  if (foreign.length > 0) {
    throw new Error(`requests left the local host ${baseUrl.host}: ${foreign.map((r) => r.url).join(', ')}`)
  }
}

const suffix = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}`
const posthogEvent = `sdk_contract_posthog_${suffix}`
const posthogAiEvent = `sdk_contract_posthog_ai_${suffix}`
const segmentEvent = `sdk_contract_segment_${suffix}`
const rootCaptureEvent = `sdk_contract_posthog_root_capture_${suffix}`
const rootBatchEvent = `sdk_contract_posthog_root_batch_${suffix}`
const rootEEvent = `sdk_contract_posthog_root_e_${suffix}`
const identity = `sdk-contract-${suffix}`
const aliasIdentity = `sdk-contract-alias-${suffix}`

async function readEvent(name) {
  const url = `${base}/api/v1/events?name=${encodeURIComponent(name)}&limit=5`
  const res = await fetch(url, { headers: { authorization: `Bearer ${readToken}` } })
  if (!res.ok) throw new Error(`read events failed for ${name}: HTTP ${res.status} ${await res.text()}`)
  const body = await res.json()
  return body.events ?? []
}

async function waitForEventWhere(name, predicate, timeoutMs = 10_000) {
  const deadline = Date.now() + timeoutMs
  let lastError
  while (Date.now() < deadline) {
    try {
      const rows = await readEvent(name)
      const match = rows.find(predicate)
      if (match) return match
    } catch (err) {
      lastError = err
    }
    await new Promise((resolve) => setTimeout(resolve, 250))
  }
  if (lastError) throw lastError
  throw new Error(`timed out waiting for ${name}`)
}

function waitForEvent(name, timeoutMs = 10_000) {
  return waitForEventWhere(name, () => true, timeoutMs)
}

async function postFixture(path, body, contentType = 'application/json', bearer = '') {
  const headers = { 'Content-Type': contentType }
  if (bearer) headers.Authorization = `Bearer ${bearer}`
  const res = await fetch(`${base}${path}`, { method: 'POST', headers, body })
  const text = await res.text()
  if (!res.ok) throw new Error(`POST ${path} failed: HTTP ${res.status} ${text}`)
  let parsed = null
  try {
    parsed = JSON.parse(text)
  } catch {
    parsed = null
  }
  if (parsed && typeof parsed.status === 'number' && parsed.status !== 1) {
    throw new Error(`POST ${path} returned status ${parsed.status}: ${text}`)
  }
  return parsed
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

// PostHog root capture paths and identity payload shapes. These mirror the
// legacy posthog-js (array payload with token in properties), posthog-python
// (single /capture and /batch envelopes) and lz64 browsers.
const rootResponses = await Promise.all([
  postFixture(
    '/capture',
    JSON.stringify({
      api_key: posthogKey,
      event: rootCaptureEvent,
      distinct_id: identity,
      properties: { contract: 'posthog-root-capture', suffix },
      timestamp: new Date().toISOString(),
    }),
  ),
  postFixture(
    '/batch',
    JSON.stringify({
      api_key: posthogKey,
      batch: [
        {
          uuid: `batch-${suffix}`,
          event: rootBatchEvent,
          distinct_id: identity,
          properties: { contract: 'posthog-root-batch', suffix },
          timestamp: new Date().toISOString(),
        },
        {
          uuid: `identify-${suffix}`,
          event: '$identify',
          distinct_id: identity,
          properties: {
            contract: 'posthog-identify',
            suffix,
            $set: { plan: 'contract', email: 'sdk-contract@example.test' },
            $set_once: { initial_source: 'sdkcontract' },
          },
          timestamp: new Date().toISOString(),
        },
        {
          uuid: `alias-${suffix}`,
          event: '$create_alias',
          distinct_id: identity,
          properties: {
            contract: 'posthog-alias',
            suffix,
            alias: aliasIdentity,
          },
          timestamp: new Date().toISOString(),
        },
      ],
    }),
  ),
  postFixture(
    '/e',
    JSON.stringify([
      {
        event: rootEEvent,
        properties: {
          token: posthogKey,
          distinct_id: identity,
          contract: 'posthog-root-e',
          suffix,
        },
      },
    ]),
  ),
  postFixture('/e/?compression=lz64', posthogLz64Capture, 'text/plain', posthogKey),
])
for (const response of rootResponses) {
  if (response && response.status !== undefined && response.status !== 1 && response.status !== 'ok') {
    throw new Error(`root capture response was not accepted: ${JSON.stringify(response)}`)
  }
}

const [ph, ai, seg, cap, batch, ee, lz, ident, alias] = await Promise.all([
  waitForEvent(posthogEvent),
  waitForEvent(posthogAiEvent),
  waitForEvent(segmentEvent),
  waitForEvent(rootCaptureEvent),
  waitForEvent(rootBatchEvent),
  waitForEvent(rootEEvent),
  waitForEventWhere(posthogLz64Event, (row) => row.properties?.contract === 'posthog-lz64'),
  waitForEventWhere(
    '$identify',
    (row) => row.properties?.suffix === suffix && row.properties?.contract === 'posthog-identify',
  ),
  waitForEventWhere(
    '$create_alias',
    (row) => row.properties?.suffix === suffix && row.properties?.contract === 'posthog-alias',
  ),
])

if (ph.source !== 'posthog') throw new Error(`posthog event stored with wrong source: ${ph.source}`)
if (ai.source !== 'posthog' || ai.properties?.contract !== 'posthog-node-ai') throw new Error('posthog AI event did not round-trip')
if (seg.source !== 'segment') throw new Error(`segment event stored with wrong source: ${seg.source}`)
if (ph.properties?.contract !== 'posthog-node') throw new Error('posthog properties did not round-trip')
if (seg.properties?.contract !== '@segment/analytics-node') throw new Error('segment properties did not round-trip')
if (cap.source !== 'posthog' || cap.properties?.contract !== 'posthog-root-capture') throw new Error('root /capture fixture did not round-trip')
if (batch.source !== 'posthog' || batch.properties?.contract !== 'posthog-root-batch') throw new Error('root /batch fixture did not round-trip')
if (ee.source !== 'posthog' || ee.properties?.contract !== 'posthog-root-e') throw new Error('root /e fixture did not round-trip')
if (lz.source !== 'posthog' || lz.properties?.contract !== 'posthog-lz64') throw new Error('lz64 fixture did not round-trip')
if (ident.properties?.$set?.plan !== 'contract' || ident.properties?.$set_once?.initial_source !== 'sdkcontract') {
  throw new Error('identify $set/$set_once did not round-trip')
}
if (alias.properties?.alias !== aliasIdentity) throw new Error('alias property did not round-trip')
if (!ident.distinctId || ident.distinctId !== identity) throw new Error(`identify distinct id = ${ident.distinctId}`)
if (!alias.distinctId || alias.distinctId !== identity) throw new Error(`alias distinct id = ${alias.distinctId}`)

assertNoPostHogDomain()
const paths = new Set(outbound.map((request) => request.pathname))
for (const required of ['/capture', '/batch', '/e', '/e/', '/ingest/posthog/i/v1/analytics/events', '/ingest/posthog/i/v1/ai/events']) {
  if (!paths.has(required)) throw new Error(`contract request path was not exercised: ${required}`)
}

console.log(JSON.stringify({
  ok: true,
  posthog: ph.name,
  posthogAi: ai.name,
  posthogRootCapture: cap.name,
  posthogRootBatch: batch.name,
  posthogRootE: ee.name,
  posthogLz64: lz.name,
  posthogIdentify: ident.name,
  posthogAlias: alias.name,
  segment: seg.name,
  outboundHost: baseUrl.host,
  requestsChecked: outbound.length,
}))
