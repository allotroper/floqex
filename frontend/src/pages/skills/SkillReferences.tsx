import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronRight, ExternalLink } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { skillsApi, type Skill, type SkillReferences as References } from '@/api/skills'
import { agentModeLabel } from '@/utils/agentModeLabels'

export default function SkillReferences({ workspaceId, row }: { workspaceId: string; row: Skill }) {
  const [open, setOpen] = useState(false)
  const [data, setData] = useState<References>()
  const [error, setError] = useState('')
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setData(undefined)
    setError('')
    skillsApi(workspaceId).references(row, controller.signal).then(result => {
      if (!controller.signal.aborted) setData(result)
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '无法读取引用信息'))
    })
    return () => controller.abort()
  }, [workspaceId, row, open])

  return <details className="skill-file" onToggle={e => setOpen(e.currentTarget.open)}>
    <summary><ChevronRight size={14} />查看引用此技能的智能体</summary>
    <small>仅显示直接绑定此技能的已发布智能体和你自己的草稿。</small>
    {error && <p role="alert" className="error-msg">{error}</p>}
    {!data && !error && <p role="status">加载引用中…</p>}
    {data?.items.map(ref => <div className="skill-reference" key={ref.app_id}>
      {ref.owned ? <Link to={'/workspaces/' + encodeURIComponent(workspaceId) + '/apps/' + ref.app_id + '/' + ref.mode}
        target="_blank" rel="noopener noreferrer">{ref.name} <ExternalLink size={12} /></Link> : <span>{ref.name}</span>}
      <small>{agentModeLabel(ref.mode)} · {ref.published ? ref.draft ? '草稿及发布版' : '发布版' : '草稿'}</small>
    </div>)}
    {data && !data.items.length && !data.truncated && <p>暂无可见引用</p>}
    {data?.truncated && <p>仅显示部分引用，调整技能前请先核对使用情况。</p>}
  </details>
}
