import { checkPanel } from './panel.mjs'
import { createRequire } from 'node:module'
import { createServer } from 'node:http'
import { mkdtemp, rm } from 'node:fs/promises'
import { spawn } from 'node:child_process'
import { once } from 'node:events'
import { tmpdir } from 'node:os'
import path from 'node:path'
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'

const { chromium } = createRequire(
  process.env.PLAYWRIGHT_PACKAGE || import.meta.url,
)('playwright-core')
const dir = await mkdtemp(path.join(tmpdir(), 'oce-go-browser-'))
const host = '127.0.0.1'
const admin = 'browser-admin-test'
async function listen(server) {
  server.listen(0, host)
  await once(server, 'listening')
  return server.address().port
}
let proc, browser
try {
  const placeholder = createServer()
  const port = await listen(placeholder)
  await new Promise((done) => placeholder.close(done))
  const url = 'http://' + host + ':' + port
  proc = spawn(
    process.env.OCE_BIN || 'bin/oce-go',
    ['serve', '--data-dir', dir, '--port', String(port)],
    {
      env: {
        ...process.env,
        API_KEY: 'browser-user-test',
        ADMIN_API_KEY: admin,
        REDIS_URL: '',
        HOST: host,
      },
      stdio: 'inherit',
    },
  )
  for (let i = 0; i < 600; i++) {
    if (proc.exitCode !== null) throw Error('service exited')
    try {
      if ((await fetch(url + '/health')).ok) break
    } catch {}
    await delay(100)
  }
  browser = await chromium.launch({
    headless: true,
    executablePath: process.env.CHROMIUM_BIN || undefined,
  })
  const page = await browser.newPage({
    locale: 'en-US',
    viewport: { width: 1500, height: 980 },
  })
  page.setDefaultTimeout(12000)
  const errors = [],
    reports = new Set()
  page.on('pageerror', (e) => errors.push(e.message))
  page.on('response', (res) => {
    if (!res.url().startsWith(url + '/admin/')) return
    if (!res.ok()) errors.push(res.url() + ' ' + res.status())
    if (res.url().includes('/reports/'))
      reports.add(new URL(res.url()).pathname)
  })
  await checkPanel(page, url, admin, reports)
  assert.deepEqual(errors, [])
  console.log('Admin UI OK')
} finally {
  if (browser) await browser.close()
  if (proc && proc.exitCode === null) {
    proc.kill()
    await once(proc, 'exit')
  }
  await rm(dir, { recursive: true, force: true })
}
