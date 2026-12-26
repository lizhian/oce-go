import { checkWorkspaces } from './workspaces.mjs'
import { checkSettings } from './settings.mjs'
import assert from 'node:assert/strict'

export async function checkPanel(page, url, admin, reports) {
  const click = async (name) =>
    page.getByRole('button', { name, exact: true }).click()
  await page.route('**/*', (route) =>
    new URL(route.request().url()).origin === url
      ? route.continue()
      : route.abort(),
  )
  await page.goto(url)
  assert.equal(page.url(), url + '/ui/')
  await page.locator('#key').fill(admin)
  await click('连接')
  await page.getByText('文件状态', { exact: true }).waitFor()
  await click('报表')
  await page.getByText('各接口调用').waitFor()
  for (const label of [
    '检索',
    'Token',
    '索引',
    '资源',
    '存储',
    '慢查询',
    '空查询',
  ]) {
    await click(label)
    await page.locator('#content article').first().waitFor()
    if (label === '存储') {
      await page.getByText('向量缓存', { exact: true }).waitFor()
      await page.getByText('文件命中率', { exact: true }).waitFor()
      await page.getByText('容量淘汰 / 空闲过期', { exact: true }).waitFor()
    }
  }
  assert.equal(reports.size, 8)
  await click('凭据')
  await click('添加凭据')
  const dialog = page.locator('dialog')
  const name = dialog.locator('[name=name]')
  await name.fill('Browser fixture')
  await dialog.locator('[name=kind]').selectOption('rerank')
  await dialog.locator('[name=model]').fill('model')
  await dialog.locator('[name=api_key]').fill('fixture-key-1234')
  await click('保存')
  await page.getByText('Browser fixture').waitFor()
  await click('复制')
  await name.fill('Copy')
  await dialog.locator('[name=api_key]').fill('fixture-key-5678')
  await click('保存')
  await page.getByText('Copy', { exact: true }).waitFor()
  await page.getByRole('button', { name: '编辑' }).first().click()
  await name.fill('Updated')
  await click('保存')
  await page.getByText('Updated').waitFor()
  page.once('dialog', (d) => d.accept())
  await page.getByRole('button', { name: '删除' }).first().click()
  await page.getByText('Updated').waitFor({ state: 'detached' })
  await click('重载配置')
  await page.getByText('配置已重载').waitFor()
  await click('运维')
  await page.setViewportSize({ width: 375, height: 790 })
  assert.ok(await page.getByRole('button', { name: '执行清理' }).isDisabled())
  const preview = page.waitForRequest((r) => r.url().endsWith('/admin/gc'))
  await click('预览清理')
  assert.equal((await preview).postDataJSON().dry_run, true)
  await page.getByText(/本批可清理文件/).waitFor()
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  )
  await checkWorkspaces(
    page,
    url,
    admin,
    page.getByRole('button', { name: '工作区索引' }),
  )
  await click('检索调试')
  await page.getByRole('button', { name: '执行检索', exact: true }).waitFor()
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  )
  await checkSettings(page, url, admin)
  await click('退出')
  await page.locator('#login').waitFor()
  assert.equal(await page.locator('#key').inputValue(), '')
  assert.equal(
    await page.evaluate(() => localStorage.length + sessionStorage.length),
    0,
  )
  console.log(
    'Built-in dashboard, eight reports, credentials, GC preview, mobile layout and logout OK',
  )
}
