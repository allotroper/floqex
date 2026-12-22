import { Layers, MessageSquare, UserRound } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'

const scopeLabels: Record<string, string> = {
  memory: '应用记忆',
  short_term: '短期（旧）',
  long_term: '长期（旧）',
}

export function MemoryScope({ scope }: { scope?: string }) {
  const { user } = useAuth()
  const personal = scope?.startsWith('user:')
  // 个人作用域对应登录用户，会话的 source_id 不能用于匹配用户。
  const owner = user?.id && scope === `user:${user.id}` ? user.name?.trim() : ''
  const label = personal ? owner || '个人记忆' : scope ? scopeLabels[scope] ?? scope : '—'
  const Icon = personal ? UserRound : Layers

  return (
    <span className="mem-scope" title={label}>
      <Icon size={16} aria-hidden />
      <span>{label}</span>
    </span>
  )
}

export function MemorySource({ type }: { type?: string }) {
  return (
    <span className="mem-source">
      {type === 'conversation' ? <><MessageSquare size={14} aria-hidden />会话</>
        : type === 'user' ? <><UserRound size={14} aria-hidden />用户</>
        : type || '—'}
    </span>
  )
}

const dateFormat = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})

export function MemoryTime({ value }: { value?: string }) {
  if (!value) return <>—</>
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return <>{value}</>
  return <time dateTime={value} title={date.toLocaleString()}>{dateFormat.format(date)}</time>
}
