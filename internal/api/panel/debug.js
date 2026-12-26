// Built-in retrieval debug view. The host supplies its authenticated request
// function. All dynamic values are rendered via textContent; no web storage is used.

const SVG_NS = 'http://www.w3.org/2000/svg'
const ICON_PATHS = {
  chevron: ['M4.2 6.2 8 10l3.8-3.8'],
  play: ['M5 3.4 12.2 8 5 12.6V3.4Z'],
  copy: [
    'M5.5 5.5v-2a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-2',
    'M3.5 5.5h6a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1h-6a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1Z',
  ],
  check: ['M3.5 8.3 6.5 11.3 12.6 4.8'],
  alert: [
    'M8 2.4 13.8 12.6a.8.8 0 0 1-.7 1.2H2.9a.8.8 0 0 1-.7-1.2L8 2.4Z',
    'M8 6.2v3.3M8 11.4h.01',
  ],
  search: ['M7.2 11.4a4.2 4.2 0 1 0 0-8.4 4.2 4.2 0 0 0 0 8.4Zm3.2-1 2.9 2.9'],
}

const INTENT_LABELS = {
  F: '功能实现',
  M: '多子句',
  C: '调用链',
  U: '引用位置',
  R: '接口契约',
  S: '符号定义',
  P: '路径查找',
  O: '系统概览',
}

const INTENT_SOURCES = {
  rule_hard: '硬规则',
  rule_only: '规则',
  provider: '模型',
}

const STAGE_ORDER = [
  ['intent', '意图'],
  ['rewrite', '改写'],
  ['dense', '向量'],
  ['exact', '精确'],
  ['fuse', '融合'],
  ['rerank', '重排'],
  ['llm_rerank', 'LLM 重排'],
  ['select', '筛选'],
]

const COLLAPSE_LINES = 12
const MAX_HISTORY = 8

function el(tag, text, cls) {
  const node = document.createElement(tag)
  if (text != null) node.textContent = text
  if (cls) node.className = cls
  return node
}

function icon(name, cls = 'p-icon') {
  const svg = document.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('viewBox', '0 0 16 16')
  svg.setAttribute('aria-hidden', 'true')
  svg.setAttribute('focusable', 'false')
  svg.setAttribute('class', cls)
  for (const d of ICON_PATHS[name] || []) {
    const p = document.createElementNS(SVG_NS, 'path')
    p.setAttribute('d', d)
    svg.append(p)
  }
  return svg
}

function badge(text, tone = 'muted', withDot = false) {
  const node = el('span', null, 'p-badge is-' + tone)
  if (withDot) node.append(el('span', null, 'p-dot'))
  node.append(document.createTextNode(text))
  return node
}

function splitPath(text) {
  const idx = Math.max(text.lastIndexOf('/'), text.lastIndexOf('\\'))
  if (idx < 0) return ['', text]
  return [text.slice(0, idx + 1), text.slice(idx + 1)]
}

function workspaceLabel(w) {
  const base =
    w.project || w.branch
      ? [w.project || '未命名', w.branch || '未标注分支'].join(' / ')
      : w.worktree || w.chain.slice(0, 12)
  return `${base} (${Number(w.ready || 0).toLocaleString('zh-CN')}/${Number(w.total || 0).toLocaleString('zh-CN')})`
}

function splitLines(content) {
  if (!content) return []
  const normalized = content.replace(/\r\n/g, '\n').replace(/\r/g, '\n')
  const lines = normalized.split('\n')
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop()
  return lines
}

function numValue(input) {
  if (input.value.trim() === '') return undefined
  const n = Number(input.value)
  return Number.isFinite(n) ? n : undefined
}

export function retrievalDebug(host, request) {
  let alive = true
  let config = null
  let workspaces = []
  let lastResult = null
  let lastError = ''
  let viewMode = 'hits'
  let history = []
  let copyTimer = null
  let copyTick = false
  let running = false

  const root = el('div', null, 'p-debug-layout')
  const pane = el('aside', null, 'p-debug-pane')
  pane.setAttribute('aria-label', '检索调试参数')
  const resultHost = el('section', null, 'p-debug-result')
  resultHost.setAttribute('aria-label', '检索调试结果')
  root.append(pane, resultHost)
  host.append(root)

  // Left pane structure
  const paneHead = el('div', null, 'p-panel-head')
  paneHead.append(el('h2', '检索参数'))
  const configMeta = el('span', '加载中…', 'p-panel-meta')
  paneHead.append(configMeta)

  const paneBody = el('form', null, 'p-debug-form')
  paneBody.noValidate = false

  const blockedBanner = el('div', null, 'p-debug-banner')
  blockedBanner.setAttribute('role', 'alert')
  blockedBanner.hidden = true

  // Scope selector
  const scopeField = el('label', null, 'p-field')
  scopeField.append(el('span', '检索范围'))
  const scopeWrap = el('div', null, 'p-select-wrap')
  const scopeSelect = el('select', null, 'p-select')
  scopeSelect.setAttribute('aria-label', '检索范围')
  scopeWrap.append(scopeSelect, icon('chevron', 'p-select-caret'))
  scopeField.append(scopeWrap)

  // Query textarea
  const queryField = el('label', null, 'p-field')
  queryField.append(el('span', '查询内容'))
  const queryInput = el('textarea', null, 'p-textarea')
  queryInput.rows = 3
  queryInput.required = true
  queryInput.maxLength = 16384
  queryInput.placeholder = '输入自然语言问题、函数名或文件路径…'
  queryInput.setAttribute('aria-label', '查询内容')
  queryField.append(queryInput)

  // Primary & clear actions
  const actionRow = el('div', null, 'p-debug-actions')
  const runBtn = el('button', null, 'p-btn p-btn-primary')
  runBtn.type = 'submit'
  runBtn.append(icon('play', 'p-icon p-icon-sm'), document.createTextNode('执行检索'))
  const clearBtn = el('button', '清空', 'p-btn')
  clearBtn.type = 'button'
  const hint = el('span', 'Ctrl / Cmd + Enter', 'p-debug-shortcut')
  actionRow.append(runBtn, clearBtn, hint)

  // Live capability pills
  const capWrap = el('div', null, 'p-debug-caps')

  // Collapsible override options
  const details = el('details', null, 'p-details p-debug-details')
  const summary = el('summary')
  const sumTitle = el('span', null, 'p-details-title')
  sumTitle.append(el('span', '参数调优（仅本次生效）'))
  summary.append(sumTitle, icon('chevron', 'p-details-caret'))
  const detailsBody = el('div', null, 'p-details-body')

  const tuneGrid = el('div', null, 'p-debug-tune-grid')
  function makeNumField(labelText, min, max, step) {
    const f = el('label', null, 'p-field')
    f.append(el('span', labelText))
    const input = el('input', null, 'p-input')
    input.type = 'number'
    input.min = String(min)
    input.max = String(max)
    input.step = String(step)
    f.append(input)
    tuneGrid.append(f)
    return input
  }
  const finalKInput = makeNumField('返回条数', 1, 50, 1)
  finalKInput.title = 'final_select_k'
  const topKInput = makeNumField('召回数量', 1, 200, 1)
  topKInput.title = 'default_top_k'
  const vecThInput = makeNumField('向量阈值', 0, 1, 'any')
  vecThInput.title = 'vector_threshold'
  const floorInput = makeNumField('置信下限', 0, 1, 'any')
  floorInput.title = 'confidence_floor'

  const skipRerankLabel = el('label', null, 'p-check p-debug-check')
  const skipRerankInput = el('input')
  skipRerankInput.type = 'checkbox'
  skipRerankLabel.append(skipRerankInput, el('span', '跳过重排 (Rerank)'))

  const skipPathLabel = el('label', null, 'p-check p-debug-check')
  const skipPathInput = el('input')
  skipPathInput.type = 'checkbox'
  skipPathLabel.append(skipPathInput, el('span', '关闭路径加权'))

  const resetDefaultsBtn = el('button', '恢复默认', 'p-btn p-btn-sm')
  resetDefaultsBtn.type = 'button'

  const tuneFoot = el('div', null, 'p-debug-tune-foot')
  const skipGroup = el('div', null, 'p-debug-checks')
  skipGroup.append(skipRerankLabel, skipPathLabel)
  tuneFoot.append(skipGroup, resetDefaultsBtn)

  detailsBody.append(tuneGrid, tuneFoot)
  details.append(summary, detailsBody)

  // In-memory recent debug runs
  const historyBox = el('div', null, 'p-debug-history')
  historyBox.hidden = true

  paneBody.append(
    blockedBanner,
    scopeField,
    queryField,
    actionRow,
    capWrap,
    details,
  )
  pane.append(paneHead, paneBody, historyBox)

  function applyDefaults(overwrite = false) {
    if (!config) return
    if (overwrite || finalKInput.value === '') {
      finalKInput.value = String(config.final_select_k ?? 10)
    }
    if (overwrite || topKInput.value === '') {
      topKInput.value = String(config.default_top_k ?? 30)
    }
    if (overwrite || vecThInput.value === '') {
      vecThInput.value = String(config.vector_threshold ?? 0)
    }
    if (overwrite || floorInput.value === '') {
      floorInput.value = String(config.confidence_floor ?? 0)
    }
    if (overwrite) {
      skipRerankInput.checked = false
      skipPathInput.checked = false
    }
  }

  function renderCaps() {
    capWrap.replaceChildren()
    if (!config) return
    if (config.embed_model) {
      capWrap.append(badge(config.embed_model, 'code'))
    }
    capWrap.append(
      badge(
        config.rerank_enabled
          ? '重排' + (config.rerank_model ? ' · ' + config.rerank_model : '')
          : '重排已关',
        config.rerank_enabled ? 'ok' : 'muted',
      ),
    )
    if (config.llm_rerank_enabled) capWrap.append(badge('LLM 重排', 'pending'))
    capWrap.append(
      badge(
        config.path_index_enabled ? '路径索引' : '无路径索引',
        config.path_index_enabled ? 'ok' : 'muted',
      ),
      badge(
        config.intent_classification_enabled ? '意图识别' : '意图已关',
        config.intent_classification_enabled ? 'ok' : 'muted',
      ),
      badge(
        config.query_rewrite_enabled ? '查询改写' : '改写已关',
        config.query_rewrite_enabled ? 'pending' : 'muted',
      ),
    )
  }

  function renderScopes(keepValue) {
    scopeSelect.replaceChildren()
    for (const w of workspaces) {
      scopeSelect.add(new Option(workspaceLabel(w), w.chain))
    }
    scopeSelect.add(new Option('全部已就绪文件', ''))
    const hasPrev =
      keepValue !== undefined &&
      [...scopeSelect.options].some((o) => o.value === keepValue)
    if (hasPrev) {
      scopeSelect.value = keepValue
    } else if (workspaces.length > 0) {
      scopeSelect.value = workspaces[0].chain
    } else {
      scopeSelect.value = ''
    }
  }

  function renderHistory() {
    historyBox.replaceChildren()
    if (history.length === 0) {
      historyBox.hidden = true
      return
    }
    historyBox.hidden = false
    historyBox.append(el('div', '最近调试', 'p-debug-history-head'))
    const list = el('div', null, 'p-debug-history-list')
    for (const entry of history) {
      const btn = el('button', null, 'p-debug-history-item')
      btn.type = 'button'
      btn.append(el('span', entry.query, 'p-debug-history-q'))
      const meta = el('span', null, 'p-debug-history-meta')
      meta.append(
        el('span', entry.scopeName),
        el(
          'span',
          `${entry.result.hits?.length ?? 0} 条 · ${entry.result.elapsed_ms ?? 0} ms`,
        ),
      )
      btn.append(meta)
      btn.onclick = () => {
        queryInput.value = entry.query
        if ([...scopeSelect.options].some((o) => o.value === entry.chain)) {
          scopeSelect.value = entry.chain
        }
        finalKInput.value = entry.opts.final_select_k ?? ''
        topKInput.value = entry.opts.default_top_k ?? ''
        vecThInput.value = entry.opts.vector_threshold ?? ''
        floorInput.value = entry.opts.confidence_floor ?? ''
        skipRerankInput.checked = Boolean(entry.opts.skip_rerank)
        skipPathInput.checked = Boolean(entry.opts.skip_path_boost)
        lastError = ''
        lastResult = entry.result
        renderResult()
      }
      list.append(btn)
    }
    historyBox.append(list)
  }

  function makeCodeBlock(content, startLine = 1, maxLines = 0) {
    const lines = splitLines(content)
    const truncated = maxLines > 0 && lines.length > maxLines
    const visible = truncated ? lines.slice(0, maxLines) : lines
    const pre = el('pre', null, 'p-code')
    const code = el('code')
    if (visible.length === 0) {
      code.append(el('span', '（空片段）', 'p-text-muted'))
    } else {
      for (let i = 0; i < visible.length; i++) {
        const row = el('span', null, 'p-code-line')
        row.append(
          el('span', String(startLine + i), 'p-code-ln'),
          el('span', visible[i] || ' ', 'p-code-tx'),
        )
        code.append(row)
      }
    }
    pre.append(code)
    return { pre, totalLines: lines.length, truncated }
  }

  function renderResult() {
    if (copyTimer) {
      clearTimeout(copyTimer)
      copyTimer = null
    }
    resultHost.replaceChildren()

    if (lastError) {
      const box = el('div', null, 'p-debug-error')
      box.setAttribute('role', 'alert')
      box.append(icon('alert', 'p-icon'), el('span', lastError))
      resultHost.append(box)
    }

    if (!lastResult) {
      if (!lastError) {
        const empty = el('div', null, 'p-debug-empty')
        empty.append(
          icon('search', 'p-debug-empty-icon'),
          el('strong', '输入查询开始调试'),
          el(
            'p',
            '在左侧选择工作区范围并输入问题、函数名或路径，查看召回漏斗、阶段耗时和命中代码。调试不会写入生产检索报表。',
          ),
        )
        resultHost.append(empty)
      }
      return
    }

    const r = lastResult
    const hits = r.hits || []
    const trace = r.trace || {}
    const stages = r.stages || {}

    // Compact summary card
    const summaryCard = el('div', null, 'p-debug-summary')

    const row1 = el('div', null, 'p-debug-sum-row')
    row1.append(
      badge(`命中 ${hits.length} 条`, hits.length > 0 ? 'ok' : 'warn', true),
      badge(`${r.elapsed_ms ?? 0} ms`, 'code'),
      badge(`${Number(r.scope_size || 0).toLocaleString('zh-CN')} 文件`, 'muted'),
      badge(`${Number(r.total_tokens || 0).toLocaleString('zh-CN')} tokens`, 'muted'),
    )
    if (r.intent) {
      const intentLabel = INTENT_LABELS[r.intent]
        ? `${r.intent} · ${INTENT_LABELS[r.intent]}`
        : r.intent
      const src = INTENT_SOURCES[r.intent_source] || r.intent_source || ''
      const intentBadge = badge(src ? `${intentLabel} (${src})` : intentLabel, 'pending')
      if (r.intent_decision_reason) {
        intentBadge.title = `意图判定依据：${r.intent_decision_reason}`
      }
      row1.append(intentBadge)
    }
    if (r.path_boosted) {
      row1.append(badge('路径加权', 'ok'))
    }
    summaryCard.append(row1)

    // Row 2: recall funnel + stage timings
    const row2 = el('div', null, 'p-debug-sum-row p-debug-funnel-row')
    const funnel = el('div', null, 'p-debug-funnel')
    const steps = []
    if (r.path_boosted || (trace.path_matches ?? 0) > 0) {
      steps.push(['路径', trace.path_matches ?? 0])
    }
    steps.push(['向量', trace.dense_count ?? 0])
    if (!r.path_boosted && (stages.exact != null || (trace.exact_count ?? 0) > 0)) {
      steps.push(['精确', trace.exact_count ?? 0])
    }
    steps.push(['融合', trace.fused_count ?? 0])
    if (stages.rerank != null) {
      steps.push(['重排', trace.reranked_count ?? 0])
    }
    steps.push(['阈值后', trace.after_floor_count ?? 0])
    steps.push(['最终', trace.final_count ?? hits.length])
    for (let i = 0; i < steps.length; i++) {
      if (i > 0) funnel.append(el('span', '→', 'p-debug-arrow'))
      const [label, count] = steps[i]
      const chip = el('span', null, 'p-debug-step')
      chip.append(el('span', label), el('strong', String(count)))
      funnel.append(chip)
    }
    row2.append(funnel)

    const stageList = el('div', null, 'p-debug-stages')
    for (const [key, label] of STAGE_ORDER) {
      if (stages[key] == null) continue
      const ms = Number(stages[key])
      stageList.append(
        el('span', `${label} ${ms.toFixed(1)} ms`, 'p-debug-stage'),
      )
    }
    if (stageList.childNodes.length > 0) row2.append(stageList)
    summaryCard.append(row2)

    // Row 3 (optional): symbols & variants
    const syms = Array.isArray(trace.symbols) ? trace.symbols : []
    const variants = Array.isArray(trace.variants) ? trace.variants : []
    if (syms.length > 0 || variants.length > 1) {
      const row3 = el('div', null, 'p-debug-sum-row p-debug-tokens-row')
      if (syms.length > 0) {
        const g = el('div', null, 'p-debug-token-group')
        g.append(el('span', '符号', 'p-debug-token-label'))
        for (const s of syms) g.append(badge(s, 'code'))
        row3.append(g)
      }
      if (variants.length > 1) {
        const g = el('div', null, 'p-debug-token-group')
        g.append(el('span', '变体', 'p-debug-token-label'))
        for (const v of variants) g.append(badge(v, 'muted'))
        row3.append(g)
      }
      summaryCard.append(row3)
    }
    resultHost.append(summaryCard)

    // Viewbar: plain toggle buttons (not role="tab") + copy button + sibling status region
    const viewbar = el('div', null, 'p-debug-viewbar')
    const switcher = el('div', null, 'p-debug-switch')
    const hitsBtn = el(
      'button',
      `命中片段 (${hits.length})`,
      'p-debug-switch-btn' + (viewMode === 'hits' ? ' is-active' : ''),
    )
    hitsBtn.type = 'button'
    hitsBtn.setAttribute('aria-pressed', String(viewMode === 'hits'))
    const rawBtn = el(
      'button',
      '原始输出',
      'p-debug-switch-btn' + (viewMode === 'raw' ? ' is-active' : ''),
    )
    rawBtn.type = 'button'
    rawBtn.setAttribute('aria-pressed', String(viewMode === 'raw'))
    hitsBtn.onclick = () => {
      if (viewMode === 'hits') return
      viewMode = 'hits'
      renderResult()
    }
    rawBtn.onclick = () => {
      if (viewMode === 'raw') return
      viewMode = 'raw'
      renderResult()
    }
    switcher.append(hitsBtn, rawBtn)

    const copyGroup = el('div', null, 'p-debug-copy')
    const copyStatus = el('span', '', 'p-copy-status')
    copyStatus.setAttribute('role', 'status')
    const copyBtn = el('button', null, 'p-btn p-btn-sm')
    copyBtn.type = 'button'
    const copyIcon = icon('copy', 'p-icon p-icon-sm')
    const copyLabel = el('span', '复制原始输出')
    copyBtn.append(copyIcon, copyLabel)
    if (!r.formatted_retrieval) {
      copyBtn.disabled = true
    }
    copyBtn.onclick = async () => {
      const text = r.formatted_retrieval || ''
      if (!text) return
      let ok = false
      try {
        if (navigator.clipboard?.writeText) {
          await navigator.clipboard.writeText(text)
          ok = true
        }
      } catch {
        ok = false
      }
      if (!alive) return
      copyTick = !copyTick
      const suffix = copyTick ? '\u00A0' : ''
      if (copyTimer) clearTimeout(copyTimer)
      const currentIcon = copyBtn.querySelector('svg')
      if (currentIcon) currentIcon.replaceWith(icon(ok ? 'check' : 'alert', 'p-icon p-icon-sm'))
      copyLabel.textContent = ok ? '已复制' : '复制失败'
      copyStatus.textContent = (ok ? '已复制原始输出' : '复制失败，请手动选择') + suffix
      copyStatus.className = 'p-copy-status' + (ok ? ' is-ok' : ' is-err')
      copyBtn.classList.toggle('is-copied', ok)
      copyTimer = setTimeout(() => {
        if (!alive) return
        const currentIcon = copyBtn.querySelector('svg')
        if (currentIcon) currentIcon.replaceWith(icon('copy', 'p-icon p-icon-sm'))
        copyLabel.textContent = '复制原始输出'
        copyStatus.textContent = ''
        copyStatus.className = 'p-copy-status'
        copyBtn.classList.remove('is-copied')
      }, 2000)
    }
    copyGroup.append(copyStatus, copyBtn)
    viewbar.append(switcher, copyGroup)
    resultHost.append(viewbar)

    if (viewMode === 'raw') {
      const rawCard = el('div', null, 'p-panel p-debug-raw-card')
      const pre = el('pre', null, 'p-code p-code-raw')
      pre.append(el('code', r.formatted_retrieval || ''))
      rawCard.append(pre)
      resultHost.append(rawCard)
      return
    }

    if (hits.length === 0) {
      resultHost.append(el('p', '本次检索未命中代码片段。', 'p-panel p-empty'))
      return
    }

    const hitList = el('div', null, 'p-hit-list')
    for (const h of hits) {
      const card = el('article', null, 'p-hit-card')
      const head = el('div', null, 'p-hit-head')

      const headLeft = el('div', null, 'p-hit-title')
      headLeft.append(el('span', `#${h.rank}`, 'p-badge is-code'))
      const [dir, leaf] = splitPath(h.path || h.blob_name || '')
      const pathEl = el('span', null, 'p-hit-path')
      if (dir) pathEl.append(el('span', dir, 'p-hit-dir'))
      pathEl.append(el('span', leaf, 'p-hit-leaf'))
      headLeft.append(pathEl)

      const headRight = el('div', null, 'p-hit-meta')
      headRight.append(
        badge(`L${h.start}–${h.end}`, 'muted'),
        badge(Number(h.score || 0).toFixed(4), 'code'),
      )

      const startLine = Number(h.start) || 1
      let expanded = false
      const bodyWrap = el('div', null, 'p-hit-body')
      const initial = makeCodeBlock(h.content || '', startLine, COLLAPSE_LINES)
      bodyWrap.append(initial.pre)

      if (initial.truncated) {
        const toggleBtn = el('button', `展开 (${initial.totalLines} 行)`, 'p-btn p-btn-sm')
        toggleBtn.type = 'button'
        toggleBtn.onclick = () => {
          expanded = !expanded
          const next = makeCodeBlock(
            h.content || '',
            startLine,
            expanded ? 0 : COLLAPSE_LINES,
          )
          bodyWrap.replaceChildren(next.pre)
          toggleBtn.textContent = expanded
            ? '收起'
            : `展开 (${initial.totalLines} 行)`
        }
        headRight.append(toggleBtn)
      }

      head.append(headLeft, headRight)
      card.append(head, bodyWrap)
      hitList.append(card)
    }
    resultHost.append(hitList)
  }

  async function runDebug() {
    if (running) return
    if (!queryInput.value.trim()) {
      queryInput.setCustomValidity('请输入查询内容')
      queryInput.reportValidity()
      queryInput.setCustomValidity('')
      return
    }
    if (!paneBody.reportValidity()) return
    const query = queryInput.value.trim()
    const chain = scopeSelect.value
    const selectedOption = scopeSelect.options[scopeSelect.selectedIndex]
    const scopeName = selectedOption
      ? chain
        ? selectedOption.textContent.replace(/\s*\([^)]*\)$/, '')
        : '全部文件'
      : '全部文件'
    const payload = {
      query,
      chain,
      skip_rerank: skipRerankInput.checked,
      skip_path_boost: skipPathInput.checked,
    }
    const fk = numValue(finalKInput)
    const tk = numValue(topKInput)
    const vt = numValue(vecThInput)
    const cf = numValue(floorInput)
    if (fk !== undefined) payload.final_select_k = fk
    if (tk !== undefined) payload.default_top_k = tk
    if (vt !== undefined) payload.vector_threshold = vt
    if (cf !== undefined) payload.confidence_floor = cf

    running = true
    runBtn.disabled = true
    lastError = ''
    try {
      const data = await request('retrieval/debug', payload)
      if (!alive) return
      lastResult = data
      history = [
        {
          query,
          chain,
          scopeName,
          opts: {
            final_select_k: fk !== undefined ? String(fk) : '',
            default_top_k: tk !== undefined ? String(tk) : '',
            vector_threshold: vt !== undefined ? String(vt) : '',
            confidence_floor: cf !== undefined ? String(cf) : '',
            skip_rerank: skipRerankInput.checked,
            skip_path_boost: skipPathInput.checked,
          },
          result: data,
        },
        ...history.filter((x) => !(x.query === query && x.chain === chain)),
      ].slice(0, MAX_HISTORY)
      renderHistory()
      renderResult()
    } catch (e) {
      if (!alive) return
      lastError = e.message || '调试请求失败'
      renderResult()
    } finally {
      running = false
      runBtn.disabled = Boolean(config?.blocked)
    }
  }

  paneBody.onsubmit = (e) => {
    e.preventDefault()
    runDebug()
  }
  queryInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
      e.preventDefault()
      runDebug()
    }
  })
  clearBtn.onclick = () => {
    queryInput.value = ''
    lastError = ''
    lastResult = null
    renderResult()
    queryInput.focus()
  }
  resetDefaultsBtn.onclick = () => applyDefaults(true)

  async function loadMeta(preserveValues = true) {
    configMeta.textContent = '加载中…'
    try {
      const data = await request('retrieval/debug')
      if (!alive) return
      workspaces = Array.isArray(data.workspaces) ? data.workspaces : []
      config = data.config || {}
      configMeta.textContent = `${workspaces.length} 个工作区`
      if (config.blocked) {
        blockedBanner.textContent = '检索当前不可用：' + config.blocked
        blockedBanner.hidden = false
        runBtn.disabled = true
      } else {
        blockedBanner.textContent = ''
        blockedBanner.hidden = true
        runBtn.disabled = running
      }
      renderScopes(preserveValues ? scopeSelect.value : undefined)
      renderCaps()
      applyDefaults(!preserveValues)
    } catch (e) {
      if (!alive) return
      configMeta.textContent = '加载失败'
      lastError = e.message || '读取调试配置失败'
      renderResult()
    }
  }

  renderResult()
  loadMeta(false)

  return () => loadMeta(true)
}
