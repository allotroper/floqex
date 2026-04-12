import { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { workspaceApi, type WorkspaceInviteCode, type WorkspaceInviteRecord, type WorkspaceMember } from '@/api/workspace'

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
  const [pager, setPager] = useState<{ CurrentPage: number; PerPage: number; TotalPage: number; TotalCount: number } | null>(null)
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
    setPager((data.data as any)?.pager ?? null)
    if (typeof (data.data as any)?.my_role === 'string') {
      setMyRole((data.data as any).my_role)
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

  if (!currentId) {
    return (
      <div className="page">
        <div className="page-header">
          <h1>工作空间</h1>
          <p className="text-muted">你还没有选择当前工作空间。可先通过邀请码加入团队，加入成功后会自动切换到该空间。</p>
        </div>
        <div className="welcome-card">
          <div className="welcome-card-inner">
            <div className="welcome-icon">WS</div>
            <div>
              <h3>加入工作空间</h3>
              <p>如果你有邀请码，可以先加入一个工作空间，然后再在左侧选择它。</p>
            </div>
          </div>
          <div className="workspace-actions" style={{ justifyContent: 'flex-start', marginTop: '1rem' }}>
            <button className="btn btn-primary" onClick={() => setJoinModalOpen(true)}>
              通过邀请码加入
            </button>
          </div>
          {error ? <div className="error-msg">{error}</div> : null}
        </div>
        {joinModalOpen ? (
          <div className="modal-backdrop" role="dialog" aria-modal="true" onClick={() => setJoinModalOpen(false)}>
            <div className="modal" onClick={(e) => e.stopPropagation()}>
              <button type="button" className="modal-close" onClick={() => setJoinModalOpen(false)} aria-label="关闭">
                ×
              </button>
              <h2>加入工作空间</h2>
              <div className="modal-body">
                <div className="form-group">
                  <label>邀请码</label>
                  <input
                    className="workspace-join-input"
                    placeholder="输入邀请码"
                    value={joinCode}
                    onChange={(e) => setJoinCode(e.target.value)}
                  />
                </div>
                {error ? <div className="error-msg">{error}</div> : null}
              </div>
              <div className="modal-actions">
                <button className="btn btn-secondary" type="button" onClick={() => setJoinModalOpen(false)} disabled={joining}>
                  取消
                </button>
                <button
                  className="btn btn-primary"
                  type="button"
                  onClick={handleJoin}
                  disabled={joining || !joinCode.trim()}
                >
                  {joining ? '加入中…' : '加入'}
                </button>
              </div>
            </div>
          </div>
        ) : null}
      </div>
    )
  }

  return (
    <div className="page">
      <div className="page-header">
        <div className="page-header-row">
          <div>
            <div className="page-header-title-row">
              <h1>工作空间</h1>
              <span className="page-header-id">{currentWorkspace?.name ?? `ID: ${currentId}`}</span>
            </div>
            <p className="text-muted">默认展示当前工作空间，并列出成员列表。</p>
          </div>
          <div className="workspace-actions">
            <button className="btn btn-primary" type="button" onClick={() => setJoinModalOpen(true)}>
              加入工作空间
            </button>
          </div>
        </div>

        {error ? <div className="error-msg">{error}</div> : null}
      </div>

      <div className="workspace-members-card">
        <div className="workspace-members-head">
          <div className="workspace-members-title">团队成员</div>
          <div className="workspace-members-subtitle">
            {loading ? '加载中…' : `共 ${members.length} 人`}
          </div>
        </div>

        <div className="workspace-members-tools">
          <input
            className="workspace-members-search"
            placeholder="按名称搜索成员"
            value={nameQuery}
            onChange={(e) => setNameQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') handleSearch()
            }}
          />
          <button className="btn btn-secondary" onClick={handleSearch} disabled={loading}>
            搜索
          </button>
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
                <div className="workspace-members-role">
                  {m.role === 'owner' ? '创建者' : m.role === 'manager' ? '管理员' : '成员'}
                </div>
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

        {pager && pager.TotalPage > 1 ? (
          <div className="pagination">
            <button type="button" onClick={() => setPage(Math.max(1, page - 1))} disabled={page <= 1}>
              上一页
            </button>
            <div className="pagination-info">
              第 {pager.CurrentPage} / {pager.TotalPage} 页（共 {pager.TotalCount} 人）
            </div>
            <button type="button" onClick={() => setPage(Math.min(pager.TotalPage, page + 1))} disabled={page >= pager.TotalPage}>
              下一页
            </button>
          </div>
        ) : null}

      </div>

      {isManagerOrOwner ? (
        <div className="workspace-sections">
          <div className="workspace-section-card">
            <div className="workspace-section-head">
              <div className="workspace-section-title">邀请</div>
              <div className="workspace-section-subtitle">
                仅创建者 / 管理员可用
                <button
                  className="btn btn-secondary btn-sm"
                  style={{ marginLeft: '0.75rem' }}
                  type="button"
                  onClick={handleCopyInviteCode}
                  disabled={!inviteCode?.code}
                >
                  复制
                </button>
              </div>
            </div>
            <div className="workspace-invite-banner">
              <div>
                <div className="workspace-invite-title">邀请码</div>
                <div className="workspace-invite-code">{inviteCode?.code ?? '—'}</div>
              </div>
              <div className="workspace-invite-meta">
                <span>已使用：{inviteCode?.used_count ?? 0}</span>
                {inviteCode?.max_uses ? <span>上限：{inviteCode.max_uses}</span> : <span>上限：不限</span>}
              </div>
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
                    <div className="mono">{r.inviter_email || r.inviter_id}</div>
                    <div className="mono">{r.invitee_email || r.invitee_id}</div>
                    <div>{r.status}</div>
                    <div className="muted">{formatJoinedAtLabel(r.created_at)}</div>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      ) : null}

      {joinModalOpen ? (
        <div className="modal-backdrop" role="dialog" aria-modal="true" onClick={() => setJoinModalOpen(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <button type="button" className="modal-close" onClick={() => setJoinModalOpen(false)} aria-label="关闭">
              ×
            </button>
            <h2>加入工作空间</h2>
            <div className="modal-body">
              <div className="form-group">
                <label>邀请码</label>
                <input
                  className="workspace-join-input"
                  placeholder="输入邀请码"
                  value={joinCode}
                  onChange={(e) => setJoinCode(e.target.value)}
                />
              </div>
              {error ? <div className="error-msg">{error}</div> : null}
            </div>
            <div className="modal-actions">
              <button className="btn btn-secondary" type="button" onClick={() => setJoinModalOpen(false)} disabled={joining}>
                取消
              </button>
              <button className="btn btn-primary" type="button" onClick={handleJoin} disabled={joining || !joinCode.trim()}>
                {joining ? '加入中…' : '加入'}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      <div className="workspace-danger-zone">
          <div className="workspace-section-head">
            <div className="workspace-section-title"></div>
            <div className="workspace-section-subtitle">退出工作空间后，将无法访问该工作空间资源</div>
          </div>
          <div className="workspace-danger-actions">
            <button className="btn btn-danger" onClick={handleLeave} disabled={leaving}>
              {leaving ? '退出中…' : '退出工作空间'}
            </button>
          </div>
        </div>
    </div>
  )
}

