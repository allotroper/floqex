import { useRef, useState } from 'react'
import { Bot, Info, Layers, Search, Workflow } from 'lucide-react'
import { apiScopes, type ReleasedAgent } from '@/api/apiManagement'
import Checkbox from '@/components/Checkbox'
import Pagination from '@/components/Pagination'
import { applicable, fullySelected, toggleRows, type GrantDraft } from './keyGrants'
import { agentsPerPage, paginate } from './pagination'

const allScopes = apiScopes.map(scope => scope.value)
const titles = {
  'agents:read': ['列出智能体', '列出'],
  'agents:run': ['调用智能体', '调用'],
  'runs:read': ['查询运行记录', '记录'],
  'runs:approve': ['确认 MCP 调用', '确认'],
}
const workspace = { id: '*', name: '全部智能体', mode: undefined }

function scopeHeading(value: keyof typeof titles, label: string) {
  const [title, compact] = titles[value]
  return <span className="api-grant-title" title={label}><span>{title}</span><span>{compact}</span></span>
}

export default function KeyPermissions({ apps, draft, busy, onChange }: {
  apps: ReleasedAgent[]
  draft: GrantDraft
  busy: boolean
  onChange: (draft: GrantDraft) => void
}) {
  const { allApps, scopes, rows } = draft
  const [query, setQuery] = useState('')
  const [requestedPage, setRequestedPage] = useState(1)
  const grid = useRef<HTMLDivElement>(null)
  const filter = query.trim().toLowerCase()
  const matches: (ReleasedAgent | typeof workspace)[] = allApps ? [workspace]
    : apps.filter(app => app.name.toLowerCase().includes(filter) || app.id.includes(filter))
  const { items, page, pages } = paginate(matches, requestedPage, agentsPerPage)
  // Only the displayed rows are paged. Bulk actions span the entire filtered result.
  const grants = allApps ? { [workspace.id]: scopes } : rows
  const full = fullySelected(grants, matches, allScopes)

  function changePage(next: number) {
    if (busy) return
    setRequestedPage(next)
    grid.current?.scrollTo(0, 0)
  }

  function toggle(targets: typeof matches, permissions: string[]) {
    const next = toggleRows(grants, targets, permissions)
    onChange(allApps ? { ...draft, scopes: next[workspace.id] ?? [] } : { ...draft, rows: next })
  }

  return <div className="api-grants">
    <div className="api-grant-toolbar">
      <span>访问范围</span>
      <div className="api-key-range" role="radiogroup" aria-label="智能体访问范围">
        {[true, false].map(all => <label key={String(all)}>
          <input type="radio" name="range" checked={allApps === all} disabled={busy} onChange={() => {
            changePage(1)
            onChange({ ...draft, allApps: all })
          }} />
          {all ? '全部智能体' : '指定智能体'}
        </label>)}
      </div>
      {allApps ? <small>已发布 {apps.length} 个</small> : <div className="api-key-filter">
        <label><Search size={15} aria-hidden="true" />
          <input aria-label="搜索智能体" type="search" placeholder="搜索名称或 ID"
            onKeyDown={e => { if (e.key === 'Enter') e.preventDefault() }}
            value={query} onChange={e => { setQuery(e.target.value); changePage(1) }} disabled={busy} />
        </label>
        <button type="button" disabled={busy || !matches.length} onClick={() => toggle(matches, allScopes)}>
          {filter ? (full ? '取消全选结果' : '全选结果') : (full ? '取消全选' : '全选权限')}
        </button>
      </div>}
    </div>
    <div className="api-grant-grid" ref={grid}>
      <table aria-label="智能体接口权限">
        <thead><tr>
          <th scope="col">授权智能体{!allApps && <small>已选 {Object.keys(rows).length} / {apps.length}</small>}</th>
          {apiScopes.map(({ value, label }) => {
            const targets = matches.filter(app => applicable(app, value))
            const count = targets.filter(app => grants[app.id]?.includes(value)).length
            const title = scopeHeading(value, label)
            return <th scope="col" key={value}>
              {allApps ? title : <Checkbox checked={!!count && count === targets.length} indeterminate={count > 0 && count < targets.length}
                disabled={busy || !targets.length} onChange={() => toggle(targets, [value])}
                label={<><span className="api-grant-hidden">{filter ? '全选搜索结果的' : '全选'}</span>{title}</>} />}
              <code>{value}</code>
            </th>
          })}
          <th scope="col">操作</th>
        </tr></thead>
        <tbody>
          {items.map(app => {
            const selected = grants[app.id] ?? []
            const Icon = !app.mode ? Layers : app.mode === 'harness' ? Bot : Workflow
            const clear = fullySelected(grants, [app], allScopes)
            return <tr key={app.id}>
              <th scope="row">
                <div className="api-grant-agent">
                  <Icon size={18} aria-hidden="true" />
                  <div><span title={app.name}>{app.name}</span>
                    {allApps ? <small>含本空间后续发布的智能体</small> : <small title={app.id}>ID <bdi>{app.id}</bdi></small>}
                  </div>
                </div>
              </th>
              {apiScopes.map(({ value, label }) => <td key={value}>
                {applicable(app, value)
                  ? <Checkbox label={<span className="api-grant-hidden">{app.name} · {label}</span>}
                    checked={selected.includes(value)} disabled={busy} onChange={() => toggle([app], [value])} />
                  : <span title="工作流不支持 MCP 调用确认" aria-label="不适用">—</span>}
              </td>)}
              <td><button type="button" disabled={busy} onClick={() => toggle([app], allScopes)}>
                {clear ? '取消全选' : '全选'}
              </button></td>
            </tr>
          })}
          {!matches.length && <tr><td colSpan={allScopes.length + 2}>
            {apps.length ? '没有匹配的智能体' : '暂无已发布的智能体，发布后即可指定。'}
          </td></tr>}
        </tbody>
      </table>
    </div>
    {!allApps && <nav className="api-grant-pages" aria-label="智能体分页">
      {pages > 1 && <small>顶部全选和表头勾选适用于所有页</small>}
      <fieldset disabled={busy}>
        <Pagination variant="inline" currentPage={page} totalPages={pages} totalCount={matches.length} onPageChange={changePage} />
      </fieldset>
    </nav>}
    <p className="api-key-hint" role="note"><Info size={15} aria-hidden="true" />
      <span>「确认 MCP 调用」需同时勾选「调用智能体」，仅适用于本 Key 发起的 Harness 任务。管理员审批仍需在工作空间处理。</span></p>
  </div>
}
