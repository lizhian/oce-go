// Built-in workspace index view. The host supplies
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
  chevron: ['M4.2 6.2 8 10l3.8-3.8'],
  search: ['M7.2 11.4a4.2 4.2 0 1 0 0-8.4 4.2 4.2 0 0 0 0 8.4Zm3.2-1 2.9 2.9'],
  empty: [
    'M2.5 5.2 8 2.5l5.5 2.7v5.6L8 13.5l-5.5-2.7V5.2Z',
    'M2.5 5.2 8 7.9l5.5-2.7M8 7.9v5.6',
  ],
  info: [
    'M8 1.8a6.2 6.2 0 1 0 0 12.4 6.2 6.2 0 0 0 0-12.4Z',
    'M8 7.2v3.6M8 4.9h.01',
  ],
}

const WORKSPACE_INFO_TEXT =
  '每条记录对应一条 checkpoint 链，展示最后一次同步后的成员。旧客户端不发送 Git 信息，可手动关联。切换分支并复用同一链时，不保留旧分支快照。'

let instanceSeq = 0

function hasAnchoredPopover() {
  return (
    typeof HTMLElement !== 'undefined' &&
    Object.hasOwn(HTMLElement.prototype, 'popover') &&
    typeof CSS !== 'undefined' &&
    typeof CSS.supports === 'function' &&
    CSS.supports('position-area: block-end')
  )
}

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

function createSelect({ id, name, labelId, ariaLabel, onChange }) {
  const usePopover = hasAnchoredPopover()
  const listId = id + '-list'
  const valueId = id + '-value'

  const wrap = node('div', undefined, 'ws-select')
  if (name) wrap.dataset.name = name

  const trigger = node('button', undefined, 'ws-select-trigger')
  trigger.type = 'button'
  trigger.id = id
  if (name) trigger.dataset.name = name
  trigger.setAttribute('role', 'combobox')
  trigger.setAttribute('aria-haspopup', 'listbox')
  trigger.setAttribute('aria-expanded', 'false')
  trigger.setAttribute('aria-controls', listId)
  if (!labelId && ariaLabel) {
    trigger.setAttribute('aria-label', ariaLabel)
  }

  const valueText = node('span', '', 'ws-select-value')
  valueText.id = valueId
  const valueBadge = node('span', '', 'ws-select-meta')
  valueBadge.hidden = true
  const arrow = icon('chevron', 'ws-icon ws-select-arrow')
  trigger.append(valueText, valueBadge, arrow)

  const menu = node('div', undefined, 'ws-select-menu')
  menu.id = listId
  menu.setAttribute('role', 'listbox')
  if (labelId) menu.setAttribute('aria-labelledby', labelId)
  else if (ariaLabel) menu.setAttribute('aria-label', ariaLabel)

  if (usePopover) {
    trigger.setAttribute('popovertarget', listId)
    menu.setAttribute('popover', 'auto')
  } else {
    menu.hidden = true
  }

  wrap.append(trigger, menu)

  let items = []
  let optionNodes = []
  let currentValue = ''
  let isOpen = false
  let activeIndex = -1

  function findSelectedIndex() {
    const idx = items.findIndex((item) => item.value === currentValue)
    return idx >= 0 ? idx : 0
  }

  function syncTrigger() {
    const selected = items.find((item) => item.value === currentValue) || items[0]
    valueText.textContent = selected ? selected.label : ''
    if (selected && selected.badge !== undefined && selected.badge !== '') {
      valueBadge.textContent = selected.badge
      valueBadge.hidden = false
    } else {
      valueBadge.textContent = ''
      valueBadge.hidden = true
    }
    trigger.dataset.value = currentValue
    wrap.classList.toggle('has-value', currentValue !== '')
    optionNodes.forEach((opt, idx) => {
      const match = items[idx]?.value === currentValue
      opt.classList.toggle('is-selected', match)
      opt.setAttribute('aria-selected', String(match))
    })
  }

  function setActive(index, scroll = true) {
    if (!optionNodes.length) {
      activeIndex = -1
      trigger.removeAttribute('aria-activedescendant')
      return
    }
    const clamped = Math.max(0, Math.min(optionNodes.length - 1, index))
    activeIndex = clamped
    optionNodes.forEach((opt, idx) => {
      opt.classList.toggle('is-focused', idx === clamped)
    })
    const activeOpt = optionNodes[clamped]
    trigger.setAttribute('aria-activedescendant', activeOpt.id)
    if (scroll && typeof activeOpt.scrollIntoView === 'function') {
      activeOpt.scrollIntoView({ block: 'nearest' })
    }
  }

  function applyFallbackPlacement() {
    wrap.classList.remove('is-flip-up', 'is-align-end')
    if (
      typeof trigger.getBoundingClientRect !== 'function' ||
      typeof window === 'undefined'
    ) {
      return
    }
    const rect = trigger.getBoundingClientRect()
    const spaceBelow = window.innerHeight - rect.bottom
    const spaceAbove = rect.top
    if (spaceBelow < 240 && spaceAbove > spaceBelow) {
      wrap.classList.add('is-flip-up')
    }
    const estWidth = Math.max(rect.width, 220)
    if (rect.left + estWidth > window.innerWidth - 12 && rect.right > estWidth) {
      wrap.classList.add('is-align-end')
    }
  }

  function onOutsidePointerDown(event) {
    if (!wrap.isConnected) {
      close(false)
      return
    }
    if (event.target && typeof wrap.contains === 'function' && wrap.contains(event.target)) {
      return
    }
    close(false)
  }

  function syncOpenState(nextOpen) {
    if (isOpen === nextOpen) return
    isOpen = nextOpen
    wrap.classList.toggle('is-open', isOpen)
    trigger.setAttribute('aria-expanded', String(isOpen))
    if (isOpen) {
      setActive(findSelectedIndex(), true)
    } else {
      activeIndex = -1
      trigger.removeAttribute('aria-activedescendant')
      for (const opt of optionNodes) opt.classList.remove('is-focused')
    }
  }

  function open() {
    if (isOpen || !items.length) return
    if (usePopover) {
      try {
        menu.showPopover({ source: trigger })
      } catch {
        try {
          menu.showPopover()
        } catch {
          return
        }
      }
      syncOpenState(true)
      return
    }
    applyFallbackPlacement()
    menu.hidden = false
    syncOpenState(true)
    if (typeof document.addEventListener === 'function') {
      document.addEventListener('pointerdown', onOutsidePointerDown, true)
    }
  }

  function close(refocus = false) {
    if (!isOpen) return
    if (usePopover) {
      try {
        menu.hidePopover()
      } catch {}
      syncOpenState(false)
      if (refocus) trigger.focus()
      return
    }
    menu.hidden = true
    wrap.classList.remove('is-flip-up', 'is-align-end')
    syncOpenState(false)
    if (typeof document.removeEventListener === 'function') {
      document.removeEventListener('pointerdown', onOutsidePointerDown, true)
    }
    if (refocus) trigger.focus()
  }

  function commit(index) {
    const chosen = items[index]
    if (!chosen) return
    const changed = chosen.value !== currentValue
    currentValue = chosen.value
    syncTrigger()
    if (changed && onChange) onChange(currentValue)
  }

  function setOptions(nextItems) {
    items = nextItems
    menu.replaceChildren()
    optionNodes = []
    items.forEach((item, idx) => {
      const opt = node('div', undefined, 'ws-select-option')
      opt.id = `${id}-opt-${idx}`
      opt.setAttribute('role', 'option')
      opt.dataset.value = item.value
      if (item.muted) opt.classList.add('is-muted')
      if (item.tone) opt.classList.add('is-' + item.tone)

      const labelEl = node('span', item.label, 'ws-select-opt-label')
      opt.append(labelEl)

      if (item.badge !== undefined && item.badge !== '') {
        opt.append(node('span', item.badge, 'ws-select-opt-badge'))
      }
      opt.append(icon('check', 'ws-icon ws-icon-xs ws-select-check'))

      opt.addEventListener('pointerdown', (e) => e.preventDefault())
      opt.addEventListener('pointerenter', () => setActive(idx, false))
      opt.addEventListener('click', () => {
        commit(idx)
        close(true)
      })

      optionNodes.push(opt)
      menu.append(opt)
    })

    if (!items.some((item) => item.value === currentValue)) {
      currentValue = items[0] ? items[0].value : ''
    }
    syncTrigger()
    if (isOpen) setActive(findSelectedIndex(), false)
  }

  if (usePopover) {
    menu.addEventListener('beforetoggle', (event) => {
      syncOpenState(event.newState === 'open')
    })
    menu.addEventListener('toggle', (event) => {
      syncOpenState(event.newState === 'open')
    })
  } else {
    trigger.onclick = () => {
      if (isOpen) close(true)
      else open()
    }
  }

  menu.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && isOpen) {
      event.preventDefault()
      event.stopPropagation()
      close(true)
    }
  })

  trigger.addEventListener('keydown', (event) => {
    const key = event.key
    if (key === 'ArrowDown') {
      event.preventDefault()
      if (!isOpen) open()
      else setActive(activeIndex + 1, true)
      return
    }
    if (key === 'ArrowUp') {
      event.preventDefault()
      if (!isOpen) open()
      else setActive(activeIndex - 1, true)
      return
    }
    if (key === 'Home' && isOpen) {
      event.preventDefault()
      setActive(0, true)
      return
    }
    if (key === 'End' && isOpen) {
      event.preventDefault()
      setActive(optionNodes.length - 1, true)
      return
    }
    if (key === 'Enter' || key === ' ') {
      event.preventDefault()
      if (!isOpen) {
        open()
      } else {
        if (activeIndex >= 0) commit(activeIndex)
        close(true)
      }
      return
    }
    if (key === 'Escape' && isOpen) {
      event.preventDefault()
      event.stopPropagation()
      close(true)
      return
    }
    if (key === 'Tab' && isOpen) {
      close(false)
      return
    }
    if (isOpen && key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const needle = key.toLowerCase()
      const start = activeIndex >= 0 ? activeIndex + 1 : 0
      for (let offset = 0; offset < items.length; offset++) {
        const idx = (start + offset) % items.length
        if (items[idx].label.toLowerCase().startsWith(needle)) {
          setActive(idx, true)
          break
        }
      }
    }
  })

  return {
    el: wrap,
    trigger,
    menu,
    get value() {
      return currentValue
    },
    set value(next) {
      const normalized = next == null ? '' : String(next)
      if (items.some((item) => item.value === normalized)) {
        currentValue = normalized
      } else if (normalized === '') {
        currentValue = ''
      }
      syncTrigger()
    },
    setOptions,
    close: () => close(false),
    destroy() {
      close(false)
    },
  }
}

function createInfoTooltip(tipId, text) {
  const usePopover = hasAnchoredPopover()
  const wrap = node('span', undefined, 'ws-info-wrap')

  const trigger = node('button', undefined, 'ws-info-btn')
  trigger.type = 'button'
  trigger.setAttribute('aria-label', '工作区索引说明')
  trigger.setAttribute('aria-expanded', 'false')
  trigger.append(icon('info', 'ws-icon ws-icon-xs'))

  const tip = node('div', text, 'ws-info-tip')
  tip.id = tipId
  tip.setAttribute('role', 'tooltip')

  wrap.append(trigger, tip)

  let closeTimer = 0
  let supportsHint = false
  let fallbackOutside = null

  function clearTimer() {
    if (closeTimer) {
      clearTimeout(closeTimer)
      closeTimer = 0
    }
  }

  function showTip() {
    clearTimer()
    if (usePopover) {
      try {
        tip.showPopover({ source: trigger })
      } catch {
        try {
          tip.showPopover()
        } catch {}
      }
      return
    }
    wrap.classList.add('is-open')
    trigger.setAttribute('aria-expanded', 'true')
  }

  function hideTip() {
    clearTimer()
    if (usePopover) {
      try {
        tip.hidePopover()
      } catch {}
      return
    }
    wrap.classList.remove('is-open')
    trigger.setAttribute('aria-expanded', 'false')
  }

  function scheduleHide() {
    clearTimer()
    closeTimer = setTimeout(hideTip, 120)
  }

  if (usePopover) {
    const probe = document.createElement('div')
    probe.popover = 'hint'
    supportsHint = probe.popover === 'hint'
    tip.setAttribute('popover', 'hint')
    if (!supportsHint) {
      tip.addEventListener('beforetoggle', (event) => {
        if (event.newState === 'open') {
          tip.setAttribute('popover', 'auto')
        }
      })
    }
    trigger.setAttribute('interestfor', tipId)
    trigger.setAttribute('popovertarget', tipId)
    trigger.setAttribute('popovertargetaction', 'show')
    tip.addEventListener('toggle', (event) => {
      trigger.setAttribute('aria-expanded', String(event.newState === 'open'))
    })
    if (!('interestForElement' in HTMLButtonElement.prototype)) {
      trigger.addEventListener('pointerenter', showTip)
      trigger.addEventListener('pointerleave', scheduleHide)
      trigger.addEventListener('focus', showTip)
      trigger.addEventListener('blur', scheduleHide)
      tip.addEventListener('pointerenter', clearTimer)
      tip.addEventListener('pointerleave', scheduleHide)
    }
  } else {
    trigger.onclick = () => {
      if (wrap.classList.contains('is-open')) hideTip()
      else showTip()
    }
    wrap.addEventListener('keydown', (event) => {
      if (event.key === 'Escape' && wrap.classList.contains('is-open')) {
        event.preventDefault()
        event.stopPropagation()
        hideTip()
        trigger.focus()
      }
    })
    fallbackOutside = (event) => {
      if (!wrap.isConnected || !wrap.classList.contains('is-open')) return
      if (event.target && wrap.contains(event.target)) return
      hideTip()
    }
    document.addEventListener('pointerdown', fallbackOutside, true)
  }

  return {
    el: wrap,
    destroy() {
      clearTimer()
      if (usePopover) {
        try {
          tip.hidePopover()
        } catch {}
      } else if (fallbackOutside) {
        document.removeEventListener('pointerdown', fallbackOutside, true)
      }
    },
  }
}

function buildListSkeleton() {
  const frag = document.createDocumentFragment()
  for (let i = 0; i < 3; i++) {
    const item = node('div', undefined, 'ws-skeleton-card')
    item.setAttribute('aria-hidden', 'true')
    const top = node('div', undefined, 'ws-skeleton-row')
    top.append(
      node('span', undefined, 'ws-skel ws-skel-title'),
      node('span', undefined, 'ws-skel ws-skel-num'),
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

function buildDetailSkeleton() {
  const box = node('div', undefined, 'ws-detail-skeleton')
  box.setAttribute('aria-hidden', 'true')
  const row1 = node('div', undefined, 'ws-skeleton-row')
  row1.append(
    node('span', undefined, 'ws-skel ws-skel-title'),
    node('span', undefined, 'ws-skel ws-skel-chip'),
    node('span', undefined, 'ws-skel ws-skel-actions'),
  )
  const row2 = node('div', undefined, 'ws-skeleton-row')
  row2.append(node('span', undefined, 'ws-skel ws-skel-path'))
  const bar = node('div', undefined, 'ws-skeleton-row')
  bar.append(node('span', undefined, 'ws-skel ws-skel-panel'))
  const tbl = node('div', undefined, 'ws-files-skeleton')
  for (let i = 0; i < 4; i++) {
    const r = node('div', undefined, 'ws-files-skel-row')
    r.append(
      node('span', undefined, 'ws-skel ws-skel-file'),
      node('span', undefined, 'ws-skel ws-skel-state'),
      node('span', undefined, 'ws-skel ws-skel-num'),
    )
    tbl.append(r)
  }
  box.append(row1, row2, bar, tbl)
  return box
}

export function workspaceIndex(host, request) {
  const uid = 'ws-' + ++instanceSeq
  const root = node('div', undefined, 'ws-index')
  host.replaceChildren(root)

  const errorBanner = node('div', undefined, 'ws-error-banner')
  errorBanner.setAttribute('role', 'alert')
  errorBanner.hidden = true

  // Workbench: left summary+filter+list pane and right detail+files pane
  const workbench = node('div', undefined, 'ws-workbench')
  const listPane = node('aside', undefined, 'ws-pane-list')
  listPane.setAttribute('aria-label', '工作区筛选与列表')

  const paneHead = node('div', undefined, 'ws-pane-head')
  const paneHeadRow = node('div', undefined, 'ws-pane-head-row')
  const summaryLead = node('div', undefined, 'ws-summary-lead')
  const note = node('div', '正在读取工作区索引…', 'ws-note')
  note.setAttribute('role', 'status')
  const refreshingTag = node('span', '正在刷新…', 'ws-refreshing')
  refreshingTag.hidden = true
  summaryLead.append(note, refreshingTag)
  const overview = node('div', undefined, 'ws-overview')
  paneHeadRow.append(summaryLead, overview)
  const paneKpis = node('div', undefined, 'ws-pane-kpis')
  paneKpis.hidden = true
  paneHead.append(paneHeadRow, paneKpis)

  const filters = node('div', undefined, 'ws-filters')

  const projectField = node('div', undefined, 'ws-field')
  const projectLabel = node('label', '项目')
  projectLabel.id = `${uid}-project-label`
  projectLabel.htmlFor = `${uid}-project`
  const projectSelect = createSelect({
    id: `${uid}-project`,
    name: 'project',
    labelId: projectLabel.id,
    onChange: () => {
      branchSelect.value = ''
      render()
    },
  })
  projectField.append(projectLabel, projectSelect.el)

  const branchField = node('div', undefined, 'ws-field')
  const branchLabel = node('label', '分支')
  branchLabel.id = `${uid}-branch-label`
  branchLabel.htmlFor = `${uid}-branch`
  const branchSelect = createSelect({
    id: `${uid}-branch`,
    name: 'branch',
    labelId: branchLabel.id,
    onChange: () => render(),
  })
  branchField.append(branchLabel, branchSelect.el)

  const pathField = node('div', undefined, 'ws-field ws-field-search')
  const pathLabel = node('label', 'Worktree 路径')
  pathLabel.htmlFor = `${uid}-worktree`
  const searchRow = node('div', undefined, 'ws-search-row')
  const searchWrap = node('div', undefined, 'ws-input-wrap')
  const pathInput = node('input')
  pathInput.id = `${uid}-worktree`
  pathInput.type = 'search'
  pathInput.name = 'worktree'
  pathInput.placeholder = '输入路径或目录名'
  searchWrap.append(icon('search', 'ws-icon ws-icon-xs ws-input-icon'), pathInput)
  const resetBtn = button('重置', reset, 'ws-btn ws-reset')
  searchRow.append(searchWrap, resetBtn)
  pathField.append(pathLabel, searchRow)

  filters.append(projectField, branchField, pathField)

  const listWrap = node('div', undefined, 'ws-list')
  listWrap.setAttribute('role', 'list')
  listPane.append(paneHead, filters, listWrap)

  const detailPane = node('div', undefined, 'ws-pane-detail')

  workbench.append(listPane, detailPane)

  root.append(errorBanner, workbench)

  let rows = []
  let selected = ''
  let editing = false
  let anomalyOnly = false
  let epoch = 0
  let dataRevision = 0
  let fileEpoch = 0
  let loadedOnce = false
  let loading = false
  let loadError = ''

  let activeDetail = null
  let mountedKey = ''

  function buildCountedOptions(values, allLabel) {
    const counts = new Map()
    for (const v of values) {
      counts.set(v, (counts.get(v) || 0) + 1)
    }
    const items = [
      { value: '', label: allLabel, badge: fmt(values.length) },
    ]
    const sorted = [...counts.keys()].sort((a, b) => a.localeCompare(b))
    for (const label of sorted) {
      items.push({
        value: ':' + label,
        label: label || '未标注',
        badge: fmt(counts.get(label)),
        muted: !label,
      })
    }
    return items
  }

  function unmountDetail() {
    fileEpoch++
    if (activeDetail) {
      activeDetail.destroy()
      activeDetail = null
    }
    mountedKey = ''
  }

  function restoreFocus(hint) {
    if (!hint) return
    if (hint.target === 'anomaly-toggle') {
      const btn = overview.querySelector('.ws-anomaly-toggle')
      if (btn) btn.focus()
      return
    }
    if (hint.target === 'card' && hint.chain) {
      for (const btn of listWrap.querySelectorAll('button[data-chain]')) {
        if (btn.dataset.chain === hint.chain) {
          btn.focus()
          return
        }
      }
      return
    }
    if (hint.target === 'edit-btn') {
      const btn = detailPane.querySelector('button[data-action="edit"]')
      if (btn) btn.focus()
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
    paneKpis.replaceChildren()
    paneKpis.hidden = true
    refreshingTag.hidden = !(loading && loadedOnce)
    renderErrorBanner()

    if (!loadedOnce) {
      note.textContent = loadError ? '工作区索引读取失败' : '正在读取工作区索引…'
      return
    }

    const hasFilters = Boolean(
      projectSelect.value ||
        branchSelect.value ||
        pathInput.value.trim() ||
        anomalyOnly,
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
      if (h.tone === 'healthy') pill.append(icon('check', 'ws-icon ws-icon-xs'))
      else if (h.tone === 'danger' || h.tone === 'warn')
        pill.append(icon('alert', 'ws-icon ws-icon-xs'))
      pill.append(node('span', label))
      overview.append(pill)
      return
    }

    if (matches.length > 0) {
      let sumTotal = 0
      let sumReady = 0
      let sumChunks = 0
      let sumPending = 0
      for (const w of matches) {
        const h = workspaceHealth(w)
        sumTotal += h.total
        sumReady += h.ready
        sumChunks += h.chunks
        sumPending += h.pending
      }
      paneKpis.append(
        node('span', `整体就绪 ${formatPercent(sumReady, sumTotal)}`, 'ws-kpi-inline'),
        node('span', '·', 'ws-sep'),
        node('span', `${fmt(sumReady)}/${fmt(sumTotal)} 文件`, 'ws-kpi-inline'),
        node('span', '·', 'ws-sep'),
        node('span', `${fmt(sumChunks)} 代码块`, 'ws-kpi-inline'),
      )
      if (sumPending > 0) {
        paneKpis.append(
          node('span', '·', 'ws-sep'),
          node('span', `待索引 ${fmt(sumPending)}`, 'ws-kpi-inline is-pending'),
        )
      }
      paneKpis.hidden = false
    }

    const baseAnomalies = baseMatches.filter(
      (w) => workspaceHealth(w).hasAnomaly,
    ).length
    if (baseAnomalies > 0 || anomalyOnly) {
      const chip = button(
        '',
        () => {
          anomalyOnly = !anomalyOnly
          render({ target: 'anomaly-toggle' })
        },
        anomalyOnly ? 'ws-anomaly-toggle is-active' : 'ws-anomaly-toggle',
      )
      chip.setAttribute('aria-pressed', String(anomalyOnly))
      chip.append(
        icon('alert', 'ws-icon ws-icon-xs'),
        node('span', '仅看异常'),
        node('span', fmt(baseAnomalies), 'ws-chip-count'),
      )
      overview.append(chip)
    }
  }

  function buildListCard(w, isSelected) {
    const h = workspaceHealth(w)
    const item = node(
      'div',
      undefined,
      `ws-card is-${h.tone}${isSelected ? ' is-selected' : ''}`,
    )
    item.setAttribute('role', 'listitem')

    const btn = node('button', undefined, 'ws-card-btn')
    btn.type = 'button'
    btn.dataset.chain = w.chain
    btn.setAttribute('aria-current', isSelected ? 'true' : 'false')
    btn.onclick = () => {
      if (selected === w.chain) return
      selected = w.chain
      editing = false
      render({ target: 'card', chain: w.chain })
    }
    btn.addEventListener('keydown', (e) => {
      if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
      const btns = [...listWrap.querySelectorAll('button[data-chain]')]
      const pos = btns.indexOf(btn)
      if (pos < 0) return
      const nextPos = e.key === 'ArrowDown' ? pos + 1 : pos - 1
      if (nextPos >= 0 && nextPos < btns.length) {
        e.preventDefault()
        btns[nextPos].focus()
      }
    })

    const rowTop = node('div', undefined, 'ws-card-top')
    const proj = node(
      'strong',
      w.project || '未关联项目',
      w.project ? 'ws-card-project' : 'ws-card-project is-unset',
    )
    const pct = node('span', formatPercent(h.ready, h.total), 'ws-card-pct is-' + h.tone)
    rowTop.append(proj, pct)

    const rowSub = node('div', undefined, 'ws-card-sub')
    const branchChip = node(
      'span',
      undefined,
      w.branch ? 'ws-branch ws-branch-sm' : 'ws-branch ws-branch-sm is-unset',
    )
    branchChip.append(
      icon('branch', 'ws-icon ws-icon-xs'),
      node('span', w.branch || '未标注分支'),
    )
    rowSub.append(branchChip)
    if (h.stale) {
      rowSub.append(node('span', '待确认', 'ws-mini-tag is-warn ws-warn'))
    }

    const pathLine = node(
      'div',
      w.worktree || '未标注 worktree 路径',
      w.worktree ? 'ws-card-path' : 'ws-card-path is-unset',
    )

    const prog = node('progress', undefined, 'ws-progress ws-progress-xs is-' + h.tone)
    prog.value = h.total ? h.ready : 0
    prog.max = h.total || 1
    prog.setAttribute('aria-label', `就绪进度 ${formatPercent(h.ready, h.total)}`)

    const footLine = node('div', undefined, 'ws-card-foot')
    const countsSpan = node(
      'span',
      `${fmt(h.ready)}/${fmt(h.total)} 文件`,
      'ws-card-counts',
    )
    footLine.append(countsSpan)

    const tags = node('span', undefined, 'ws-card-tags')
    if (h.failed > 0) tags.append(node('span', `失败 ${fmt(h.failed)}`, 'ws-mini-tag is-danger ws-warn'))
    if (h.missing > 0) tags.append(node('span', `缺失 ${fmt(h.missing)}`, 'ws-mini-tag is-danger ws-warn'))
    if (h.pathPending > 0) tags.append(node('span', `路径待补 ${fmt(h.pathPending)}`, 'ws-mini-tag is-warn ws-warn'))
    if (h.pending > 0 && !h.failed && !h.missing) {
      tags.append(node('span', `待索引 ${fmt(h.pending)}`, 'ws-mini-tag is-pending'))
    }
    if (tags.childElementCount) footLine.append(tags)

    btn.append(rowTop, rowSub, pathLine, prog, footLine)
    item.append(btn)
    return item
  }

  function mountDetail(w) {
    unmountDetail()
    detailPane.replaceChildren()

    const h = workspaceHealth(w)
    const detail = node(
      'section',
      undefined,
      `ws-detail is-${h.tone}`,
    )

    // Detail Header: compact 2-row identity + telemetry
    const head = node('div', undefined, 'ws-detail-head')
    const topLine = node('div', undefined, 'ws-detail-top')
    const headMain = node('div', undefined, 'ws-head-main')
    const titleRow = node('div', undefined, 'ws-title-row')
    const heading = node('h2', undefined, 'ws-detail-title')
    heading.append(
      node(
        'strong',
        w.project || '未关联项目',
        w.project ? 'ws-project' : 'ws-project is-unset',
      ),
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
    titleRow.append(heading, branchChip)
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
    if (w.worktree) {
      pathEl.title = w.worktree
      renderPathText(pathEl, w.worktree)
    } else {
      pathEl.textContent = '未标注 worktree 路径'
    }
    pathRow.append(pathEl)
    headMain.append(titleRow, pathRow)

    const actions = node('div', undefined, 'ws-actions')
    const chainText = `${w.chain}:${w.version}`
    const chainCode = node('code', chainText, 'ws-chain')
    chainCode.title = chainText
    const editBtn = button(
      '编辑标识',
      () => {
        editing = !editing
        syncEditSlot(editing)
      },
      editing ? 'ws-btn ws-btn-sm is-pressed' : 'ws-btn ws-btn-sm',
    )
    editBtn.dataset.action = 'edit'
    editBtn.setAttribute('aria-expanded', String(editing))
    actions.append(chainCode, editBtn)
    topLine.append(headMain, actions)
    head.append(topLine)
    detail.append(head)

    if (h.stale) {
      const staleNotice = node('div', undefined, 'ws-stale-bar')
      staleNotice.append(
        icon('alert', 'ws-icon ws-icon-xs'),
        node(
          'span',
          `当前已同步至 v${w.version}，工作区标注仍停留在 v${w.bound_version}，建议核对项目、分支与目录。`,
        ),
      )
      detail.append(staleNotice)
    }

    // Row 2: readiness progress + status pills + last sync time
    const telemetry = node('div', undefined, 'ws-telemetry')
    const telemetryMain = node('div', undefined, 'ws-telemetry-main')
    const pctText = formatPercent(h.ready, h.total)
    const pctGroup = node('div', undefined, 'ws-pct-group')
    pctGroup.append(
      node('span', pctText, 'ws-pct is-' + h.tone),
      node('span', '已就绪', 'ws-pct-label'),
    )
    const prog = node('progress', undefined, 'ws-progress ws-progress-inline is-' + h.tone)
    prog.value = h.total ? h.ready : 0
    prog.max = h.total || 1
    prog.setAttribute('aria-label', `就绪进度 ${pctText}`)
    const ratioGroup = node('div', undefined, 'ws-ratio-group')
    ratioGroup.append(
      node('span', `${fmt(h.ready)} / ${fmt(h.total)} 文件`, 'ws-ratio'),
      node('span', '·', 'ws-sep'),
      node('span', `${fmt(h.chunks)} 代码块`, 'ws-chunks'),
    )

    const signals = node('div', undefined, 'ws-signals')
    const signalItems = [
      { key: 'error', label: '失败', count: h.failed, tone: 'danger' },
      { key: 'missing', label: '缺失', count: h.missing, tone: 'danger' },
      { key: 'path_pending', label: '路径待补', count: h.pathPending, tone: 'warn' },
      { key: 'pending', label: '待索引', count: h.pending, tone: 'pending' },
      { key: 'skipped', label: '已跳过', count: h.skipped, tone: 'neutral' },
    ].filter((item) => item.count > 0)

    const pillButtons = []
    if (signalItems.length) {
      for (const item of signalItems) {
        const pill = button(
          '',
          () => {
            const next = fileView.statusValue() === item.key ? '' : item.key
            fileView.setStatus(next)
          },
          `ws-pill is-${item.tone}${item.tone === 'danger' || item.tone === 'warn' ? ' ws-warn' : ''}`,
        )
        pill.setAttribute('aria-pressed', 'false')
        pill.dataset.pillStatus = item.key
        pill.append(
          node('span', undefined, 'ws-dot'),
          node('span', item.label),
          node('b', fmt(item.count)),
        )
        pillButtons.push(pill)
        signals.append(pill)
      }
    } else if (h.total > 0) {
      const ok = node('span', undefined, 'ws-pill-static is-healthy')
      ok.append(icon('check', 'ws-icon ws-icon-xs'), node('span', '全部就绪'))
      signals.append(ok)
    } else {
      signals.append(node('span', '暂无文件', 'ws-pill-static is-neutral'))
    }

    telemetryMain.append(pctGroup, prog, ratioGroup, signals)

    const time = formatTime(w.updated)
    const syncInfo = node('span', undefined, 'ws-sync')
    syncInfo.append(node('span', '最后同步 ' + time.full))
    if (time.rel) syncInfo.append(node('span', time.rel, 'ws-rel'))

    telemetry.append(telemetryMain, syncInfo)
    detail.append(telemetry)

    // Inline edit slot
    const editSlot = node('div', undefined, 'ws-edit-slot')
    detail.append(editSlot)

    function syncEditSlot(shouldFocus) {
      editBtn.classList.toggle('is-pressed', editing)
      editBtn.setAttribute('aria-expanded', String(editing))
      editSlot.replaceChildren()
      if (!editing) return
      buildEditForm(editSlot, w, shouldFocus, () => {
        editing = false
        syncEditSlot(false)
        editBtn.focus()
      })
    }

    // Inline file explorer directly visible in right pane
    const fileView = mountFiles(
      detail,
      w,
      request,
      uid,
      () => ++fileEpoch,
      () => fileEpoch,
      (activeStatus) => {
        for (const p of pillButtons) {
          const on = p.dataset.pillStatus === activeStatus
          p.classList.toggle('is-selected', on)
          p.setAttribute('aria-pressed', String(on))
        }
      },
    )

    detailPane.append(detail)
    if (editing) syncEditSlot(false)

    activeDetail = {
      destroy() {
        fileView.destroy()
      },
    }
    mountedKey = `${dataRevision}:${w.chain}`
  }

  function buildEditForm(slot, w, shouldFocus, onCancel) {
    const form = node('form', undefined, 'ws-edit')
    const head = node('div', undefined, 'ws-edit-head')
    head.append(node('h3', '编辑工作区标识', 'ws-edit-title'))
    if (w.bound_version && w.bound_version !== w.version) {
      head.append(
        node('span', `保存后确认至 v${w.version}`, 'ws-edit-badge'),
      )
    }

    const grid = node('div', undefined, 'ws-edit-grid')
    const fields = [
      { name: 'project', label: '项目', max: 256, placeholder: '例如：oce-go', wide: false },
      { name: 'branch', label: '分支', max: 512, placeholder: '例如：main 或 feat/api', wide: false },
      { name: 'worktree', label: 'Worktree 路径', max: 4096, placeholder: '例如：/Users/dev/code/oce-go', wide: true },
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
        event.stopPropagation()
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
        editing = false
        selected = w.chain
        projectSelect.value = ''
        branchSelect.value = ''
        pathInput.value = ''
        anomalyOnly = false
        await refresh()
      } catch (e) {
        hint.className = 'ws-hint is-error'
        hint.setAttribute('role', 'alert')
        hint.textContent = e.message
        save.disabled = false
      }
    }

    slot.append(form)
    if (shouldFocus && firstInput) firstInput.focus()
  }

  function render(focusHint) {
    if (!loadedOnce) {
      unmountDetail()
      workbench.classList.remove('is-empty-mode')
      renderSummary([], [])
      listWrap.replaceChildren()
      detailPane.replaceChildren()
      if (loadError) {
        workbench.classList.add('is-empty-mode')
        const errBox = node('div', undefined, 'ws-empty ws-empty-error')
        errBox.setAttribute('role', 'alert')
        errBox.append(
          icon('alert', 'ws-icon ws-icon-lg ws-icon-danger'),
          node('strong', '无法读取工作区索引', 'ws-empty-title'),
          node('p', loadError, 'ws-empty-desc'),
          button('重试', () => refresh(), 'ws-btn ws-primary'),
        )
        detailPane.append(errBox)
      } else {
        listWrap.append(buildListSkeleton())
        detailPane.append(buildDetailSkeleton())
      }
      return
    }

    const subset = rows.filter(
      (w) => !projectSelect.value || ':' + w.project === projectSelect.value,
    )
    branchSelect.setOptions(
      buildCountedOptions(
        subset.map((w) => w.branch),
        '全部分支',
      ),
    )

    const term = pathInput.value.trim().toLowerCase()
    const baseMatches = subset.filter(
      (w) =>
        (!branchSelect.value || ':' + w.branch === branchSelect.value) &&
        w.worktree.toLowerCase().includes(term),
    )
    const matches = anomalyOnly
      ? baseMatches.filter((w) => workspaceHealth(w).hasAnomaly)
      : baseMatches

    renderSummary(baseMatches, matches)

    // True empty repository state (no workspaces at all)
    if (!rows.length) {
      unmountDetail()
      workbench.classList.add('is-empty-mode')
      listWrap.replaceChildren()
      const empty = node('div', undefined, 'ws-empty')
      empty.append(
        icon('empty', 'ws-icon ws-icon-lg'),
        node('strong', '暂无工作区索引', 'ws-empty-title'),
        node(
          'p',
          '客户端完成首次 checkpoint 同步后，工作区及其文件索引会在此显示。',
          'ws-empty-desc',
        ),
      )
      detailPane.replaceChildren(empty)
      return
    }

    workbench.classList.remove('is-empty-mode')

    // Default-select the first matching workspace when current selection is empty or filtered out
    if (!matches.length) {
      selected = ''
      editing = false
    } else if (!matches.some((w) => w.chain === selected)) {
      selected = matches[0].chain
      editing = false
    }

    listWrap.replaceChildren()
    if (!matches.length) {
      const listEmpty = node('div', undefined, 'ws-list-empty')
      listEmpty.append(node('p', '无匹配工作区'))
      listWrap.append(listEmpty)
    } else {
      for (const w of matches) {
        listWrap.append(buildListCard(w, w.chain === selected))
      }
    }

    // Render right-pane detail (or empty match view)
    if (!matches.length) {
      unmountDetail()
      const empty = node('div', undefined, 'ws-empty')
      empty.append(
        icon('empty', 'ws-icon ws-icon-lg'),
        node('strong', '没有匹配的工作区', 'ws-empty-title'),
        node(
          'p',
          anomalyOnly
            ? '当前筛选范围内没有异常工作区，可关闭“仅看异常”或调整筛选条件。'
            : '没有匹配当前筛选条件的工作区，请调整项目、分支或路径关键字。',
          'ws-empty-desc',
        ),
        button('清除筛选条件', reset, 'ws-btn'),
      )
      detailPane.replaceChildren(empty)
      restoreFocus(focusHint)
      return
    }

    const activeWorkspace = matches.find((w) => w.chain === selected) || matches[0]
    const nextKey = `${dataRevision}:${activeWorkspace.chain}`
    if (mountedKey !== nextKey) {
      mountDetail(activeWorkspace)
    }
    restoreFocus(focusHint)
  }

  function reset() {
    projectSelect.value = ''
    branchSelect.value = ''
    pathInput.value = ''
    anomalyOnly = false
    editing = false
    selected = ''
    render()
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
      dataRevision++
      projectSelect.setOptions(
        buildCountedOptions(
          rows.map((w) => w.project),
          '全部项目',
        ),
      )
      render()
    } catch (e) {
      if (id !== epoch || !root.isConnected) return
      loading = false
      loadError = e.message || '请求失败'
      render()
    }
  }

  pathInput.oninput = () => render()
  refresh()
  return refresh
}

function mountFiles(
  container,
  w,
  request,
  uid,
  nextEpoch,
  currentEpoch,
  onStatusSync,
) {
  const box = node('div', undefined, 'ws-files')

  const sectionHead = node('div', undefined, 'ws-files-head')
  sectionHead.append(node('h3', '文件明细', 'ws-files-title'))
  const noteWrap = node('div', undefined, 'ws-files-stats')
  const note = node('span', '正在读取文件…', 'ws-files-note')
  note.setAttribute('role', 'status')
  const rangeInfo = node('span', '', 'ws-files-range')
  noteWrap.append(note, rangeInfo)
  sectionHead.append(noteWrap)

  const form = node('form', undefined, 'ws-files-form')
  const searchWrap = node('div', undefined, 'ws-input-wrap ws-files-search')
  const input = node('input')
  input.type = 'search'
  input.setAttribute('aria-label', '文件路径')
  input.placeholder = '搜索文件路径或 blob 名称'
  input.maxLength = 4096
  searchWrap.append(icon('search', 'ws-icon ws-icon-xs ws-input-icon'), input)

  const statusSelect = createSelect({
    id: `${uid}-file-status`,
    name: 'file_status',
    ariaLabel: '文件状态',
    onChange: (val) => {
      if (onStatusSync) onStatusSync(val)
      search()
    },
  })
  const statusItems = [
    { value: '', label: '全部状态', badge: fmt(w.total) },
  ]
  for (const [value, label] of Object.entries(states)) {
    const count = statusCount(w, value)
    const tone =
      value === 'error' || value === 'missing'
        ? 'danger'
        : value === 'path_pending'
          ? 'warn'
          : value === 'pending'
            ? 'pending'
            : ''
    statusItems.push({
      value,
      label,
      badge: fmt(count),
      muted: count === 0,
      tone: count > 0 ? tone : '',
    })
  }
  statusSelect.setOptions(statusItems)

  const submit = node('button', '搜索', 'ws-btn ws-btn-files-search')
  submit.type = 'submit'
  form.append(searchWrap, statusSelect.el, submit)

  const toolbar = node('div', undefined, 'ws-files-bar')
  toolbar.append(sectionHead, form)

  const area = node('div', undefined, 'ws-files-body')
  const pages = node('div', undefined, 'ws-pages')
  const pageInfo = node('span', '第 1 / 1 页', 'ws-page-info')
  const pageControls = node('div', undefined, 'ws-page-btns')
  const infoTip = createInfoTooltip(`${uid}-ws-tip`, WORKSPACE_INFO_TEXT)
  let currentPage = 1
  let totalPages = 1
  const prevBtn = button(
    '上一页',
    () => {
      if (currentPage > 1) load(currentPage - 1)
    },
    'ws-btn ws-btn-sm',
  )
  const nextBtn = button(
    '下一页',
    () => {
      if (currentPage < totalPages) load(currentPage + 1)
    },
    'ws-btn ws-btn-sm',
  )
  prevBtn.disabled = true
  nextBtn.disabled = true
  pageControls.append(infoTip.el, prevBtn, nextBtn)
  pages.append(pageInfo, pageControls)

  box.append(toolbar, area, pages)
  container.append(box)

  let query = ''

  function updatePager(page, last) {
    currentPage = page
    totalPages = last
    pageInfo.textContent = `第 ${fmt(page)} / ${fmt(last)} 页`
    prevBtn.disabled = page <= 1
    nextBtn.disabled = page >= last
  }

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
    const id = nextEpoch()
    note.textContent = '正在读取文件…'
    rangeInfo.textContent = ''
    prevBtn.disabled = true
    nextBtn.disabled = true
    renderLoading()
    try {
      const params = new URLSearchParams({
        status: statusSelect.value,
        q: query,
        page,
      })
      const data = await request(endpoint(w) + '/files?' + params)
      if (id !== currentEpoch() || !box.isConnected) return
      const pageSize = data.page_size || 50
      const last = Math.max(1, Math.ceil(data.total / pageSize))
      if (page > last) return load(last)

      note.textContent = `共 ${fmt(data.total)} 个文件`
      area.replaceChildren()
      updatePager(page, last)

      if (!data.total) {
        const empty = node('div', undefined, 'ws-files-empty')
        const hasFilter = Boolean(statusSelect.value || query)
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
                query = ''
                statusSelect.value = ''
                if (onStatusSync) onStatusSync('')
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
        rangeInfo.textContent = `· 第 ${fmt(start)}–${fmt(end)} 条`
      }

      const tableWrap = node('div', undefined, 'ws-table')
      tableWrap.tabIndex = 0
      tableWrap.setAttribute('role', 'region')
      tableWrap.setAttribute('aria-label', '工作区文件明细')

      const table = node('table')
      table.append(node('caption', '工作区文件列表', 'ws-sr-only'))

      const head = table.createTHead().insertRow()
      for (const col of [
        { label: '文件路径', css: '' },
        { label: '状态', css: '' },
        { label: '代码块', css: 'ws-num' },
        { label: '重试', css: 'ws-num' },
      ]) {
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
        stateCell.append(
          node(
            'span',
            states[file.status] || file.status,
            `ws-state-badge is-${file.status}${isWarnState ? ' ws-warn' : ''}`,
          ),
        )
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
    } catch (e) {
      if (id !== currentEpoch() || !box.isConnected) return
      note.textContent = '文件读取失败'
      updatePager(1, 1)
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
  input.onsearch = search
  load(1)

  return {
    statusValue: () => statusSelect.value,
    setStatus(next) {
      statusSelect.value = next
      if (onStatusSync) onStatusSync(statusSelect.value)
      search()
    },
    destroy() {
      statusSelect.destroy()
      infoTip.destroy()
    },
  }
}
