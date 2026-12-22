import { createContext, useCallback, useContext, useMemo, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { ArrowLeft, ArrowRight, ChevronLeft, ChevronRight, Search } from 'lucide-react'
import { catalogApi, pageSize, systemCatalog, workspaces } from './catalogApi'
import { LoadState } from './ui'
import { useResource } from './useResource'
import './catalog.css'

type Kind = 'skills' | 'mcp'
const labels = { skills: '技能', mcp: 'MCP 工具' }
const CatalogContext = createContext<typeof systemCatalog | null>(null)

export function useCatalog() {
  const catalog = useContext(CatalogContext)
  if (!catalog) throw new Error('缺少资源管理范围')
  return {
    ...catalog,
    scopeLabel: catalog.workspace ? '工作空间' : '系统',
    audience: catalog.workspace ? '该工作空间' : '所有工作空间',
  }
}

function Directory({ kind }: { kind: Kind }) {
  const [params, setParams] = useSearchParams()
  const keyword = (params.get('keyword') ?? '').slice(0, 255)
  const requested = Number(params.get('page'))
  const page = Number.isInteger(requested) && requested > 0 && requested <= 10000000 ? requested : 1
  const load = useCallback((signal: AbortSignal) => workspaces(signal, { keyword, page }), [keyword, page])
  const { value, error, retry } = useResource(load, keyword ? 250 : 0)

  function filter(text: string, next = 1) {
    const query = new URLSearchParams({ scope: 'workspace' })
    if (text) query.set('keyword', text)
    if (next > 1) query.set('page', String(next))
    setParams(query, { replace: true })
  }

  function target(id: string, resource: Kind) {
    const query = new URLSearchParams(params)
    query.set('workspace_id', id)
    return '/' + resource + '?' + query
  }

  const resources: Kind[] = kind === 'skills' ? ['skills', 'mcp'] : ['mcp', 'skills']
  return <>
    <p>选择工作空间，管理团队技能和 MCP 工具。数量包含草稿和已停用的资源，不包含个人技能和系统资源。</p>
    <section className="panel users-panel catalog-spaces">
      <div className="catalog-filter">
        <div className="search">
          <Search size={16} />
          <input type="search" aria-label="搜索工作空间" placeholder="搜索工作空间名称或 ID" maxLength={255}
            value={keyword} onChange={e => filter(e.target.value)} />
        </div>
        {value && <small>共 {value.total} 个工作空间</small>}
      </div>
      {!value ? <LoadState error={error} retry={retry} /> : value.items.length ? <>
        <table>
          <thead><tr><th>工作空间</th><th>技能</th><th>MCP 服务</th><th>工具</th><th>操作</th></tr></thead>
          <tbody>{value.items.map(item => <tr key={item.id}>
            <td id={'space-' + item.id}><strong>{item.name || '未命名工作空间'}</strong><small>ID {item.id}</small></td>
            <td data-label="技能">{item.skill_count}</td>
            <td data-label="MCP 服务">{item.mcp_count}</td>
            <td data-label="工具">{item.tool_count}</td>
            <td><div className="actions">
              {resources.map(resource => <Link key={resource} to={target(item.id, resource)} aria-describedby={'space-' + item.id}>
                {labels[resource]}<ArrowRight size={14} />
              </Link>)}
            </div></td>
          </tr>)}</tbody>
        </table>
        <div className="pages">
          <span>第 {page} / {Math.ceil(value.total / pageSize)} 页</span>
          <button aria-label="上一页工作空间" disabled={page <= 1} onClick={() => filter(keyword, page - 1)}><ChevronLeft size={17} /></button>
          <button aria-label="下一页工作空间" disabled={page * pageSize >= value.total} onClick={() => filter(keyword, page + 1)}><ChevronRight size={17} /></button>
        </div>
      </> : <div className="empty">
        <strong>{page > 1 ? '此页已没有工作空间' : keyword ? '没有匹配的工作空间' : '暂无工作空间'}</strong>
        {page > 1 ? <button onClick={() => filter(keyword)}>返回第一页</button> :
          keyword && <button onClick={() => filter('')}>清除搜索</button>}
      </div>}
    </section>
  </>
}

function Workspace({ id, kind, children }: { id: string; kind: Kind; children: ReactNode }) {
  const [params] = useSearchParams()
  const load = useCallback((signal: AbortSignal) => workspaces(signal, { id }), [id])
  const { value, error, retry } = useResource(load)
  const catalog = useMemo(() => value && catalogApi(value.items[0]), [value])
  const space = catalog?.workspace
  const back = new URLSearchParams(params)
  back.delete('workspace_id')
  back.set('scope', 'workspace')
  const other = kind === 'skills' ? 'mcp' : 'skills'

  return <>
    <div className="catalog-path">
      <Link to={'?' + back}><ArrowLeft size={15} />工作空间列表</Link>
      {space && <Link to={'/' + other + '?' + params}>
        管理本空间的{other === 'mcp' ? ' MCP 工具' : '技能'}<ArrowRight size={15} />
      </Link>}
    </div>
    {catalog && space ? <CatalogContext.Provider value={catalog}>
      <h2 className="catalog-workspace">{space.name || '未命名工作空间'}<small>ID {space.id}</small></h2>
      {children}
    </CatalogContext.Provider> : <LoadState error={error} retry={retry} />}
  </>
}

export function CatalogPage({ kind, children, globalSettings }: { kind: Kind; children: ReactNode; globalSettings?: ReactNode }) {
  const [params, setParams] = useSearchParams()
  const id = params.get('workspace_id')
  const local = id !== null || params.get('scope') === 'workspace'
  return <main className="content users catalog">
    <div className="heading">
      <h1>{labels[kind]}管理</h1>
      <div className="choices" role="group" aria-label="管理范围">
        <button type="button" aria-pressed={!local} onClick={() => { if (local) setParams({}) }}>系统</button>
        <button type="button" aria-pressed={local} onClick={() => { if (!local) setParams({ scope: 'workspace' }) }}>工作空间</button>
      </div>
    </div>
    {globalSettings && <CatalogContext.Provider value={systemCatalog}>{globalSettings}</CatalogContext.Provider>}
    {!local ? <CatalogContext.Provider value={systemCatalog}>{children}</CatalogContext.Provider> :
      id === null ? <Directory kind={kind} /> :
        <Workspace key={id} id={id} kind={kind}>{children}</Workspace>}
  </main>
}
