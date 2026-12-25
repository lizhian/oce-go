import { checkWorkspaces } from './workspaces.mjs'
import { checkPanel } from './panel.mjs'
import { createRequire } from 'node:module'
import { createServer } from 'node:http'
import { cp, mkdtemp, readFile, rm } from 'node:fs/promises'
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
const dist = process.argv[2] && path.resolve(process.argv[2])
const admin = 'browser-admin-test'
const site = createServer(async (req, res) => {
  const { pathname } = new URL(req.url, 'http://localhost')
  const file = pathname === '/ui/' ? 'index.html' : pathname.slice(4)
  if (
    !pathname.startsWith('/ui/') ||
    file.includes('..') ||
    file.startsWith('/')
  ) {
    res.writeHead(404).end()
    return
  }
  try {
    const data = await readFile(path.join(dist, file))
    res.setHeader(
      'content-type',
      {
        '.js': 'application/javascript',
        '.css': 'text/css',
        '.svg': 'image/svg+xml',
        '.html': 'text/html',
      }[path.extname(file)] || 'application/octet-stream',
    )
    res.end(data)
  } catch {
    res.writeHead(404).end()
  }
})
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
  const origin = dist ? 'http://' + host + ':' + (await listen(site)) : ''
  const url = 'http://' + host + ':' + port
  if (dist) await cp(dist, path.join(dir, 'ui'), { recursive: true })
  proc = spawn(
    process.env.OCE_BIN || 'bin/oce-go',
    ['serve', '--data-dir', dir, '--port', String(port)],
    {
      env: {
        ...process.env,
        API_KEY: 'browser-user-test',
        ADMIN_API_KEY: admin,
        CORS_ORIGINS: origin,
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
  if (!dist && !process.env.OCE_OFFICIAL_ADMIN) {
    await checkPanel(page, url, admin, reports)
  } else {
    const menu = page.locator('.app-menu .el-menu-item')
    async function connect(address) {
      await page.goto(address + '/ui/')
      await page.locator('input[type=url]').fill(url)
      await page.locator('input[type=password]').fill(admin)
      await page.locator('.connect-button').click()
      await menu.first().waitFor()
      await page.getByText('OCE 0.3.1', { exact: true }).first().waitFor()
    }
    await connect(origin || url)
    console.log(dist ? 'Cross-origin connection OK' : 'Embedded connection OK')
    await menu.nth(1).click()
    await page.locator('.report-controls').waitFor()
    for (let i = 0; i < 5; i++)
      await page.locator('.report-controls .el-segmented__item').nth(i).click()
    await page.getByText('oce_chunks', { exact: true }).first().waitFor()
    assert.equal(reports.size, 8)
    assert.equal(await page.locator('.report-alert').count(), 0)
    console.log('All eight reports rendered')
    await menu.nth(2).click()
    await page
      .getByRole('button', { name: /add credential|添加凭据/i })
      .first()
      .click()
    const dialog = page.locator('.el-dialog:visible')
    await dialog.locator('input').first().fill('Browser fixture')
    await dialog.locator('input[type=password]').fill('local-demo-4321')
    await dialog.getByPlaceholder('model-name').fill('browser-test')
    await dialog.locator('.el-dialog__footer button.el-button--primary').click()
    await page.getByText('Browser fixture', { exact: true }).first().waitFor()
    await page
      .getByRole('button', { name: /^duplicate$|^复制$/i })
      .first()
      .click()
    await dialog.locator('input').first().fill('Copied fixture')
    await dialog.locator('input[type=password]').fill('local-demo-9876')
    await dialog.locator('.el-dialog__footer button.el-button--primary').click()
    await page.getByText('Copied fixture', { exact: true }).first().waitFor()
    const reload = page.waitForResponse((r) =>
      r.url().endsWith('/admin/credentials/reload'),
    )
    await page
      .getByRole('button', { name: /^reload$|热加载|重新加载|重载/i })
      .first()
      .click()
    assert.equal((await (await reload).json()).reloaded, true)
    console.log('Credential create, duplicate and reload OK')
    await menu.nth(3).click()
    const gc = page.waitForResponse((r) => r.url().endsWith('/admin/gc'))
    await page.getByRole('button', { name: /run gc|执行垃圾回收/i }).click()
    assert.equal((await (await gc).json()).dry_run, true)
    console.log('GC preview OK')
    if (dist) await connect(url)
    else await checkWorkspaces(page, url, admin, menu.nth(4))
  }
  assert.deepEqual(errors, [])
  console.log('Admin UI OK')
} finally {
  if (browser) await browser.close()
  if (proc && proc.exitCode === null) {
    proc.kill()
    await once(proc, 'exit')
  }
  if (dist) site.close()
  await rm(dir, { recursive: true, force: true })
}
