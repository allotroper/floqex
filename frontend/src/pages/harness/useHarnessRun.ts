import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { getApiErrorMessage } from '@/api/client'
import { harnessApi, harnessFailure, type FailurePolicy, type HarnessRun, type RunAction } from '@/api/harness'
import { useAuth } from '@/contexts/AuthContext'

function nonce() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
}

const pendingPrefix = 'pending:'
const lookupDelays = [500, 1000, 2000, 4000]
const states = ['queued', 'running', 'paused', 'canceled', 'succeeded', 'failed', 'needs_reconciliation']
class InvalidRun extends Error {}

function readBookmark(key: string) {
  if (!key) return ''
  try {
    const id = localStorage.getItem(key)
    return id && /^(?:[a-zA-Z0-9_-]{1,128}|pending:[0-9a-f]{32})$/.test(id) ? id : ''
  } catch { return '' }
}

function saveBookmark(key: string, id: string, expected?: string) {
  if (!key) return
  try {
    // A newer submission in another tab owns its bookmark.
    if (expected !== undefined && readBookmark(key) !== expected) return
    if (id) localStorage.setItem(key, id)
    else localStorage.removeItem(key)
  } catch { /* Private browsing may disallow persistence. */ }
}

export function isActive(run: HarnessRun) {
  return ['queued', 'running', 'paused'].includes(run.status)
}

// Both hosts key their component by user/workspace/app. Never persist a query,
// prompt or answer. The server authenticates each poll and command.
export function useHarnessRun(workspace: string, app: string, mode: 'debug' | 'plaza' | null) {
  const { user } = useAuth()
  const key = mode && user?.id ? `floqex.harness:${user.id}:${workspace}:${app}:${mode}` : ''
  const client = useMemo(() => harnessApi(workspace, app), [workspace, app])
  const [bookmark, setBookmark] = useState(() => readBookmark(key))
  const pending = bookmark.startsWith(pendingPrefix) ? bookmark.slice(pendingPrefix.length) : ''
  const id = pending ? '' : bookmark
  const [run, setRun] = useState<HarnessRun | null>(null)
  const [policy, setPolicy] = useState<FailurePolicy>()
  const [refresh, setRefresh] = useState(0)
  const [error, setError] = useState('')
  const [offline, setOffline] = useState(false)
  const [denied, setDenied] = useState(false)
  const [busy, setBusy] = useState(false)
  const locked = useRef(false)
  const request = useRef({ signature: '', id: '' })
  const command = useRef({ signature: '', id: '' })
  const active = !!bookmark && (!run || isActive(run))
  const retry = useCallback(() => setRefresh(n => n + 1), [])

  const accept = useCallback((next: HarnessRun, expected?: string) => {
    if (typeof next?.run_id !== 'string' || !next.run_id || next.origin !== mode || (expected && next.run_id !== expected) ||
        (mode === 'plaza' && !next.conversation_id) || !states.includes(next.status)) {
      throw new InvalidRun('运行记录与当前入口不匹配，请重新打开智能体')
    }
    setRun(prev => prev?.run_id === next.run_id && (prev.revision > next.revision ||
      (prev.revision === next.revision && prev.last_seq > next.last_seq)) ? prev : next)
    setOffline(false)
  }, [mode])

  const forget = useCallback((mark: string, message: string, lostAccess = false) => {
    saveBookmark(key, '', mark)
    setBookmark('')
    setRun(null)
    setPolicy(undefined)
    setOffline(false)
    setError(message)
    setDenied(lostAccess)
  }, [key])

  useEffect(() => {
    if (!bookmark || !active || !key) return
    const abort = new AbortController()
    let timer: number
    let missing = 0
    async function poll() {
      try {
        const { data } = pending
          ? await client.submission(pending, abort.signal)
          : await client.run(id, abort.signal)
        if (abort.signal.aborted) return
        accept(data.data, id || undefined)
        if (pending) {
          saveBookmark(key, data.data.run_id, bookmark)
          setBookmark(data.data.run_id)
          return
        }
        if (isActive(data.data)) timer = window.setTimeout(poll, data.data.status === 'paused' ? 3500 : 1300)
      } catch (e) {
        if (abort.signal.aborted) return
        const status = harnessFailure(e)
        if (pending && status === 404) {
          // A reload can race the original transaction. Only look it up,
          // never replay the POST or guess what was in its body.
          setOffline(false)
          if (missing < lookupDelays.length) timer = window.setTimeout(poll, lookupDelays[missing++])
          else forget(bookmark, '没有找到可恢复的任务，请先核对记录再决定是否重新提交。')
          return
        }
        if (e instanceof InvalidRun || (status >= 400 && status < 500 && status !== 429 && status !== 408)) {
          forget(bookmark, getApiErrorMessage(e, '此运行已不可访问'), [401, 403, 404].includes(status))
          return
        }
        setOffline(true)
        timer = window.setTimeout(poll, 5000)
      }
    }
    void poll()
    window.addEventListener('online', retry)
    return () => {
      abort.abort()
      window.clearTimeout(timer)
      window.removeEventListener('online', retry)
    }
  }, [client, id, active, bookmark, pending, key, refresh, retry, accept, forget])

  function clear() {
    forget(bookmark, '')
    if (request.current.id) saveBookmark(key, '', pendingPrefix + request.current.id)
    request.current.signature = ''
  }

  async function submit(query: string, revision?: number, conversation?: string) {
    if (!query.trim() || !key || locked.current || active || (mode === 'debug' && revision === undefined)) return
    locked.current = true
    setBusy(true)
    setError('')
    const signature = JSON.stringify([query, revision, conversation, policy])
    if (request.current.signature !== signature) request.current = { signature, id: nonce() }
    const marker = pendingPrefix + request.current.id
    saveBookmark(key, marker)
    try {
      const { data } = mode === 'debug'
        ? await client.debug(query, request.current.id, revision!, policy)
        : await client.submit(query, request.current.id, conversation || undefined, policy)
      const next = data.data
      accept(next)
      request.current.signature = ''
      setPolicy(undefined)
      saveBookmark(key, next.run_id, marker)
      setBookmark(next.run_id)
      return next
    } catch (e) {
      const status = harnessFailure(e)
      const message = status || e instanceof InvalidRun
        ? getApiErrorMessage(e, '提交失败，请重试')
        : '未收到提交确认。可刷新查看任务，或使用相同内容重试。'
      if ([401, 403, 404].includes(status)) forget(marker, message, true)
      else {
        // Network errors and 5xx are ambiguous. Keep the marker for refresh
        // and reuse the nonce when the same input is retried in this tab.
        if (status >= 400 && status < 500 && status !== 408) saveBookmark(key, bookmark, marker)
        setError(message)
      }
    } finally {
      locked.current = false
      setBusy(false)
    }
  }

  async function control(action: RunAction, expectedRunID: string) {
    if (!run || !active || locked.current || !key || !id || id !== expectedRunID || run.run_id !== id) return
    locked.current = true
    setBusy(true)
    setError('')
    const signature = [id, action, run.revision].join(':')
    if (command.current.signature !== signature) command.current = { signature, id: nonce() }
    try {
      const { data } = await client.command(id, action, command.current.id, run.revision)
      accept(data.data, id)
      retry()
    } catch (e) {
      const message = getApiErrorMessage(e, '操作失败，正在同步状态')
      if ([401, 403, 404].includes(harnessFailure(e))) forget(bookmark, message, true)
      else {
        setError(message)
        retry()
      }
    } finally {
      locked.current = false
      setBusy(false)
    }
  }
  return { run, active, busy, error, offline, control, retry, submit, clear, policy, setPolicy, denied, recovering: !!pending }
}
