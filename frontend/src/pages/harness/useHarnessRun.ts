import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { requireImageRefs, sameAttachments, type AttachmentRef } from '@/api/chatAttachments'
import { getApiErrorMessage } from '@/api/client'
import { harnessApi, harnessFailure, type SkillChoices, type FailurePolicy, type HarnessRun, type RunAction, type WorkflowChoice } from '@/api/harness'
import { useAuth } from '@/contexts/AuthContext'
import { checkRun, followRun, InvalidRun, isActive, isWaiting, streamRun, submissionSignature } from './runStream'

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
  useEffect(() => () => watch.current?.abort(), [])
  const [policy, setPolicy] = useState<FailurePolicy>()
  const [refresh, setRefresh] = useState(0)
  const [error, setError] = useState('')
  const [offline, setOffline] = useState(false)
  const [denied, setDenied] = useState(false)
  const [busy, setBusy] = useState(false)
  const [submitting, setSubmitting] = useState<string | undefined>()
  const locked = useRef(false)
  const request = useRef({ signature: '', id: '' })
  const recovery = useRef<{ query: string; attachments?: AttachmentRef[]; conversation?: string; onAccepted?: () => void }>()
  const command = useRef({ signature: '', id: '' })
  const active = !!bookmark && (!run || isActive(run))
  const retry = useCallback(() => setRefresh(n => n + 1), [])

  const accept = useCallback((next: HarnessRun, expected?: string, conversation?: string, preview?: string) => {
    const prev = expected && current.current?.run_id === expected ? current.current : null
    next = checkRun(next, mode, expected, conversation || prev?.conversation_id, preview)
    if (prev && (prev.query !== next.query || !sameAttachments(prev.attachments, next.attachments))) throw new InvalidRun()
    if (prev?.origin === 'plaza' && (prev.include_steps !== next.include_steps ||
      (prev.include_steps !== undefined && (!!prev.stream !== !!next.stream || !!prev.async !== !!next.async)))) throw new InvalidRun()
    if (prev && (prev.revision > next.revision ||
      (prev.revision === next.revision && prev.last_seq > next.last_seq))) return false
    if (prev?.previews_hidden && !next.previews_hidden) throw new InvalidRun()
    // Keep the original references stable across SSE frames so stepping through a
    // run doesn't reload the conversation or repeatedly request its pictures.
    if (prev?.attachments && next.attachments && prev.attachments.every((item, i) =>
      item.expired === next.attachments?.[i]?.expired && item.expires_at === next.attachments?.[i]?.expires_at)) {
      next = { ...next, attachments: prev.attachments }
    }
    current.current = next
    setRun(next)
    setOffline(false)
    return true
  }, [mode])

  const forget = useCallback((mark: string, message: string, lostAccess = false) => {
    watch.current?.abort()
    current.current = null
    recovery.current = undefined
    saveBookmark(key, '', mark)
    setBookmark('')
    setRun(null)
    setPolicy(undefined)
    setOffline(false)
    setError(message)
    setDenied(lostAccess)
  }, [key])

  const deny = useCallback(() => forget(bookmark, '此对话已不可访问，请新建对话或切换智能体。', true), [bookmark, forget])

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
        // On restoration, read the original release's mode before opening SSE.
        const previous = current.current
        if (!pending && !isWaiting(previous) && (mode === 'debug' || (previous && streamRun(previous)))) {
          try {
            await followRun(client, id, signal, (snapshot, preview) => accept(snapshot, id, undefined, preview), previous)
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
        const original = pending ? recovery.current : undefined
        if (original && (data.data?.query !== original.query || !sameAttachments(original.attachments, data.data?.attachments))) throw new InvalidRun()
        if (!accept(data.data, id || undefined, original?.conversation)) return schedule(1300)
        if (pending) {
          saveBookmark(key, data.data.run_id, bookmark)
          setBookmark(data.data.run_id)
          setError('')
          setPolicy(undefined)
          request.current.signature = ''
          recovery.current = undefined
          original?.onAccepted?.()
        } else if (isActive(data.data)) {
          schedule(isWaiting(data.data) ? 3500 : !previous && streamRun(data.data) ? 0 : 1300)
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
  }, [client, id, active, busy, bookmark, pending, key, refresh, retry, accept, forget, mode])

  function clear() {
    forget(bookmark, '')
    if (request.current.id) saveBookmark(key, '', pendingPrefix + request.current.id)
    request.current.signature = ''
  }

  async function submit(query: string, { revision, conversation, skills, workflow, attachments, onConflict, onAccepted }: {
    revision?: number; conversation?: string; skills?: SkillChoices; workflow?: WorkflowChoice; attachments?: AttachmentRef[]
    onConflict?: () => void; onAccepted?: () => void
  }) {
    if ((!query.trim() && !attachments?.length) || !key || locked.current || active || (mode === 'debug' && revision === undefined)) return
    locked.current = true
    setBusy(true)
    if (mode === 'plaza') setSubmitting(query)
    setError('')
    const signature = submissionSignature(query, revision, conversation, policy, skills, workflow, attachments)
    if (request.current.signature !== signature) request.current = { signature, id: nonce() }
    const marker = pendingPrefix + request.current.id
    saveBookmark(key, marker)
    try {
      const { data } = mode === 'debug'
        ? await client.debug(query, request.current.id, revision!, policy, workflow, requireImageRefs(attachments))
        : await client.submit(query, request.current.id, conversation || undefined, policy, skills, workflow, attachments)
      const next = data.data
      if (next?.query !== query || !sameAttachments(attachments, next?.attachments)) throw new InvalidRun()
      accept(next, undefined, conversation)
      request.current.signature = ''
      setPolicy(undefined)
      saveBookmark(key, next.run_id, marker)
      setBookmark(next.run_id)
      onAccepted?.()
      return next
    } catch (e) {
      const status = harnessFailure(e)
      if (status === 409) onConflict?.()
      const message = status || e instanceof InvalidRun
        ? getApiErrorMessage(e, '提交失败，请重试')
        : '未收到提交确认。可刷新查看任务，或使用相同内容重试。'
      if (e instanceof InvalidRun || [401, 403, 404].includes(status)) forget(marker, '无法访问此任务', true)
      else if (!status || status === 408 || status >= 500) {
        // The synchronous POST may have committed before a proxy timed out.
        // Recover by request ID, never by replaying the submission.
        current.current = null
        recovery.current = { query, attachments, conversation, onAccepted }
        setRun(null)
        setBookmark(marker)
      } else {
        if (status >= 400 && status < 500 && status !== 408) saveBookmark(key, bookmark, marker)
        setError(message)
      }
    } finally {
      locked.current = false
      setBusy(false)
      setSubmitting(undefined)
    }
  }

  async function control(action: RunAction, expectedRunID: string) {
    if (!run || !active || locked.current || !key || !id || id !== expectedRunID || run.run_id !== id) return
    locked.current = true
    setBusy(true)
    setError('')
    // Stop incoming deltas synchronously, before awaiting the command receipt.
    watch.current?.abort()
    try {
      let revision = run.revision
      // Answer-only streams intentionally omit intermediate revisions.
      // Recheck before issuing a new command, never replay a stale decision.
      if (run.stream && run.include_steps === false && !isWaiting(run)) {
        const read = new AbortController()
        watch.current = read
        const fresh = (await client.run(id, read.signal)).data.data
        if (read.signal.aborted || current.current?.run_id !== id || !accept(fresh, id) || !isActive(fresh) || isWaiting(fresh)) return
        revision = fresh.revision
      }
      const signature = [id, action, revision].join(':')
      if (command.current.signature !== signature) command.current = { signature, id: nonce() }
      const { data } = await client.command(id, action, command.current.id, revision)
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
  return { workspace, run, active, busy, submitting, error, offline, control, retry, submit, clear, deny, policy, setPolicy, denied, recovering: !!pending }
}
