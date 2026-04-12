import { useParams, Link } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'

export default function AppDetail() {
  const { workspaceId, appId } = useParams()
  const { currentId } = useWorkspace()

  if (currentId !== workspaceId) return null

  return (
    <div className="page">
      <Link to="/apps" className="back-link">← 返回智能体</Link>
      <h1>智能体 {appId}</h1>
      <p className="text-muted">功能开发中</p>
    </div>
  )
}
