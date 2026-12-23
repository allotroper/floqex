import { useEffect, useState } from 'react'
import { errorText } from './api'

export function useResource<T>(load: (signal: AbortSignal) => Promise<T>, delay = 0) {
  const [value, setValue] = useState<T>()
  const [error, setError] = useState('')
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setError('')
    setValue(undefined)
    const timer = window.setTimeout(() => load(controller.signal)
      .then(data => { if (!controller.signal.aborted) setValue(data) })
      .catch(err => { if (!controller.signal.aborted) setError(errorText(err)) }), delay)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [load, attempt, delay])
  return { value, setValue, error, retry: () => setAttempt(old => old + 1) }
}
