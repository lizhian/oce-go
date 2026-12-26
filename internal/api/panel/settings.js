const MODE_INFO = {
  live: {
    label: '即时生效',
    tone: 'ok',
    reason: '当前运行状态不支持修改。',
  },
  restart: {
    label: '重启生效',
    tone: 'muted',
    reason: '需修改环境变量或 .env 并重启服务后生效。',
  },
  reindex: {
    label: '需重建索引',
    tone: 'warn',
    reason: '修改后需停止服务并运行 oce-go reindex 重建索引。',
  },
  credential: {
    label: '凭据覆盖',
    tone: 'pending',
    reason: '当前由数据库模型凭据覆盖，请在凭据页管理。',
  },
  secret: {
    label: '敏感信息',
    tone: 'muted',
    reason: '敏感配置已遮蔽，无法在设置页直接修改。',
  },
}

const SETTING_META = {
  // 服务与鉴权 (8)
  HOST: {
    label: '监听地址',
    desc: 'HTTP 服务绑定的主机地址，默认仅监听本机回环地址。',
  },
  PORT: {
    label: '监听端口',
    desc: 'HTTP 服务监听的 TCP 端口号。',
  },
  API_KEY: {
    label: '客户端 API 密钥',
    desc: '客户端访问检索与同步等业务接口所需的鉴权密钥。',
  },
  ADMIN_API_KEY: {
    label: '管理员 API 密钥',
    desc: '管理接口与管理面板登录使用的鉴权密钥，留空时沿用 API_KEY。',
  },
  CORS_ORIGINS: {
    label: '跨域白名单',
    desc: '允许跨域访问的完整来源列表，多个来源以逗号分隔。',
    rangeNote: '多个完整来源以逗号分隔',
  },
  REDIS_URL: {
    label: 'Redis 连接地址',
    desc: '外部 Redis 队列连接 URL，留空时使用进程内内存队列。',
  },
  REDIS_QUEUE_NAME: {
    label: 'Redis 队列名称',
    desc: '启用 Redis 时用于投递嵌入任务的队列键名。',
  },
  OCE_BENCH_HOT_CONFIG: {
    label: '评测热更新开关',
    desc: '设为 allow 时开放 /admin/bench/retrieval-config 临时热调接口，仅用于评测。',
    rangeNote: '留空关闭，设为 allow 开启',
  },

  // 嵌入 (13)
  EMBED_ENABLED: {
    label: '启用向量嵌入',
    desc: '控制是否对新上传的有效代码块执行向量嵌入，关闭时文件保持待索引状态。',
  },
  EMBED_ENDPOINT: {
    label: '嵌入服务端点',
    desc: 'OpenAI 兼容 /embeddings 服务的完整接口地址。',
  },
  EMBED_API_KEY: {
    label: '嵌入服务密钥',
    desc: '调用向量嵌入服务时附带的认证密钥。',
  },
  EMBED_MODEL: {
    label: '嵌入模型名称',
    desc: '请求嵌入服务时使用的模型标识，需与向量维度匹配。',
  },
  EMBED_DIMENSIONS: {
    label: '向量维度',
    desc: '嵌入向量输出维数，变更会改变向量空间并需重建索引。',
  },
  EMBED_MAX_BATCH_SIZE: {
    label: '单批最大条数',
    desc: '单次嵌入请求最多打包的文本条数。',
  },
  EMBED_MAX_BATCH_CHARS: {
    label: '单批最大字符数',
    desc: '单次嵌入请求累计允许的最大字符总数。',
  },
  EMBED_MAX_INPUT_CHARS: {
    label: '单条最大输入字符数',
    desc: '送入嵌入模型的单条文本长度上限，超出后按滑窗切分。',
  },
  EMBED_INPUT_OVERLAP_CHARS: {
    label: '输入滑窗重叠字符数',
    desc: '单条超长文本切分时的相邻窗口重叠字符数。',
    rangeNote: '需小于 EMBED_MAX_INPUT_CHARS',
  },
  EMBED_MAX_CONCURRENCY: {
    label: '嵌入最大并发数',
    desc: '同时发往嵌入服务的并发请求上限。',
  },
  EMBED_TIMEOUT_SECONDS: {
    label: '嵌入请求超时（秒）',
    desc: '单次嵌入 HTTP 请求的超时时间。',
  },
  EMBED_PROXY: {
    label: '嵌入请求代理',
    desc: '访问嵌入服务时使用的 HTTP/HTTPS 代理地址，留空直连。',
  },
  EMBED_QUERY_INSTRUCTION: {
    label: '查询向量指令前缀',
    desc: '生成检索查询向量时附加的指令前缀，变更会影响向量空间。',
  },

  // API 重排 (7)
  RERANK_ENABLED: {
    label: '启用 API 重排',
    desc: '控制检索流程是否调用专用重排服务对候选片段精排。',
  },
  RERANK_ENDPOINT: {
    label: '重排服务端点',
    desc: '专用重排 /rerank 服务的完整接口地址。',
  },
  RERANK_API_KEY: {
    label: '重排服务密钥',
    desc: '调用重排服务的认证密钥，留空时回退到环境中的 EMBED_API_KEY。',
  },
  RERANK_MODEL: {
    label: '重排模型名称',
    desc: '发送给专用重排服务的模型标识。',
  },
  RERANK_TOP_N: {
    label: '重排返回条数',
    desc: '专用重排接口最多返回的候选结果数量。',
  },
  RERANK_MIN_SCORE: {
    label: '重排最低分数',
    desc: '过滤低于该相关性分数的重排候选结果。',
  },
  RERANK_TIMEOUT_SECONDS: {
    label: '重排请求超时（秒）',
    desc: '单次重排 HTTP 请求的超时时间。',
  },

  // LLM (9)
  LLM_RERANK_ENABLED: {
    label: '启用 LLM 重排',
    desc: '控制是否使用大语言模型对检索候选进行二次重排。',
  },
  LLM_MODEL: {
    label: 'LLM 模型名称',
    desc: '用于 LLM 重排等任务的对话模型标识。',
  },
  LLM_API_KEY: {
    label: 'LLM 服务密钥',
    desc: '调用 OpenAI 兼容聊天补全服务的认证密钥。',
  },
  LLM_BASE_URL: {
    label: 'LLM 接口地址',
    desc: 'OpenAI 兼容 /chat/completions 服务的基础 URL。',
  },
  LLM_PROXY: {
    label: 'LLM 请求代理',
    desc: '访问 LLM 接口时使用的 HTTP/HTTPS 代理地址，留空直连。',
  },
  LLM_MAX_CANDIDATES: {
    label: 'LLM 重排候选上限',
    desc: '送入 LLM 重排的最大候选片段数。',
  },
  LLM_OUTPUT_TOP_K: {
    label: 'LLM 重排输出条数',
    desc: 'LLM 重排后最终保留的片段数量上限。',
  },
  LLM_SNIPPET_CHARS: {
    label: 'LLM 片段截断字符数',
    desc: '传给 LLM 评审的单个代码片段最大字符长度。',
  },
  LLM_TPM_LIMIT: {
    label: 'LLM 每分钟 Token 上限',
    desc: 'LLM 调用的每分钟 Token 速率限制。',
    rangeNote: '0 表示不限制',
  },

  // 切块 (4)
  CHUNK_RECURSIVE_SIZE: {
    label: '递归切块大小',
    desc: '纯文本或降级递归切分时的目标块字符长度。',
  },
  CHUNK_RECURSIVE_OVERLAP: {
    label: '递归切块重叠',
    desc: '递归切分相邻代码块之间的重叠字符数。',
    rangeNote: '需小于 CHUNK_RECURSIVE_SIZE',
  },
  CHUNK_AST_MAX_SIZE: {
    label: 'AST 切块上限',
    desc: '基于语法树切分代码时的单块最大字符长度。',
  },
  CHUNK_AST_OVERLAP: {
    label: 'AST 切块重叠',
    desc: '基于语法树切分时相邻块之间的重叠字符数。',
  },

  // 检索 (28)
  RETRIEVAL_DEFAULT_TOP_K: {
    label: '默认向量召回条数',
    desc: '单次向量检索默认召回的候选片段数。',
  },
  RETRIEVAL_VECTOR_THRESHOLD: {
    label: '向量相似度阈值',
    desc: '过滤低于该相似度阈值的向量召回候选。',
  },
  RETRIEVAL_FINAL_SELECT_K: {
    label: '最终返回条数',
    desc: '检索完成后最终返回给调用方的最大片段数。',
  },
  RETRIEVAL_RRF_K: {
    label: 'RRF 融合平滑系数',
    desc: '倒数排名融合（RRF）算法中的平滑常数 k。',
  },
  RETRIEVAL_CONFIDENCE_FLOOR: {
    label: '置信度下限',
    desc: '过滤低于该最终得分下限的候选结果。',
  },
  RETRIEVAL_EXACT_MAX_SCOPE_BLOBS: {
    label: '精确检索最大文件范围',
    desc: '触发词法精确匹配时允许扫描的最大文件数。',
    rangeNote: '0 表示关闭范围上限',
  },
  RETRIEVAL_EXACT_TIMEOUT_SECONDS: {
    label: '精确检索超时（秒）',
    desc: '词法精确匹配阶段的最大执行耗时。',
  },
  RETRIEVAL_QUERY_DECOMPOSITION_ENABLED: {
    label: '启用查询拆分',
    desc: '将复杂多子句问题拆分为多个子查询并行召回。',
  },
  RETRIEVAL_QUERY_MAX_QUERIES: {
    label: '查询拆分最大子句数',
    desc: '单次检索最多生成的子查询数量上限。',
  },
  RETRIEVAL_QUERY_MIN_FACET_CHARS: {
    label: '子句最小字符数',
    desc: '拆分出的单个子查询需满足的最小字符长度。',
  },
  RETRIEVAL_QUERY_FACET_WEIGHT: {
    label: '子句召回权重',
    desc: '融合时拆分后的子查询相较原始查询的权重比例。',
  },
  RETRIEVAL_PER_QUERY_TOP_K: {
    label: '单子句召回条数',
    desc: '每个子查询或改写变体单独召回的候选数量。',
  },
  RETRIEVAL_MAX_CHUNKS_PER_PATH: {
    label: '单文件最大命中块数',
    desc: '同一文件路径在最终结果中允许保留的最多片段数。',
  },
  RETRIEVAL_MAX_CONTEXT_CHARS: {
    label: '返回上下文最大字符数',
    desc: '单次检索返回所有片段拼接后的总字符上限。',
  },
  RETRIEVAL_OVERLAP_THRESHOLD: {
    label: '片段重叠去重阈值',
    desc: '同一文件内两个片段行重叠比例超过此值时合并去重。',
  },
  RETRIEVAL_QUERY_REWRITE_ENABLED: {
    label: '启用查询改写',
    desc: '通过 LLM 生成多个等价搜索表述以提升召回率。',
  },
  RETRIEVAL_QUERY_REWRITE_MODEL: {
    label: '查询改写模型',
    desc: '执行查询改写时调用的 LLM 模型名称。',
  },
  RETRIEVAL_QUERY_REWRITE_NUM: {
    label: '查询改写条数',
    desc: '每次查询改写生成的候选表述数量。',
  },
  RETRIEVAL_PATH_INDEX_ENABLED: {
    label: '启用路径索引',
    desc: '启用文件路径向量索引以增强按路径定位能力。',
  },
  RETRIEVAL_PATH_BOOST_WEIGHT: {
    label: '路径加权系数',
    desc: '路径检索命中时给予对应文件候选的融合加权比重。',
  },
  RETRIEVAL_INTENT_CLASSIFICATION_ENABLED: {
    label: '启用意图识别',
    desc: '根据查询意图动态调整检索策略与路径加权。',
  },
  RETRIEVAL_INTENT_PROVIDER_ENABLED: {
    label: '启用远程意图模型',
    desc: '硬规则未命中时是否调用外部意图分类服务。',
  },
  RETRIEVAL_INTENT_PROVIDER_BASE_URL: {
    label: '意图服务接口地址',
    desc: '外部查询意图分类服务的基础 URL。',
  },
  RETRIEVAL_INTENT_PROVIDER_API_KEY: {
    label: '意图服务密钥',
    desc: '调用外部查询意图分类服务的认证密钥。',
  },
  RETRIEVAL_INTENT_PROVIDER_MODEL: {
    label: '意图识别模型',
    desc: '外部意图分类请求使用的模型名称。',
  },
  RETRIEVAL_INTENT_PROVIDER_TIMEOUT_SECONDS: {
    label: '意图服务超时（秒）',
    desc: '调用外部意图分类服务的超时时间。',
  },
  RETRIEVAL_INTENT_PROVIDER_MIN_CONFIDENCE: {
    label: '意图识别最低置信度',
    desc: '外部意图模型结果低于此置信度时回退为规则判定。',
  },
  RETRIEVAL_INTENT_PROVIDER_CACHE_SIZE: {
    label: '意图缓存容量',
    desc: '内存中缓存查询意图判定结果的最大条目数。',
    rangeNote: '0 表示不缓存',
  },

  // Zvec (3)
  ZVEC_HNSW_M: {
    label: 'HNSW 图连接度 M',
    desc: 'Zvec HNSW 索引每个节点的最大邻接边数，建库后变更需重建。',
  },
  ZVEC_HNSW_EF_CONSTRUCTION: {
    label: 'HNSW 构建搜索深度',
    desc: '构建 HNSW 索引时的候选队列宽度，影响索引质量与构建耗时。',
  },
  ZVEC_HNSW_EF_SEARCH: {
    label: 'HNSW 查询搜索深度',
    desc: '检索阶段 HNSW 图遍历的候选队列宽度，越大召回越准。',
  },

  // 队列 (3)
  WORKER_ENABLED: {
    label: '启用后台工作线程',
    desc: '控制服务启动后是否消费待索引文件队列。',
  },
  WORKER_CONCURRENCY: {
    label: '后台工作并发数',
    desc: '同时处理嵌入与索引任务的工作协程数。',
  },
  WORKER_MAX_RETRIES: {
    label: '任务最大重试次数',
    desc: '单个文件索引失败后允许自动重试的最大次数。',
  },

  // 监控 (8)
  MONITORING_ENABLED: {
    label: '启用运行监控',
    desc: '控制是否采集 API 调用、检索、Token 与资源监控指标。',
  },
  MONITORING_FLUSH_INTERVAL_SECONDS: {
    label: '指标落盘间隔（秒）',
    desc: '监控缓冲区批量写入 SQLite 的时间间隔。',
  },
  MONITORING_FLUSH_MAX_BUFFER: {
    label: '指标缓冲条数上限',
    desc: '触发监控缓冲区提前落盘的最大待写记录数。',
  },
  MONITORING_RESOURCE_SAMPLE_INTERVAL_SECONDS: {
    label: '资源采样间隔（秒）',
    desc: '定期采集进程 CPU、内存与磁盘占用的时间间隔。',
  },
  MONITORING_RETENTION_DAYS: {
    label: '监控数据保留天数',
    desc: '历史监控指标在数据库中保留的天数。',
  },
  MONITORING_CLEANUP_INTERVAL_SECONDS: {
    label: '过期指标清理间隔（秒）',
    desc: '后台清理超过保留期监控记录的周期。',
  },
  MONITORING_RETRIEVAL_AUDIT_ENABLED: {
    label: '启用检索审计',
    desc: '控制是否记录慢查询与空查询等检索审计明细。',
  },
  MONITORING_STORE_QUERY_TEXT: {
    label: '记录查询原文',
    desc: '检索审计中是否保存用户的原始查询文本。',
  },

  // 日志 (6)
  LOG_FILE_ENABLED: {
    label: '启用文件日志',
    desc: '除标准输出外是否将服务日志写入本地文件。',
  },
  LOG_FILE_PATH: {
    label: '日志文件路径',
    desc: '日志文件输出路径，留空时写入数据目录下 logs/oce-go.log。',
  },
  LOG_ROTATION: {
    label: '日志轮换大小',
    desc: '单个日志文件达到该大小后自动轮换。',
    rangeNote: '正整数 + MB，如 100 MB',
  },
  LOG_RETENTION: {
    label: '日志保留策略',
    desc: '历史轮换日志的保留时长或份数。',
    rangeNote: '正整数 + days 或 files，如 30 days',
  },
  LOG_FORMAT_JSON: {
    label: 'JSON 格式日志',
    desc: '是否以结构化 JSON 行格式输出日志。',
  },
  LOG_LEVEL: {
    label: '日志级别',
    desc: '服务日志输出的最低严重级别。',
    options: ['DEBUG', 'INFO', 'WARN', 'ERROR'],
  },
}

function formatRange(item, meta) {
  const opts = meta.options
  if (item.type === 'boolean') return '布尔值（开启 / 关闭）'
  if (opts) return '可选：' + opts.join(' / ')
  if (item.type === 'string') {
    return meta.rangeNote ? `文本 · ${meta.rangeNote}` : '文本'
  }
  const kind = item.type === 'integer' ? '整数' : '数值'
  const hasMin = item.min != null
  const hasExMin = item.exclusiveMin != null
  const hasMax = item.max != null
  let text = kind
  if (hasMin && hasMax) text = `${kind} ${item.min} ~ ${item.max}`
  else if (hasExMin && hasMax)
    text = `${kind} > ${item.exclusiveMin} 且 ≤ ${item.max}`
  else if (hasMin) text = `${kind} ≥ ${item.min}`
  else if (hasExMin) text = `${kind} > ${item.exclusiveMin}`
  else if (hasMax) text = `${kind} ≤ ${item.max}`
  if (meta.rangeNote) text += ' · ' + meta.rangeNote
  return text
}

function normalizeServerValue(item) {
  if (item.type === 'boolean') return Boolean(item.value)
  if (item.value == null) return ''
  return String(item.value)
}

function parseNumericDraft(item, raw) {
  const s = String(raw ?? '').trim()
  if (s === '') return { ok: false, error: '请输入有效数值' }
  const n = Number(s)
  if (!Number.isFinite(n)) return { ok: false, error: '请输入有效数值' }
  if (item.type === 'integer' && !Number.isInteger(n)) {
    return { ok: false, error: '请输入整数' }
  }
  if (item.min != null && n < Number(item.min)) {
    return { ok: false, error: `不能小于 ${item.min}` }
  }
  if (item.exclusiveMin != null && n <= Number(item.exclusiveMin)) {
    return { ok: false, error: `必须大于 ${item.exclusiveMin}` }
  }
  if (item.max != null && n > Number(item.max)) {
    return { ok: false, error: `不能大于 ${item.max}` }
  }
  return { ok: true, value: n }
}

function evaluateDraft(item, raw) {
  if (item.type === 'boolean') {
    const val = Boolean(raw)
    return {
      ok: true,
      value: val,
      changed: val !== Boolean(item.value),
    }
  }
  if (item.type === 'integer' || item.type === 'number') {
    const res = parseNumericDraft(item, raw)
    if (!res.ok) return { ok: false, error: res.error, changed: true }
    return {
      ok: true,
      value: res.value,
      changed: res.value !== Number(item.value),
    }
  }
  const str = String(raw ?? '')
  if (!str.trim()) return { ok: false, error: '模型名称不能为空', changed: true }
  return {
    ok: true,
    value: str,
    changed: str !== String(item.value ?? ''),
  }
}

export function settingsView(host, { request, show, el, icon, badge }) {
  let revision = 0
  let items = []
  let activeGroup = '全部'
  let searchQuery = ''
  let onlyEditable = false
  let saving = false
  let loading = true

  // User pending edits: drafts holds raw control values; resets holds keys marked for null
  const drafts = new Map()
  const resets = new Set()
  const fieldErrors = new Map()
  const rowRefs = new Map()

  const root = el('div', null, 'p-set-layout')
  const navAside = el('aside', null, 'p-report-nav p-set-nav')
  navAside.setAttribute('aria-label', '参数分组')

  const mainCol = el('div', null, 'p-set-main')
  root.append(navAside, mainCol)
  host.append(root)

  const formId = 'p-set-form'

  // Top toolbar (search outside settings form so Enter in search never submits)
  const toolbar = el('div', null, 'p-toolbar p-set-toolbar')

  const searchWrap = el('search', null, 'p-set-search-wrap')
  const searchBox = el('div', null, 'p-set-search-box')
  searchBox.append(icon('search', 'p-icon p-set-search-icon'))
  const searchInput = el('input', null, 'p-input p-set-search-input')
  searchInput.type = 'search'
  searchInput.name = 'settings_search'
  searchInput.placeholder = '搜索中文名、用途或参数名…'
  searchInput.setAttribute('aria-label', '搜索服务参数')
  searchInput.setAttribute('autocorrect', 'off')
  searchInput.setAttribute('autocapitalize', 'none')
  searchInput.spellcheck = false
  const searchClear = el('button', null, 'p-icon-btn p-set-search-clear')
  searchClear.type = 'button'
  searchClear.setAttribute('aria-label', '清空搜索')
  searchClear.append(icon('close', 'p-icon p-icon-sm'))
  searchClear.hidden = true
  searchBox.append(searchInput, searchClear)

  const editableFilterLabel = el('label', null, 'p-check p-set-filter-check')
  const editableFilterInput = el('input')
  editableFilterInput.type = 'checkbox'
  editableFilterInput.name = 'only_editable'
  editableFilterLabel.append(editableFilterInput, el('span', '仅看可编辑'))

  searchWrap.append(searchBox, editableFilterLabel)

  const actionGroup = el('div', null, 'p-toolbar-actions p-set-actions')
  const summaryText = el('span', '', 'p-set-dirty-summary')
  summaryText.setAttribute('aria-live', 'polite')
  const cancelBtn = el('button', '取消修改', 'p-btn')
  cancelBtn.type = 'button'
  cancelBtn.disabled = true
  const saveBtn = el('button', '保存并生效', 'p-btn p-btn-primary')
  saveBtn.type = 'submit'
  saveBtn.setAttribute('form', formId)
  saveBtn.disabled = true
  actionGroup.append(summaryText, cancelBtn, saveBtn)

  toolbar.append(searchWrap, actionGroup)

  // Feedback banner
  const feedback = el('p', '', 'p-set-feedback')
  feedback.hidden = true

  // Settings form wrapping parameter groups
  const form = el('form', null, 'p-set-form')
  form.id = formId
  form.noValidate = true
  form.setAttribute('aria-label', '服务参数设置')

  // Parameter groups container
  const listHost = el('div', null, 'p-set-groups')
  form.append(listHost)

  mainCol.append(toolbar, feedback, form)

  function setBanner(text, isError = false) {
    feedback.textContent = text
    feedback.hidden = !text
    feedback.className = 'p-set-feedback' + (isError ? ' is-error' : ' is-ok')
    feedback.setAttribute('role', isError ? 'alert' : 'status')
  }

  function isKeyDirty(item) {
    if (!item.editable) return false
    if (resets.has(item.key)) return true
    if (!drafts.has(item.key)) return false
    return evaluateDraft(item, drafts.get(item.key)).changed
  }

  function collectChanges() {
    const patch = {}
    const invalid = []
    let resetCount = 0
    for (const item of items) {
      if (!item.editable) continue
      if (resets.has(item.key)) {
        patch[item.key] = null
        resetCount++
        continue
      }
      if (!drafts.has(item.key)) continue
      const result = evaluateDraft(item, drafts.get(item.key))
      if (!result.ok) {
        invalid.push({ item, error: result.error })
      } else if (result.changed) {
        patch[item.key] = result.value
      }
    }
    return {
      patch,
      invalid,
      resetCount,
      dirtyCount: Object.keys(patch).length + invalid.length,
    }
  }

  function matchesSearch(item, tokens) {
    if (onlyEditable && !item.editable) return false
    if (tokens.length === 0) return true
    const meta = SETTING_META[item.key]
    const mode = MODE_INFO[item.mode]
    const haystack = [item.key, meta.label, meta.desc, item.group, mode.label]
      .join(' ')
      .toLowerCase()
    return tokens.every((tok) => haystack.includes(tok))
  }

  function currentTokens() {
    return searchQuery
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter(Boolean)
  }

  function updateToolbarState() {
    const { dirtyCount, resetCount } = collectChanges()
    const total = items.length
    const editableTotal = items.filter((x) => x.editable).length
    if (loading) {
      summaryText.textContent = '正在加载设置…'
    } else if (dirtyCount > 0) {
      summaryText.textContent =
        resetCount > 0
          ? `待保存 ${dirtyCount} 项（含 ${resetCount} 项恢复默认）`
          : `已修改 ${dirtyCount} 项`
    } else {
      summaryText.textContent = `共 ${total} 项 · ${editableTotal} 项可实时编辑`
    }
    summaryText.className =
      'p-set-dirty-summary' + (dirtyCount > 0 ? ' is-dirty' : '')
    cancelBtn.disabled = saving || dirtyCount === 0
    saveBtn.disabled = saving || dirtyCount === 0
    saveBtn.textContent = saving ? '保存中…' : '保存并生效'
  }

  function renderNav() {
    navAside.replaceChildren()
    const tokens = currentTokens()
    const groups = [...new Set(items.map((item) => item.group))]

    const counts = new Map()
    const dirtyByGroup = new Map()
    let totalMatched = 0
    let totalDirty = 0
    for (const item of items) {
      const dirty = isKeyDirty(item)
      if (dirty) {
        totalDirty++
        dirtyByGroup.set(item.group, (dirtyByGroup.get(item.group) || 0) + 1)
      }
      if (matchesSearch(item, tokens)) {
        totalMatched++
        counts.set(item.group, (counts.get(item.group) || 0) + 1)
      }
    }

    const entries = [
      { name: '全部', label: '全部分组', count: totalMatched, dirty: totalDirty },
      ...groups.map((g) => ({
        name: g,
        label: g,
        count: counts.get(g) || 0,
        dirty: dirtyByGroup.get(g) || 0,
      })),
    ]

    for (const entry of entries) {
      const active = activeGroup === entry.name
      const btn = el(
        'button',
        null,
        'p-report-btn p-set-nav-btn' + (active ? ' is-active' : ''),
      )
      btn.type = 'button'
      btn.setAttribute('aria-pressed', String(active))
      btn.dataset.group = entry.name
      const labelSpan = el('span', entry.label, 'p-set-nav-label')
      const countSpan = el('span', String(entry.count), 'p-set-nav-count')
      btn.append(labelSpan)
      if (entry.dirty > 0) {
        const dot = el('span', String(entry.dirty), 'p-set-nav-dirty')
        dot.title = `${entry.dirty} 项待保存`
        btn.append(dot)
      }
      btn.append(countSpan)
      btn.onclick = () => {
        if (activeGroup === entry.name) return
        activeGroup = entry.name
        renderNav()
        renderGroups()
      }
      navAside.append(btn)
    }
  }

  function syncRowVisual(key) {
    const ref = rowRefs.get(key)
    if (!ref) return
    const { item } = ref

    const isReset = resets.has(key)
    const isDirty = isKeyDirty(item)
    const errText = fieldErrors.get(key) || ''

    ref.row.classList.toggle('is-dirty', isDirty)
    ref.row.classList.toggle('is-reset', isReset)
    ref.row.classList.toggle('is-invalid', Boolean(errText))

    // Update dynamic status badge (edited / pending reset)
    ref.stateBadgeSlot.replaceChildren()
    if (isReset) {
      ref.stateBadgeSlot.append(badge('待恢复默认', 'warn'))
    } else if (isDirty) {
      ref.stateBadgeSlot.append(badge('已修改', 'pending'))
    }

    // Update control disabled & aria-invalid state
    const disabled = !item.editable || isReset || saving
    ref.control.disabled = disabled
    if (errText) {
      ref.control.setAttribute('aria-invalid', 'true')
    } else {
      ref.control.removeAttribute('aria-invalid')
    }

    // Sync checkbox label text if boolean
    if (ref.checkText) {
      ref.checkText.textContent = ref.control.checked ? '已启用' : '已关闭'
    }

    // Update per-item restore button
    if (ref.resetBtn) {
      ref.resetBtn.disabled = saving
      ref.resetBtn.textContent = isReset ? '撤销恢复' : '恢复默认'
      ref.resetBtn.setAttribute('aria-pressed', String(isReset))
    }

    // Inline error
    ref.errorEl.textContent = errText
    ref.errorEl.hidden = !errText
  }

  function buildRow(item) {
    const meta = SETTING_META[item.key]
    const mode = MODE_INFO[item.mode]
    const editable = Boolean(item.editable)
    const opts = meta.options
    const inputId = 'set-input-' + item.key
    const titleId = 'set-title-' + item.key
    const descId = 'set-desc-' + item.key
    const reasonId = 'set-reason-' + item.key
    const errorId = 'set-err-' + item.key

    const row = el('div', null, 'p-set-row' + (editable ? '' : ' is-readonly'))
    row.dataset.settingKey = item.key
    row.dataset.mode = item.mode

    // Left column: info
    const info = el('div', null, 'p-set-info')
    const head = el('div', null, 'p-set-row-head')

    let titleNode
    if (item.type === 'boolean') {
      titleNode = el('span', meta.label, 'p-set-label')
      titleNode.id = titleId
    } else {
      titleNode = el('label', meta.label, 'p-set-label')
      titleNode.htmlFor = inputId
      titleNode.id = titleId
    }
    head.append(titleNode, el('code', item.key, 'p-set-key'))

    const badges = el('div', null, 'p-set-badges')
    badges.append(badge(mode.label, mode.tone, item.mode === 'live'))
    if (item.overridden) {
      badges.append(badge('已覆盖', 'pending'))
    }
    const stateBadgeSlot = el('span', null, 'p-set-state-slot')
    badges.append(stateBadgeSlot)
    head.append(badges)

    const desc = el('p', meta.desc, 'p-set-desc')
    desc.id = descId

    const rangeLine = el('p', '范围：' + formatRange(item, meta), 'p-set-range')
    info.append(head, desc, rangeLine)

    // Right column: control + actions + reason/error
    const ctrlCol = el('div', null, 'p-set-ctrl-col')
    const ctrlRow = el('div', null, 'p-set-ctrl-row')

    rangeLine.id = 'set-range-' + item.key
    const describedBy = [descId, rangeLine.id]
    if (!editable) describedBy.push(reasonId)
    describedBy.push(errorId)

    let control
    let checkText = null
    const currentVal = drafts.has(item.key)
      ? drafts.get(item.key)
      : normalizeServerValue(item)

    if (item.type === 'boolean') {
      const checkLabel = el('label', null, 'p-check p-set-check')
      checkLabel.htmlFor = inputId
      control = el('input')
      control.type = 'checkbox'
      control.id = inputId
      control.name = item.key
      control.checked = Boolean(currentVal)
      control.setAttribute('aria-labelledby', titleId)
      control.setAttribute('aria-describedby', describedBy.join(' '))
      checkText = el(
        'span',
        control.checked ? '已启用' : '已关闭',
        'p-set-check-text',
      )
      checkLabel.append(control, checkText)
      ctrlRow.append(checkLabel)
    } else if (opts) {
      const selectWrap = el('div', null, 'p-select-wrap p-set-select-wrap')
      control = el('select', null, 'p-select')
      control.id = inputId
      control.name = item.key
      control.setAttribute('aria-describedby', describedBy.join(' '))
      const valStr = String(currentVal ?? '')
      const values = new Set(opts)
      for (const opt of opts) {
        control.add(new Option(opt, opt))
      }
      if (valStr && !values.has(valStr)) {
        control.add(new Option(valStr, valStr))
      }
      control.value = valStr
      selectWrap.append(control, icon('chevron', 'p-select-caret'))
      ctrlRow.append(selectWrap)
    } else {
      control = el(
        'input',
        null,
        'p-input p-set-input' +
          (item.mode === 'secret' ? ' p-set-secret-input' : ''),
      )
      control.id = inputId
      control.name = item.key
      control.setAttribute('aria-describedby', describedBy.join(' '))
      if (item.type === 'integer' || item.type === 'number') {
        control.type = 'number'
        control.step = item.type === 'integer' ? '1' : 'any'
        control.inputMode = item.type === 'integer' ? 'numeric' : 'decimal'
        if (item.min != null) control.min = String(item.min)
        if (item.max != null) control.max = String(item.max)
      } else {
        control.type = 'text'
        control.setAttribute('autocorrect', 'off')
        control.setAttribute('autocapitalize', 'none')
        control.spellcheck = false
        if (item.mode === 'secret') {
          control.autocomplete = 'off'
          control.placeholder = '未设置'
        } else {
          control.placeholder = '未设置'
        }
      }
      control.value = String(currentVal ?? '')
      ctrlRow.append(control)
    }

    if (editable) {
      const isBoolean = item.type === 'boolean'
      control.addEventListener(isBoolean || opts ? 'change' : 'input', () => {
        setBanner('')
        const raw = isBoolean ? control.checked : control.value
        const result = evaluateDraft(item, raw)
        if (result.changed) drafts.set(item.key, raw)
        else drafts.delete(item.key)
        if (result.ok) fieldErrors.delete(item.key)
        else if (fieldErrors.has(item.key)) fieldErrors.set(item.key, result.error)
        syncRowVisual(item.key)
        updateToolbarState()
        renderNav()
      })
      control.addEventListener('blur', () => {
        if (!drafts.has(item.key)) return
        const result = evaluateDraft(item, drafts.get(item.key))
        if (!result.ok) fieldErrors.set(item.key, result.error)
        syncRowVisual(item.key)
      })
    }

    // Per-item restore default button (only when editable && overridden)
    let resetBtn = null
    if (editable && item.overridden) {
      resetBtn = el('button', '恢复默认', 'p-btn p-btn-sm p-set-reset-btn')
      resetBtn.type = 'button'
      resetBtn.setAttribute('aria-describedby', titleId)
      resetBtn.onclick = () => {
        if (saving) return
        setBanner('')
        if (resets.has(item.key)) {
          resets.delete(item.key)
        } else {
          resets.add(item.key)
          drafts.delete(item.key)
          fieldErrors.delete(item.key)
          // Visually restore server value while marked pending reset
          if (item.type === 'boolean') {
            control.checked = Boolean(item.value)
          } else {
            control.value = normalizeServerValue(item)
          }
        }
        syncRowVisual(item.key)
        updateToolbarState()
        renderNav()
      }
      ctrlRow.append(resetBtn)
    }

    ctrlCol.append(ctrlRow)

    // Inline error element
    const errorEl = el('p', '', 'p-set-field-error')
    errorEl.id = errorId
    errorEl.hidden = true
    ctrlCol.append(errorEl)

    // Disabled reason & credential page jump
    if (!editable) {
      const reasonWrap = el('div', null, 'p-set-reason-row')
      const reasonText = el(
        'span',
        mode.reason,
        'p-set-reason',
      )
      reasonText.id = reasonId
      reasonWrap.append(reasonText)
      if (item.mode === 'credential') {
        const jumpBtn = el('button', null, 'p-btn p-btn-sm p-set-jump-btn')
        jumpBtn.type = 'button'
        jumpBtn.append(
          document.createTextNode('前往凭据页'),
          icon('arrow', 'p-icon p-icon-sm'),
        )
        jumpBtn.onclick = () => show('凭据')
        reasonWrap.append(jumpBtn)
      }
      ctrlCol.append(reasonWrap)
    }

    row.append(info, ctrlCol)
    rowRefs.set(item.key, {
      item,
      row,
      control,
      checkText,
      stateBadgeSlot,
      resetBtn,
      errorEl,
    })
    syncRowVisual(item.key)
    return row
  }

  function renderGroups() {
    rowRefs.clear()
    listHost.replaceChildren()

    if (loading) {
      listHost.append(el('p', '正在读取服务参数…', 'p-panel p-empty'))
      return
    }

    const tokens = currentTokens()
    const groups = [...new Set(items.map((item) => item.group))]
    const targetGroups =
      activeGroup === '全部' ? groups : groups.filter((g) => g === activeGroup)

    let shownTotal = 0
    for (const groupName of targetGroups) {
      const groupItems = items.filter(
        (x) => x.group === groupName && matchesSearch(x, tokens),
      )
      if (groupItems.length === 0) continue
      shownTotal += groupItems.length

      const section = el('section', null, 'p-panel p-set-group')
      section.dataset.group = groupName

      const head = el('div', null, 'p-panel-head')
      head.append(el('h2', groupName))
      const editableCount = groupItems.filter((x) => x.editable).length
      const metaLabel =
        editableCount > 0
          ? `${groupItems.length} 项 · ${editableCount} 项可编辑`
          : `${groupItems.length} 项`
      head.append(el('span', metaLabel, 'p-panel-meta'))
      section.append(head)

      const list = el('div', null, 'p-set-list')
      for (const item of groupItems) {
        list.append(buildRow(item))
      }
      section.append(list)
      listHost.append(section)
    }

    if (shownTotal === 0) {
      const emptyBox = el('div', null, 'p-panel p-set-empty')
      const allMatched = items.filter((x) => matchesSearch(x, tokens)).length
      if (activeGroup !== '全部' && allMatched > 0) {
        emptyBox.append(
          el(
            'p',
            `当前分组「${activeGroup}」下无匹配参数（全部分组共有 ${allMatched} 项匹配）。`,
          ),
        )
        const showAllBtn = el('button', '查看全部分组', 'p-btn p-btn-sm')
        showAllBtn.type = 'button'
        showAllBtn.onclick = () => {
          activeGroup = '全部'
          renderNav()
          renderGroups()
        }
        emptyBox.append(showAllBtn)
      } else {
        emptyBox.append(el('p', '未找到匹配的服务参数。'))
        if (searchQuery || onlyEditable || activeGroup !== '全部') {
          const clearBtn = el('button', '清空筛选', 'p-btn p-btn-sm')
          clearBtn.type = 'button'
          clearBtn.onclick = () => {
            searchQuery = ''
            searchInput.value = ''
            searchClear.hidden = true
            onlyEditable = false
            editableFilterInput.checked = false
            activeGroup = '全部'
            renderNav()
            renderGroups()
            searchInput.focus()
          }
          emptyBox.append(clearBtn)
        }
      }
      listHost.append(emptyBox)
    }
  }

  function renderAll() {
    updateToolbarState()
    renderNav()
    renderGroups()
  }

  function cancelEdits() {
    drafts.clear()
    resets.clear()
    fieldErrors.clear()
    setBanner('')
    renderAll()
  }

  async function saveChanges() {
    if (saving) return
    const { patch, invalid, dirtyCount } = collectChanges()
    if (dirtyCount === 0) return

    if (invalid.length > 0) {
      for (const { item, error } of invalid) {
        fieldErrors.set(item.key, error)
        syncRowVisual(item.key)
      }
      const first = invalid[0]
      const firstMeta = SETTING_META[first.item.key]
      setBanner(
        `有 ${invalid.length} 项参数未通过校验：${firstMeta.label}（${first.item.key}）${first.error}`,
        true,
      )
      const ref = rowRefs.get(first.item.key)
      if (ref?.control && !ref.control.disabled) {
        ref.control.focus()
      } else {
        // Reveal hidden invalid item by clearing filter/group so user can fix it
        activeGroup = first.item.group
        searchQuery = ''
        searchInput.value = ''
        searchClear.hidden = true
        onlyEditable = false
        editableFilterInput.checked = false
        renderNav()
        renderGroups()
        rowRefs.get(first.item.key)?.control?.focus()
      }
      return
    }

    revision++ // Ignore refreshes started before this write.
    saving = true
    setBanner('')
    updateToolbarState()
    for (const key of rowRefs.keys()) syncRowVisual(key)

    try {
      const data = await request('settings', patch, 'PATCH')
      if (!root.isConnected) return
      saving = false
      items = data.settings
      drafts.clear()
      resets.clear()
      fieldErrors.clear()
      const savedCount = Object.keys(patch).length
      setBanner(`已保存 ${savedCount} 项设置并生效`, false)
      renderAll()
    } catch (e) {
      if (!root.isConnected) return
      saving = false
      // Keep user's drafts & resets intact so nothing is lost on failure
      setBanner(e.message || '保存设置失败', true)
      updateToolbarState()
      for (const key of rowRefs.keys()) syncRowVisual(key)
    }
  }

  async function load() {
    if (saving) return
    const current = ++revision
    loading = items.length === 0
    if (loading) renderAll()
    try {
      const data = await request('settings')
      if (!root.isConnected || current !== revision) return
      items = data.settings
      // Refresh keeps unsaved edits unless the field is now read-only.
      for (const item of items) {
        if (!item.editable) {
          drafts.delete(item.key)
          fieldErrors.delete(item.key)
        }
        if (!item.editable || !item.overridden) resets.delete(item.key)
      }
      setBanner('')
    } catch (e) {
      if (!root.isConnected || current !== revision) return
      setBanner(e.message, true)
    }
    loading = false
    renderAll()
  }

  // Event wiring
  searchInput.addEventListener('input', () => {
    searchQuery = searchInput.value
    searchClear.hidden = searchQuery === ''
    renderNav()
    renderGroups()
  })

  searchInput.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && searchQuery) {
      e.preventDefault()
      searchQuery = ''
      searchInput.value = ''
      searchClear.hidden = true
      renderNav()
      renderGroups()
    }
  })

  searchClear.onclick = () => {
    searchQuery = ''
    searchInput.value = ''
    searchClear.hidden = true
    renderNav()
    renderGroups()
    searchInput.focus()
  }

  editableFilterInput.addEventListener('change', () => {
    onlyEditable = editableFilterInput.checked
    renderNav()
    renderGroups()
  })

  cancelBtn.onclick = cancelEdits

  form.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && e.isComposing) e.preventDefault()
  })

  form.addEventListener('submit', (e) => {
    e.preventDefault()
    saveChanges()
  })

  load()
  return load
}
