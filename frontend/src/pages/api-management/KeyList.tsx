import { useMemo, useRef, useState, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight, Copy, Eye, KeyRound, LoaderCircle, Search } from 'lucide-react'
import { apiScopes, displayKey, keyAppIDs, type ApiKey, type KeyCatalog } from '@/api/apiManagement'
import Pagination from '@/components/Pagination'
import { agentsPerPage, paginate } from './pagination'

export type KeyAction =
  | { kind: 'form'; key?: ApiKey }
  | { kind: 'toggle' | 'revoke'; key: ApiKey }

function keyTime(value: string) {
  return new Date(value).toLocaleString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hour12: false })
}

function AuthorizedAgents({ row, ids, names }: { row: ApiKey; ids: string[]; names: Map<string, string> }) {
  const [requestedPage, setPage] = useState(1)
  if (row.all_apps) return <>全部智能体<small>含后续发布的智能体</small></>
  if (ids.length === 1 && !row.app_scopes) return <>{names.get(ids[0]) || '已不可用'}</>

  const { items, page, pages } = paginate(ids, requestedPage, agentsPerPage)
  return <details>
    <summary>{ids.length} 个智能体</summary>
    {items.map(id => <div key={id}>{names.get(id) || '已不可用'}
      {row.app_scopes && <small>{row.app_scopes[id].join(' · ')}</small>}
    </div>)}
    <nav className="api-key-agent-pages" aria-label={row.name + ' 的授权智能体分页'}>
      <button type="button" aria-label="上一页" disabled={page === 1} onClick={() => setPage(page - 1)}><ChevronLeft size={15} /></button>
      <span aria-live="polite">{page} / {pages}</span>
      <button type="button" aria-label="下一页" disabled={page === pages} onClick={() => setPage(page + 1)}><ChevronRight size={15} /></button>
    </nav>
  </details>
}

function matchingKeys(catalog: KeyCatalog, query: string) {
  const needle = query.trim().toLowerCase()
  if (!needle) return catalog.keys
  const matchingApps = new Set(catalog.apps.filter(app => app.name.toLowerCase().includes(needle) || app.id.includes(needle)).map(app => app.id))
  return catalog.keys.filter(row => row.name.toLowerCase().includes(needle) || displayKey(row.masked_key).toLowerCase().includes(needle) ||
    (row.all_apps ? matchingApps.size > 0 || '全部智能体'.includes(needle) : keyAppIDs(row).some(id => matchingApps.has(id))))
}

export default function KeyList({ catalog, createButton, query, page: requestedPage, onChange, open, readKey, reading }: {
  catalog: KeyCatalog
  createButton: ReactNode
  query: string
  page: number
  onChange: (value: { query: string; page: number }) => void
  open: (dialog: KeyAction) => void
  readKey: (key: ApiKey, action: 'view' | 'copy') => void
  reading?: string
}) {
  const tools = useRef<HTMLDivElement>(null)
  const names = useMemo(() => new Map(catalog.apps.map(app => [app.id, app.name])), [catalog.apps])
  const rows = useMemo(() => matchingKeys(catalog, query), [catalog, query])
  const { items, page, pages } = paginate(rows, requestedPage, 10)

  function changePage(next: number) {
    onChange({ query, page: next })
    tools.current?.scrollIntoView({ block: 'nearest' })
  }

  return <>
    {catalog.keys.length > 0 && <div className="api-key-tools" ref={tools}>
      <strong>{rows.length} 个 API Key</strong>
      <label><Search size={15} /><input aria-label="搜索 Key 或智能体" type="search"
        placeholder="搜索 Key 或智能体" value={query} onChange={e => onChange({ query: e.target.value, page: 1 })} /></label>
    </div>}
    {!catalog.keys.length ? <div className="resource-empty">
      <span className="resource-icon"><KeyRound size={28} /></span><h2>还没有 API Key</h2>
      <p>建议每个外部服务使用独立的 Key，只授予必要的访问权限。</p>
      {createButton}
    </div> : !rows.length ? <p role="status">没有匹配的 API Key</p> : <div className="api-key-table">
      <table aria-label="API Keys">
        <thead><tr><th>名称</th><th>API Key</th><th>接口权限</th><th>授权智能体</th><th>最近使用</th><th>操作</th></tr></thead>
        <tbody>{items.map(row => {
          const ids = keyAppIDs(row)
          const missing = ids.some(id => !names.has(id))
          return <tr key={row.id}>
            <td><div className="api-key-name">
              <strong>{row.name}</strong>
              <span data-state={!row.issuer_valid ? 'invalid' : row.enabled ? 'on' : 'off'}>
                {!row.issuer_valid ? '已失效' : row.enabled ? '已启用' : '已停用'}
              </span>
            </div></td>
            <td data-label="API Key"><div>
              <div className="api-key-value">
                <code>{displayKey(row.masked_key)}</code>
                {row.issuer_valid && row.has_secret && row.can_reveal && <>
                  <button type="button" title="查看密钥" aria-label={'查看密钥 ' + row.name}
                    disabled={!!reading} onClick={() => readKey(row, 'view')}>
                    {reading === row.id ? <LoaderCircle className="api-key-spinner" size={15} /> : <Eye size={15} />}
                  </button>
                  <button type="button" title="复制完整密钥" aria-label={'复制完整密钥 ' + row.name}
                    disabled={!!reading} onClick={() => readKey(row, 'copy')}><Copy size={14} /></button>
                </>}
              </div>
              {row.issuer_valid && !row.has_secret && <small>旧版密钥未保留原值，无法查看或复制。</small>}
              {row.issuer_valid && row.has_secret && !row.can_reveal && <small>仅创建者可查看或复制。</small>}
              {!row.issuer_valid && <small>签发人的凭据或权限已变化，请删除并重建。</small>}
            </div></td>
            <td data-label="接口权限"><div className="api-key-scopes">
              {row.app_scopes ? '按智能体分配' : apiScopes.filter(scope => row.scopes.includes(scope.value)).map(scope =>
                <code key={scope.value} title={scope.label}>{scope.value}</code>)}
            </div></td>
            <td data-label="授权智能体"><div>
              <AuthorizedAgents key={row.revision} row={row} ids={ids} names={names} />
              {missing && row.issuer_valid && <small>含不可用的授权，请更新。</small>}
            </div></td>
            <td data-label="最近使用"><div>
              {row.last_used_at ? keyTime(row.last_used_at) : '尚未使用'}
              <small>创建于 {keyTime(row.created_at)}</small>
            </div></td>
            <td><div className="api-key-actions" role="group" aria-label={row.name + ' ' + displayKey(row.masked_key)}>
              {row.issuer_valid && <>
                <button type="button" onClick={() => open({ kind: 'form', key: row })}>编辑</button>
                <button type="button" onClick={() => open({ kind: 'toggle', key: row })} disabled={!row.enabled && missing}>
                  {row.enabled ? '停用' : '启用'}
                </button>
              </>}
              <button type="button" onClick={() => open({ kind: 'revoke', key: row })}>删除</button>
            </div></td>
          </tr>
        })}</tbody>
      </table>
    </div>}
    <nav aria-label="API Key 分页">
      <Pagination variant="inline" currentPage={page} totalPages={pages} onPageChange={changePage} />
    </nav>
  </>
}
