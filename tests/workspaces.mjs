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
  const cards = root.locator('.ws-list .ws-card')
  const detail = root.locator('.ws-detail')
  await cards.nth(2).waitFor()
  const left = await root.locator('.ws-pane-list').boundingBox()
  const right = await detail.boundingBox()
  if (page.viewportSize().width >= 1280) assert.ok(left.x + left.width <= right.x)
  else assert.ok(left.y + left.height <= right.y)
  assert.equal(await root.locator('[style]').count(), 0)
  assert.equal(await cards.locator('progress.ws-progress').count(), 3)
  assert.equal(await detail.locator('progress.ws-progress').count(), 1)

  // Default selection shows first workspace detail and switching in left pane updates detail
  assert.equal(
    await cards.nth(0).locator('button[data-chain]').getAttribute('aria-current'),
    'true',
  )
  const mainCard = cards.filter({ hasText: '/code/main' })
  const frontCard = cards.filter({ hasText: '/code/front' })
  await mainCard.locator('button[data-chain]').click()
  assert.equal(
    await mainCard.locator('button[data-chain]').getAttribute('aria-current'),
    'true',
  )
  await detail.getByText('/code/main').waitFor()
  await frontCard.locator('button[data-chain]').click()
  assert.equal(
    await frontCard.locator('button[data-chain]').getAttribute('aria-current'),
    'true',
  )
  await detail.getByText('/code/front').waitFor()

  // Anomaly filter isolates the anomalous workspace and reset restores all
  await root.locator('.ws-anomaly-toggle').click()
  assert.equal(await cards.count(), 1)
  await detail.getByText('/code/front').waitFor()
  await click('重置')
  assert.equal(await cards.count(), 3)

  // Custom project dropdown: keyboard open, Escape close, keyboard ArrowDown + Enter select
  const projectCombo = root.getByRole('combobox', { name: '项目', exact: true })
  await projectCombo.focus()
  await projectCombo.press('ArrowDown')
  assert.equal(await projectCombo.getAttribute('aria-expanded'), 'true')
  await projectCombo.press('Escape')
  assert.equal(await projectCombo.getAttribute('aria-expanded'), 'false')
  assert.equal(await cards.count(), 3)
  await projectCombo.press('ArrowDown')
  await projectCombo.press('ArrowDown')
  await projectCombo.press('ArrowDown')
  await projectCombo.press('Enter')
  assert.equal(await projectCombo.getAttribute('aria-expanded'), 'false')
  assert.equal(await cards.count(), 2)
  assert.equal(await root.locator('img').count(), 0)

  // Linked branch dropdown: click open and choose branch option
  const branchCombo = root.getByRole('combobox', { name: '分支', exact: true })
  await branchCombo.click()
  const branchMenu = root.locator('.ws-select[data-name="branch"] [role="listbox"]')
  await branchMenu
    .locator('[role="option"]')
    .filter({ hasText: label.branch })
    .click()
  assert.equal(await cards.count(), 1)

  const filter = root.locator('input[name=worktree]')
  await filter.fill('main')
  assert.equal(await cards.count(), 0)
  await filter.fill('FRONT')
  assert.equal(await cards.count(), 1)
  await detail.getByText('共 51 个文件').waitFor()

  // Clicking anomaly pill filters file list directly and toggles back cleanly
  const missingPill = detail.locator('button[data-pill-status="missing"]')
  await missingPill.click()
  const statusCombo = root.getByRole('combobox', { name: '文件状态', exact: true })
  assert.equal(await statusCombo.getAttribute('data-value'), 'missing')
  await detail.getByText('共 51 个文件').waitFor()
  await missingPill.click()
  assert.equal(await statusCombo.getAttribute('data-value'), '')

  // File paging, path search, and file status custom dropdown
  await click('下一页')
  await detail.getByText('file-150').waitFor()
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  )
  const search = detail.getByLabel('文件路径')
  await search.fill('file-101')
  await click('搜索')
  await detail.getByText('file-101').waitFor()

  await statusCombo.click()
  await root
    .locator('.ws-select[data-name="file_status"] [role="option"][data-value="ready"]')
    .click()
  assert.equal(await statusCombo.getAttribute('data-value'), 'ready')
  await detail.getByText('共 0 个文件').waitFor()

  // Inline label edit: Escape closes, then save updates workspace
  await click('编辑标识')
  await page.keyboard.press('Escape')
  await detail.locator('.ws-edit').waitFor({ state: 'detached' })
  await click('编辑标识')
  await detail.locator('.ws-edit [name=project]').fill('renamed')
  await click('保存')
  await detail.locator('strong').filter({ hasText: 'renamed' }).waitFor()
  assert.equal(await root.locator('[style]').count(), 0)
  const data = await (await call(api, undefined, admin)).json()
  assert.equal(data.workspaces.find((w) => w.chain === id).project, 'renamed')
  console.log(
    'Workspace split-pane, dropdown keyboard/mouse, file paging, status and label updates OK',
  )
}
