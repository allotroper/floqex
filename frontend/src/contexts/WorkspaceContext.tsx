import { createContext, useContext, useState, useCallback, useEffect, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import type { Workspace } from '@/api/auth'

const STORAGE_KEY = 'floqex_workspace_id'

export type SetCurrentWorkspaceOptions = {
  /** 邀请加入后用户信息可能尚未在同一轮渲染内带上新空间，允许先写入当前空间 */
  allowMissingFromList?: boolean
  /** 默认跳转 /dashboard；传 false 仅更新当前空间不跳转 */
  redirectTo?: string | false
}

interface WorkspaceContextValue {
  workspaces: Workspace[]
  currentId: string | null
  setCurrent: (id: string, options?: SetCurrentWorkspaceOptions) => void
}

const WorkspaceContext = createContext<WorkspaceContextValue | null>(null)

export function WorkspaceProvider({ children }: { children: ReactNode }) {
  const { user } = useAuth()
  const [currentId, setCurrentId] = useState<string | null>(() => localStorage.getItem(STORAGE_KEY))
  const navigate = useNavigate()

  const workspaces = user?.workspaces ?? []

  useEffect(() => {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved && !workspaces.some((w) => w.id === saved)) {
      setCurrentId(null)
      localStorage.removeItem(STORAGE_KEY)
    }
  }, [workspaces])

  const setCurrent = useCallback(
    (id: string, options?: SetCurrentWorkspaceOptions) => {
      const trimmed = id.trim()
      if (!trimmed) return
      const inList = workspaces.some((w) => w.id === trimmed)
      if (!inList && !options?.allowMissingFromList) return
      localStorage.setItem(STORAGE_KEY, trimmed)
      setCurrentId(trimmed)
      const redirect = options?.redirectTo
      if (redirect === false) return
      navigate(typeof redirect === 'string' ? redirect : '/dashboard')
    },
    [navigate, workspaces]
  )

  return (
    <WorkspaceContext.Provider
      value={{
        workspaces,
        currentId,
        setCurrent,
      }}
    >
      {children}
    </WorkspaceContext.Provider>
  )
}

export function useWorkspace() {
  const ctx = useContext(WorkspaceContext)
  if (!ctx) throw new Error('useWorkspace must be used within WorkspaceProvider')
  return ctx
}
