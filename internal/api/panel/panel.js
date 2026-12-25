import { workspaceIndex } from './workspaces.js'
const $ = (id) => document.getElementById(id)
const content = $('content')
const dialog = document.querySelector('dialog')
let key = '',
  page = '概览',
  generation = 0
$('address').textContent = location.origin
function el(tag, text, cls) {
  const node = document.createElement(tag)
  if (text != null) node.textContent = text
  if (cls) node.className = cls
  return node
}
function button(name, action, cls) {
  const b = el('button', name, cls)
  b.type = 'button'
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
function statusMessage(msg, error = false) {
  $('status').textContent = msg
  $('status').className = error ? 'error' : ''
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
    if (response.status === 401) throw Error('管理密钥无效，请重新连接')
    throw Error(
      typeof data.detail === 'string'
        ? data.detail
        : '请求失败，HTTP ' + response.status,
    )
  }
  return data
}
function logout() {
  refreshWorkspaces = null
  generation++
  key = ''
  dialog.close()
  $('fields').replaceChildren()
  content.replaceChildren()
  $('login').hidden = false
  $('console').hidden = $('logout').hidden = true
  statusMessage('')
  $('key').focus()
}
$('logout').onclick = logout
$('login').onsubmit = async (event) => {
  event.preventDefault()
  const submit = event.target.querySelector('button')
  submit.disabled = true
  key = $('key').value.trim()
  try {
    await request('queue')
    $('login').hidden = true
    $('key').value = ''
    $('console').hidden = $('logout').hidden = false
    await show('概览')
  } catch (e) {
    key = ''
    statusMessage(e.message, true)
  } finally {
    submit.disabled = false
  }
}
function block(title) {
  const box = el('article')
  box.append(el('h2', title))
  content.append(box)
  return box
}
function cards(values) {
  const grid = el('div', null, 'grid')
  for (const [label, value] of Object.entries(values)) {
    const card = el('div', null, 'card')
    card.append(el('span', label), el('strong', value ?? '—'))
    grid.append(card)
  }
  content.append(grid)
}
function table(title, rows, columns) {
  const box = block(title)
  if (!rows?.length) {
    box.append(el('p', '当前暂无记录'))
    return
  }
  const wrap = el('div', null, 'scroll'),
    t = el('table'),
    head = t.createTHead().insertRow()
  for (const label of Object.keys(columns)) head.append(el('th', label))
  const body = t.createTBody()
  for (const item of rows) {
    const tr = body.insertRow()
    for (const column of Object.values(columns)) {
      const cell = tr.insertCell()
      const value = typeof column === 'function' ? column(item) : item[column]
      if (value instanceof Node) cell.append(value)
      else cell.textContent = value ?? '—'
    }
  }
  wrap.append(t)
  box.append(wrap)
}
const bytes = (n) =>
  n == null
    ? '—'
    : n >= 1073741824
      ? (n / 1073741824).toFixed(2) + ' GiB'
      : (n / 1048576).toFixed(2) + ' MiB'
const pct = (n) => (n == null ? '—' : (n * 100).toFixed(1) + '%')
const time = (r) => new Date(r.ts).toLocaleString()
function overview(s, q, i) {
  cards({
    文件: i.blob_total,
    代码块: i.chunk_total,
    工作区链: i.chain_total,
    待索引: q.db_pending,
    符号: i.symbol_total,
  })
  cards({
    'API 请求': s.api_calls.count,
    检索次数: s.retrieval.count,
    空结果率: pct(s.retrieval.empty_rate),
    'P95 延迟': s.api_calls.p95_latency_ms + ' ms',
    'Token 用量': s.tokens_total,
  })
  table('文件状态', i.blob_by_status, { 状态: 'key', 文件数: 'count' })
  table('模型调用', s.tokens, {
    类型: 'kind',
    请求: 'calls',
    输入: 'prompt_tokens',
    输出: 'completion_tokens',
    总用量: 'total_tokens',
  })
}
const reports = {
  'API 调用': [
    'api-calls',
    (d) => {
      table('各接口调用', d.endpoints, {
        方法: 'method',
        接口: 'endpoint',
        请求: 'count',
        错误: 'error_count',
        错误率: (x) => pct(x.error_rate),
        'P95 (ms)': 'p95_latency_ms',
      })
      table('按小时统计', d.buckets, {
        时间: time,
        请求: 'count',
        错误: 'error_count',
        '平均 (ms)': 'avg_latency_ms',
        'P95 (ms)': 'p95_latency_ms',
      })
    },
  ],
  检索: [
    'retrieval',
    (d) => {
      table('检索概况', d.buckets, {
        时间: time,
        检索: 'count',
        空结果: 'empty_count',
        平均命中: 'avg_hit_count',
        'P95 (ms)': 'p95_total_ms',
      })
      table('阶段耗时', d.stages, {
        阶段: 'stage',
        次数: 'count',
        '平均 (ms)': 'avg_ms',
        'P95 (ms)': 'p95_ms',
      })
      table('意图分布', d.intents, {
        意图: 'intent',
        次数: 'count',
        路径加权: 'path_boosted_count',
        空结果: 'empty_count',
      })
    },
  ],
  Token: [
    'tokens',
    (d) =>
      table('模型用量', d.models, {
        模型: 'model',
        类型: 'kind',
        次数: 'calls',
        输入: 'prompt_tokens',
        输出: 'completion_tokens',
        合计: 'total_tokens',
      }),
  ],
  索引: [
    'index-inventory',
    (d) => {
      cards({
        文件: d.blob_total,
        代码块: d.chunk_total,
        符号: d.symbol_total,
        工作区链: d.chain_total,
        '30 天未同步': d.chain_stale_30d,
      })
      for (const [label, k] of Object.entries({
        语言: 'blob_by_language',
        块类型: 'chunk_by_type',
        符号类型: 'symbol_by_kind',
      }))
        table(label, d[k], { 分组: 'key', 数量: 'count' })
    },
  ],
  资源: [
    'resources',
    (d) =>
      table('资源采样', d.buckets, {
        时间: time,
        'CPU 均值 (%)': 'avg_cpu_percent',
        峰值内存: (x) => bytes(x.max_mem_rss_bytes),
        可用空间: (x) => bytes(x.disk_free_bytes),
      }),
  ],
  存储: [
    'storage',
    (d) => {
      cards({
        数据目录: bytes(d.data_dir_total_bytes),
        'SQLite 表': bytes(d.total_table_bytes),
        向量目录: bytes(d.vector.file_bytes),
      })
      table('Zvec 集合', d.vector.collections, {
        集合: 'name',
        向量数: 'rows',
        向量估算: (x) => bytes(x.est_bytes),
      })
      table('SQLite 表', d.tables, {
        名称: 'table',
        记录数: 'rows',
        大小: (x) => bytes(x.bytes),
      })
    },
  ],
}
for (const [name, part] of [
  ['慢查询', 'slow-queries'],
  ['空查询', 'empty-queries'],
]) {
  reports[name] = [
    'retrieval/' + part,
    (d) =>
      table(name, d.items, {
        时间: time,
        查询: 'query_text',
        意图: 'intent',
        范围: 'scope_size',
        命中: 'hit_count',
        '耗时 (ms)': 'total_ms',
      }),
  ]
}
let report = 'API 调用'
function reportView(data) {
  const tabs = el('div', null, 'row')
  for (const label of Object.keys(reports))
    tabs.append(
      button(
        label,
        () => {
          report = label
          return show(page)
        },
        label === report ? 'primary' : '',
      ),
    )
  content.append(tabs)
  if (data) reports[report][1](data)
}
const kinds = {
  embed: '嵌入',
  rerank: '重排',
  llm_rerank: 'LLM 重排',
  query_rewrite: '查询改写',
  intent: '意图识别',
}
function credentials(data) {
  const tools = el('div', null, 'row')
  tools.append(
    button('添加凭据', () => edit(), 'primary'),
    button('重载配置', async () => {
      const r = await request('credentials/reload', {})
      statusMessage(r.reloaded ? '配置已重载' : r.reason, !r.reloaded)
    }),
    el('p', '修改后请重载。这里仅列出数据库凭据。'),
  )
  content.append(tools)
  table('模型凭据', data.credentials, {
    名称: 'name',
    类型: (x) => kinds[x.kind],
    模型: 'model',
    密钥末四位: 'api_key_last4',
    优先级: 'priority',
    状态: (x) => (x.status === 'active' ? '启用' : '停用'),
    操作: (x) => {
      const group = el('div')
      group.append(
        button('编辑', () => edit(x)),
        button('复制', () => edit(x, true)),
        button(
          '删除',
          async () => {
            if (!confirm('确定删除凭据「' + x.name + '」？')) return
            await request('credentials/' + x.id, null, 'DELETE')
            await show(page)
          },
          'danger',
        ),
      )
      return group
    },
  })
}
function field(container, name, label, value, type = 'text') {
  const wrap = el('label', label),
    input = el(typeof type === 'object' ? 'select' : 'input')
  input.name = name
  if (typeof type === 'object') {
    for (const [k, v] of Object.entries(type)) input.add(new Option(v, k))
  } else {
    input.type = type
    if (type === 'number') input.step = name === 'min_score' ? 'any' : '1'
    if (type === 'password') input.autocomplete = 'new-password'
  }
  if (value != null) input.value = value
  wrap.append(input)
  container.append(wrap)
  return input
}
function edit(row = {}, duplicate = false) {
  const form = $('editor'),
    fields = $('fields'),
    error = form.querySelector('p')
  fields.replaceChildren()
  error.textContent = ''
  form.querySelector('h2').textContent = duplicate
    ? '复制凭据'
    : row.id
      ? '编辑凭据'
      : '添加凭据'
  field(fields, 'name', '名称', row.name).required = true
  field(fields, 'kind', '类型', row.kind, kinds)
  field(fields, 'model', '模型', row.model)
  field(fields, 'endpoint', '服务端点', row.endpoint, 'url')
  field(
    fields,
    'api_key',
    row.id ? '密钥（留空沿用）' : 'API Key',
    '',
    'password',
  ).required = !row.id
  field(fields, 'status', '状态', row.status, {
    active: '启用',
    disabled: '停用',
  })
  field(fields, 'priority', '优先级', row.priority ?? 100, 'number')
  field(
    fields,
    'timeout_seconds',
    '超时（秒）',
    row.timeout_seconds ?? 30,
    'number',
  )
  field(fields, 'provider', '提供方', row.provider)
  field(fields, 'note', '备注', row.note)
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
  for (const [name, label] of Object.entries(extra))
    field(fields, name, label, row[name], 'number')
  form.onsubmit = async (e) => {
    e.preventDefault()
    const data = {}
    for (const input of fields.querySelectorAll('input,select')) {
      if (input.value !== '')
        data[input.name] =
          input.type === 'number' ? input.valueAsNumber : input.value
    }
    const path =
      'credentials' +
      (row.id ? '/' + row.id : '') +
      (duplicate ? '/duplicate' : '')
    const submit = form.querySelector('.primary')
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
$('cancel').onclick = () => dialog.close()
dialog.onclose = () => {
  $('fields').replaceChildren()
  $('editor').onsubmit = null
}
function maintenance(q) {
  cards({
    后台任务: q.enabled ? '运行中' : '已停用',
    排队: q.main_size,
    在途: q.inflight,
    数据库待办: q.db_pending,
  })
  const jobs = block('队列维护')
  const hours = field(jobs, 'hours', '未处理时长（小时）', 24, 'number')
  hours.min = '0'
  const actions = el('div', null, 'row')
  const reset = button('重置队列', async () => {
    if (!confirm('清空队列，并从数据库重新投递待办？')) return
    const data = await request('queue/reset', { mode: 'purge', requeue: true })
    await show(page)
    statusMessage('重新投递 ' + data.requeued + ' 项')
  })
  reset.disabled = q.enabled
  actions.append(
    button('补投过期待办', async () => {
      if (!hours.value || !hours.reportValidity()) return
      const data = await request('queue/requeue-stale', {
        stale_hours: hours.valueAsNumber,
        limit: 100,
      })
      await show(page)
      statusMessage('已补投 ' + data.requeued_count + ' 项')
    }),
    reset,
    el('p', '重置前请停用后台任务。'),
  )
  jobs.append(actions)
  const gc = block('清理过期索引')
  gc.append(
    el('p', '按最后同步时间判断。只检索不会刷新保留期。清理前请先备份。'),
  )
  const days = field(gc, 'days', '保留天数', 30, 'number')
  days.min = '1'
  days.required = true
  const result = el('p'),
    buttons = el('div', null, 'row')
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
    'danger',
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
  buttons.append(preview, remove, result)
  gc.append(buttons)
}
const pages = ['概览', '报表', '凭据', '运维', '工作区索引']
let refreshWorkspaces
async function show(next) {
  if (next === '工作区索引' && refreshWorkspaces) return refreshWorkspaces()
  refreshWorkspaces = null
  page = next
  const current = ++generation
  const hours = '?window_hours=' + $('window').value
  $('window').hidden = !['概览', '报表'].includes(next)
  $('title').textContent = next
  for (const b of document.querySelectorAll('nav button'))
    b.setAttribute('aria-current', b.textContent === page ? 'page' : 'false')
  content.replaceChildren()
  if (next === '工作区索引') {
    statusMessage('')
    refreshWorkspaces = workspaceIndex(content, request)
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
for (const name of pages)
  document.querySelector('nav').append(button(name, () => show(name)))
$('refresh').onclick = $('window').onchange = () => show(page)
