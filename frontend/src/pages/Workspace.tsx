import { useEffect, useMemo, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { ArrowRight, Copy, Search, UserPlus, Users, X } from 'lucide-react'
import Pagination from '@/components/Pagination'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { workspaceApi, type Pager, type WorkspaceInviteCode, type WorkspaceInviteRecord, type WorkspaceMember } from '@/api/workspace'
import './resources.css'
import './management.css'

const inviteStatusLabels = new Map([
  ['pending', '待接受'],
  ['accepted', '已接受'],
  ['rejected', '已拒绝'],
])

function formatJoinedAtLabel(iso?: string) {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleString()
}

export default function WorkspacePage() {
  const { user, refreshUser } = useAuth()
  const { workspaces, currentId, setCurrent } = useWorkspace()
  const location = useLocation()
  const navigate = useNavigate()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [members, setMembers] = useState<WorkspaceMember[]>([])
  const [pager, setPager] = useState<Pager | null>(null)
  const [page, setPage] = useState(1)
  const [nameQuery, setNameQuery] = useState('')
  const [myRole, setMyRole] = useState<string>('')
  const [inviteCode, setInviteCode] = useState<WorkspaceInviteCode | null>(null)
  const [inviteRecords, setInviteRecords] = useState<WorkspaceInviteRecord[]>([])
  const [joining, setJoining] = useState(false)
  const [joinCode, setJoinCode] = useState('')
  const [joinModalOpen, setJoinModalOpen] = useState(false)
  const [leaving, setLeaving] = useState(false)

  const currentWorkspace = useMemo(() => workspaces.find((w) => w.id === currentId) ?? null, [workspaces, currentId])
  const meId = user?.id ?? ''
  const isManagerOrOwner = myRole === 'manager' || myRole === 'owner'

  useEffect(() => {
    const st = location.state as { openJoin?: boolean } | null | undefined
    if (!st?.openJoin) return
    setJoinModalOpen(true)
    navigate('.', { replace: true, state: {} })
  }, [location.state, navigate])

  const refreshMembers = async (wsId: string, nextPage = page, nextName = nameQuery) => {
    const { data } = await workspaceApi.getMembers(wsId, nextPage, 10, nextName)
    setMembers(data.data?.members ?? [])
    setPager(data.data?.pager ?? null)
    if (typeof data.data?.my_role === 'string') {
      setMyRole(data.data.my_role)
    }
  }

  useEffect(() => {
    const wsId = currentId ?? ''
    if (!wsId) return
    setLoading(true)
    setError('')
    setInviteCode(null)
    setInviteRecords([])
    setPage(1)
    refreshMembers(wsId, 1, nameQuery)
      .catch((err) => setError(getApiErrorMessage(err, '加载成员失败')))
      .finally(() => setLoading(false))
  }, [currentId])

  useEffect(() => {
    const wsId = currentId ?? ''
    if (!wsId) return
    setLoading(true)
    setError('')
    refreshMembers(wsId, page, nameQuery)
      .catch((err) => setError(getApiErrorMessage(err, '加载成员失败')))
      .finally(() => setLoading(false))
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page])

  const handleSearch = async () => {
    if (!currentId) return
    setPage(1)
    setLoading(true)
    setError('')
    try {
      await refreshMembers(currentId, 1, nameQuery.trim())
    } catch (err) {
      setError(getApiErrorMessage(err, '搜索失败'))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!currentId) return
    if (!isManagerOrOwner) return
    let cancelled = false
    setError('')
    Promise.all([workspaceApi.getInviteCode(currentId), workspaceApi.getInviteRecords(currentId)])
      .then(([codeRes, recordsRes]) => {
        if (cancelled) return
        setInviteCode(codeRes.data.data)
        setInviteRecords(recordsRes.data.data?.invite_records ?? [])
      })
      .catch((err) => {
        if (cancelled) return
        setError(getApiErrorMessage(err, '加载邀请信息失败'))
      })
    return () => {
      cancelled = true
    }
  }, [currentId, isManagerOrOwner])

  const handleCopyInviteCode = async () => {
    if (!inviteCode?.code) return
    try {
      await navigator.clipboard.writeText(inviteCode.code)
    } catch {
      // fallback: ignore
    }
  }

  const handleJoin = async () => {
    const code = joinCode.trim()
    if (!code) return
    setJoining(true)
    setError('')
    try {
      const { data } = await workspaceApi.joinWorkspace(code)
      const joinedId = typeof data.data?.id === 'string' ? data.data.id.trim() : ''
      await refreshUser()
      setJoinModalOpen(false)
      setJoinCode('')
      if (joinedId) {
        setCurrent(joinedId, { allowMissingFromList: true })
      } else {
        window.location.reload()
      }
    } catch (err) {
      setError(getApiErrorMessage(err, '加入失败'))
    } finally {
      setJoining(false)
    }
  }

  const handleRemoveMember = async (targetUserId: string) => {
    if (!currentId) return
    if (!targetUserId) return
    if (targetUserId === meId) return
    setError('')
    try {
      await workspaceApi.removeMember(currentId, targetUserId)
      await refreshMembers(currentId)
    } catch (err) {
      setError(getApiErrorMessage(err, '移除失败'))
    }
  }

  const handleLeave = async () => {
    if (!currentId) return
    setLeaving(true)
    setError('')
    try {
      await workspaceApi.leaveWorkspace(currentId)
      window.location.reload()
    } catch (err) {
      setError(getApiErrorMessage(err, '退出失败'))
    } finally {
      setLeaving(false)
    }
  }

  const joinModal = joinModalOpen && (
    <div className="modal-backdrop" onClick={() => !joining && setJoinModalOpen(false)}>
      <form
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="join-space-title"
        onClick={(event) => event.stopPropagation()}
        onSubmit={(event) => {
          event.preventDefault()
          if (!joining) void handleJoin()
        }}
        onKeyDown={(event) => {
          if (event.key === 'Escape' && !joining) setJoinModalOpen(false)
        }}
      >
        <button type="button" className="modal-close" onClick={() => setJoinModalOpen(false)} disabled={joining} aria-label="关闭">
          <X size={18} aria-hidden />
        </button>
        <h2 id="join-space-title">加入工作空间</h2>
        <div className="modal-body">
          <div className="form-group">
            <label htmlFor="workspace-code">邀请码</label>
            <input
              id="workspace-code"
              className="workspace-join-input"
              placeholder="输入邀请码"
              value={joinCode}
              onChange={(e) => setJoinCode(e.target.value)}
              autoFocus
            />
          </div>
          {error && <div role="alert" className="error-msg">{error}</div>}
        </div>
        <div className="modal-actions">
          <button className="btn btn-secondary" type="button" onClick={() => setJoinModalOpen(false)} disabled={joining}>
            取消
          </button>
          <button className="btn btn-primary" type="submit" disabled={joining || !joinCode.trim()}>
            {joining ? '加入中…' : '加入'}
          </button>
        </div>
      </form>
    </div>
  )

  if (!currentId) {
    return (
      <div className="page resource-list management-page">
        <header className="resource-header">
          <h1>工作空间</h1>
          <p>加入团队，共享智能体和知识库。</p>
        </header>
        <div className="resource-empty">
          <span className="resource-icon"><Users size={30} strokeWidth={1.7} aria-hidden /></span>
          <h2>{workspaces.length ? '请选择工作空间' : '还没有加入工作空间'}</h2>
          <p>向团队管理员获取邀请码，加入后会自动切换到该工作空间。</p>
          <button className="btn btn-primary" type="button" onClick={() => setJoinModalOpen(true)}>
            <UserPlus size={17} aria-hidden />通过邀请码加入
          </button>
          {workspaces.length > 0 && <Link to="/dashboard">选择已有工作空间 <ArrowRight size={15} aria-hidden /></Link>}
        </div>
        {joinModal}
      </div>
    )
  }

  return (
    <div className="page resource-list management-page">
      <header className="resource-header">
        <h1>工作空间</h1>
        <button className="btn btn-primary" type="button" onClick={() => setJoinModalOpen(true)}>
          <UserPlus size={17} aria-hidden />加入工作空间
        </button>
        <p>{currentWorkspace?.name ?? currentId}</p>
      </header>

      {error && !joinModalOpen && <div role="alert" className="error-msg">{error}</div>}
      <div className="workspace-members-card">
        <div className="workspace-members-head">
          <div className="workspace-members-title">
            团队成员
            <span className="workspace-members-subtitle" role="status">
              {loading ? '加载中…' : typeof pager?.TotalCount === 'number' ? `共 ${pager.TotalCount} 人` : ''}
            </span>
          </div>
          <div className="workspace-members-tools">
            <input
              type="search"
              className="workspace-members-search"
              placeholder="按名称搜索成员"
              aria-label="按名称搜索成员"
              value={nameQuery}
              onChange={(e) => setNameQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.nativeEvent.isComposing) handleSearch()
              }}
            />
            <button className="btn btn-secondary" onClick={handleSearch} disabled={loading}>
              <Search size={15} aria-hidden />搜索
            </button>
          </div>
        </div>

        <div className="workspace-members-table">
          <div className="workspace-members-row workspace-members-row--head">
            <div>成员</div>
            <div>角色</div>
            <div>加入时间</div>
            <div />
          </div>
          {members.map((m) => {
            const isMe = m.user_id === meId
            return (
              <div key={m.user_id} className="workspace-members-row">
                <div className="workspace-members-user">
                  <div className="workspace-members-name">
                    {m.name} {isMe ? <span className="workspace-members-me">（我）</span> : null}
                  </div>
                  <div className="workspace-members-email">{m.email ?? ''}</div>
                </div>
                <span className="workspace-badge workspace-members-role" data-role={m.role}>
                  {m.role === 'owner' ? '创建者' : m.role === 'manager' ? '管理员' : '成员'}
                </span>
                <div className="workspace-members-joined">{formatJoinedAtLabel(m.joined_at)}</div>
                <div className="workspace-members-actions">
                  <button
                    className="btn btn-secondary btn-sm"
                    disabled={!isManagerOrOwner || isMe}
                    onClick={() => handleRemoveMember(m.user_id)}
                    title={!isManagerOrOwner ? '仅创建者/管理员可移除成员' : isMe ? '不能移除自己，请使用退出工作空间' : '移除成员'}
                  >
                    移除
                  </button>
                </div>
              </div>
            )
          })}
        </div>

        {!loading && !members.length && !error && (
          <div className="workspace-section-empty" role="status">没有找到匹配的成员</div>
        )}
        {pager && pager.TotalPage > 1 && (
          <Pagination variant="inline" currentPage={pager.CurrentPage} totalPages={pager.TotalPage} onPageChange={setPage} />
        )}
      </div>

      {isManagerOrOwner ? (
        <div className="workspace-sections">
          <div className="workspace-section-card">
            <div className="workspace-section-head">
              <div className="workspace-section-title">邀请</div>
              <button
                className="btn btn-secondary btn-sm"
                type="button"
                onClick={handleCopyInviteCode}
                disabled={!inviteCode?.code}
              >
                <Copy size={14} aria-hidden />复制邀请码
              </button>
            </div>
            <div className="workspace-invite-banner">
              <div>
                <div className="workspace-invite-title">邀请码</div>
                <div className="workspace-invite-code">{inviteCode?.code ?? '—'}</div>
              </div>
              {inviteCode && (
                <div className="workspace-invite-meta">
                  <span>已使用 {inviteCode.used_count ?? 0} 次</span>
                  <span>{inviteCode.max_uses ? `最多 ${inviteCode.max_uses} 次` : '不限次数'}</span>
                </div>
              )}
            </div>
            <div className="workspace-invite-records-divider" />
            <div className="workspace-section-head" style={{ marginBottom: '0.5rem' }}>
              <div className="workspace-section-title">邀请记录</div>
              <div className="workspace-section-subtitle">{inviteRecords.length} 条</div>
            </div>
            {inviteRecords.length === 0 ? (
              <div className="workspace-section-empty">暂无邀请记录</div>
            ) : (
              <div className="workspace-invite-records">
                <div className="workspace-invite-records-row workspace-invite-records-row--head">
                  <div>邀请人</div>
                  <div>被邀请人</div>
                  <div>状态</div>
                  <div>时间</div>
                </div>
                {inviteRecords.map((r) => (
                  <div key={r.id} className="workspace-invite-records-row">
                    <div className="mono" data-label="邀请人">{r.inviter_email || r.inviter_id}</div>
                    <div className="mono" data-label="被邀请人">{r.invitee_email || r.invitee_id}</div>
                    <span className="workspace-badge" data-status={r.status}>
                      {inviteStatusLabels.get(r.status) ?? '未知状态'}
                    </span>
                    <div className="muted">{formatJoinedAtLabel(r.created_at)}</div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      ) : null}

      {joinModal}

      <div className="workspace-danger-zone">
        <div className="workspace-section-subtitle">退出后，你将无法访问这个工作空间的资源。</div>
        <button className="btn btn-danger" type="button" onClick={handleLeave} disabled={leaving}>
          {leaving ? '退出中…' : '退出工作空间'}
        </button>
      </div>
    </div>
  )
}
