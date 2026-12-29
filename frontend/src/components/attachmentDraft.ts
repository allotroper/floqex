import { getApiErrorMessage } from '@/api/client'
import { fileDigest } from '@/utils/fileDigest'
import {
  attachmentRefs, isImageFile, fileSelectionError, imageSelectionError,
  uploadChatAttachment, type ChatAttachment, type FileLimits,
} from '@/api/chatAttachments'

interface DraftAttachment {
  id: number
  file: File
  field?: string
  orphaned?: boolean
  digest: string
  url: string
  error?: string
  receipt?: ChatAttachment
  progress?: number
}

interface SelectionTarget {
  field?: string
  orphaned?: boolean
}

interface Snapshot {
  rows: DraftAttachment[]
  error: string
  notice: string
  checking: boolean
  uploading: boolean
}

function preview(file: File) {
  return isImageFile(file) ? URL.createObjectURL(file) : ''
}

function release(row: DraftAttachment) {
  if (row.url) URL.revokeObjectURL(row.url)
}

// One in-memory draft per app. Only prepare() may send file bytes. Keep a
// synchronous lock so two send events cannot start overlapping batches.
export function createAttachmentDraft(workspace: string, app: string, origin: 'debug' | 'plaza', enabled: boolean, initialLimits?: FileLimits) {
  let state: Snapshot = { rows: [], error: '', notice: '', checking: false, uploading: false }
  let visible = true
  let id = 0
  let batch: AbortController | undefined
  let selection: { controller: AbortController; ready: Promise<void>; targets: Set<SelectionTarget> } | undefined
  let limits = initialLimits
  const listeners = new Set<() => void>()

  function update(change: Partial<Snapshot>) {
    state = { ...state, ...change }
    for (const notify of listeners) notify()
  }

  function updateRow(id: number, change: Partial<DraftAttachment>) {
    update({ rows: state.rows.map(item => item.id === id ? { ...item, ...change } : item) })
  }

  function abortOperations() {
    if (!batch && !selection) return false
    batch?.abort()
    selection?.controller.abort()
    batch = undefined
    selection = undefined
    return true
  }

  function cancel() {
    if (!abortOperations()) return
    update({ checking: false, uploading: false, rows: state.rows.map(row => ({ ...row, progress: undefined })) })
  }

  function replaceRows(source: readonly DraftAttachment[]) {
    if (source === state.rows) return
    const now = Date.now()
    const rows = source.map(row => ({
      ...row,
      id: ++id,
      url: visible ? preview(row.file) : '',
      progress: undefined,
      receipt: row.receipt && !row.receipt.expired && row.receipt.expires_at > now ? { ...row.receipt } : undefined,
    }))
    abortOperations()
    state.rows.forEach(release)
    update({ rows, error: '', notice: '', checking: false, uploading: false })
  }

  function reset() {
    cancel()
    state.rows.forEach(release)
    update({ rows: [], error: '', notice: '' })
  }

  function setVisible(next: boolean) {
    visible = next
    if (!next) cancel()
    if (!state.rows.length) return
    update({ rows: state.rows.map(row => {
      if (!next) release(row)
      return { ...row, url: next ? row.url || preview(row.file) : '' }
    }) })
  }

  async function append(files: File[], field?: string, single = false) {
    if (!enabled || !visible || batch || !files.length) return
    const first = !selection
    const current = selection ??= { controller: new AbortController(), ready: Promise.resolve(), targets: new Set() }
    const target: SelectionTarget = { field }
    current.targets.add(target)
    const ready = current.ready.then(() => checkSelection(files, current.controller.signal, target, single))
    current.ready = ready
    if (first) update({ checking: true, error: '', notice: '' })
    try {
      await ready
    } finally {
      current.targets.delete(target)
      if (selection === current && current.ready === ready) {
        selection = undefined
        update({ checking: false })
      }
    }
  }

  async function checkSelection(files: File[], signal: AbortSignal, target: SelectionTarget, single: boolean) {
    if (signal.aborted) return
    const validate = (rows: File[]) => limits ? fileSelectionError(rows, limits) : imageSelectionError(rows)
    const invalid = files.map(file => validate([file])).find(Boolean)
    if (invalid) return update({ error: invalid })
    try {
      const existing = target.orphaned ? [] : state.rows.filter(row => !row.orphaned && row.field === target.field)
      const seen = new Set(existing.map(row => row.digest))
      const selected = state.rows.map(row => row.file)
      const added: Pick<DraftAttachment, 'file' | 'digest'>[] = []
      let duplicates = 0
      for (const file of files) {
        const digest = await fileDigest(file, signal)
        if (signal.aborted) return
        if (seen.has(digest)) {
          duplicates++
          continue
        }
        seen.add(digest)
        if (single && existing.length + added.length >= 1) {
          return update({ error: '参数「' + target.field + '」只能添加一个附件。' })
        }
        selected.push(file)
        const error = validate(selected)
        if (error) return update({ error })
        added.push({ file, digest })
      }
      const rows = added.map(row => ({ ...row, ...target, id: ++id, url: preview(row.file) }))
      update({
        rows: [...state.rows, ...rows],
        notice: duplicates ? '已跳过内容相同的附件。' : state.notice,
      })
    } catch {
      if (!signal.aborted) update({ error: '无法校验文件内容，请重新选择文件。' })
    }
  }

  // A removed field's draft remains visible for removal, even if the name is reused.
  function updateField(previous: string, next?: string) {
    if (previous === next) return
    for (const target of selection?.targets ?? []) {
      if (!target.orphaned && target.field === previous) {
        if (next === undefined) target.orphaned = true
        else target.field = next
      }
    }
    if (!state.rows.some(row => !row.orphaned && row.field === previous)) return
    if (batch) cancel()
    update({ rows: state.rows.map(row => {
      if (row.orphaned || row.field !== previous) return row
      return next === undefined ? { ...row, orphaned: true } : { ...row, field: next }
    }) })
  }

  function remove(row: DraftAttachment) {
    if (batch || selection) return
    release(row)
    update({ rows: state.rows.filter(item => item.id !== row.id), error: '', notice: '' })
  }

  function move(index: number, to: number) {
    if (batch || selection || to < 0 || to >= state.rows.length) return
    const rows = [...state.rows]
    rows.splice(to, 0, ...rows.splice(index, 1))
    update({ rows })
  }

  // The server may already have attached these IDs to an unconfirmed run.
  // Keep the same local files, and obtain new IDs only on the next send.
  function requireReupload() {
    if (batch || !state.rows.length) return
    update({ rows: state.rows.map(row => ({ ...row, receipt: undefined })) })
  }

  async function prepare() {
    if (!visible || batch || selection || state.error || state.rows.some(row => row.orphaned)) return
    if (!state.rows.length) return { receipts: [], refs: undefined }
    if (!enabled) return
    const files = state.rows.map(row => row.file)
    const error = limits ? fileSelectionError(files, limits) : imageSelectionError(files)
    if (error) {
      update({ error })
      return
    }
    const controller = new AbortController()
    batch = controller
    const { signal } = controller
    const rows = state.rows.map(row => ({ ...row, error: undefined, progress: undefined,
      receipt: row.receipt && row.receipt.expires_at > Date.now() ? row.receipt : undefined }))
    update({ rows, uploading: true })

    // Keep successful receipts for retries. The selection order is independent
    // of the order in which uploads complete.
    const pending = rows.filter(row => !row.receipt)
    async function worker() {
      while (!signal.aborted) {
        const row = pending.shift()
        if (!row) return
        let change: Partial<DraftAttachment>
        let lastProgress = -1
        let settled = false
        try {
          const receipt = await uploadChatAttachment(workspace, app, origin, row.file, signal, row.digest, percent => {
            if (settled || signal.aborted || batch !== controller || percent <= lastProgress) return
            lastProgress = percent
            updateRow(row.id, { progress: percent })
          })
          change = { receipt }
        } catch (err) {
          change = { error: getApiErrorMessage(err, '文件上传失败。') }
        } finally {
          settled = true
        }
        if (signal.aborted) return
        if (change.error) pending.length = 0
        updateRow(row.id, { ...change, progress: undefined })
      }
    }

    try {
      await Promise.all([worker(), worker()])
      if (signal.aborted) return
      const receipts = state.rows.flatMap(row => row.receipt ? [row.receipt] : [])
      if (receipts.length !== rows.length) return
      if (receipts.some(row => row.expires_at <= Date.now())) {
        update({ error: '附件已过期，请关闭提示后重试。' })
        return
      }
      const refs = attachmentRefs(state.rows.flatMap(row => row.receipt
        ? [{ ...row.receipt, field: row.field }] : []))
      return { receipts, refs }
    } finally {
      if (batch === controller) {
        batch = undefined
        update({ uploading: false })
      }
    }
  }

  return {
    subscribe(notify: () => void) {
      listeners.add(notify)
      return () => { listeners.delete(notify) }
    },
    snapshot: () => state, setVisible, append, updateField, remove, move, prepare, cancel, reset, replaceRows, requireReupload,
    setFileLimits: (next?: FileLimits) => { limits = next },
    reportError: (error: string) => update({ error }),
    dismiss: () => update({ error: '', notice: '' }),
  }
}
