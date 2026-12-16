import { useEffect, useRef, useState } from 'react'
import { providerApi, type ProviderProtocol } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'

/** 只在弹窗挂载期间处理结果。工作空间或供应商变化时外层会重新挂载。 */
export function useProviderProtocols() {
  const [protocols, setProtocols] = useState<ProviderProtocol[] | null>(null)
  const [error, setError] = useState('')
  const active = useRef(false)

  useEffect(() => {
    let cancelled = false
    active.current = true
    providerApi.getProtocols()
      .then((list) => {
        if (!cancelled) setProtocols(list)
      })
      .catch((err) => {
        if (!cancelled) setError(getApiErrorMessage(err, '无法加载协议规范'))
      })
    return () => {
      active.current = false
      cancelled = true
    }
  }, [])

  return { protocols, active, loadError: error }
}
