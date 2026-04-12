import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type ReleasedApp } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { formatTimeAgoLabel } from '@/utils/time'

function EnterIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M5 12h12" />
      <path d="M13 6l6 6-6 6" />
    </svg>
  )
}

export default function Plaza() {
  const { currentId } = useWorkspace()
  const [list, setList] = useState<ReleasedApp[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!currentId) {
      setLoading(false)
      return
    }
    setLoading(true)
    setError('')
    workspaceApi.getReleasedApps(currentId)
      .then(({ data }) => {
        setList(data.data?.apps ?? [])
      })
      .catch((err) => {
        setError(getApiErrorMessage(err, '加载已发布应用失败'))
      })
      .finally(() => setLoading(false))
  }, [currentId])

  if (!currentId) {
    return (
      <div className="page">
        <h1>广场</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  return (
    <div className="page">
      <h1>广场</h1>
      <p className="text-muted">当前工作空间下已发布的智能体</p>
      {loading ? (
        <p>加载中...</p>
      ) : error ? (
        <div className="error-msg">{error}</div>
      ) : list.length === 0 ? (
        <div className="plaza-empty">
          <div className="plaza-empty__title">暂无已发布智能体</div>
          <div className="plaza-empty__desc">请先在智能体中点击发布。</div>
        </div>
      ) : (
        <>
          <div className="entry-grid">
            {list.map((item) => {
              const isHarness = item.mode === 'harness'
              const detailPath = `/plaza/apps/${item.app_id}/chat`
              const timeAgo = formatTimeAgoLabel(item.last_release_at)
              const releaseText = timeAgo ? `发布于 ${timeAgo}${timeAgo === '刚刚' ? '' : '前'}` : '未记录发布时间'
              const creatorName = (item.creator_name ?? '').trim()
              const creatorReleaseText = creatorName ? `${creatorName} · ${releaseText}` : releaseText
              return (
                <Link key={item.id} to={detailPath} className="entry-card">
                  <div className="entry-card-body">
                    <div className="entry-card-title-row">
                      <div className="entry-card-title">{item.name || item.app_id}</div>
                      <span className={`entry-agent-type-tag ${isHarness ? 'entry-agent-type-tag--harness' : 'entry-agent-type-tag--workflow'}`}>
                        {isHarness ? 'Harness' : '工作流'}
                      </span>
                    </div>
                    <div className="entry-card-meta">
                      <div className="entry-card-subtitle plaza-card-description">
                        {item.description?.trim() ? item.description : '暂无描述'}
                      </div>
                      <div className="entry-card-subtitle entry-card-subtitle--muted">{creatorReleaseText}</div>
                    </div>
                  </div>
                  <span className="entry-enter-icon" aria-hidden="true">
                    <EnterIcon />
                  </span>
                </Link>
              )
            })}
          </div>
        </>
      )}
    </div>
  )
}

