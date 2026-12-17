import { useEffect, useState } from 'react'
import { useParams, Link, Navigate } from 'react-router-dom'
import { workspaceApi } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'

export default function AppDetail() {
  const { workspaceId = '', appId = '' } = useParams()
  const [resolved, setResolved] = useState({ workspace: '', app: '', mode: '', error: '' })

  useEffect(() => {
    let ignore = false
    workspaceApi.getApp(workspaceId, appId).then(({ data }) => {
      const app = data.data
      if (ignore) return
      if (app?.id !== appId || app.workspace_id !== workspaceId) throw new Error('未找到此智能体')
      setResolved({ workspace: workspaceId, app: appId, mode: app.mode === 'harness' ? 'harness' : 'workflow', error: '' })
    }).catch(e => {
      if (!ignore) setResolved({ workspace: workspaceId, app: appId, mode: '', error: getApiErrorMessage(e, '加载智能体失败') })
    })
    return () => { ignore = true }
  }, [workspaceId, appId])

  const current = resolved.workspace === workspaceId && resolved.app === appId
  if (current && resolved.mode) return <Navigate to={resolved.mode} replace />
  return (
    <div className="page">
      <Link to="/apps" className="back-link">← 返回智能体</Link>
      <p role="status">{current && resolved.error || '加载智能体…'}</p>
    </div>
  )
}
