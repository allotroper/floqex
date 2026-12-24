import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { ArrowDownWideNarrow, LayoutGrid, Search, X, type LucideIcon } from 'lucide-react'
import Select from './Select'

const sortOptions = [
  { value: 'updated_at', label: '更新时间' },
  { value: 'created_at', label: '创建时间' },
]

interface FilterOption<T> {
  value: T
  label: string
  Icon: LucideIcon
  empty: string
  hint: string
}

export function useResourceFilters<T extends string>(
  title: string,
  param: 'mode' | 'status',
  options: readonly FilterOption<T>[],
) {
  const [params, setParams] = useSearchParams()
  const filter = options.find(item => item.value === params.get(param))
  const value = filter?.value
  const sort = params.get('sort') === 'created_at' ? 'created_at' : 'updated_at'
  const q = params.get('q')?.trim() ?? ''

  function changeFilter(key: string, nextValue?: string) {
    const next = new URLSearchParams(params)
    if (nextValue) next.set(key, nextValue)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  const toolbar = (
    <div className="resource-toolbar">
      <div className="resource-filters" role="group" aria-label={`筛选${title}${param === 'mode' ? '类型' : '状态'}`}>
        <button type="button" aria-pressed={!filter} onClick={() => changeFilter(param)}>
          <LayoutGrid size={16} aria-hidden />全部
        </button>
        {options.map(({ value: option, label, Icon }) => (
          <button type="button" key={option} aria-pressed={value === option} onClick={() => changeFilter(param, option)}>
            <Icon size={16} aria-hidden />{label}
          </button>
        ))}
      </div>
      <div className="resource-tools">
        <ResourceSearch label={`搜索${title}名称`} query={q} onSearch={text => changeFilter('q', text)} />
        <div className="resource-sort">
          <ArrowDownWideNarrow size={16} aria-hidden />
          <Select aria-label="排序方式" title="按时间从新到旧排序" options={sortOptions} value={sort}
            onChange={next => changeFilter('sort', next === 'updated_at' ? undefined : next)} />
        </div>
      </div>
    </div>
  )

  const listProps = {
    filterKey: `${value ?? 'all'}:${sort}:${q}`,
    toolbar,
    emptyState: q ? {
      Icon: Search,
      empty: `没有找到匹配的${title}`,
      hint: '试试其他名称，或清空搜索框。',
    } : filter,
  }
  return { value, sort, q, listProps } as const
}

function ResourceSearch({ label, query, onSearch }: { label: string; query: string; onSearch: (value: string) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const [value, setValue] = useState(query)
  const [composing, setComposing] = useState(false)

  // 同步外部导航，同时保留输入下一段名称前键入的空格。
  useEffect(() => { setValue(text => text.trim() === query ? text : query) }, [query])
  useEffect(() => {
    if (composing || value.trim() === query) return
    const timer = window.setTimeout(() => onSearch(value.trim()), 250)
    return () => window.clearTimeout(timer)
  }, [value, query, composing, onSearch])

  return (
    <div className="resource-search">
      <Search size={16} aria-hidden />
      <input ref={input} type="search" placeholder={label} aria-label={label} value={value}
        onCompositionStart={() => setComposing(true)} onCompositionEnd={() => setComposing(false)}
        onChange={event => setValue(event.target.value)}
        onKeyDown={event => {
          if (event.key === 'Enter' && !composing && !event.nativeEvent.isComposing) onSearch(value.trim())
        }}
      />
      {value && (
        <button type="button" aria-label="清空搜索" onClick={() => {
          setValue('')
          onSearch('')
          input.current?.focus()
        }}><X size={15} aria-hidden /></button>
      )}
    </div>
  )
}
