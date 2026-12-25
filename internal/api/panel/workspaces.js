// Shared by the standalone panel and the local Vue build. The host supplies
// its authenticated request function. All dynamic values are rendered via textContent.
const states = {
  ready: '已就绪',
  pending: '待索引',
  error: '失败',
  missing: '缺失',
  skipped: '已跳过',
  path_pending: '路径待补',
}

const SVG_NS = 'http://www.w3.org/2000/svg'
const ICON_PATHS = {
  branch: [
    'M5 3.5a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3Zm0 7a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3Zm6-5a1.5 1.5 0 1 0 0 3 1.5 1.5 0 0 0 0-3Z',
    'M5 6.5v4M11 8.5c0 2-1.6 3-4.5 3.4',
  ],
  folder: [
    'M2.5 4.2c0-.66.54-1.2 1.2-1.2h2.6l1.3 1.5h4.7c.66 0 1.2.54 1.2 1.2v6.1c0 .66-.54 1.2-1.2 1.2H3.7c-.66 0-1.2-.54-1.2-1.2V4.2Z',
  ],
  alert: [
    'M8 2.4 13.8 12.6a.8.8 0 0 1-.7 1.2H2.9a.8.8 0 0 1-.7-1.2L8 2.4Z',
    'M8 6.2v3.3M8 11.4h.01',
  ],
  check: ['M3.5 8.3 6.5 11.3 12.6 4.8'],
  empty: [
    'M2.5 5.2 8 2.5l5.5 2.7v5.6L8 13.5l-5.5-2.7V5.2Z',
    'M2.5 5.2 8 7.9l5.5-2.7M8 7.9v5.6',
  ],
}

let instanceSeq = 0

function node(tag, text, css) {
  const n = document.createElement(tag)
  if (text !== undefined) n.textContent = text
  if (css) n.className = css
  return n
}

function button(text, action, css) {
  const b = node('button', text, css)
  b.type = 'button'
  b.onclick = action
  return b
}

function icon(name, css = 'ws-icon') {
  const svg = document.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('viewBox', '0 0 16 16')
  svg.setAttribute('aria-hidden', 'true')
  svg.setAttribute('focusable', 'false')
  svg.setAttribute('class', css)
  for (const d of ICON_PATHS[name] || []) {
    const p = document.createElementNS(SVG_NS, 'path')
    p.setAttribute('d', d)
    svg.append(p)
  }
  return svg
}

const fmt = (n) => Number(n || 0).toLocaleString('zh-CN')
const endpoint = (w) => 'workspaces/' + encodeURIComponent(w.chain)

function formatPercent(ready, total) {
  if (!total) return '—'
  if (ready >= total) return '100%'
  if (ready <= 0) return '0%'
  const pct = (ready / total) * 100
  if (pct > 99.9) return '99.9%'
  if (pct < 0.1) return '<0.1%'
  return pct.toFixed(1).replace(/\.0$/, '') + '%'
}

function formatTime(ts) {
  if (!ts) return { full: '未知', rel: '' }
  const date = new Date(ts)
  if (Number.isNaN(date.getTime())) return { full: '未知', rel: '' }
  const full = date.toLocaleString('zh-CN', { hour12: false })
  const diffSec = Math.floor((Date.now() - date.getTime()) / 1000)
  let rel = ''
  if (diffSec < 60) rel = '刚刚'
  else if (diffSec < 3600) rel = Math.floor(diffSec / 60) + ' 分钟前'
  else if (diffSec < 86400) rel = Math.floor(diffSec / 3600) + ' 小时前'
  else rel = Math.floor(diffSec / 86400) + ' 天前'
  return { full, rel }
}

function splitPath(text) {
  const trimmed = text.replace(/[/\\]+$/, '')
  const idx = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'))
  if (idx < 0) return ['', text]
  return [text.slice(0, idx + 1), text.slice(idx + 1)]
}

function renderPathText(container, text) {
  const [dir, leaf] = splitPath(text)
  if (dir) {
    container.append(
      node('span', dir, 'ws-path-dir'),
      node('span', leaf, 'ws-path-leaf'),
    )
  } else {
    container.append(node('span', leaf, 'ws-path-leaf'))
  }
}

function workspaceHealth(w) {
  const stale = Boolean(w.bound_version && w.bound_version !== w.version)
  const total = Number(w.total || 0)
  const ready = Number(w.ready || 0)
  const pending = Number(w.pending || 0)
  const failed = Number(w.failed || 0)
  const missing = Number(w.missing || 0)
  const skipped = Number(w.skipped || 0)
  const pathPending = Number(w.path_pending || 0)
  const chunks = Number(w.chunks || 0)
  const hardErrors = failed + missing
  const hasAnomaly = hardErrors > 0 || pathPending > 0 || stale
  let tone = 'empty'
  if (hardErrors > 0) tone = 'danger'
  else if (pathPending > 0 || stale) tone = 'warn'
  else if (pending > 0) tone = 'pending'
  else if (total > 0) tone = 'healthy'
  return {
    stale,
    total,
    ready,
    pending,
    failed,
    missing,
    skipped,
    pathPending,
    chunks,
    hardErrors,
    hasAnomaly,
    tone,
  }
}

function statusCount(w, key) {
  if (key === 'error') return Number(w.failed || 0)
  return Number(w[key] || 0)
}

function buildSkeleton() {
  const frag = document.createDocumentFragment()
  for (let i = 0; i < 2; i++) {
    const item = node('div', undefined, 'ws-skeleton-card')
    item.setAttribute('aria-hidden', 'true')
    const top = node('div', undefined, 'ws-skeleton-row')
    top.append(
      node('span', undefined, 'ws-skel ws-skel-title'),
      node('span', undefined, 'ws-skel ws-skel-chip'),
      node('span', undefined, 'ws-skel ws-skel-actions'),
    )
    const mid = node('div', undefined, 'ws-skeleton-row')
    mid.append(node('span', undefined, 'ws-skel ws-skel-path'))
    const bar = node('div', undefined, 'ws-skeleton-row')
    bar.append(node('span', undefined, 'ws-skel ws-skel-bar'))
    item.append(top, mid, bar)
    frag.append(item)
  }
  return frag
}

export function workspaceIndex(host, request) {
  const uid = 'ws-' + ++instanceSeq
  const root = node('div', undefined, 'ws-index')
  host.replaceChildren(root)

  const consoleBox = node('div', undefined, 'ws-console')
  const summaryBar = node('div', undefined, 'ws-summary')
  const summaryLead = node('div', undefined, 'ws-summary-lead')
  const note = node('div', '正在读取工作区索引…', 'ws-note')
  note.setAttribute('role', 'status')
  const refreshingTag = node('span', '正在刷新…', 'ws-refreshing')
  refreshingTag.hidden = true
  summaryLead.append(note, refreshingTag)
  const overview = node('div', undefined, 'ws-overview')
  summaryBar.append(summaryLead, overview)

  const errorBanner = node('div', undefined, 'ws-error-banner')
  errorBanner.setAttribute('role', 'alert')
  errorBanner.hidden = true

  const filters = node('div', undefined, 'ws-filters')
  function makeField(labelText, control, wide = false) {
    const wrap = node('div', undefined, wide ? 'ws-field ws-field-wide' : 'ws-field')
    const id = `${uid}-${control.name}`
    control.id = id
    const label = node('label', labelText)
    label.htmlFor = id
    wrap.append(label, control)
    return wrap
  }

  const project = node('select')
  project.name = 'project'
  const branch = node('select')
  branch.name = 'branch'
  const path = node('input')
  path.type = 'search'
  path.name = 'worktree'
  path.placeholder = '输入路径或目录名'
  const resetBtn = button('重置', reset, 'ws-btn ws-reset')

  const resetWrap = node('div', undefined, 'ws-filter-actions')
  resetWrap.append(resetBtn)
  filters.append(
    makeField('项目', project),
    makeField('分支', branch),
    makeField('Worktree 路径', path, true),
    resetWrap,
  )

  consoleBox.append(summaryBar, errorBanner, filters)

  const list = node('div', undefined, 'ws-list')
  const foot = node(
    'p',
    '每条记录对应一条 checkpoint 链，展示最后一次同步后的成员。旧客户端不发送 Git 信息，可手动关联。切换分支并复用同一链时，不保留旧分支快照。',
    'ws-foot',
  )
  root.append(consoleBox, list, foot)

  let rows = []
  let selected = ''
  let mode = ''
  let initialFileStatus = ''
  let anomalyOnly = false
  let epoch = 0
  let loadedOnce = false
  let loading = false
  let loadError = ''

  function options(select, labels, title) {
    const previous = select.value
    select.replaceChildren(new Option(title, ''))
    for (const label of [...new Set(labels)].sort((a, b) =>
      a.localeCompare(b),
    )) {
      select.add(new Option(label || '未标注', ':' + label))
    }
    if ([...select.options].some((o) => o.value === previous))
      select.value = previous
  }

  function restoreActionFocus(chain, action, pillStatus) {
    if (action === 'anomaly-toggle') {
      const toggleBtn = overview.querySelector('.ws-anomaly-toggle')
      if (toggleBtn) toggleBtn.focus()
      return
    }
    if (pillStatus) {
      for (const btn of list.querySelectorAll('button[data-pill-status]')) {
        if (
          btn.dataset.chain === chain &&
          btn.dataset.pillStatus === pillStatus
        ) {
          btn.focus()
          return
        }
      }
      return
    }
    for (const btn of list.querySelectorAll('button[data-action]')) {
      if (btn.dataset.chain === chain && btn.dataset.action === action) {
        btn.focus()
        return
      }
    }
  }

  function renderErrorBanner() {
    errorBanner.replaceChildren()
    if (!loadError || !loadedOnce) {
      errorBanner.hidden = true
      return
    }
    errorBanner.hidden = false
    const msg = node('span', '刷新失败：' + loadError, 'ws-error-text')
    const retry = button('重试', () => refresh(), 'ws-btn ws-btn-sm')
    errorBanner.append(icon('alert', 'ws-icon ws-icon-danger'), msg, retry)
  }

  function renderSummary(baseMatches, matches) {
    overview.replaceChildren()
    refreshingTag.hidden = !(loading && loadedOnce)
    renderErrorBanner()

    if (!loadedOnce) {
      note.textContent = loadError ? '工作区索引读取失败' : '正在读取工作区索引…'
      return
    }

    const hasFilters = Boolean(
      project.value || branch.value || path.value.trim() || anomalyOnly,
    )
    if (!rows.length) {
      note.textContent = '共 0 个工作区'
      return
    }
    note.textContent = hasFilters
      ? `显示 ${fmt(matches.length)} / ${fmt(rows.length)} 个工作区`
      : `共 ${fmt(rows.length)} 个工作区`

    if (rows.length === 1 && matches.length === 1) {
      const h = workspaceHealth(matches[0])
      const label =
        h.tone === 'danger'
          ? '存在异常待处理'
          : h.tone === 'warn'
            ? '存在提示待确认'
            : h.tone === 'pending'
              ? '索引处理中'
              : h.tone === 'healthy'
                ? '索引已就绪'
                : '等待文件同步'
      const pill = node('span', undefined, 'ws-summary-badge is-' + h.tone)
      if (h.tone === 'healthy') pill.append(icon('check', 'ws-icon'))
      else if (h.tone === 'danger' || h.tone === 'warn')
        pill.append(icon('alert', 'ws-icon'))
      pill.append(node('span', label))
      overview.append(pill)
      return
    }

    if (matches.length > 0) {
      let sumTotal = 0
      let sumReady = 0
      let sumChunks = 0
      let sumPending = 0
      let sumHard = 0
      let sumWarn = 0
      for (const w of matches) {
        const h = workspaceHealth(w)
        sumTotal += h.total
        sumReady += h.ready
        sumChunks += h.chunks
        sumPending += h.pending
        sumHard += h.hardErrors
        sumWarn += h.pathPending + (h.stale ? 1 : 0)
      }
      const overallTone =
        sumHard > 0
          ? 'danger'
          : sumWarn > 0
            ? 'warn'
            : sumPending > 0
              ? 'pending'
              : sumTotal > 0
                ? 'healthy'
                : 'empty'

      const readyWrap = node('div', undefined, 'ws-kpi')
      readyWrap.append(
        node('span', '整体就绪', 'ws-kpi-label'),
        node('strong', formatPercent(sumReady, sumTotal), 'ws-kpi-value'),
      )
      const prog = node('progress', undefined, 'ws-progress ws-progress-sm is-' + overallTone)
      prog.value = sumTotal ? sumReady : 0
      prog.max = sumTotal || 1
      prog.setAttribute(
        'aria-label',
        '整体就绪进度 ' + formatPercent(sumReady, sumTotal),
      )
      readyWrap.append(
        prog,
        node('span', `${fmt(sumReady)}/${fmt(sumTotal)} 文件`, 'ws-kpi-sub'),
      )
      overview.append(readyWrap)

      const chunkWrap = node('div', undefined, 'ws-kpi')
      chunkWrap.append(
        node('span', '代码块', 'ws-kpi-label'),
        node('strong', fmt(sumChunks), 'ws-kpi-value'),
      )
      overview.append(chunkWrap)

      if (sumPending > 0) {
        const pendingWrap = node('div', undefined, 'ws-kpi')
        pendingWrap.append(
          node('span', '待索引', 'ws-kpi-label'),
          node('strong', fmt(sumPending), 'ws-kpi-value is-pending'),
        )
        overview.append(pendingWrap)
      }
    }

    const baseAnomalies = baseMatches.filter((w) => workspaceHealth(w).hasAnomaly).length
    if (baseAnomalies > 0 || anomalyOnly) {
      const chip = button(
        '',
        () => {
          anomalyOnly = !anomalyOnly
          render({ action: 'anomaly-toggle' })
        },
        anomalyOnly ? 'ws-anomaly-toggle is-active' : 'ws-anomaly-toggle',
      )
      chip.setAttribute('aria-pressed', String(anomalyOnly))
      chip.append(
        icon('alert', 'ws-icon'),
        node('span', '仅看异常'),
        node('span', fmt(baseAnomalies), 'ws-chip-count'),
      )
      overview.append(chip)
    }
  }

  function render(focusHint) {
    if (!loadedOnce) {
      renderSummary([], [])
      list.replaceChildren()
      if (loadError) {
        const errBox = node('div', undefined, 'ws-empty ws-empty-error')
        errBox.setAttribute('role', 'alert')
        errBox.append(
          icon('alert', 'ws-icon ws-icon-lg ws-icon-danger'),
          node('strong', '无法读取工作区索引', 'ws-empty-title'),
          node('p', loadError, 'ws-empty-desc'),
          button('重试', () => refresh(), 'ws-btn ws-primary'),
        )
        list.append(errBox)
      } else {
        list.append(buildSkeleton())
      }
      return
    }

    const subset = rows.filter(
      (w) => !project.value || ':' + w.project === project.value,
    )
    options(
      branch,
      subset.map((w) => w.branch),
      '全部分支',
    )
    const term = path.value.trim().toLowerCase()
    const baseMatches = subset.filter(
      (w) =>
        (!branch.value || ':' + w.branch === branch.value) &&
        w.worktree.toLowerCase().includes(term),
    )
    const matches = anomalyOnly
      ? baseMatches.filter((w) => workspaceHealth(w).hasAnomaly)
      : baseMatches

    renderSummary(baseMatches, matches)
    list.replaceChildren()

    if (!matches.length) {
      const empty = node('div', undefined, 'ws-empty')
      empty.append(icon('empty', 'ws-icon ws-icon-lg'))
      if (rows.length) {
        empty.append(
          node('strong', '没有匹配的工作区', 'ws-empty-title'),
          node(
            'p',
            anomalyOnly
              ? '当前筛选范围内没有异常工作区，可关闭“仅看异常”或调整条件。'
              : '没有匹配当前筛选条件的工作区，请调整项目、分支或路径关键字。',
            'ws-empty-desc',
          ),
          button('清除筛选条件', reset, 'ws-btn'),
        )
      } else {
        empty.append(
          node('strong', '暂无工作区索引', 'ws-empty-title'),
          node(
            'p',
            '客户端完成首次 checkpoint 同步后，工作区及其文件索引会在此显示。',
            'ws-empty-desc',
          ),
        )
      }
      list.append(empty)
      return
    }

    matches.forEach((w, idx) => {
      const h = workspaceHealth(w)
      const active = selected === w.chain
      const card = node(
        'section',
        undefined,
        `ws-card is-${h.tone}${active ? ' is-active' : ''}${rows.length === 1 ? ' is-single' : ''}`,
      )
      const headingId = `${uid}-ws-${idx}`

      function toggle(next, presetStatus = '') {
        if (next === 'files' && presetStatus) {
          if (active && mode === 'files' && initialFileStatus === presetStatus) {
            mode = ''
            selected = ''
            initialFileStatus = ''
          } else {
            selected = w.chain
            mode = 'files'
            initialFileStatus = presetStatus
          }
          render({ chain: w.chain, pillStatus: presetStatus })
          return
        }
        const closing = active && mode === next
        mode = closing ? '' : next
        selected = mode ? w.chain : ''
        initialFileStatus = ''
        render(
          closing
            ? { chain: w.chain, action: next }
            : next === 'edit'
              ? { chain: w.chain, focusEdit: true }
              : { chain: w.chain, action: 'files' },
        )
      }

      const head = node('div', undefined, 'ws-head')
      const identity = node('div', undefined, 'ws-identity')
      const titleRow = node('div', undefined, 'ws-title-row')
      titleRow.id = headingId

      const proj = node(
        'strong',
        w.project || '未关联项目',
        w.project ? 'ws-project' : 'ws-project is-unset',
      )
      const branchChip = node(
        'span',
        undefined,
        w.branch ? 'ws-branch' : 'ws-branch is-unset',
      )
      branchChip.append(
        icon('branch', 'ws-icon ws-icon-xs'),
        node('span', w.branch || '未标注分支'),
      )
      titleRow.append(proj, branchChip)

      if (h.stale) {
        const staleBadge = node('span', undefined, 'ws-badge ws-badge-warn ws-warn')
        staleBadge.append(
          icon('alert', 'ws-icon ws-icon-xs'),
          node('span', '标识待确认'),
        )
        titleRow.append(staleBadge)
      }

      const pathRow = node('div', undefined, 'ws-path-row')
      pathRow.append(icon('folder', 'ws-icon ws-icon-xs ws-path-icon'))
      const pathEl = node(
        'span',
        undefined,
        w.worktree ? 'ws-path' : 'ws-path is-unset',
      )
      if (w.worktree) renderPathText(pathEl, w.worktree)
      else pathEl.textContent = '未标注 worktree 路径'
      pathRow.append(pathEl)

      identity.append(titleRow, pathRow)

      const actions = node('div', undefined, 'ws-actions')
      const editBtn = button(
        '编辑标识',
        () => toggle('edit'),
        active && mode === 'edit' ? 'ws-btn is-pressed' : 'ws-btn',
      )
      editBtn.setAttribute('aria-expanded', String(active && mode === 'edit'))
      editBtn.setAttribute('aria-describedby', headingId)
      editBtn.dataset.chain = w.chain
      editBtn.dataset.action = 'edit'

      const filesBtn = button(
        active && mode === 'files' ? '收起文件' : '查看文件',
        () => toggle('files'),
        active && mode === 'files' ? 'ws-btn ws-primary' : 'ws-btn ws-btn-accent',
      )
      filesBtn.setAttribute('aria-expanded', String(active && mode === 'files'))
      filesBtn.setAttribute('aria-describedby', headingId)
      filesBtn.dataset.chain = w.chain
      filesBtn.dataset.action = 'files'

      actions.append(editBtn, filesBtn)
      head.append(identity, actions)
      card.append(head)

      if (h.stale) {
        const staleNotice = node('div', undefined, 'ws-stale-bar')
        staleNotice.append(
          icon('alert', 'ws-icon ws-icon-xs'),
          node(
            'span',
            `当前已同步至 v${w.version}，工作区标注仍停留在 v${w.bound_version}，建议核对项目、分支与目录。`,
          ),
        )
        card.append(staleNotice)
      }

      const telemetry = node('div', undefined, 'ws-telemetry')
      const readiness = node('div', undefined, 'ws-readiness')
      const pctText = formatPercent(h.ready, h.total)
      const readinessHead = node('div', undefined, 'ws-readiness-head')
      const pctGroup = node('div', undefined, 'ws-pct-group')
      pctGroup.append(
        node('span', pctText, 'ws-pct is-' + h.tone),
        node('span', '已就绪', 'ws-pct-label'),
      )
      const ratioGroup = node('div', undefined, 'ws-ratio-group')
      ratioGroup.append(
        node('span', `${fmt(h.ready)} / ${fmt(h.total)} 文件`, 'ws-ratio'),
        node('span', '·', 'ws-sep'),
        node('span', `${fmt(h.chunks)} 代码块`, 'ws-chunks'),
      )
      readinessHead.append(pctGroup, ratioGroup)

      const prog = node('progress', undefined, 'ws-progress is-' + h.tone)
      prog.value = h.total ? h.ready : 0
      prog.max = h.total || 1
      prog.setAttribute('aria-label', `就绪进度 ${pctText}`)

      readiness.append(readinessHead, prog)

      const signals = node('div', undefined, 'ws-signals')
      const signalItems = [
        { key: 'error', label: '失败', count: h.failed, tone: 'danger' },
        { key: 'missing', label: '缺失', count: h.missing, tone: 'danger' },
        {
          key: 'path_pending',
          label: '路径待补',
          count: h.pathPending,
          tone: 'warn',
        },
        { key: 'pending', label: '待索引', count: h.pending, tone: 'pending' },
        { key: 'skipped', label: '已跳过', count: h.skipped, tone: 'neutral' },
      ].filter((item) => item.count > 0)

      if (signalItems.length) {
        for (const item of signalItems) {
          const isSelectedPill =
            active && mode === 'files' && initialFileStatus === item.key
          const pill = button(
            '',
            () => toggle('files', item.key),
            `ws-pill is-${item.tone}${item.tone === 'danger' || item.tone === 'warn' ? ' ws-warn' : ''}${isSelectedPill ? ' is-selected' : ''}`,
          )
          pill.setAttribute('aria-describedby', headingId)
          pill.setAttribute('aria-pressed', String(isSelectedPill))
          pill.dataset.chain = w.chain
          pill.dataset.pillStatus = item.key
          pill.append(
            node('span', undefined, 'ws-dot'),
            node('span', item.label),
            node('b', fmt(item.count)),
          )
          signals.append(pill)
        }
      } else if (h.total > 0) {
        const ok = node('span', undefined, 'ws-pill-static is-healthy')
        ok.append(icon('check', 'ws-icon ws-icon-xs'), node('span', '全部就绪'))
        signals.append(ok)
      } else {
        signals.append(node('span', '暂无文件', 'ws-pill-static is-neutral'))
      }

      telemetry.append(readiness, signals)
      card.append(telemetry)

      const meta = node('div', undefined, 'ws-meta')
      const time = formatTime(w.updated)
      const syncInfo = node('span', undefined, 'ws-sync')
      syncInfo.append(node('span', '最后同步 ' + time.full))
      if (time.rel) syncInfo.append(node('span', time.rel, 'ws-rel'))
      const chainCode = node('code', `${w.chain}:${w.version}`, 'ws-chain')
      meta.append(syncInfo, chainCode)
      card.append(meta)

      list.append(card)

      if (active && mode === 'edit') {
        edit(card, w, Boolean(focusHint?.focusEdit), () => {
          mode = selected = ''
          render({ chain: w.chain, action: 'edit' })
        })
      }
      if (active && mode === 'files') {
        files(
          card,
          w,
          request,
          initialFileStatus,
          () => {
            mode = selected = initialFileStatus = ''
            render({ chain: w.chain, action: 'files' })
          },
          (nextStatus) => {
            initialFileStatus = nextStatus
            for (const p of card.querySelectorAll('button[data-pill-status]')) {
              const matched = p.dataset.pillStatus === nextStatus
              p.classList.toggle('is-selected', matched)
              p.setAttribute('aria-pressed', String(matched))
            }
          },
        )
      }
    })

    if (focusHint?.action || focusHint?.pillStatus) {
      restoreActionFocus(
        focusHint.chain,
        focusHint.action,
        focusHint.pillStatus,
      )
    }
  }

  function reset() {
    project.value = branch.value = path.value = ''
    selected = mode = initialFileStatus = ''
    anomalyOnly = false
    render()
  }

  function edit(card, w, shouldFocus, onCancel) {
    const form = node('form', undefined, 'ws-edit')
    const head = node('div', undefined, 'ws-edit-head')
    head.append(node('h3', '编辑工作区标识', 'ws-edit-title'))
    if (w.bound_version && w.bound_version !== w.version) {
      head.append(
        node(
          'span',
          `保存后确认至 v${w.version}`,
          'ws-edit-badge',
        ),
      )
    }

    const grid = node('div', undefined, 'ws-edit-grid')
    const fields = [
      {
        name: 'project',
        label: '项目',
        max: 256,
        placeholder: '例如：oce-go',
        wide: false,
      },
      {
        name: 'branch',
        label: '分支',
        max: 512,
        placeholder: '例如：main 或 feat/api',
        wide: false,
      },
      {
        name: 'worktree',
        label: 'Worktree 路径',
        max: 4096,
        placeholder: '例如：/Users/dev/code/oce-go',
        wide: true,
      },
    ]
    let firstInput
    for (const def of fields) {
      const wrap = node(
        'div',
        undefined,
        def.wide ? 'ws-field ws-field-wide' : 'ws-field',
      )
      const id = `${uid}-edit-${def.name}`
      const label = node('label', def.label)
      label.htmlFor = id
      const input = node('input')
      input.id = id
      input.name = def.name
      input.maxLength = def.max
      input.placeholder = def.placeholder
      input.value = w[def.name] || ''
      if (!firstInput) firstInput = input
      wrap.append(label, input)
      grid.append(wrap)
    }

    const footer = node('div', undefined, 'ws-edit-foot')
    const hint = node(
      'div',
      '只更新标识，不修改文件、检索范围或同步时间。路径仅作展示。',
      'ws-hint',
    )
    hint.setAttribute('role', 'status')
    const actions = node('div', undefined, 'ws-edit-actions')
    const cancel = button('取消', onCancel, 'ws-btn')
    const save = node('button', '保存', 'ws-btn ws-primary')
    save.type = 'submit'
    actions.append(cancel, save)
    footer.append(hint, actions)

    form.append(head, grid, footer)

    form.addEventListener('keydown', (event) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        onCancel()
      }
    })

    form.onsubmit = async (event) => {
      event.preventDefault()
      save.disabled = true
      hint.className = 'ws-hint'
      hint.setAttribute('role', 'status')
      hint.textContent = '正在保存标识…'
      try {
        await request(
          endpoint(w),
          {
            version: w.version,
            workspace: Object.fromEntries(new FormData(form)),
          },
          'PATCH',
        )
        if (!root.isConnected) return
        selected = mode = initialFileStatus = ''
        project.value = branch.value = path.value = ''
        anomalyOnly = false
        await refresh()
      } catch (e) {
        hint.className = 'ws-hint is-error'
        hint.setAttribute('role', 'alert')
        hint.textContent = e.message
        save.disabled = false
      }
    }
    card.append(form)
    if (shouldFocus && firstInput) firstInput.focus()
  }

  async function refresh() {
    const id = ++epoch
    loading = true
    loadError = ''
    render()
    try {
      const data = await request('workspaces')
      if (id !== epoch || !root.isConnected) return
      rows = Array.isArray(data?.workspaces) ? data.workspaces : []
      loadedOnce = true
      loading = false
      loadError = ''
      if (selected && !rows.some((w) => w.chain === selected)) {
        selected = mode = initialFileStatus = ''
      }
      options(
        project,
        rows.map((w) => w.project),
        '全部项目',
      )
      render()
    } catch (e) {
      if (id !== epoch || !root.isConnected) return
      loading = false
      loadError = e.message || '请求失败'
      render()
    }
  }

  project.onchange = () => {
    branch.value = ''
    render()
  }
  branch.onchange = path.oninput = () => render()
  refresh()
  return refresh
}

function files(card, w, request, initialStatus, onClose, onStatusChange) {
  const box = node('div', undefined, 'ws-files')

  const form = node('form', undefined, 'ws-files-form')
  const input = node('input')
  input.type = 'search'
  input.setAttribute('aria-label', '文件路径')
  input.placeholder = '搜索文件路径或 blob 名称'
  input.maxLength = 4096

  const status = node('select')
  status.setAttribute('aria-label', '文件状态')
  status.add(new Option(`全部状态 (${fmt(w.total)})`, ''))
  for (const [value, label] of Object.entries(states)) {
    const count = statusCount(w, value)
    status.add(new Option(`${label} (${fmt(count)})`, value))
  }
  if (initialStatus) status.value = initialStatus

  const submit = node('button', '搜索', 'ws-btn')
  submit.type = 'submit'
  form.append(input, status, submit)

  const statusRow = node('div', undefined, 'ws-files-bar')
  const note = node('div', '正在读取文件…', 'ws-files-note')
  note.setAttribute('role', 'status')
  const rangeInfo = node('div', '', 'ws-files-range')
  statusRow.append(note, rangeInfo)

  const area = node('div', undefined, 'ws-files-body')
  const pages = node('div', undefined, 'ws-pages')

  box.append(form, statusRow, area, pages)
  card.append(box)

  let epoch = 0
  let query = ''

  function renderLoading() {
    const wrap = node('div', undefined, 'ws-files-skeleton')
    wrap.setAttribute('aria-hidden', 'true')
    for (let i = 0; i < 4; i++) {
      const row = node('div', undefined, 'ws-files-skel-row')
      row.append(
        node('span', undefined, 'ws-skel ws-skel-file'),
        node('span', undefined, 'ws-skel ws-skel-state'),
        node('span', undefined, 'ws-skel ws-skel-num'),
      )
      wrap.append(row)
    }
    area.replaceChildren(wrap)
  }

  async function load(page) {
    const id = ++epoch
    note.textContent = '正在读取文件…'
    rangeInfo.textContent = ''
    renderLoading()
    pages.replaceChildren()
    try {
      const params = new URLSearchParams({
        status: status.value,
        q: query,
        page,
      })
      const data = await request(endpoint(w) + '/files?' + params)
      if (id !== epoch || !box.isConnected) return
      const pageSize = data.page_size || 50
      const last = Math.max(1, Math.ceil(data.total / pageSize))
      if (page > last) return load(last)

      note.textContent = `共 ${fmt(data.total)} 个文件`
      area.replaceChildren()

      if (!data.total) {
        const empty = node('div', undefined, 'ws-files-empty')
        const hasFilter = Boolean(status.value || query)
        empty.append(
          node(
            'span',
            hasFilter ? '当前筛选条件下没有匹配的文件。' : '该工作区暂无文件记录。',
          ),
        )
        if (hasFilter) {
          empty.append(
            button(
              '查看全部文件',
              () => {
                input.value = ''
                status.value = ''
                query = ''
                if (onStatusChange) onStatusChange('')
                load(1)
              },
              'ws-btn ws-btn-sm',
            ),
          )
        }
        area.append(empty)
        return
      }

      const start = (page - 1) * pageSize + 1
      const end = Math.min(data.total, start + data.files.length - 1)
      if (last > 1) {
        rangeInfo.textContent = `显示第 ${fmt(start)}–${fmt(end)} 条`
      }

      const tableWrap = node('div', undefined, 'ws-table')
      tableWrap.tabIndex = 0
      tableWrap.setAttribute('role', 'region')
      tableWrap.setAttribute('aria-label', '工作区文件明细')

      const table = node('table')
      const caption = node('caption', '工作区文件列表', 'ws-sr-only')
      table.append(caption)

      const head = table.createTHead().insertRow()
      const cols = [
        { label: '文件路径', css: '' },
        { label: '状态', css: '' },
        { label: '代码块', css: 'ws-num' },
        { label: '重试', css: 'ws-num' },
      ]
      for (const col of cols) {
        const th = node('th', col.label, col.css)
        th.scope = 'col'
        head.append(th)
      }

      const body = table.createTBody()
      for (const file of data.files) {
        const row = body.insertRow()

        const pathCell = node('th', undefined, 'ws-cell-path')
        pathCell.scope = 'row'
        if (file.path) {
          renderPathText(pathCell, file.path)
        } else {
          pathCell.append(
            node('span', file.blob_name, 'ws-blob-name'),
            node('span', '未解析路径', 'ws-blob-tag'),
          )
        }
        row.append(pathCell)

        const stateCell = row.insertCell()
        stateCell.className = 'ws-cell-state'
        stateCell.dataset.label = '状态'
        const isWarnState = ['error', 'missing'].includes(file.status)
        const stateTag = node(
          'span',
          states[file.status] || file.status,
          `ws-state-badge is-${file.status}${isWarnState ? ' ws-warn' : ''}`,
        )
        stateCell.append(stateTag)
        if (file.path_pending) {
          stateCell.append(
            node('span', '路径待补', 'ws-state-badge is-path-pending ws-warn'),
          )
        }

        const chunksCell = row.insertCell()
        chunksCell.className = 'ws-num'
        chunksCell.dataset.label = '代码块'
        chunksCell.textContent = fmt(file.chunks)

        const retriesCell = row.insertCell()
        retriesCell.className = file.retries ? 'ws-num ws-retry-warn' : 'ws-num'
        retriesCell.dataset.label = '重试'
        retriesCell.textContent = fmt(file.retries)
      }

      tableWrap.append(table)
      area.append(tableWrap)

      if (last > 1) {
        const info = node('span', `第 ${fmt(page)} / ${fmt(last)} 页`, 'ws-page-info')
        const controls = node('div', undefined, 'ws-page-btns')
        const prev = button('上一页', () => load(page - 1), 'ws-btn ws-btn-sm')
        const next = button('下一页', () => load(page + 1), 'ws-btn ws-btn-sm')
        prev.disabled = page === 1
        next.disabled = page === last
        controls.append(prev, next)
        pages.append(info, controls)
      }
    } catch (e) {
      if (id !== epoch || !box.isConnected) return
      note.textContent = '文件读取失败'
      const err = node('div', undefined, 'ws-inline-error')
      err.setAttribute('role', 'alert')
      err.append(
        icon('alert', 'ws-icon ws-icon-danger'),
        node('span', e.message || '请求失败'),
        button('重试', () => load(page), 'ws-btn ws-btn-sm'),
      )
      area.replaceChildren(err)
    }
  }

  function search() {
    query = input.value.trim()
    load(1)
  }

  form.onsubmit = (e) => {
    e.preventDefault()
    search()
  }
  status.onchange = () => {
    if (onStatusChange) onStatusChange(status.value)
    search()
  }
  input.onsearch = search
  box.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && !(e.target === input && input.value)) {
      e.preventDefault()
      e.stopPropagation()
      onClose()
    }
  })
  load(1)
}
