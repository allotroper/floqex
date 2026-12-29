import { Fragment, useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { createPortal } from 'react-dom'
import {
  datasetApi,
  DEFAULT_RETRIEVAL_METHOD,
  parseRetrievalMethodFromApi,
  retrievalMethodPayloadToGoShape,
  type RetrievalMethodPayload,
} from '@/api/dataset'
import type { GroupedSelectGroup } from '@/components/GroupedSelect'
import KnowledgeBaseRetrievalForm from '@/components/KnowledgeBaseRetrievalForm'
import { ProviderUpsertModal } from '@/plugins/provider-form'

type RetrievalMeta = Record<string, { providerId: string; modelName: string }>

export default function KnowledgeBaseRetrievalSettings({
  workspaceId,
  databaseId,
  nodeId,
  storedGo,
  embeddingModelMeta,
  rerankerGroups,
  rerankerModelMeta,
  onCommitRetrieval,
  onReloadKbProviders,
  requireDatabase = true,
  panelMode = 'popover',
}: {
  workspaceId: string
  databaseId: string
  nodeId: string
  storedGo: unknown
  embeddingModelMeta: RetrievalMeta
  rerankerGroups: GroupedSelectGroup[]
  rerankerModelMeta: RetrievalMeta
  onCommitRetrieval: (go: ReturnType<typeof retrievalMethodPayloadToGoShape>) => void
  onReloadKbProviders: () => void
  requireDatabase?: boolean
  panelMode?: 'popover' | 'inline'
}) {
  const isInlineMode = panelMode === 'inline'
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<RetrievalMethodPayload>(DEFAULT_RETRIEVAL_METHOD)
  const latestDraft = useRef(draft)
  const wrapRef = useRef<HTMLDivElement>(null)
  const popoverRef = useRef<HTMLDivElement>(null)
  const [popoverStyle, setPopoverStyle] = useState<{
    top: number
    left: number
    width: number
    maxHeight: number
  } | null>(null)
  const embedMetaRef = useRef(embeddingModelMeta)
  const rrMetaRef = useRef(rerankerModelMeta)
  embedMetaRef.current = embeddingModelMeta
  rrMetaRef.current = rerankerModelMeta

  const [providerUpsertOpen, setProviderUpsertOpen] = useState(false)
  const [providerUpsertModelType, setProviderUpsertModelType] = useState<'reranker'>('reranker')

  useEffect(() => {
    if (isInlineMode) return
    if (!open) return
    const onDoc = (e: MouseEvent) => {
      const target = e.target as Node
      if (wrapRef.current?.contains(target)) return
      if (popoverRef.current?.contains(target)) return
      setOpen(false)
    }
    document.addEventListener('mousedown', onDoc)
    return () => document.removeEventListener('mousedown', onDoc)
  }, [open, isInlineMode])

  useEffect(() => {
    if (isInlineMode) return
    if (!open) return
    const updatePopoverPosition = () => {
      const wrap = wrapRef.current
      if (!wrap) return
      const rect = wrap.getBoundingClientRect()
      const viewportPadding = 16
      const width = Math.min(340, Math.max(260, window.innerWidth - viewportPadding * 2))
      let left = rect.right - width
      left = Math.max(viewportPadding, Math.min(left, window.innerWidth - viewportPadding - width))
      const top = Math.min(rect.bottom + 4, window.innerHeight - viewportPadding)
      const maxHeight = Math.max(220, Math.min(560, window.innerHeight - top - viewportPadding))
      setPopoverStyle({ top, left, width, maxHeight })
    }

    updatePopoverPosition()
    window.addEventListener('resize', updatePopoverPosition)
    window.addEventListener('scroll', updatePopoverPosition, true)
    return () => {
      window.removeEventListener('resize', updatePopoverPosition)
      window.removeEventListener('scroll', updatePopoverPosition, true)
    }
  }, [open, isInlineMode])

  useEffect(() => {
    if (!open) {
      setPopoverStyle(null)
    }
  }, [open])

  useEffect(() => {
    setOpen(false)
  }, [nodeId])

  const panelOpen = isInlineMode || open

  useEffect(() => {
    if (!panelOpen) return
    let cancelled = false
    ;(async () => {
      let rm: unknown = storedGo
      if (rm == null && requireDatabase && databaseId && workspaceId) {
        try {
          const { data } = await datasetApi.getProcessRule(workspaceId, databaseId)
          const ds = data.data?.dataset as { retrieval_method?: unknown } | undefined
          rm = ds?.retrieval_method
        } catch {
          /* ignore */
        }
      }
      if (cancelled) return
      const next = parseRetrievalMethodFromApi(
        rm,
        embedMetaRef.current,
        rrMetaRef.current,
        DEFAULT_RETRIEVAL_METHOD,
      )
      latestDraft.current = next
      setDraft(next)
    })()
    return () => {
      cancelled = true
    }
  }, [panelOpen, storedGo, databaseId, workspaceId, requireDatabase])

  const pushDraft: Dispatch<SetStateAction<RetrievalMethodPayload>> = (action) => {
    const next = typeof action === 'function' ? action(latestDraft.current) : action
    latestDraft.current = next
    setDraft(next)
    onCommitRetrieval(retrievalMethodPayloadToGoShape(next))
  }

  const disabled = requireDatabase ? !databaseId : false
  const radioPrefix = `wf-kb-retrieval-${nodeId}`

  const panelContent = (
    <div
      ref={isInlineMode ? undefined : popoverRef}
      className={`wf-kb-retrieval-popover${isInlineMode ? ' wf-kb-retrieval-popover--inline' : ' wf-kb-retrieval-popover--portal'}`}
      role={isInlineMode ? 'group' : 'dialog'}
      aria-label="知识库检索设置"
      style={isInlineMode ? undefined : popoverStyle ?? undefined}
      onMouseDown={isInlineMode ? undefined : (e) => e.stopPropagation()}
    >
      <KnowledgeBaseRetrievalForm
        method={draft}
        setMethod={pushDraft}
        rerankerGroups={rerankerGroups}
        rerankerModelMeta={rerankerModelMeta}
        radioPrefix={radioPrefix}
        onCreateRerankProvider={() => {
          setProviderUpsertModelType('reranker')
          setProviderUpsertOpen(true)
        }}
      />
    </div>
  )

  return (
    <Fragment>
      {isInlineMode ? (
        panelContent
      ) : (
        <div className="wf-model-params-popover-wrap" ref={wrapRef}>
          <button
            type="button"
            className={`wf-model-params-icon-btn${open ? ' wf-model-params-icon-btn--open' : ''}`}
            disabled={disabled}
            title={disabled ? '请先选择知识库' : '检索设置'}
            aria-expanded={open}
            aria-haspopup="dialog"
            onClick={() => !disabled && setOpen((o) => !o)}
          >
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
              strokeLinejoin="round"
              aria-hidden
            >
              <circle cx="11" cy="11" r="6" />
              <path d="m16 16 4 4" />
              <path d="M11 8v6M8 11h6" />
            </svg>
          </button>
          {open && popoverStyle ? createPortal(panelContent, document.body) : null}
        </div>
      )}
      {workspaceId ? (
        <ProviderUpsertModal
          workspaceId={workspaceId}
          open={providerUpsertOpen}
          mode="create"
          defaultModelTypeForNew={providerUpsertModelType}
          onClose={() => setProviderUpsertOpen(false)}
          onSuccess={() => {
            onReloadKbProviders()
            setProviderUpsertOpen(false)
          }}
        />
      ) : null}
    </Fragment>
  )
}
