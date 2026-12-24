// Bundle @sentry/browser for a real headless Chromium run and drive one
// exception through the crowsnest Sentry receiver over real HTTP.
//
// Required environment:
//   CROWSNEST_SENTRY_DSN   example http://<publicKey>@127.0.0.1:8080/<dsnProjectId>
//   CROWSNEST_MARKER       unique exception message for this run
// Optional:
//   CROWSNEST_CHROME       chrome/chromium binary (default: first found)
//   CROWSNEST_SCRATCH      writable dir for the bundle and chrome profile

import { build } from 'esbuild'
import { spawn } from 'node:child_process'
import { createServer } from 'node:http'
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'

const dsn = process.env.CROWSNEST_SENTRY_DSN?.trim() ?? ''
const marker = process.env.CROWSNEST_MARKER?.trim() ?? ''
if (!dsn || !marker) {
  console.error('CROWSNEST_SENTRY_DSN and CROWSNEST_MARKER are required')
  process.exit(2)
}

const scratch = process.env.CROWSNEST_SCRATCH ?? mkdtempSync(join(tmpdir(), 'crowsnest-sentrybrowser-'))
const bundlePath = join(scratch, 'bundle.js')

function findChrome() {
  if (process.env.CROWSNEST_CHROME) return process.env.CROWSNEST_CHROME
  for (const candidate of ['/usr/bin/google-chrome', '/usr/bin/google-chrome-stable', '/usr/bin/chromium', '/usr/bin/chromium-browser', '/snap/bin/chromium']) {
    if (existsSync(candidate)) return candidate
  }
  return ''
}

const chrome = findChrome()
if (!chrome) {
  console.error('no chrome/chromium binary found; set CROWSNEST_CHROME')
  process.exit(2)
}

// Bundle the official browser SDK as an IIFE exposing window.Sentry.
await build({
  entryPoints: [new URL('./browser-entry.js', import.meta.url).pathname],
  bundle: true,
  format: 'iife',
  globalName: 'Sentry',
  outfile: bundlePath,
  logLevel: 'silent',
})

const page = `<!doctype html>
<html>
<head><meta charset="utf-8"><title>sentry contract</title></head>
<body>
<script src="/bundle.js"></script>
<script>
  (async () => {
    const beacon = (query) => fetch('/done' + query).catch(() => {})
    try {
      Sentry.init({
        dsn: ${JSON.stringify(dsn)},
        tracesSampleRate: 0,
        sendDefaultPii: false,
        autoSessionTracking: false,
      })
      Sentry.captureException(new Error(${JSON.stringify(marker)}))
      const flushed = await Sentry.flush(15000)
      await beacon(flushed ? '?flushed=1' : '?flushed=0')
    } catch (err) {
      await beacon('?error=' + encodeURIComponent(String(err && err.stack || err)))
    }
  })()
</script>
</body>
</html>
`

let doneQuery = ''
const server = createServer((req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1')
  if (url.pathname === '/bundle.js') {
    res.writeHead(200, { 'content-type': 'text/javascript' })
    res.end(readFileSync(bundlePath))
    return
  }
  if (url.pathname === '/done') {
    doneQuery = url.search
    res.writeHead(200, { 'content-type': 'text/plain' })
    res.end('ok')
    return
  }
  res.writeHead(200, { 'content-type': 'text/html' })
  res.end(page)
})

await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve))
const port = server.address().port
const profileDir = join(scratch, 'chrome-profile')
writeFileSync(join(scratch, 'chrome-command.txt'), `${chrome} --user-data-dir=${profileDir} http://127.0.0.1:${port}/`)

const attempts = [['--headless=new'], ['--headless']]
let lastError = ''
for (const headlessFlags of attempts) {
  doneQuery = ''
  const child = spawn(chrome, [
    ...headlessFlags,
    '--no-sandbox',
    '--disable-gpu',
    '--disable-dev-shm-usage',
    '--disable-extensions',
    '--no-first-run',
    '--no-default-browser-check',
    '--mute-audio',
    `--user-data-dir=${profileDir}`,
    `http://127.0.0.1:${port}/`,
  ], { stdio: ['ignore', 'pipe', 'pipe'] })
  let chromeLog = ''
  child.stdout.on('data', (d) => { chromeLog += d })
  child.stderr.on('data', (d) => { chromeLog += d })

  const deadline = Date.now() + 45_000
  let exited = false
  child.on('exit', () => { exited = true })
  while (Date.now() < deadline && !doneQuery && !exited) {
    await new Promise((resolve) => setTimeout(resolve, 250))
  }
  try { child.kill('SIGKILL') } catch {}
  if (doneQuery) break
  lastError = `chrome exited or timed out (flags: ${headlessFlags.join(' ')})\n${chromeLog.slice(-2000)}`
}

server.close()

if (!doneQuery) {
  console.error(`browser sender: page never signalled completion\n${lastError}`)
  process.exit(1)
}
if (doneQuery.includes('error=')) {
  console.error(`browser sender: page error ${decodeURIComponent(doneQuery)}`)
  process.exit(1)
}
if (!doneQuery.includes('flushed=1')) {
  console.error(`browser sender: SDK flush did not complete (${doneQuery})`)
  process.exit(1)
}
console.log(JSON.stringify({ ok: true, sdk: '@sentry/browser', marker, chrome }))
