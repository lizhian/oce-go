// Shared by the standalone panel and the local Vue build. The host supplies
// its authenticated request function. Only static markup goes into innerHTML.
const states = {
  ready: '已就绪',
  pending: '待索引',
  error: '失败',
  missing: '缺失',
  skipped: '已跳过',
  path_pending: '路径待补',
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
const fmt = (n) => n.toLocaleString('zh-CN')
const endpoint = (w) => 'workspaces/' + encodeURIComponent(w.chain)

export function workspaceIndex(host, request) {
  const root = node('div', undefined, 'ws-index')
  host.replaceChildren(root)
  root.innerHTML = `<div class="ws-filters">
 <label>项目<select name="project"></select></label>
 <label>分支<select name="branch"></select></label>
 <label>Worktree 路径<input type="search" name="worktree" placeholder="输入路径或目录名"></label>
 <button type="button">重置</button></div>
 <div class="ws-note" role="status"></div>
 <div class="ws-list"></div>
 <p class="ws-foot">每条记录对应一条 checkpoint 链，展示最后一次同步后的成员。旧客户端不发送 Git 信息，可手动关联。切换分支并复用同一链时，不保留旧分支快照。</p>`
  const [project, branch] = root.querySelectorAll('select')
  const path = root.querySelector('input'),
    note = root.querySelector('.ws-note'),
    list = root.querySelector('.ws-list')
  let rows = [],
    selected = '',
    mode = '',
    epoch = 0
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
  function render() {
    const subset = rows.filter(
      (w) => !project.value || ':' + w.project === project.value,
    )
    options(
      branch,
      subset.map((w) => w.branch),
      '全部分支',
    )
    const term = path.value.trim().toLowerCase()
    const matches = subset.filter(
      (w) =>
        (!branch.value || ':' + w.branch === branch.value) &&
        w.worktree.toLowerCase().includes(term),
    )
    note.textContent = `显示 ${fmt(matches.length)} / ${fmt(rows.length)} 个工作区`
    list.replaceChildren()
    if (!matches.length)
      list.append(
        node(
          'div',
          rows.length
            ? '没有匹配的工作区，请调整筛选条件。'
            : '暂无工作区，客户端完成首次同步后会在此显示。',
          'ws-empty',
        ),
      )
    for (const w of matches) {
      const card = node('section', undefined, 'ws-card')
      const heading = node('div', undefined, 'ws-row')
      heading.append(
        node('strong', w.project || '未关联项目'),
        node('span', w.branch || '未标注分支', 'ws-branch'),
      )
      if (w.bound_version && w.bound_version !== w.version)
        heading.append(node('span', '标识待确认', 'ws-warn'))
      const actions = node('div', undefined, 'ws-actions')
      const active = selected === w.chain
      function toggle(next) {
        mode = active && mode === next ? '' : next
        selected = mode ? w.chain : ''
        render()
      }
      actions.append(
        button('编辑标识', () => toggle('edit')),
        button(
          active && mode === 'files' ? '收起文件' : '查看文件',
          () => toggle('files'),
          'ws-primary',
        ),
      )
      heading.append(actions)
      card.append(
        heading,
        node('div', w.worktree || '未标注 worktree 路径', 'ws-path'),
      )
      const counts = node('div', undefined, 'ws-counts')
      for (const [label, value] of Object.entries({
        文件: w.total,
        代码块: w.chunks,
        已就绪: w.ready,
        待索引: w.pending,
        失败: w.failed,
        缺失: w.missing,
        已跳过: w.skipped,
        路径待补: w.path_pending,
      })) {
        const cell = node('div', label)
        cell.append(
          node(
            'b',
            fmt(value),
            value && ['失败', '缺失', '路径待补'].includes(label)
              ? 'ws-warn'
              : '',
          ),
        )
        counts.append(cell)
      }
      card.append(counts)
      const meta = node('div', undefined, 'ws-meta')
      const time = new Date(w.updated).toLocaleString('zh-CN', {
        hour12: false,
      })
      meta.append(
        node('span', '最后同步 ' + time),
        node('code', w.chain + ':' + w.version),
      )
      card.append(meta)
      list.append(card)
      if (active && mode === 'edit') edit(card, w)
      if (active && mode === 'files') files(card, w, request)
    }
  }
  function reset() {
    project.value = branch.value = path.value = selected = mode = ''
    render()
  }
  function edit(card, w) {
    const form = node('form', undefined, 'ws-edit')
    form.innerHTML = `<label>项目<input name="project" maxlength="256"></label>
  <label>分支<input name="branch" maxlength="512"></label>
  <label>Worktree 路径<input name="worktree" maxlength="4096"></label>
  <div class="ws-actions"><button type="button">取消</button><button class="ws-primary">保存</button></div>
  <div class="ws-hint" role="status">只更新标识，不修改文件、检索范围或同步时间。路径仅作展示。</div>`
    for (const field of form.querySelectorAll('input'))
      field.value = w[field.name]
    form.querySelector('button').onclick = () => {
      mode = selected = ''
      render()
    }
    const save = form.querySelector('.ws-primary')
    form.onsubmit = async (event) => {
      event.preventDefault()
      save.disabled = true
      const hint = form.querySelector('.ws-hint')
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
        selected = mode = project.value = branch.value = path.value = ''
        await refresh()
      } catch (e) {
        hint.textContent = e.message
        save.disabled = false
      }
    }
    card.append(form)
  }
  async function refresh() {
    const id = ++epoch
    note.textContent = '正在读取索引…'
    try {
      const data = await request('workspaces')
      if (id !== epoch) return
      rows = data.workspaces
      options(
        project,
        rows.map((w) => w.project),
        '全部项目',
      )
      render()
    } catch (e) {
      if (id === epoch) note.textContent = e.message
    }
  }
  root.querySelector('button').onclick = reset
  project.onchange = () => {
    branch.value = ''
    render()
  }
  branch.onchange = path.oninput = render
  refresh()
  return refresh
}

function files(card, w, request) {
  const box = node('div', undefined, 'ws-files')
  box.innerHTML = `<form class="ws-row"><input type="search" aria-label="文件路径" placeholder="搜索文件路径" maxlength="4096">
 <select aria-label="文件状态"><option value="">全部状态</option></select><button>搜索</button></form>
 <div role="status" class="ws-note"></div><div class="ws-table"></div><div class="ws-pages"></div>`
  card.append(box)
  const input = box.querySelector('input'),
    status = box.querySelector('select'),
    note = box.querySelector('.ws-note')
  const area = box.querySelector('.ws-table'),
    pages = box.querySelector('.ws-pages')
  for (const [value, label] of Object.entries(states))
    status.add(new Option(label, value))
  let epoch = 0,
    query = ''
  async function load(page) {
    const id = ++epoch
    note.textContent = '正在读取文件…'
    area.replaceChildren()
    pages.replaceChildren()
    try {
      const params = new URLSearchParams({
        status: status.value,
        q: query,
        page,
      })
      const data = await request(endpoint(w) + '/files?' + params)
      if (id !== epoch || !box.isConnected) return
      const last = Math.max(1, Math.ceil(data.total / data.page_size))
      if (page > last) return load(last)
      note.textContent = `共 ${fmt(data.total)} 个文件`
      if (!data.total) return
      const table = node('table'),
        head = table.createTHead().insertRow(),
        body = table.createTBody()
      for (const label of ['文件路径', '状态', '代码块', '重试'])
        head.append(node('th', label))
      for (const file of data.files) {
        const row = body.insertRow()
        row.insertCell().textContent = file.path || file.blob_name
        const state = row.insertCell()
        state.textContent =
          states[file.status] + (file.path_pending ? ' · 路径待补' : '')
        if (['error', 'missing'].includes(file.status))
          state.className = 'ws-warn'
        row.insertCell().textContent = fmt(file.chunks)
        row.insertCell().textContent = fmt(file.retries)
      }
      area.append(table)
      if (last > 1) {
        const prev = button('上一页', () => load(page - 1)),
          next = button('下一页', () => load(page + 1))
        prev.disabled = page === 1
        next.disabled = page === last
        pages.append(prev, node('span', page + ' / ' + last), next)
      }
    } catch (e) {
      if (id === epoch) note.textContent = e.message
    }
  }
  function search() {
    query = input.value.trim()
    load(1)
  }
  box.querySelector('form').onsubmit = (e) => {
    e.preventDefault()
    search()
  }
  status.onchange = search
  input.onsearch = search
  load(1)
}
