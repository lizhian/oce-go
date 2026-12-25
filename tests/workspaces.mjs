import assert from 'node:assert/strict'

export async function checkWorkspaces(page, url, admin, menu) {
  const call = (
    path,
    body,
    key = 'browser-user-test',
    method = body ? 'POST' : 'GET',
  ) =>
    fetch(url + path, {
      method,
      headers: {
        Authorization: 'Bearer ' + key,
        'Content-Type': 'application/json',
      },
      body: JSON.stringify(body),
    })
  const api = '/admin/workspaces'
  assert.equal((await call(api)).status, 401)
  const checkpoint = (workspace, added_blobs = []) =>
    call('/checkpoint-blobs', { workspace, blobs: { added_blobs } })
  assert.equal((await checkpoint({ project: 'x'.repeat(257) })).status, 422)
  const label = {
    project: '<img src=x>',
    branch: 'feat/api',
    worktree: '/code/front',
  }
  const res = await checkpoint(
    label,
    Array.from({ length: 51 }, (_, i) => 'file-' + (100 + i)),
  )
  assert.ok(res.ok)
  const id = (await res.json()).new_checkpoint_id.split(':')[0]
  assert.ok(
    (await checkpoint({ ...label, branch: 'main', worktree: '/code/main' })).ok,
  )
  assert.ok((await checkpoint()).ok)
  const path = api + '/' + id
  assert.equal(
    (await call(path, { version: 99, workspace: label }, admin, 'PATCH'))
      .status,
    409,
  )
  assert.equal(
    (await call(path + '/files?page=0', undefined, admin)).status,
    422,
  )
  await menu.click()
  const root = page.locator('.ws-index')
  const click = (name) =>
    root.getByRole('button', { name, exact: true }).click()
  const cards = root.locator('.ws-card')
  await cards.nth(2).waitFor()
  assert.equal(await root.locator('[style]').count(), 0)
  assert.equal(await cards.locator('progress.ws-progress').count(), 3)
  await root.locator('.ws-anomaly-toggle').click()
  assert.equal(await cards.count(), 1)
  await click('重置')
  assert.equal(await cards.count(), 3)
  await root
    .locator('select[name=project]')
    .selectOption({ label: label.project })
  assert.equal(await cards.count(), 2)
  assert.equal(await root.locator('img').count(), 0)
  await root
    .locator('select[name=branch]')
    .selectOption({ label: label.branch })
  assert.equal(await cards.count(), 1)
  const filter = root.locator('input[name=worktree]')
  await filter.fill('main')
  assert.equal(await cards.count(), 0)
  await filter.fill('FRONT')
  await root.locator('button[data-pill-status="missing"]').click()
  assert.equal(await root.getByLabel('文件状态').inputValue(), 'missing')
  await root.getByText('共 51 个文件').waitFor()
  await click('收起文件')
  await click('查看文件')
  await click('下一页')
  await root.getByText('file-150').waitFor()
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  )
  const search = root.getByLabel('文件路径')
  await search.fill('file-101')
  await click('搜索')
  await root.getByText('file-101').waitFor()
  await root.getByLabel('文件状态').selectOption('ready')
  await root.getByText('共 0 个文件').waitFor()
  await click('编辑标识')
  await page.keyboard.press('Escape')
  await root.locator('.ws-edit').waitFor({ state: 'detached' })
  await click('编辑标识')
  await root.locator('.ws-edit [name=project]').fill('renamed')
  await click('保存')
  await root.locator('strong').filter({ hasText: 'renamed' }).waitFor()
  assert.equal(await root.locator('[style]').count(), 0)
  const data = await (await call(api, undefined, admin)).json()
  assert.equal(data.workspaces.find((w) => w.chain === id).project, 'renamed')
  console.log('Workspace filters, file paging, status and label updates OK')
}
