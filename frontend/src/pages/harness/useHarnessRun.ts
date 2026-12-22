import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { getApiErrorMessage } from '@/api/client'
import { harnessApi, harnessFailure, type SkillChoices, type FailurePolicy, type HarnessRun, type RunAction, type WorkflowChoice } from '@/api/harness'
import { useAuth } from '@/contexts/AuthContext'
import { checkRun, followRun, InvalidRun, isActive, isWaiting, submissionSignature } from './runStream'

function nonce() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
}

const pendingPrefix = 'pending:'
const lookupDelays = [500, 1000, 2000, 4000]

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

// Both hosts key their component by user/workspace/app. Never persist a query,
// prompt or answer. The server authenticates each stream, snapshot and command.
export function useHarnessRun(workspace: string, app: string, mode: 'debug' | 'plaza' | null) {
  const { user } = useAuth()
  const key = mode && user?.id ? `floqex.harness:${user.id}:${workspace}:${app}:${mode}` : ''
  const client = useMemo(() => harnessApi(workspace, app), [workspace, app])
  const [bookmark, setBookmark] = useState(() => readBookmark(key))
  const pending = bookmark.startsWith(pendingPrefix) ? bookmark.slice(pendingPrefix.length) : ''
  const id = pending ? '' : bookmark
  const [run, setRun] = useState<HarnessRun | null>(null)
  const current = useRef<HarnessRun | null>(null)
  const watch = useRef<AbortController>()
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

  const accept = useCallback((next: HarnessRun, expected?: string, conversation?: string) => {
    const prev = expected && current.current?.run_id === expected ? current.current : null
    next = checkRun(next, mode, expected, conversation || prev?.conversation_id)
    if (prev && prev.query !== next.query) throw new InvalidRun()
    if (prev && (prev.revision > next.revision ||
      (prev.revision === next.revision && prev.last_seq > next.last_seq))) return false
    if (prev?.previews_hidden && !next.previews_hidden) throw new InvalidRun()
    current.current = next
    setRun(next)
    setOffline(false)
    return true
  }, [mode])

  const forget = useCallback((mark: string, message: string, lostAccess = false) => {
    watch.current?.abort()
    current.current = null
    saveBookmark(key, '', mark)
    setBookmark('')
    setRun(null)
    setPolicy(undefined)
    setOffline(false)
    setError(message)
    setDenied(lostAccess)
  }, [key])

  const deny = useCallback(() => forget(bookmark, '此对话已不可访问，请返回广场。', true), [bookmark, forget])

  useEffect(() => {
    if (!bookmark || !active || !key || busy) return
    const abort = new AbortController()
    watch.current = abort
    const { signal } = abort
    let timer: number
    let missing = 0
    function schedule(delay: number) {
      if (!signal.aborted) timer = window.setTimeout(sync, delay)
    }

    async function sync() {
      try {
        if (!pending && !isWaiting(current.current)) {
          try {
            await followRun(client, id, signal, snapshot => accept(snapshot, id))
          } catch (e) {
            if (e instanceof InvalidRun) throw e
            // A transport error (including an idle connection) is not a run failure.
          }
          const latest = current.current
          if (signal.aborted || (latest && !isActive(latest))) return
          if (isWaiting(latest)) return schedule(3500)
        }

        const { data } = pending ? await client.submission(pending, signal) : await client.run(id, signal)
        if (signal.aborted) return
        if (!accept(data.data, id || undefined)) return schedule(1300)
        if (pending) {
          saveBookmark(key, data.data.run_id, bookmark)
          setBookmark(data.data.run_id)
        } else if (isActive(data.data)) {
          schedule(isWaiting(data.data) ? 3500 : 1300)
        }
      } catch (e) {
        if (signal.aborted) return
        const status = harnessFailure(e)
        if (pending && status === 404) {
          // A reload can race the original transaction. Never replay the POST.
          setOffline(false)
          if (missing < lookupDelays.length) schedule(lookupDelays[missing++])
          else forget(bookmark, '没有找到可恢复的任务，请先核对记录再决定是否重新提交。')
          return
        }
        if (e instanceof InvalidRun || (status >= 400 && status < 500 && status !== 429 && status !== 408)) {
          forget(bookmark, '此运行已不可访问', e instanceof InvalidRun || [401, 403, 404].includes(status))
          return
        }
        setOffline(true)
        schedule(5000)
      }
    }
    void sync()
    window.addEventListener('online', retry)
    return () => {
      abort.abort()
      window.clearTimeout(timer)
      window.removeEventListener('online', retry)
    }
  }, [client, id, active, busy, bookmark, pending, key, refresh, retry, accept, forget])

  function clear() {
    forget(bookmark, '')
    if (request.current.id) saveBookmark(key, '', pendingPrefix + request.current.id)
    request.current.signature = ''
  }

  async function submit(query: string, { revision, conversation, skills, workflow, onConflict }: {
    revision?: number; conversation?: string; skills?: SkillChoices; workflow?: WorkflowChoice; onConflict?: () => void
  }) {
    if (!query.trim() || !key || locked.current || active || (mode === 'debug' && revision === undefined)) return
    locked.current = true
    setBusy(true)
    setError('')
    const signature = submissionSignature(query, revision, conversation, policy, skills, workflow)
    if (request.current.signature !== signature) request.current = { signature, id: nonce() }
    const marker = pendingPrefix + request.current.id
    saveBookmark(key, marker)
    try {
      const { data } = mode === 'debug'
        ? await client.debug(query, request.current.id, revision!, policy, workflow)
        : await client.submit(query, request.current.id, conversation || undefined, policy, skills, workflow)
      const next = data.data
      if (next?.query !== query) throw new InvalidRun()
      accept(next, undefined, conversation)
      request.current.signature = ''
      setPolicy(undefined)
      saveBookmark(key, next.run_id, marker)
      setBookmark(next.run_id)
      return next
    } catch (e) {
      const status = harnessFailure(e)
      if (status === 409) onConflict?.()
      const message = status || e instanceof InvalidRun
        ? getApiErrorMessage(e, '提交失败，请重试')
        : '未收到提交确认。可刷新查看任务，或使用相同内容重试。'
      if (e instanceof InvalidRun || [401, 403, 404].includes(status)) forget(marker, '无法访问此任务', true)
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
    // Stop incoming deltas synchronously, before awaiting the command receipt.
    watch.current?.abort()
    const signature = [id, action, run.revision].join(':')
    if (command.current.signature !== signature) command.current = { signature, id: nonce() }
    try {
      const { data } = await client.command(id, action, command.current.id, run.revision)
      if (current.current?.run_id !== id) return
      accept(data.data, id)
      retry()
    } catch (e) {
      const message = getApiErrorMessage(e, '操作失败，正在同步状态')
      if (e instanceof InvalidRun || [401, 403, 404].includes(harnessFailure(e))) forget(bookmark, '无法访问此任务', true)
      else {
        setError(message)
        retry()
      }
    } finally {
      locked.current = false
      setBusy(false)
    }
  }
  return { workspace, run, active, busy, error, offline, control, retry, submit, clear, deny, policy, setPolicy, denied, recovering: !!pending }
}
