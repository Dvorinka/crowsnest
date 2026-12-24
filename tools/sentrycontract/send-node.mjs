import * as Sentry from '@sentry/node'

const usage = `Required environment:
  CROWSNEST_SENTRY_DSN   example http://<publicKey>@127.0.0.1:8080/<dsnProjectId>
  CROWSNEST_MARKER       unique exception message for this run

Captures one exception through the official @sentry/node client against the
crowsnest Sentry receiver, then flushes the transport.
`

const dsn = process.env.CROWSNEST_SENTRY_DSN?.trim() ?? ''
const marker = process.env.CROWSNEST_MARKER?.trim() ?? ''
if (!dsn || !marker) {
  console.error(usage)
  process.exit(2)
}

Sentry.init({
  dsn,
  tracesSampleRate: 0,
  sendDefaultPii: false,
  // Keep the contract event free of session/release noise.
  autoSessionTracking: false,
})

Sentry.captureException(new Error(marker))

const flushed = await Sentry.flush(15_000)
await Sentry.close(5_000)
if (!flushed) {
  console.error('node sender: transport did not flush within the timeout')
  process.exit(1)
}
console.log(JSON.stringify({ ok: true, sdk: '@sentry/node', marker }))
