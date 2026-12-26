import assert from 'node:assert/strict'

const EXPECTED_GROUPS = [
  '服务与鉴权',
  '嵌入',
  'API 重排',
  'LLM',
  '切块',
  '检索',
  'Zvec',
  '队列',
  '监控',
  '日志',
]

export async function checkSettings(page, url, admin) {
  const api = (path, body, method = body ? 'POST' : 'GET') =>
    fetch(url + '/admin/' + path, {
      method,
      headers: {
        Authorization: 'Bearer ' + admin,
        'Content-Type': 'application/json',
      },
      body: body ? JSON.stringify(body) : undefined,
    })

  // Start at desktop viewport so we verify desktop split layout first
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.getByRole('button', { name: '设置', exact: true }).click()

  const root = page.locator('.p-set-layout')
  const groups = root.locator('.p-set-group')
  const rows = root.locator('.p-set-row')
  await groups.first().waitFor()

  // 1. All 10 groups and all 89 service parameters rendered with metadata & CSP compliance
  const groupNames = await groups.evaluateAll((nodes) =>
    nodes.map((n) => n.dataset.group),
  )
  assert.deepEqual(groupNames, EXPECTED_GROUPS)
  assert.equal(await rows.count(), 89)
  assert.equal(await root.locator('[style]').count(), 0)

  const rowSummary = await rows.evaluateAll((nodes) =>
    nodes.map((n) => ({
      key: n.dataset.settingKey,
      label: n.querySelector('.p-set-label')?.textContent?.trim() || '',
      desc: n.querySelector('.p-set-desc')?.textContent?.trim() || '',
      range: n.querySelector('.p-set-range')?.textContent?.trim() || '',
    })),
  )
  assert.equal(rowSummary.length, 89)
  for (const item of rowSummary) {
    assert.ok(item.key, 'missing setting key')
    assert.ok(item.label && item.label !== item.key, `missing Chinese label for ${item.key}`)
    assert.ok(item.desc.length > 0, `missing purpose description for ${item.key}`)
    assert.ok(item.range.startsWith('范围：'), `missing range for ${item.key}`)
  }

  // Sensitive secrets must never leak in DOM text or input values
  const leaked = await root.evaluate((el, secret) => {
    if (el.textContent.includes(secret)) return true
    for (const input of el.querySelectorAll('input,select,textarea')) {
      if (String(input.value).includes(secret)) return true
    }
    return false
  }, admin)
  assert.equal(leaked, false)

  // 2. Group switching & search filtering (by key, Chinese label/purpose, and empty reset)
  await root.locator('.p-set-nav button[data-group="日志"]').click()
  assert.equal(await groups.count(), 1)
  assert.equal(await rows.count(), 6)
  const logLevelSelect = root.locator('[data-setting-key="LOG_LEVEL"] select')
  assert.equal(await logLevelSelect.count(), 1)
  assert.equal(await logLevelSelect.isDisabled(), true)

  await root.locator('.p-set-nav button[data-group="全部"]').click()
  assert.equal(await groups.count(), 10)
  assert.equal(await rows.count(), 89)

  const search = root.getByRole('searchbox', { name: '搜索服务参数' })
  await search.fill('RETRIEVAL_DEFAULT_TOP_K')
  assert.equal(await rows.count(), 1)
  assert.equal(
    await rows.first().getAttribute('data-setting-key'),
    'RETRIEVAL_DEFAULT_TOP_K',
  )

  await search.fill('重排')
  assert.ok((await rows.count()) >= 7)
  assert.equal(
    await root.locator('[data-setting-key="RERANK_ENABLED"]').count(),
    1,
  )

  await search.fill('__no_such_setting__')
  await root.getByText('未找到匹配的服务参数。').waitFor()
  await root.getByRole('button', { name: '清空筛选', exact: true }).click()
  assert.equal(await rows.count(), 89)

  // Only-editable filter isolates editable parameters
  const onlyEditable = root.locator('input[name="only_editable"]')
  await onlyEditable.check()
  const editableCount = await rows.count()
  assert.ok(editableCount > 0 && editableCount < 89)
  assert.equal(
    await root.locator('.p-set-row input:disabled, .p-set-row select:disabled').count(),
    0,
  )
  await onlyEditable.uncheck()
  assert.equal(await rows.count(), 89)

  // 3. Disabled states, masked secrets, and credential override jump to 凭据 page
  const portRow = root.locator('[data-setting-key="PORT"]')
  assert.equal(await portRow.locator('input').isDisabled(), true)
  await portRow.getByText('重启生效').waitFor()
  assert.equal(await portRow.getByRole('button', { name: '恢复默认' }).count(), 0)

  const embedModelRow = root.locator('[data-setting-key="EMBED_MODEL"]')
  assert.equal(await embedModelRow.locator('input').isDisabled(), true)
  await embedModelRow.getByText('需重建索引').waitFor()

  const adminKeyRow = root.locator('[data-setting-key="ADMIN_API_KEY"]')
  assert.equal(await adminKeyRow.locator('input').isDisabled(), true)
  await adminKeyRow.getByText('敏感信息', { exact: true }).waitFor()
  assert.equal(await adminKeyRow.locator('input').inputValue(), '••••••••')

  // Create a temporary active rerank credential to verify credential-override lock & jump
  let credId = null
  try {
    const createRes = await api('credentials', {
      name: 'Settings override fixture',
      kind: 'rerank',
      model: 'rerank-fixture',
      endpoint: 'http://127.0.0.1:18994/v1/rerank',
      api_key: 'cred-fixture-secret',
      priority: 1,
      top_n: 12,
    })
    assert.equal(createRes.status, 201)
    credId = (await createRes.json()).id
    assert.equal((await api('credentials/reload', {})).status, 200)

    await page.getByRole('button', { name: '刷新', exact: true }).click()
    const rerankTopN = root.locator('[data-setting-key="RERANK_TOP_N"]')
    await rerankTopN.getByText('凭据覆盖', { exact: true }).waitFor()
    assert.equal(await rerankTopN.locator('input').isDisabled(), true)
    assert.equal(await rerankTopN.locator('input').inputValue(), '12')
    await rerankTopN.getByRole('button', { name: '前往凭据页' }).click()
    await page.getByText('Settings override fixture').waitFor()
  } finally {
    if (credId != null) {
      await api('credentials/' + credId, null, 'DELETE')
      await api('credentials/reload', {})
    }
  }

  // Return to Settings page
  await page.getByRole('button', { name: '设置', exact: true }).click()
  await groups.first().waitFor()

  // 4. Edit & Cancel (undo)
  const topKRow = root.locator('[data-setting-key="RETRIEVAL_DEFAULT_TOP_K"]')
  const topKInput = topKRow.locator('input')
  const rerankRow = root.locator('[data-setting-key="RERANK_ENABLED"]')
  const rerankCheck = rerankRow.locator('input[type="checkbox"]')
  const saveBtn = root.getByRole('button', { name: '保存并生效', exact: true })
  const cancelBtn = root.getByRole('button', { name: '取消修改', exact: true })

  const origTopK = await topKInput.inputValue()
  const origRerank = await rerankCheck.isChecked()
  const nextTopK = origTopK === '18' ? '24' : '18'

  assert.equal(await saveBtn.isDisabled(), true)
  assert.equal(await cancelBtn.isDisabled(), true)

  await topKInput.fill(nextTopK)
  if (origRerank) await rerankCheck.uncheck()
  else await rerankCheck.check()

  await root.getByText('已修改 2 项').waitFor()
  assert.equal(await saveBtn.isDisabled(), false)
  assert.equal(await cancelBtn.isDisabled(), false)

  await cancelBtn.click()
  assert.equal(await topKInput.inputValue(), origTopK)
  assert.equal(await rerankCheck.isChecked(), origRerank)
  assert.equal(await saveBtn.isDisabled(), true)
  assert.equal(await cancelBtn.isDisabled(), true)

  // 5. Client-side range validation preserves invalid input without submitting
  await topKInput.fill('999')
  await saveBtn.click()
  await topKRow.getByText('不能大于 200').waitFor()
  assert.equal(await topKInput.inputValue(), '999')
  assert.equal(await topKInput.getAttribute('aria-invalid'), 'true')
  await cancelBtn.click()

  // 6. Save only changed keys & verify persisted overrides
  const rrfRow = root.locator('[data-setting-key="RETRIEVAL_RRF_K"]')
  assert.equal(await rrfRow.getByRole('button', { name: '恢复默认' }).count(), 0)

  await topKInput.fill(nextTopK)
  if (origRerank) await rerankCheck.uncheck()
  else await rerankCheck.check()

  const saveReqPromise = page.waitForRequest(
    (r) => r.url().endsWith('/admin/settings') && r.method() === 'PATCH',
  )
  await saveBtn.click()
  const saveReq = await saveReqPromise
  assert.deepEqual(saveReq.postDataJSON(), {
    RETRIEVAL_DEFAULT_TOP_K: Number(nextTopK),
    RERANK_ENABLED: !origRerank,
  })
  await root.getByText('已保存 2 项设置并生效').waitFor()
  assert.equal(await topKInput.inputValue(), nextTopK)
  assert.equal(await rerankCheck.isChecked(), !origRerank)
  await topKRow.getByText('已覆盖').waitFor()
  await topKRow.getByRole('button', { name: '恢复默认' }).waitFor()
  await rerankRow.getByRole('button', { name: '恢复默认' }).waitFor()
  assert.equal(await rrfRow.getByRole('button', { name: '恢复默认' }).count(), 0)

  // Refresh confirms backend persistence
  const refreshDone = page.waitForResponse(
    (r) => r.url().endsWith('/admin/settings') && r.request().method() === 'GET',
  )
  await page.getByRole('button', { name: '刷新', exact: true }).click()
  await refreshDone
  await topKRow.getByText('已覆盖').waitFor()
  assert.equal(await topKInput.inputValue(), nextTopK)

  // 7. Server PATCH failure preserves edits & shows detail (isolated page so main page response monitor stays clean)
  const errPage = await page.context().browser().newPage()
  const errPageErrors = []
  errPage.on('pageerror', (e) => errPageErrors.push(e.message))
  try {
    await errPage.route('**/admin/settings', (route) => {
      if (route.request().method() !== 'PATCH') return route.continue()
      return route.fulfill({
        status: 422,
        json: { detail: '模拟服务端校验失败：参数冲突' },
      })
    })
    await errPage.goto(url + '/ui/')
    await errPage.locator('#key').fill(admin)
    await errPage.locator('#remember').uncheck()
    await errPage.getByRole('button', { name: '连接', exact: true }).click()
    await errPage.getByRole('button', { name: '设置', exact: true }).click()
    const errRoot = errPage.locator('.p-set-layout')
    const errTopK = errRoot.locator(
      '[data-setting-key="RETRIEVAL_DEFAULT_TOP_K"] input',
    )
    await errTopK.waitFor()
    await errTopK.fill('45')
    await errRoot
      .locator('[data-setting-key="RERANK_ENABLED"]')
      .getByRole('button', { name: '恢复默认' })
      .click()
    await errRoot.getByRole('button', { name: '保存并生效', exact: true }).click()
    await errRoot.getByRole('alert').filter({ hasText: '模拟服务端校验失败：参数冲突' }).waitFor()
    // Inputs and reset marks must be preserved after failure
    assert.equal(await errTopK.inputValue(), '45')
    await errRoot
      .locator('[data-setting-key="RERANK_ENABLED"]')
      .getByText('待恢复默认')
      .waitFor()
    assert.equal(
      await errRoot
        .getByRole('button', { name: '保存并生效', exact: true })
        .isDisabled(),
      false,
    )
    assert.deepEqual(errPageErrors, [])
  } finally {
    await errPage.close()
  }

  // 8. Per-item restore default (mark -> undo mark -> mark both -> batch PATCH null)
  await topKRow.getByRole('button', { name: '恢复默认' }).click()
  await topKRow.getByText('待恢复默认').waitFor()
  assert.equal(await topKInput.isDisabled(), true)
  await topKRow.getByRole('button', { name: '撤销恢复' }).click()
  assert.equal(await topKInput.isDisabled(), false)
  assert.equal(await saveBtn.isDisabled(), true)

  await topKRow.getByRole('button', { name: '恢复默认' }).click()
  await rerankRow.getByRole('button', { name: '恢复默认' }).click()
  const resetReqPromise = page.waitForRequest(
    (r) => r.url().endsWith('/admin/settings') && r.method() === 'PATCH',
  )
  await saveBtn.click()
  const resetReq = await resetReqPromise
  assert.deepEqual(resetReq.postDataJSON(), {
    RETRIEVAL_DEFAULT_TOP_K: null,
    RERANK_ENABLED: null,
  })
  await root.getByText('已保存 2 项设置并生效').waitFor()
  assert.equal(await topKInput.inputValue(), origTopK)
  assert.equal(await rerankCheck.isChecked(), origRerank)
  assert.equal(await topKRow.getByRole('button', { name: '恢复默认' }).count(), 0)
  assert.equal(await rerankRow.getByRole('button', { name: '恢复默认' }).count(), 0)

  // 9. Mobile viewport layout check (no horizontal overflow)
  await page.setViewportSize({ width: 375, height: 790 })
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    'Settings page overflows 375px mobile viewport',
  )
  const tab = await page.getByRole('button', { name: '设置', exact: true }).boundingBox()
  assert.ok(tab.x >= 0 && tab.x + tab.width <= 375, 'Settings tab is clipped')
  await root.locator('.p-set-nav button[data-group="检索"]').click()
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    'Settings group view overflows 375px mobile viewport',
  )
  await root.locator('.p-set-nav button[data-group="全部"]').click()
  assert.equal(await root.locator('[style]').count(), 0)

  console.log(
    'Settings view (10 groups, 89 params, search, disabled/secret/credential jump, save, cancel, restore, error preservation, mobile) OK',
  )
}
