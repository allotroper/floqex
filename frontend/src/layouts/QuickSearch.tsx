import { useState, type KeyboardEvent } from 'react'
import { Bot, ClipboardCheck, CornerDownLeft, Search, UserPlus } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { actions, pages } from './navigation'

const join = { to: '/workspace', title: '通过邀请码加入', icon: UserPlus, state: { openJoin: true } }
const harness = { to: '/apps', title: '创建 Harness 智能体', icon: Bot, state: { openCreate: 'harness' } }
const approvals = { to: '/mcp/approvals', title: 'MCP 工具审批', icon: ClipboardCheck }

export default function QuickSearch({ hasWorkspace, close }: { hasWorkspace: boolean; close: () => void }) {
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState(0)
  const navigate = useNavigate()
  const options = [
    ...(hasWorkspace ? [...actions, harness, approvals] : []),
    ...pages,
    join,
  ].filter(item => {
    const keywords = item.to === '/skills' ? '技能 skills' : item.title
    return keywords.toLowerCase().includes(query.trim().toLowerCase())
  })

  function choose(index: number) {
    const item = options[index]
    if (!item) return
    close()
    navigate(item.to, { state: 'state' in item ? item.state : undefined })
  }

  function onKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing || !options.length) return
    if (event.key === 'Enter') {
      choose(selected)
    } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      const next = (selected + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
      setSelected(next)
      document.getElementById('search-result-' + next)?.scrollIntoView({ block: 'nearest' })
    }
  }

  return (
    <div className="quick-search">
      <div className="quick-search-input">
        <Search size={20} />
        <input
          autoFocus
          role="combobox"
          aria-label="搜索页面与操作"
          aria-controls="search-results"
          aria-expanded="true"
          aria-activedescendant={options.length ? 'search-result-' + selected : undefined}
          placeholder="搜索页面与操作"
          value={query}
          onKeyDown={onKeyDown}
          onChange={event => { setQuery(event.target.value); setSelected(0) }}
        />
        <button type="button" onClick={close} aria-label="关闭搜索">Esc</button>
      </div>
      <div id="search-results" role="listbox" aria-label="搜索结果">
        {options.map(({ title, icon: Icon }, index) => (
          <button
            type="button"
            role="option"
            id={'search-result-' + index}
            aria-selected={selected === index}
            tabIndex={-1}
            key={title}
            onClick={() => choose(index)}
            onMouseMove={() => setSelected(index)}
          >
            <Icon size={18} />
            {title}
            {selected === index && <CornerDownLeft size={16} />}
          </button>
        ))}
        {!options.length && <p>没有匹配的页面或操作</p>}
      </div>
    </div>
  )
}
