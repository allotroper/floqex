import { useEffect, useId, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight, KeyRound, ListFilter, RefreshCw, Search } from 'lucide-react'
import { debugRequest, type DebugEndpoint } from '@/api/apiDebug'
import { emptyParams, operations } from './operations'

const category = {
  run: '智能体', list: '智能体',
  result: '运行与审批', decide: '运行与审批',
} as const satisfies Record<DebugEndpoint, string>
type Category = typeof category[DebugEndpoint]

const groups = [...new Set(Object.values(category))].map(name => ({
  name,
  items: operations.filter(op => category[op.id] === name).map(op => {
    const { method, path } = debugRequest(op.id, emptyParams)
    const keywords = [op.title, op.summary, op.id, op.scope, method, path].join(' ').toLowerCase()
    return { ...op, method, path, keywords }
  }),
}))

interface Selection {
  id: DebugEndpoint
  busy: boolean
  select: (id: DebugEndpoint) => void
}

// A short desktop window can scroll the sidebar independently. On mobile
// leave the page at the request form or result that triggered the jump.
function revealSelection(button: HTMLButtonElement | null) {
  const sidebar = button?.closest('.api-directory')
  if (sidebar && sidebar.scrollHeight > sidebar.clientHeight) button?.scrollIntoView({ block: 'nearest' })
}

export function DirectoryGroups({ id, busy, select, search, collapsed, toggle }: Selection & {
  search: string
  collapsed: Category[]
  toggle: (name: Category) => void
}) {
  const prefix = useId()
  const query = search.trim().toLowerCase()
  const matches = groups.map(({ name, items }) => ({
    name, items: items.filter(item => name === query || item.keywords.includes(query)),
  })).filter(group => group.items.length)

  return <nav aria-label="接口列表">
    {matches.map(({ name, items }) => {
      const expanded = !collapsed.includes(name)
      const panel = prefix + name
      return <div className="api-directory-group" key={name}>
        <button type="button" aria-expanded={expanded} aria-controls={panel} onClick={() => toggle(name)}>
          <ChevronRight size={15} aria-hidden />{name}<small aria-hidden>{items.length}</small>
        </button>
        <div id={panel} hidden={!expanded}>
          {items.map(item => <button key={item.id} type="button" title={item.method + ' ' + item.path}
            ref={expanded && id === item.id ? revealSelection : undefined}
            aria-pressed={id === item.id} disabled={busy} onClick={() => select(item.id)}>
            <span className="api-method" data-method={item.method}>{item.method}</span>{item.title}
          </button>)}
        </div>
      </div>
    })}
    {!matches.length && <p role="status">没有匹配的接口</p>}
  </nav>
}

export default function ApiDirectory({ id, busy, select, reload }: Selection & { reload: () => void }) {
  const [search, setSearch] = useState('')
  const [collapsed, setCollapsed] = useState<Category[]>([])
  const [searchCollapsed, setSearchCollapsed] = useState<Category[]>([])
  const searching = !!search.trim()
  const localChoice = useRef(id)

  // A jump from a run result can target a filtered-out or collapsed group.
  useEffect(() => {
    if (localChoice.current === id) return
    localChoice.current = id
    setSearch('')
    setCollapsed(prev => prev.filter(name => name !== category[id]))
  }, [id])

  function toggle(name: Category) {
    const update = searching ? setSearchCollapsed : setCollapsed
    update(prev => prev.includes(name) ? prev.filter(value => value !== name) : [...prev, name])
  }

  return <aside className="api-directory">
    <header>
      <h2><ListFilter size={18} aria-hidden />接口列表</h2>
      <button type="button" className="api-icon" aria-label="刷新 API 管理" title="刷新接口和授权，清空调试内容"
        disabled={busy} onClick={reload}><RefreshCw size={16} /></button>
    </header>
    <label className="api-search"><Search size={15} aria-hidden />
      <input type="search" aria-label="搜索接口" placeholder="搜索接口或路径" value={search}
        onChange={event => { setSearch(event.target.value); setSearchCollapsed([]) }} />
    </label>
    <DirectoryGroups id={id} busy={busy} search={search} collapsed={searching ? searchCollapsed : collapsed}
      toggle={toggle} select={next => { localChoice.current = next; select(next) }} />
    <Link to="/api-management"><KeyRound size={15} aria-hidden />API Keys</Link>
  </aside>
}
