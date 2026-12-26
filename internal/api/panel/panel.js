import { workspaceIndex } from './workspaces.js'
import { retrievalDebug } from './debug.js'
import { settingsView } from './settings.js'

const $ = (id) => document.getElementById(id)
const content = $('content')
const dialog = document.querySelector('dialog')

const SVG_NS = 'http://www.w3.org/2000/svg'
const ICON_PATHS = {
  search: ['M7.2 11.4a4.2 4.2 0 1 0 0-8.4 4.2 4.2 0 0 0 0 8.4Zm3.2-1 2.9 2.9'],
  close: ['M4.5 4.5l7 7M11.5 4.5l-7 7'],
  arrow: ['M3.5 8h9M8.8 4.5 12.5 8l-3.7 3.5'],
  plus: ['M8 3.2v9.6M3.2 8h9.6'],
  reload: ['M13 8a5 5 0 1 1-1.46-3.54L13 6', 'M13 3v3h-3'],
  chevron: ['M4.2 6.2 8 10l3.8-3.8'],
}

let key = '',
  page = '概览',
  report = 'API 调用',
  generation = 0,
  refreshWorkspaces,
  refreshDebug,
  refreshSettings

$('address').textContent = location.origin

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

function button(name, action, cls = 'p-btn', iconName) {
  const b = el('button', null, cls)
  b.type = 'button'
  if (iconName) b.append(icon(iconName))
  b.append(document.createTextNode(name))
  b.onclick = async () => {
    b.disabled = true
    try {
      await action()
    } catch (e) {
      statusMessage(e.message, true)
    } finally {
      b.disabled = false
    }
  }
  return b
}

function badge(text, tone = 'muted', withDot = false) {
  const node = el('span', null, 'p-badge is-' + tone)
  if (withDot) node.append(el('span', null, 'p-dot'))
  node.append(document.createTextNode(text))
  return node
}

function statusMessage(msg, error = false) {
  $('status').textContent = msg
  $('status').className = error ? 'p-status error' : 'p-status'
}

const fmt = (n) => (n == null ? '—' : Number(n).toLocaleString('zh-CN'))
const bytes = (n) =>
  n == null
    ? '—'
    : n >= 1073741824
      ? (n / 1073741824).toFixed(2) + ' GiB'
      : (n / 1048576).toFixed(2) + ' MiB'
const pct = (n) => (n == null ? '—' : (n * 100).toFixed(1) + '%')
const time = (r) => new Date(r.ts).toLocaleString('zh-CN', { hour12: false })

function windowLabel() {
  const select = $('window')
  return select.options[select.selectedIndex]?.textContent || '近 24 小时'
}

const STORAGE_KEY = 'oce_panel_admin_auth'
const REMEMBER_MS = 30 * 24 * 60 * 60 * 1000

function saveRememberedKey(secret) {
  try {
    localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({ key: secret, expiresAt: Date.now() + REMEMBER_MS }),
    )
  } catch {}
}

function clearRememberedKey() {
  try {
    localStorage.removeItem(STORAGE_KEY)
  } catch {}
}

function loadRememberedKey() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return ''
    const data = JSON.parse(raw)
    if (
      !data ||
      typeof data.key !== 'string' ||
      !data.key ||
      !Number.isFinite(data.expiresAt) ||
      Date.now() >= data.expiresAt
    ) {
      clearRememberedKey()
      return ''
    }
    return data.key
  } catch {
    clearRememberedKey()
    return ''
  }
}

async function request(path, body, method = body ? 'POST' : 'GET') {
  const response = await fetch('/admin/' + path, {
    method,
    redirect: 'error',
    cache: 'no-store',
    headers: {
      Authorization: 'Bearer ' + key,
      'Content-Type': 'application/json',
    },
    body: body ? JSON.stringify(body) : undefined,
  })
  if (response.status === 204) return
  const data = await response.json()
  if (!response.ok) {
    const err = Error(
      response.status === 401
        ? '管理密钥无效，请重新连接'
        : typeof data.detail === 'string'
          ? data.detail
          : '请求失败，HTTP ' + response.status,
    )
    err.status = response.status
    throw err
  }
  return data
}

function enterConsole() {
  $('login').hidden = true
  $('key').value = ''
  $('header-origin').textContent = location.host
  $('console').hidden =
    $('nav').hidden =
    $('header-origin').hidden =
    $('logout').hidden =
      false
}

function logout() {
  refreshWorkspaces = null
  refreshDebug = null
  refreshSettings = null
  generation++
  key = ''
  clearRememberedKey()
  if (dialog.open) dialog.close()
  $('fields').replaceChildren()
  content.replaceChildren()
  $('login').hidden = false
  $('console').hidden =
    $('nav').hidden =
    $('header-origin').hidden =
    $('logout').hidden =
      true
  statusMessage('')
  $('key').focus()
}

$('logout').onclick = logout

$('login').onsubmit = async (event) => {
  event.preventDefault()
  const submit = event.target.querySelector('button[type="submit"]')
  submit.disabled = true
  key = $('key').value.trim()
  try {
    await request('queue')
    if ($('remember').checked) saveRememberedKey(key)
    else clearRememberedKey()
    enterConsole()
    await show('概览')
  } catch (e) {
    key = ''
    statusMessage(e.message, true)
  } finally {
    submit.disabled = false
  }
}

async function restoreSession() {
  const saved = loadRememberedKey()
  if (!saved) return
  const submit = $('login').querySelector('button[type="submit"]')
  submit.disabled = true
  key = saved
  statusMessage('正在自动连接…')
  try {
    await request('queue')
    enterConsole()
    await show('概览')
  } catch (e) {
    key = ''
    if (e.status === 401) {
      clearRememberedKey()
      statusMessage('已保存的管理密钥已失效，请重新连接', true)
    } else {
      statusMessage(e.message, true)
    }
    $('key').focus()
  } finally {
    submit.disabled = false
  }
}

// Light-dismiss fallback for browsers lacking <dialog closedby="any">
if (!('closedBy' in HTMLDialogElement.prototype)) {
  const outside = (e) => {
    const r = dialog.getBoundingClientRect()
    return (
      e.clientX < r.left ||
      e.clientX > r.right ||
      e.clientY < r.top ||
      e.clientY > r.bottom
    )
  }
  let pressedOutside = false
  dialog.addEventListener('pointerdown', (e) => {
    pressedOutside = outside(e)
  })
  dialog.addEventListener('pointerup', (e) => {
    if (pressedOutside && outside(e)) dialog.close()
  })
}

$('cancel').onclick = $('dialog-close').onclick = () => dialog.close()
dialog.onclose = () => {
  $('fields').replaceChildren()
  $('editor').onsubmit = null
}

function kpiStrip(title, items, extraNode, parent = content) {
  const strip = el('section', null, 'p-kpi-strip')
  if (title || extraNode) {
    const head = el('div', null, 'p-strip-head')
    head.append(el('span', title, 'p-strip-title'))
    if (extraNode) head.append(extraNode)
    strip.append(head)
  }
  const row = el('div', null, 'p-kpi-row')
  for (const item of items) {
    const cell = el('div', null, 'p-kpi-cell')
    cell.append(el('span', item.label, 'p-kpi-label'))
    cell.append(
      el(
        'strong',
        item.value ?? '—',
        'p-kpi-value' + (item.tone ? ' is-' + item.tone : ''),
      ),
    )
    if (item.sub) {
      cell.append(
        el(
          'span',
          item.sub,
          'p-kpi-sub' + (item.subTone ? ' is-' + item.subTone : ''),
        ),
      )
    }
    row.append(cell)
  }
  strip.append(row)
  parent.append(strip)
  return strip
}

function panel(parent, title, meta) {
  const box = el('article', null, 'p-panel')
  const head = el('div', null, 'p-panel-head')
  head.append(el('h2', title))
  if (meta != null && meta !== '') {
    head.append(el('span', meta, 'p-panel-meta'))
  }
  box.append(head)
  parent.append(box)
  return box
}

function tablePanel(parent, title, rows, columns) {
  const meta = rows?.length ? `${fmt(rows.length)} 条` : null
  const box = panel(parent, title, meta)
  if (!rows?.length) {
    box.append(el('p', '当前暂无记录', 'p-empty'))
    return box
  }
  const wrap = el('div', null, 'p-table-wrap')
  wrap.tabIndex = 0
  wrap.setAttribute('role', 'region')
  wrap.setAttribute('aria-label', title)
  const t = el('table', null, 'p-table')
  const head = t.createTHead().insertRow()
  for (const col of columns) {
    const th = el('th', col.label, col.cls)
    th.scope = 'col'
    head.append(th)
  }
  const body = t.createTBody()
  for (const item of rows) {
    const tr = body.insertRow()
    for (const col of columns) {
      const cell = tr.insertCell()
      if (col.cls) cell.className = col.cls
      const value = col.render ? col.render(item) : item[col.key]
      if (value instanceof Node) cell.append(value)
      else cell.textContent = value ?? '—'
    }
  }
  wrap.append(t)
  box.append(wrap)
  return box
}

const blobStates = {
  ready: ['已就绪', 'ok'],
  pending: ['待索引', 'pending'],
  error: ['失败', 'danger'],
  missing: ['缺失', 'danger'],
  skipped: ['已跳过', 'muted'],
  deleting: ['清理中', 'warn'],
}

const kinds = {
  embed: '嵌入',
  rerank: '重排',
  llm_rerank: 'LLM 重排',
  query_rewrite: '查询改写',
  intent: '意图识别',
}

function kindBadge(kind) {
  const label = kinds[kind] || kind || '—'
  const tone =
    kind === 'embed'
      ? 'ok'
      : kind === 'rerank' || kind === 'llm_rerank'
        ? 'pending'
        : 'muted'
  return badge(label, tone)
}

function methodBadge(method) {
  return badge(method || '—', 'code')
}

function overview(s, q, i) {
  let resourceMeta = null
  if (s.resource) {
    resourceMeta = el('div', null, 'p-strip-extra')
    resourceMeta.append(
      badge(`CPU ${Number(s.resource.cpu_percent || 0).toFixed(1)}%`, 'muted'),
      badge(`内存 ${bytes(s.resource.mem_rss_bytes)}`, 'muted'),
      badge(`可用磁盘 ${bytes(s.resource.disk_free_bytes)}`, 'muted'),
    )
  }
  kpiStrip(
    '索引与队列',
    [
      { label: '文件', value: fmt(i.blob_total) },
      { label: '代码块', value: fmt(i.chunk_total) },
      { label: '符号', value: fmt(i.symbol_total) },
      { label: '工作区链', value: fmt(i.chain_total) },
      {
        label: '待索引',
        value: fmt(q.db_pending),
        tone: q.db_pending > 0 ? 'pending' : '',
        sub: q.enabled ? '后台任务运行中' : '后台任务已停用',
      },
    ],
    resourceMeta,
  )
  kpiStrip('请求与检索 · ' + windowLabel(), [
    {
      label: 'API 请求',
      value: fmt(s.api_calls?.count ?? 0),
      sub:
        s.api_calls?.error_count > 0
          ? `错误 ${fmt(s.api_calls.error_count)}`
          : null,
      subTone: s.api_calls?.error_count > 0 ? 'danger' : '',
    },
    { label: '检索次数', value: fmt(s.retrieval?.count ?? 0) },
    { label: '空结果率', value: pct(s.retrieval?.empty_rate) },
    {
      label: 'P95 延迟',
      value: `${fmt(s.api_calls?.p95_latency_ms ?? 0)} ms`,
    },
    { label: 'Token 用量', value: fmt(s.tokens_total ?? 0) },
  ])
  const split = el('div', null, 'p-grid-2')
  content.append(split)
  tablePanel(split, '文件状态', i.blob_by_status, [
    {
      label: '状态',
      render: (x) => {
        const [label, tone] = blobStates[x.key] || [x.key || '—', 'muted']
        return badge(label, tone, true)
      },
    },
    { label: '文件数', cls: 'is-num', render: (x) => fmt(x.count) },
  ])
  tablePanel(split, '模型调用', s.tokens, [
    { label: '类型', render: (x) => kindBadge(x.kind) },
    { label: '请求', cls: 'is-num', render: (x) => fmt(x.calls) },
    { label: '输入', cls: 'is-num', render: (x) => fmt(x.prompt_tokens) },
    { label: '输出', cls: 'is-num', render: (x) => fmt(x.completion_tokens) },
    { label: '总用量', cls: 'is-num', render: (x) => fmt(x.total_tokens) },
  ])
}

const reports = {
  'API 调用': [
    'api-calls',
    (d, host) => {
      tablePanel(host, '各接口调用', d.endpoints, [
        { label: '方法', render: (x) => methodBadge(x.method) },
        { label: '接口', key: 'endpoint', cls: 'is-mono is-wrap' },
        { label: '请求', cls: 'is-num', render: (x) => fmt(x.count) },
        {
          label: '错误',
          cls: 'is-num',
          render: (x) =>
            x.error_count > 0
              ? el('span', fmt(x.error_count), 'p-text-danger')
              : '0',
        },
        { label: '错误率', cls: 'is-num', render: (x) => pct(x.error_rate) },
        {
          label: 'P95 (ms)',
          cls: 'is-num',
          render: (x) => fmt(x.p95_latency_ms),
        },
      ])
      tablePanel(host, '按小时统计', d.buckets, [
        { label: '时间', cls: 'is-nowrap', render: time },
        { label: '请求', cls: 'is-num', render: (x) => fmt(x.count) },
        {
          label: '错误',
          cls: 'is-num',
          render: (x) =>
            x.error_count > 0
              ? el('span', fmt(x.error_count), 'p-text-danger')
              : '0',
        },
        { label: '平均 (ms)', cls: 'is-num', key: 'avg_latency_ms' },
        {
          label: 'P95 (ms)',
          cls: 'is-num',
          render: (x) => fmt(x.p95_latency_ms),
        },
      ])
    },
  ],
  检索: [
    'retrieval',
    (d, host) => {
      tablePanel(host, '检索概况', d.buckets, [
        { label: '时间', cls: 'is-nowrap', render: time },
        { label: '检索', cls: 'is-num', render: (x) => fmt(x.count) },
        { label: '空结果', cls: 'is-num', render: (x) => fmt(x.empty_count) },
        { label: '平均命中', cls: 'is-num', key: 'avg_hit_count' },
        {
          label: 'P95 (ms)',
          cls: 'is-num',
          render: (x) => fmt(x.p95_total_ms),
        },
      ])
      const split = el('div', null, 'p-grid-2')
      host.append(split)
      tablePanel(split, '阶段耗时', d.stages, [
        { label: '阶段', key: 'stage', cls: 'is-mono' },
        { label: '次数', cls: 'is-num', render: (x) => fmt(x.count) },
        { label: '平均 (ms)', cls: 'is-num', key: 'avg_ms' },
        { label: 'P95 (ms)', cls: 'is-num', render: (x) => fmt(x.p95_ms) },
      ])
      tablePanel(split, '意图分布', d.intents, [
        {
          label: '意图',
          render: (x) => x.intent || el('span', '未识别', 'p-text-muted'),
        },
        { label: '次数', cls: 'is-num', render: (x) => fmt(x.count) },
        {
          label: '路径加权',
          cls: 'is-num',
          render: (x) => fmt(x.path_boosted_count),
        },
        { label: '空结果', cls: 'is-num', render: (x) => fmt(x.empty_count) },
      ])
    },
  ],
  Token: [
    'tokens',
    (d, host) => {
      tablePanel(host, '模型用量', d.models, [
        { label: '模型', key: 'model', cls: 'is-mono is-wrap' },
        { label: '类型', render: (x) => kindBadge(x.kind) },
        { label: '次数', cls: 'is-num', render: (x) => fmt(x.calls) },
        { label: '输入', cls: 'is-num', render: (x) => fmt(x.prompt_tokens) },
        {
          label: '输出',
          cls: 'is-num',
          render: (x) => fmt(x.completion_tokens),
        },
        { label: '合计', cls: 'is-num', render: (x) => fmt(x.total_tokens) },
      ])
    },
  ],
  索引: [
    'index-inventory',
    (d, host) => {
      kpiStrip(
        '索引盘点',
        [
          { label: '文件', value: fmt(d.blob_total) },
          { label: '代码块', value: fmt(d.chunk_total) },
          { label: '符号', value: fmt(d.symbol_total) },
          { label: '工作区链', value: fmt(d.chain_total) },
          {
            label: '30 天未同步',
            value: fmt(d.chain_stale_30d),
            tone: d.chain_stale_30d > 0 ? 'warn' : '',
          },
        ],
        null,
        host,
      )
      const tri = el('div', null, 'p-grid-3')
      host.append(tri)
      for (const [label, k] of Object.entries({
        语言: 'blob_by_language',
        块类型: 'chunk_by_type',
        符号类型: 'symbol_by_kind',
      })) {
        tablePanel(tri, label, d[k], [
          { label: '分组', key: 'key', cls: 'is-mono' },
          { label: '数量', cls: 'is-num', render: (x) => fmt(x.count) },
        ])
      }
    },
  ],
  资源: [
    'resources',
    (d, host) => {
      tablePanel(host, '资源采样', d.buckets, [
        { label: '时间', cls: 'is-nowrap', render: time },
        {
          label: 'CPU 均值 (%)',
          cls: 'is-num',
          render: (x) =>
            x.avg_cpu_percent == null
              ? '—'
              : Number(x.avg_cpu_percent).toFixed(2),
        },
        {
          label: '峰值内存',
          cls: 'is-num',
          render: (x) => bytes(x.max_mem_rss_bytes),
        },
        {
          label: '可用空间',
          cls: 'is-num',
          render: (x) => bytes(x.disk_free_bytes),
        },
      ])
    },
  ],
  存储: [
    'storage',
    (d, host) => {
      kpiStrip(
        '存储占用',
        [
          { label: '数据目录', value: bytes(d.data_dir_total_bytes) },
          { label: 'SQLite 表', value: bytes(d.total_table_bytes) },
          { label: '其中向量表', value: bytes(d.vector?.file_bytes) },
        ],
        null,
        host,
      )
      const cache = d.vector?.cache
      if (cache) {
        const accesses = cache.hits + cache.misses
        kpiStrip('向量缓存', [
          { label: '已用 / 上限', value: bytes(cache.used_bytes) + ' / ' + bytes(cache.capacity_bytes) },
          { label: '文件命中率', value: accesses ? (cache.hits / accesses * 100).toFixed(1) + '%' : '—' },
          { label: '容量淘汰 / 空闲过期', value: fmt(cache.evictions) + ' / ' + fmt(cache.expirations) },
        ], null, host)
      }
      const split = el('div', null, 'p-grid-2')
      host.append(split)
      tablePanel(split, '向量索引', d.vector?.collections, [
        { label: '索引', key: 'name', cls: 'is-mono' },
        { label: '向量数', cls: 'is-num', render: (x) => fmt(x.rows) },
        {
          label: '向量估算',
          cls: 'is-num',
          render: (x) => bytes(x.est_bytes),
        },
      ])
      tablePanel(split, 'SQLite 表', d.tables, [
        { label: '名称', key: 'table', cls: 'is-mono' },
        { label: '记录数', cls: 'is-num', render: (x) => fmt(x.rows) },
        { label: '大小', cls: 'is-num', render: (x) => bytes(x.bytes) },
      ])
    },
  ],
}

for (const [name, part] of [
  ['慢查询', 'slow-queries'],
  ['空查询', 'empty-queries'],
]) {
  reports[name] = [
    'retrieval/' + part,
    (d, host) =>
      tablePanel(host, name, d.items, [
        { label: '时间', cls: 'is-nowrap', render: time },
        { label: '查询', key: 'query_text', cls: 'is-wrap' },
        {
          label: '意图',
          render: (x) => x.intent || el('span', '—', 'p-text-muted'),
        },
        { label: '范围', cls: 'is-num', render: (x) => fmt(x.scope_size) },
        { label: '命中', cls: 'is-num', render: (x) => fmt(x.hit_count) },
        {
          label: '耗时 (ms)',
          cls: 'is-num',
          render: (x) => fmt(x.total_ms),
        },
      ]),
  ]
}

function reportView(data) {
  const layout = el('div', null, 'p-report-layout')
  const nav = el('aside', null, 'p-report-nav')
  nav.setAttribute('aria-label', '报表分类')
  for (const label of Object.keys(reports)) {
    const active = label === report
    const b = button(
      label,
      () => {
        report = label
        return show(page)
      },
      'p-report-btn' + (active ? ' is-active' : ''),
    )
    b.setAttribute('aria-pressed', String(active))
    nav.append(b)
  }
  const body = el('div', null, 'p-report-body')
  layout.append(nav, body)
  content.append(layout)
  if (data) reports[report][1](data, body)
}

function credentials(data) {
  const list = data.credentials || []
  const toolbar = el('div', null, 'p-toolbar')
  toolbar.append(
    el(
      'span',
      `共 ${fmt(list.length)} 条凭据 · 修改后请重载，这里仅列出数据库凭据`,
      'p-toolbar-meta',
    ),
  )
  const actions = el('div', null, 'p-toolbar-actions')
  actions.append(
    button(
      '重载配置',
      async () => {
        const r = await request('credentials/reload', {})
        statusMessage(r.reloaded ? '配置已重载' : r.reason, !r.reloaded)
      },
      'p-btn',
      'reload',
    ),
    button('添加凭据', () => edit(), 'p-btn p-btn-primary', 'plus'),
  )
  toolbar.append(actions)
  content.append(toolbar)

  tablePanel(content, '模型凭据', list, [
    {
      label: '名称',
      render: (x) => {
        const wrap = el('div')
        wrap.append(el('span', x.name, 'p-cell-main'))
        if (x.note) wrap.append(el('span', x.note, 'p-cell-sub'))
        return wrap
      },
    },
    { label: '类型', render: (x) => kindBadge(x.kind) },
    { label: '模型', key: 'model', cls: 'is-mono is-wrap' },
    {
      label: '密钥末四位',
      render: (x) =>
        x.api_key_last4 ? badge('••••' + x.api_key_last4, 'code') : '—',
    },
    { label: '优先级', cls: 'is-num', render: (x) => fmt(x.priority) },
    {
      label: '状态',
      render: (x) =>
        x.status === 'active'
          ? badge('启用', 'ok', true)
          : badge('停用', 'muted', true),
    },
    {
      label: '操作',
      cls: 'is-actions',
      render: (x) => {
        const group = el('div', null, 'p-row-actions')
        group.append(
          button('编辑', () => edit(x), 'p-btn p-btn-sm'),
          button('复制', () => edit(x, true), 'p-btn p-btn-sm'),
          button(
            '删除',
            async () => {
              if (!confirm('确定删除凭据「' + x.name + '」？')) return
              await request('credentials/' + x.id, null, 'DELETE')
              await show(page)
            },
            'p-btn p-btn-sm p-btn-danger',
          ),
        )
        return group
      },
    },
  ])
}

function field(container, name, label, value, type = 'text', opts = {}) {
  const wrap = el('label', null, 'p-field' + (opts.cls ? ' ' + opts.cls : ''))
  wrap.append(el('span', label))
  let input
  if (typeof type === 'object') {
    input = el('select', null, 'p-select')
    for (const [k, v] of Object.entries(type)) input.add(new Option(v, k))
    const selectWrap = el('div', null, 'p-select-wrap')
    selectWrap.append(input, icon('chevron', 'p-select-caret'))
    wrap.append(selectWrap)
  } else {
    input = el('input', null, 'p-input')
    input.type = type
    if (type === 'number') input.step = name === 'min_score' ? 'any' : '1'
    if (type === 'password') input.autocomplete = 'new-password'
    if (opts.placeholder) input.placeholder = opts.placeholder
    wrap.append(input)
  }
  input.name = name
  if (value != null) input.value = value
  container.append(wrap)
  return input
}

function edit(row = {}, duplicate = false) {
  const form = $('editor'),
    fields = $('fields'),
    error = form.querySelector('.p-dialog-error')
  fields.replaceChildren()
  error.textContent = ''
  $('editor-title').textContent = duplicate
    ? '复制凭据'
    : row.id
      ? '编辑凭据'
      : '添加凭据'

  const core = el('div', null, 'p-form-grid')
  field(core, 'name', '名称', row.name, 'text', {
    placeholder: '例如：主嵌入模型',
  }).required = true
  field(core, 'kind', '类型', row.kind, kinds)
  field(core, 'model', '模型', row.model, 'text', {
    placeholder: '例如：text-embedding-3-small',
  })
  field(core, 'provider', '提供方', row.provider, 'text', {
    placeholder: '可选',
  })
  field(core, 'endpoint', '服务端点', row.endpoint, 'url', {
    cls: 'is-span-2',
    placeholder: 'https://api.example.com/v1/embeddings',
  })
  field(
    core,
    'api_key',
    row.id ? '密钥（留空沿用）' : 'API Key',
    '',
    'password',
    {
      cls: 'is-span-2',
      placeholder: row.id ? '留空保持当前密钥不变' : '输入模型 API Key',
    },
  ).required = !row.id

  const triple = el('div', null, 'p-form-grid-3 is-span-2')
  field(triple, 'status', '状态', row.status, {
    active: '启用',
    disabled: '停用',
  })
  field(triple, 'priority', '优先级', row.priority ?? 100, 'number')
  field(triple, 'timeout_seconds', '超时（秒）', row.timeout_seconds ?? 30, 'number')
  core.append(triple)

  field(core, 'note', '备注', row.note, 'text', {
    cls: 'is-span-2',
    placeholder: '可选备注信息',
  })
  fields.append(core)

  const extra = {
    dimensions: '向量维度',
    max_batch_size: '单批条数',
    max_batch_chars: '单批字符数',
    max_input_chars: '输入字符上限',
    input_overlap_chars: '重叠字符',
    top_n: '重排条数',
    min_score: '最低分',
    rate_limit: '速率限制',
    tpm_limit: '每分钟 Token 上限',
    max_candidates: '候选上限',
    output_top_k: '输出数量',
    snippet_chars: '片段字符数',
    num_rewrites: '改写数量',
  }
  const setCount = Object.keys(extra).filter((k) => row[k] != null).length
  const details = el('details', null, 'p-details')
  if (setCount > 0) details.open = true
  const summary = el('summary')
  const sumTitle = el('span', null, 'p-details-title')
  sumTitle.append(el('span', '高级参数'))
  if (setCount > 0) sumTitle.append(badge(`已设 ${setCount} 项`, 'ok'))
  summary.append(sumTitle, icon('chevron', 'p-details-caret'))
  const advBody = el('div', null, 'p-details-body')
  const advGrid = el('div', null, 'p-form-grid-3')
  for (const [name, label] of Object.entries(extra)) {
    field(advGrid, name, label, row[name], 'number')
  }
  advBody.append(advGrid)
  details.append(summary, advBody)
  fields.append(details)

  form.onsubmit = async (e) => {
    e.preventDefault()
    const data = {}
    for (const input of fields.querySelectorAll('input,select')) {
      if (input.value !== '') {
        data[input.name] =
          input.type === 'number' ? input.valueAsNumber : input.value
      }
    }
    const path =
      'credentials' +
      (row.id ? '/' + row.id : '') +
      (duplicate ? '/duplicate' : '')
    const submit = form.querySelector('.p-btn-primary')
    submit.disabled = true
    try {
      await request(path, data, row.id && !duplicate ? 'PATCH' : 'POST')
      dialog.close()
      await show(page)
      statusMessage('已保存，重载后生效')
    } catch (e) {
      error.textContent = e.message
    } finally {
      submit.disabled = false
    }
  }
  dialog.showModal()
}

function maintenance(q) {
  kpiStrip('队列状态', [
    {
      label: '后台任务',
      value: q.enabled ? '运行中' : '已停用',
      tone: q.enabled ? 'ok' : 'warn',
    },
    { label: '排队', value: fmt(q.main_size) },
    { label: '在途', value: fmt(q.inflight) },
    {
      label: '数据库待办',
      value: fmt(q.db_pending),
      tone: q.db_pending > 0 ? 'pending' : '',
    },
  ])

  const split = el('div', null, 'p-grid-2')
  content.append(split)

  const jobs = panel(split, '队列维护')
  const jobsBody = el('div', null, 'p-panel-body')
  jobsBody.append(
    el(
      'p',
      '补投超过指定时长仍未处理的待办任务，或清空队列后从数据库重新入队。',
      'p-op-desc',
    ),
  )
  const requeueRow = el('div', null, 'p-op-row')
  const hours = field(requeueRow, 'hours', '未处理时长（小时）', 24, 'number')
  hours.min = '0'
  requeueRow.append(
    button('补投过期待办', async () => {
      if (!hours.value || !hours.reportValidity()) return
      const data = await request('queue/requeue-stale', {
        stale_hours: hours.valueAsNumber,
        limit: 100,
      })
      await show(page)
      statusMessage('已补投 ' + data.requeued_count + ' 项')
    }),
  )
  jobsBody.append(requeueRow)

  jobsBody.append(el('hr', null, 'p-op-divider'))
  const dangerBar = el('div', null, 'p-op-danger-bar')
  const dangerInfo = el('div', null, 'p-op-danger-info')
  dangerInfo.append(
    el('strong', '重置队列'),
    el('span', '重置前请停用后台任务。'),
  )
  const reset = button(
    '重置队列',
    async () => {
      if (!confirm('清空队列，并从数据库重新投递待办？')) return
      const data = await request('queue/reset', {
        mode: 'purge',
        requeue: true,
      })
      await show(page)
      statusMessage('重新投递 ' + data.requeued + ' 项')
    },
    'p-btn p-btn-danger',
  )
  reset.disabled = q.enabled
  dangerBar.append(dangerInfo, reset)
  jobsBody.append(dangerBar)
  jobs.append(jobsBody)

  const gc = panel(split, '清理过期索引')
  const gcBody = el('div', null, 'p-panel-body')
  gcBody.append(
    el(
      'p',
      '按最后同步时间判断。只检索不会刷新保留期。清理前请先备份。',
      'p-op-desc',
    ),
  )
  const gcRow = el('div', null, 'p-op-row')
  const days = field(gcRow, 'days', '保留天数', 30, 'number')
  days.min = '1'
  days.required = true
  const result = el('p', '', 'p-gc-preview')
  const remove = button(
    '执行清理',
    async () => {
      if (
        !days.reportValidity() ||
        !confirm(
          '将删除超过 ' + days.value + ' 天未同步的工作区链和文件，确定继续？',
        )
      )
        return
      const data = await request('gc', {
        ttl_days: days.valueAsNumber,
        dry_run: false,
        limit: 1000,
      })
      await show(page)
      statusMessage(
        '已删除 ' +
          data.deleted_chains +
          ' 条链，' +
          data.deleted_blobs +
          ' 个文件',
      )
    },
    'p-btn p-btn-danger-solid',
  )
  remove.disabled = true
  days.oninput = () => {
    remove.disabled = true
    result.textContent = ''
  }
  const preview = button('预览清理', async () => {
    if (!days.reportValidity()) return
    const ttl = days.valueAsNumber
    const data = await request('gc', {
      ttl_days: ttl,
      dry_run: true,
      limit: 1000,
    })
    if (days.valueAsNumber !== ttl) return
    result.textContent =
      '过期链 ' +
      data.expired_chains +
      '，本批可清理文件 ' +
      data.deletable_blobs +
      '，跳过 ' +
      data.skipped_inflight
    remove.disabled = !(data.expired_chains || data.deletable_blobs)
  })
  gcRow.append(preview, remove)
  gcBody.append(gcRow, result)
  gc.append(gcBody)
}

const pages = ['概览', '报表', '凭据', '运维', '工作区索引', '检索调试', '设置']

async function show(next) {
  if (next === '工作区索引' && refreshWorkspaces) return refreshWorkspaces()
  if (next === '检索调试' && refreshDebug) return refreshDebug()
  if (next === '设置' && refreshSettings) return refreshSettings()
  refreshWorkspaces = null
  refreshDebug = null
  refreshSettings = null
  page = next
  const current = ++generation
  const hours = '?window_hours=' + $('window').value
  $('window').hidden = !['概览', '报表'].includes(next)
  $('title').textContent = next
  for (const b of document.querySelectorAll('#nav button')) {
    b.setAttribute('aria-current', b.textContent === page ? 'page' : 'false')
  }
  content.replaceChildren()
  if (next === '工作区索引') {
    statusMessage('')
    refreshWorkspaces = workspaceIndex(content, request)
    return
  }
  if (next === '检索调试') {
    statusMessage('')
    refreshDebug = retrievalDebug(content, request)
    return
  }
  if (next === '设置') {
    statusMessage('')
    refreshSettings = settingsView(content, { request, show, el, icon, badge })
    return
  }
  statusMessage('正在读取…')
  try {
    const [paths, render] = {
      概览: [['stats' + hours, 'queue', 'reports/index-inventory'], overview],
      报表: [['reports/' + reports[report][0] + hours], reportView],
      凭据: [['credentials'], credentials],
      运维: [['queue'], maintenance],
    }[next]
    const data = await Promise.all(paths.map((path) => request(path)))
    if (current !== generation) return
    render(...data)
    statusMessage('')
  } catch (e) {
    if (current !== generation) return
    if (next === '报表') reportView()
    statusMessage(e.message, true)
  }
}

for (const name of pages) {
  $('nav').append(button(name, () => show(name), 'p-nav-btn'))
}
$('refresh').onclick = $('window').onchange = () => show(page)
restoreSession()
