import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { fetchBootstrap, type Bootstrap } from '@/api/meta'
import AuthShell from './AuthShell'

type Props = {
  children: (settings: Bootstrap, refresh: () => void) => ReactNode
}

// No authentication, captcha, or workspace requests until setup is complete.
export default function DeploymentGate({ children }: Props) {
  const [settings, setSettings] = useState<Bootstrap | null>(null)
  const [failed, setFailed] = useState(false)
  const [loading, setLoading] = useState(true)
  const latestRequest = useRef(0)

  const refresh = useCallback(async () => {
    const request = ++latestRequest.current
    setLoading(true)
    try {
      const result = await fetchBootstrap()
      if (request === latestRequest.current) {
        setSettings(result)
        setFailed(false)
      }
    } catch {
      if (request === latestRequest.current) setFailed(true)
    } finally {
      if (request === latestRequest.current) setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    window.addEventListener('focus', refresh)
    return () => {
      ++latestRequest.current
      window.removeEventListener('focus', refresh)
    }
  }, [refresh])

  useEffect(() => {
    if (settings?.initialized || loading || failed) return
    const timer = window.setTimeout(refresh, 5000)
    return () => window.clearTimeout(timer)
  }, [settings, loading, failed, refresh])

  if (settings?.initialized) return children(settings, refresh)
  if (!settings && !failed) return <div className="loading-screen">加载中...</div>

  return (
    <AuthShell title={failed ? '暂时无法连接服务' : '系统尚未完成初始化'}>
      <p className="auth-explanation" role="status">
        {failed
          ? '未能获取系统状态，请稍后重试。'
          : '请联系管理员在管理后台完成首次部署。初始化完成后，本页会自动更新。'}
      </p>
      <button className="submit-btn" disabled={loading} onClick={refresh}>
        {loading ? '正在检查…' : failed ? '重试' : '检查初始化状态'}
      </button>
    </AuthShell>
  )
}
