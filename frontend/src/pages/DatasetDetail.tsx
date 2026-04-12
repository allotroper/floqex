import { useState, useEffect, useRef } from 'react'
import { useParams, Link, useNavigate } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { api, getApiErrorMessage, type ApiResponse } from '@/api/client'
import {
  datasetApi,
  DEFAULT_RETRIEVAL_METHOD,
  parseRetrievalMethodFromApi,
  type DatasetDocument,
  type HitTestingResult,
  type ProcessRulePayload,
  type RetrievalMethodPayload,
} from '@/api/dataset'
import { workspaceApi, type Provider } from '@/api/workspace'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import ConfirmDialog from '@/components/ConfirmDialog'
import KnowledgeBaseRetrievalForm from '@/components/KnowledgeBaseRetrievalForm'
import { ProviderUpsertModal } from '@/plugins/provider-form'

const CHUNK_SIZE = 5 * 1024 * 1024 // 5MB

type ActiveTab = 'documents' | 'hitTesting' | 'settings'

const DEFAULT_PROCESS_RULE: ProcessRulePayload = {
  rules: {
    pre_processing_rules: [
      { rule: 'remove_extra_spaces', enabled: true },
      { rule: 'remove_urls_emails', enabled: false },
    ],
    segmentation: {
      separator: '\n\n',
      max_tokens: 500,
      chunk_overlap: 50,
    },
  },
  mode: 'manual',
}

function parseProcessRuleFromApi(raw: unknown): ProcessRulePayload {
  if (!raw || typeof raw !== 'object') return DEFAULT_PROCESS_RULE
  const source = raw as {
    mode?: unknown
    rules?: {
      mode?: unknown
      rules?: {
        pre_processing_rules?: Array<{ rule?: unknown; enabled?: unknown; enable?: unknown }>
        segmentation?: { separator?: unknown; max_tokens?: unknown; chunk_overlap?: unknown }
      }
      pre_processing_rules?: Array<{ rule?: unknown; enabled?: unknown; enable?: unknown }>
      segmentation?: { separator?: unknown; max_tokens?: unknown; chunk_overlap?: unknown }
    }
  }

  const nestedRules =
    source.rules && typeof source.rules === 'object' && source.rules.rules && typeof source.rules.rules === 'object'
      ? source.rules.rules
      : source.rules
  const preRules = Array.isArray(nestedRules?.pre_processing_rules)
    ? nestedRules.pre_processing_rules
    : DEFAULT_PROCESS_RULE.rules.pre_processing_rules
  const segmentationRaw = nestedRules?.segmentation

  const modeRaw =
    source.mode ??
    (source.rules && typeof source.rules === 'object' ? source.rules.mode : undefined) ??
    DEFAULT_PROCESS_RULE.mode
  const mode: ProcessRulePayload['mode'] = modeRaw === 'automatic' ? 'automatic' : 'manual'

  return {
    mode,
    rules: {
      pre_processing_rules: preRules.map((r) => {
        const item = r as { rule?: unknown; enabled?: unknown; enable?: unknown }
        return {
          rule: typeof item.rule === 'string' ? item.rule : '',
          enabled: Boolean(item.enabled ?? item.enable),
        }
      }),
      segmentation: {
        separator:
          typeof segmentationRaw?.separator === 'string'
            ? segmentationRaw.separator
            : DEFAULT_PROCESS_RULE.rules.segmentation.separator,
        max_tokens:
          typeof segmentationRaw?.max_tokens === 'number'
            ? segmentationRaw.max_tokens
            : DEFAULT_PROCESS_RULE.rules.segmentation.max_tokens,
        chunk_overlap:
          typeof segmentationRaw?.chunk_overlap === 'number'
            ? segmentationRaw.chunk_overlap
            : DEFAULT_PROCESS_RULE.rules.segmentation.chunk_overlap,
      },
    },
  }
}

interface UploadStorage {
  id: string
  key: string
  upload_id: string
  name: string
  file_size: number
  extension: string
  mime_type: string
  path: string
  created_at: string
  updated_at: string
}

interface UploadChunkResponse {
  key: string
  upload_id: string
  storage?: UploadStorage
}

function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  if (bytes < 1024) return `${bytes} bytes`
  const kb = bytes / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  return `${(kb / 1024).toFixed(2)} MB`
}

function formatDateTime(iso?: string) {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function indexStatusLabel(status: string) {
  const map: Record<string, string> = {
    done: '已完成',
    indexing: '索引中',
    parsing: '解析中',
    error: '失败',
    pending: '待处理',
    waiting: '等待中',
  }
  return map[status] ?? status
}

function isVideoUrl(url: string) {
  const u = url.split('?')[0].toLowerCase()
  return u.endsWith('.mp4') || u.endsWith('.webm') || u.endsWith('.ogg') || u.endsWith('.mov')
}

function isImageUrl(url: string) {
  const u = url.split('?')[0].toLowerCase()
  return u.endsWith('.png') || u.endsWith('.jpg') || u.endsWith('.jpeg') || u.endsWith('.gif') || u.endsWith('.webp')
}

function renderRichContent(content: string) {
  const text = content ?? ''
  const re = /!\[([^\]]*)\]\(([^)]+)\)/g
  const parts: React.ReactNode[] = []
  let last = 0
  let m: RegExpExecArray | null

  while ((m = re.exec(text))) {
    const [raw, alt, urlRaw] = m
    const url = urlRaw.trim()
    const start = m.index
    if (start > last) {
      parts.push(
        <span key={`t-${start}`} className="hit-rich-text">
          {text.slice(last, start)}
        </span>
      )
    }
    if (url && isVideoUrl(url)) {
      parts.push(
        <video key={`v-${start}`} className="hit-rich-media" src={url} controls preload="metadata" />
      )
    } else if (url && isImageUrl(url)) {
      parts.push(
        <img key={`i-${start}`} className="hit-rich-media" src={url} alt={alt || 'image'} loading="lazy" />
      )
    } else if (url) {
      parts.push(
        <a key={`a-${start}`} className="hit-rich-link" href={url} target="_blank" rel="noreferrer">
          {alt || url}
        </a>
      )
    }
    last = start + raw.length
  }

  if (last < text.length) {
    parts.push(
      <span key={`t-end`} className="hit-rich-text">
        {text.slice(last)}
      </span>
    )
  }

  return parts.length ? parts : <span className="hit-rich-text">{text}</span>
}

export default function DatasetDetail() {
  const { workspaceId, datasetId } = useParams()
  const navigate = useNavigate()
  const { currentId } = useWorkspace()
  const [activeTab, setActiveTab] = useState<ActiveTab>('documents')
  const [documents, setDocuments] = useState<DatasetDocument[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [page, setPage] = useState(1)
  const [totalPage, setTotalPage] = useState(1)
  const [totalCount, setTotalCount] = useState(0)
  const [updatingDocId, setUpdatingDocId] = useState<string | null>(null)
  const [editingDocId, setEditingDocId] = useState<string | null>(null)
  const [editingName, setEditingName] = useState('')
  const [deletingDocId, setDeletingDocId] = useState<string | null>(null)
  const [confirmDeleteDoc, setConfirmDeleteDoc] = useState<DatasetDocument | null>(null)
  const [showAddFileModal, setShowAddFileModal] = useState(false)
  const [addFile, setAddFile] = useState<File | null>(null)
  const [addUploading, setAddUploading] = useState(false)
  const [addProgress, setAddProgress] = useState(0)
  const [addError, setAddError] = useState('')
  const [addSuccess, setAddSuccess] = useState('')
  const [addStorage, setAddStorage] = useState<UploadStorage | null>(null)
  const [addDragOver, setAddDragOver] = useState(false)
  const [addSubmitLoading, setAddSubmitLoading] = useState(false)
  const [datasetName, setDatasetName] = useState<string | null>(null)
  const [datasetProcessRule, setDatasetProcessRule] = useState<ProcessRulePayload>(DEFAULT_PROCESS_RULE)
  const [showProcessRuleModal, setShowProcessRuleModal] = useState(false)
  const [editingProcessRule, setEditingProcessRule] = useState<ProcessRulePayload>(DEFAULT_PROCESS_RULE)
  const [processRuleSaving, setProcessRuleSaving] = useState(false)
  const [processRuleError, setProcessRuleError] = useState('')
  const perPage = 10

  // Hit testing
  const [hitQuery, setHitQuery] = useState('')
  const [hitMethod, setHitMethod] = useState<RetrievalMethodPayload>(DEFAULT_RETRIEVAL_METHOD)
  const [hitLoading, setHitLoading] = useState(false)
  const [hitResults, setHitResults] = useState<HitTestingResult[]>([])
  const [hitConfigLoading, setHitConfigLoading] = useState(false)
  const [hitMethodLoaded, setHitMethodLoaded] = useState(false)

  // Settings
  const [settingsName, setSettingsName] = useState('')
  const [settingsDesc, setSettingsDesc] = useState('')
  const [settingsEmbeddingModel, setSettingsEmbeddingModel] = useState('')
  const [settingsEmbeddingProviderId, setSettingsEmbeddingProviderId] = useState('')
  const [embeddingModelMeta, setEmbeddingModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [embeddingGroups, setEmbeddingGroups] = useState<GroupedSelectGroup[]>([])
  const [rerankerModelMeta, setRerankerModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [rerankerGroups, setRerankerGroups] = useState<GroupedSelectGroup[]>([])
  const [settingsSaving, setSettingsSaving] = useState(false)
  const [confirmDeleteDataset, setConfirmDeleteDataset] = useState(false)
  const [deletingDataset, setDeletingDataset] = useState(false)
  const [deleteDatasetError, setDeleteDatasetError] = useState('')
  const pendingEmbeddingModelId = useRef<string | null>(null)
  const pendingRerankerModelId = useRef<string | null>(null)
  const providerUpsertKindRef = useRef<'text-embedding' | 'reranker'>('text-embedding')
  const [providerUpsertOpen, setProviderUpsertOpen] = useState(false)
  const [providerUpsertDefaultModelType, setProviderUpsertDefaultModelType] = useState<
    'text-embedding' | 'reranker'
  >('text-embedding')
  const [providerListKey, setProviderListKey] = useState(0)

  useEffect(() => {
    if (currentId !== workspaceId || !workspaceId || !datasetId) {
      setLoading(false)
      return
    }
    const load = async () => {
      setLoading(true)
      setError('')
      try {
        const [datasetsRes, docsRes] = await Promise.all([
          workspaceApi.getDatasets(workspaceId),
          datasetApi.getDocuments(workspaceId, datasetId, {
            page,
            per_page: perPage,
          }),
        ])
        if (datasetsRes.data.status === 0 && datasetsRes.data.data?.datasets) {
          const name =
            datasetsRes.data.data.datasets.find((d) => d.id === datasetId)
              ?.name ?? null
          setDatasetName(name)
        }
        if (docsRes.data.status === 0 && docsRes.data.data) {
          setDocuments(docsRes.data.data.documents ?? [])
          const p = docsRes.data.data.pager
          if (p) {
            setTotalPage(p.TotalPage ?? 1)
            setTotalCount(p.TotalCount ?? 0)
          }
        }
      } catch (e) {
        setError(getApiErrorMessage(e, '加载文档列表失败'))
      } finally {
        setLoading(false)
      }
    }
    load()
  }, [currentId, workspaceId, datasetId, page])

  useEffect(() => {
    if (!workspaceId) return
    let cancelled = false
    const loadProviders = async () => {
      try {
        const { data } = await workspaceApi.getProviders(workspaceId, { model_type: 'text-embedding' })
        const providers = (data.data ?? []) as Provider[]
        const groups: GroupedSelectGroup[] =
          providers
            .filter((p) => p?.is_available !== false)
            .map((p) => {
              const opts =
                (p.models ?? [])
                  .filter((m) => m?.is_available !== false && m?.model_type === 'text-embedding')
                  .map((m) => ({
                    value: m.id,
                    label: m.model_name,
                  })) ?? []
              return {
                key: p.id,
                title: p.provider_name,
                subtitle: p.remark || undefined,
                options: opts,
              }
            })
            .filter((g) => g.options.length > 0) ?? []

        if (cancelled) return
        setEmbeddingGroups(groups)
        const nextMeta: Record<string, { providerId: string; modelName: string }> = {}
        providers.forEach((p) => {
          ;(p.models ?? []).forEach((m) => {
            if (m?.is_available !== false && m?.model_type === 'text-embedding') {
              nextMeta[m.id] = { providerId: p.id, modelName: m.model_name }
            }
          })
        })
        setEmbeddingModelMeta(nextMeta)

        setSettingsEmbeddingModel((prev) => {
          const flat = groups.flatMap((g) => g.options)
          const pend = pendingEmbeddingModelId.current
          if (pend && flat.some((o) => o.value === pend)) {
            pendingEmbeddingModelId.current = null
            return pend
          }
          if (prev && flat.some((o) => o.value === prev)) return prev
          return flat[0]?.value ?? prev
        })
      } catch {
        if (cancelled) return
        setEmbeddingGroups([])
        setEmbeddingModelMeta({})
      }
    }
    const loadRerankers = async () => {
      try {
        const { data } = await workspaceApi.getProviders(workspaceId, { model_type: 'reranker' })
        const providers = (data.data ?? []) as Provider[]
        const groups: GroupedSelectGroup[] =
          providers
            .filter((p) => p?.is_available !== false)
            .map((p) => {
              const opts =
                (p.models ?? [])
                  .filter((m) => m?.is_available !== false && m?.model_type === 'reranker')
                  .map((m) => ({
                    value: m.id,
                    label: m.model_name,
                  })) ?? []
              return {
                key: p.id,
                title: p.provider_name,
                subtitle: p.remark || undefined,
                options: opts,
              }
            })
            .filter((g) => g.options.length > 0) ?? []

        if (cancelled) return
        setRerankerGroups(groups)
        const nextMeta: Record<string, { providerId: string; modelName: string }> = {}
        providers.forEach((p) => {
          ;(p.models ?? []).forEach((m) => {
            if (m?.is_available !== false && m?.model_type === 'reranker') {
              nextMeta[m.id] = { providerId: p.id, modelName: m.model_name }
            }
          })
        })
        setRerankerModelMeta(nextMeta)

        setHitMethod((prev) => {
          if (!prev.reranking_enable) return prev
          const flat = groups.flatMap((g) => g.options)
          const pend = pendingRerankerModelId.current
          if (pend && flat.some((o) => o.value === pend)) {
            pendingRerankerModelId.current = null
            return { ...prev, reranking_model: pend, reranking_model_name: nextMeta[pend]?.modelName ?? '' }
          }
          const current = prev.reranking_model
          if (current && flat.some((o) => o.value === current)) return prev
          const nextId = flat[0]?.value ?? ''
          return { ...prev, reranking_model: nextId, reranking_model_name: nextMeta[nextId]?.modelName ?? '' }
        })
      } catch {
        if (cancelled) return
        setRerankerGroups([])
        setRerankerModelMeta({})
      }
    }
    void loadProviders()
    void loadRerankers()
    return () => {
      cancelled = true
    }
  }, [workspaceId, providerListKey])

  useEffect(() => {
    if (!settingsEmbeddingModel) return
    const meta = embeddingModelMeta[settingsEmbeddingModel]
    if (!meta) return
    setSettingsEmbeddingProviderId(meta.providerId)
    setHitMethod((prev) => ({
      ...prev,
      weights: {
        ...prev.weights,
        weight_vector: {
          ...prev.weights.weight_vector,
          embedding_model: settingsEmbeddingModel,
          embedding_model_name: meta.modelName,
          embedding_provider_id: meta.providerId,
          embedding_provider_model_id: settingsEmbeddingModel,
        },
      },
    }))
  }, [settingsEmbeddingModel, embeddingModelMeta])

  useEffect(() => {
    if (!workspaceId || !datasetId) return
    if (hitConfigLoading || hitMethodLoaded) return
    // 默认加载知识库检索参数（process-rule -> dataset.retrieval_method）
    const loadConfig = async () => {
      setHitConfigLoading(true)
      try {
        const { data } = await datasetApi.getProcessRule(workspaceId, datasetId)
        if (data.status === 0 && data.data?.dataset) {
          const ds = data.data.dataset as {
            name?: string
            description?: string
            indexing_method?: 'expensive'
            model?: string
            model_id?: string
            embedding_model?: string
            embedding_model_id?: string
            retrieval_method?: any
          }
          const processRule = parseProcessRuleFromApi((data.data as { process_rule?: unknown }).process_rule)
          setDatasetProcessRule(processRule)
          setEditingProcessRule(processRule)
          const rm = ds.retrieval_method
          if (rm && typeof rm === 'object') {
            setHitMethod((prev) =>
              parseRetrievalMethodFromApi(rm, embeddingModelMeta, rerankerModelMeta, prev),
            )
          }
          if (typeof ds.name === 'string') setSettingsName(ds.name)
          if (typeof ds.description === 'string') setSettingsDesc(ds.description)
          const embFromRetrieval =
            rm?.weights?.weight_vector?.embedding_model_id ?? rm?.weights?.weight_vector?.embedding_model
          if (typeof embFromRetrieval === 'string' && embFromRetrieval) {
            if (embeddingModelMeta[embFromRetrieval]) {
              setSettingsEmbeddingModel(embFromRetrieval)
            } else {
              const matchedByName = Object.entries(embeddingModelMeta).find(
                ([, meta]) => meta.modelName === embFromRetrieval,
              )?.[0]
              if (matchedByName) setSettingsEmbeddingModel(matchedByName)
              else setSettingsEmbeddingModel(embFromRetrieval)
            }
          } else {
            const emb = ds.embedding_model_id ?? ds.model_id ?? ds.embedding_model ?? ds.model
            if (typeof emb === 'string' && emb) {
              if (embeddingModelMeta[emb]) {
                setSettingsEmbeddingModel(emb)
              } else {
                const matchedId = Object.entries(embeddingModelMeta).find(
                  ([, meta]) => meta.modelName === emb,
                )?.[0]
                if (matchedId) setSettingsEmbeddingModel(matchedId)
              }
            }
          }

          if (!datasetName) setDatasetName(ds.name ?? null)
          setHitMethodLoaded(true)
        }
      } catch {

      } finally {
        setHitConfigLoading(false)
      }
    }
    void loadConfig()
  }, [workspaceId, datasetId, hitConfigLoading, hitMethodLoaded, embeddingModelMeta, rerankerModelMeta])

  useEffect(() => {
    setHitMethodLoaded(false)
    setHitResults([])
  }, [workspaceId, datasetId])

  const saveSettings = async () => {
    if (!workspaceId || !datasetId) return
    const name = settingsName.trim()
    const description = settingsDesc.trim()
    if (!name || !description) return
    if (!settingsEmbeddingModel || !settingsEmbeddingProviderId) return
    setSettingsSaving(true)
    try {
      const { data } = await datasetApi.updateDataset(workspaceId, datasetId, {
        name,
        description,
        embedding_provider_id: settingsEmbeddingProviderId,
        embedding_provider_model_id: settingsEmbeddingModel,
        indexing_method: 'expensive',
        retrieval_method: {
          ...hitMethod,
          reranking_model_name: hitMethod.reranking_enable
            ? (rerankerModelMeta[hitMethod.reranking_model]?.modelName ?? '')
            : '',
          reranking_provider_id: hitMethod.reranking_enable
            ? (rerankerModelMeta[hitMethod.reranking_model]?.providerId ?? '')
            : '',
          reranking_provider_model_id: hitMethod.reranking_enable ? hitMethod.reranking_model : '',
        },
      })
      if (data.status === 0) {
        setDatasetName(name)
      }
    } catch {

    } finally {
      setSettingsSaving(false)
    }
  }

  const confirmDeleteDatasetAction = async () => {
    if (!workspaceId || !datasetId) return
    setDeletingDataset(true)
    setDeleteDatasetError('')
    try {
      const { data } = await datasetApi.deleteDataset(workspaceId, datasetId)
      if (data.status === 0) {
        setConfirmDeleteDataset(false)
        navigate('/datasets')
      }
    } catch (e) {
      setConfirmDeleteDataset(false)
      setDeleteDatasetError(getApiErrorMessage(e, '删除知识库失败'))
    } finally {
      setDeletingDataset(false)
    }
  }

  const handleToggleEnable = async (doc: DatasetDocument) => {
    if (!workspaceId || !datasetId || updatingDocId) return
    const next = !doc.enable
    setUpdatingDocId(doc.id)
    try {
      const { data } = await datasetApi.updateDocumentStatus(
        workspaceId,
        datasetId,
        doc.id,
        { enable: next }
      )
      if (data.status === 0) {
        setDocuments((prev) =>
          prev.map((d) => (d.id === doc.id ? { ...d, enable: next } : d))
        )
      }
    } catch {

    } finally {
      setUpdatingDocId(null)
    }
  }

  const openEditName = (doc: DatasetDocument) => {
    setEditingDocId(doc.id)
    setEditingName(doc.name)
  }

  const handleSaveName = async () => {
    if (!workspaceId || !datasetId || !editingDocId) return
    const name = editingName.trim()
    if (name.length < 2) return
    setUpdatingDocId(editingDocId)
    try {
      const { data } = await datasetApi.updateDocumentName(
        workspaceId,
        datasetId,
        editingDocId,
        { name }
      )
      if (data.status === 0) {
        setDocuments((prev) =>
          prev.map((d) => (d.id === editingDocId ? { ...d, name } : d))
        )
        setEditingDocId(null)
      }
    } catch {

    } finally {
      setUpdatingDocId(null)
    }
  }

  const handleDelete = async (doc: DatasetDocument) => {
    if (!workspaceId || !datasetId) return
    setConfirmDeleteDoc(doc)
  }

  const confirmDelete = async () => {
    if (!workspaceId || !datasetId || !confirmDeleteDoc) return
    const doc = confirmDeleteDoc
    setDeletingDocId(doc.id)
    try {
      const { data } = await datasetApi.deleteDocument(
        workspaceId,
        datasetId,
        doc.id
      )
      if (data.status === 0) {
        setDocuments((prev) => prev.filter((d) => d.id !== doc.id))
        setTotalCount((c) => Math.max(0, c - 1))
        setConfirmDeleteDoc(null)
      }
    } catch {

    } finally {
      setDeletingDocId(null)
    }
  }

  const openAddFileModal = () => {
    setShowAddFileModal(true)
    setAddFile(null)
    setAddStorage(null)
    setAddProgress(0)
    setAddError('')
    setAddSuccess('')
  }

  const setAddSelectedFile = (f: File | null) => {
    if (f && !/\.(txt|docx?|DOCX?)$/.test(f.name)) {
      setAddError('仅支持上传 TXT 和 Word（.doc/.docx）文件')
      setAddFile(null)
      setAddSuccess('')
      setAddProgress(0)
      return
    }
    setAddFile(f)
    setAddStorage(null)
    setAddError('')
    setAddSuccess('')
    setAddProgress(0)
    if (f && currentId) void handleAddUpload(f)
  }

  const handleAddUpload = async (targetFile: File) => {
    if (!currentId) return
    setAddError('')
    setAddSuccess('')
    setAddUploading(true)
    setAddProgress(0)
    try {
      const total = Math.max(1, Math.ceil(targetFile.size / CHUNK_SIZE))
      let uploadId: string | undefined
      let key: string | undefined
      let lastStorage: UploadStorage | null = null
      for (let i = 0; i < total; i += 1) {
        const start = i * CHUNK_SIZE
        const end = Math.min(targetFile.size, start + CHUNK_SIZE)
        const chunk = targetFile.slice(start, end)
        const formData = new FormData()
        formData.append('chunk', chunk, targetFile.name)
        formData.append('index', String(i + 1))
        formData.append('total', String(total))
        formData.append('type', 'datasets')
        formData.append('name', targetFile.name)
        if (key) formData.append('key', key)
        if (uploadId) formData.append('upload_id', uploadId)
        const res = await api.post<ApiResponse<UploadChunkResponse>>(
          `/v1/workspace/${currentId}/storage/upload-chunk`,
          formData,
          { headers: { 'Content-Type': 'multipart/form-data' } },
        )
        const payload = res.data.data
        if (payload?.upload_id) uploadId = payload.upload_id
        if (payload?.key) key = payload.key
        if (payload?.storage) lastStorage = payload.storage
        setAddProgress(Math.round(((i + 1) / total) * 100))
      }
      if (lastStorage) {
        setAddStorage(lastStorage)
        setAddSuccess('文件上传成功，可点击「添加为文档」加入知识库。')
      } else {
        setAddSuccess('文件上传成功。')
      }
    } catch (err) {
      setAddError(getApiErrorMessage(err, '上传失败'))
    } finally {
      setAddUploading(false)
    }
  }

  const handleAddAsDocument = async () => {
    if (!workspaceId || !datasetId || !addStorage) return
    setAddSubmitLoading(true)
    setAddError('')
    try {
      const { data } = await datasetApi.createDocument(workspaceId, datasetId, {
        source_type: 'upload_storage',
        source_id: addStorage.id,
      })
      if (data.status === 0) {
        setShowAddFileModal(false)
        setAddStorage(null)
        setAddFile(null)
        const { data: listData } = await datasetApi.getDocuments(
          workspaceId,
          datasetId,
          { page, per_page: perPage },
        )
        if (listData.status === 0 && listData.data) {
          setDocuments(listData.data.documents ?? [])
          const p = listData.data.pager
          if (p) {
            setTotalPage(p.TotalPage ?? 1)
            setTotalCount(p.TotalCount ?? 0)
          }
        }
      }
    } catch {

    } finally {
      setAddSubmitLoading(false)
    }
  }

  const openProcessRuleModal = () => {
    setProcessRuleError('')
    setEditingProcessRule(datasetProcessRule)
    setShowProcessRuleModal(true)
  }

  const updateProcessPreRule = (ruleKey: string, enabled: boolean) => {
    setEditingProcessRule((prev) => ({
      ...prev,
      rules: {
        ...prev.rules,
        pre_processing_rules: prev.rules.pre_processing_rules.map((r) =>
          r.rule === ruleKey ? { ...r, enabled } : r,
        ),
      },
    }))
  }

  const updateProcessSegmentation = (
    field: 'separator' | 'max_tokens' | 'chunk_overlap',
    value: string | number,
  ) => {
    setEditingProcessRule((prev) => ({
      ...prev,
      rules: {
        ...prev.rules,
        segmentation: {
          ...prev.rules.segmentation,
          [field]: value,
        },
      },
    }))
  }

  const saveProcessRule = async () => {
    if (!workspaceId || !datasetId) return
    setProcessRuleError('')
    setProcessRuleSaving(true)
    try {
      const { data } = await datasetApi.updateProcessRule(workspaceId, datasetId, {
        process_rule: editingProcessRule,
      })
      if (data.status === 0) {
        setDatasetProcessRule(editingProcessRule)
        setShowProcessRuleModal(false)
      }
    } catch (err) {
      setProcessRuleError(getApiErrorMessage(err, '保存分段规则失败'))
    } finally {
      setProcessRuleSaving(false)
    }
  }

  if (currentId !== workspaceId) return null

  const runHitTesting = async () => {
    if (!workspaceId || !datasetId) return
    const query = hitQuery.trim()
    if (!query) return
    setHitLoading(true)
    setHitResults([])
    try {
      const { data } = await datasetApi.hitTesting(workspaceId, datasetId, {
        query,
        retrieval_method: {
          ...hitMethod,
          reranking_model_name: hitMethod.reranking_enable
            ? (rerankerModelMeta[hitMethod.reranking_model]?.modelName ?? '')
            : '',
        },
      })
      if (data.status === 0 && Array.isArray(data.data)) {
        setHitResults(data.data)
      }
    } catch {

    } finally {
      setHitLoading(false)
    }
  }

  return (
    <div className="page">
      <div className="page-header-block">
        <Link to="/datasets" className="back-link">
          ← 返回知识库
        </Link>
        <div className="page-header-title-row">
          <h1>{datasetName ?? '知识库详情'}</h1>
        </div>
        <div className="page-header-desc">
          {settingsDesc.trim() ? settingsDesc : '暂无描述'}
        </div>
      </div>

      {loading ? (
        <p>加载中...</p>
      ) : error ? (
        <div className="error-msg">{error}</div>
      ) : (
        <div className="dataset-detail-layout">
          <div className="dataset-detail-main">
            {activeTab === 'documents' && (
              <section className="section-block">
                <div className="section-title-row">
                  <h2 className="section-title">文档列表</h2>
                  <div className="section-title-actions">
                    <button
                      type="button"
                      className="btn btn-secondary"
                      disabled={processRuleSaving}
                      onClick={openProcessRuleModal}
                    >
                      设置分段规则
                    </button>
                    <button
                      type="button"
                      className="btn btn-primary"
                      onClick={openAddFileModal}
                    >
                      添加文件
                    </button>
                  </div>
                </div>
                {documents.length === 0 ? (
                  <p className="text-muted">暂无文档</p>
                ) : (
                  <>
                    <ul className="doc-list">
                      {documents.map((doc) => (
                        <li key={doc.id} className="doc-list-item">
                          <Link
                            className="doc-list-item-link"
                            to={`/workspaces/${workspaceId}/datasets/${datasetId}/documents/${doc.id}`}
                            title="查看分段详情"
                          >
                            <div className="doc-list-item-main">
                              <span className="doc-list-item-name">{doc.name}</span>
                              <span
                                className={`doc-list-item-status doc-list-item-status--${doc.index_status}`}
                                title={doc.index_status}
                              >
                                {indexStatusLabel(doc.index_status)}
                              </span>
                              <div className="doc-list-item-actions">
                                <button
                                  type="button"
                                  className="doc-list-item-icon-btn"
                                  title="编辑名称"
                                  disabled={updatingDocId === doc.id || deletingDocId === doc.id}
                                  onClick={(e) => {
                                    e.preventDefault()
                                    e.stopPropagation()
                                    openEditName(doc)
                                  }}
                                  aria-label="编辑文档名称"
                                >
                                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/><path d="m15 5 4 4"/></svg>
                                </button>
                                <button
                                  type="button"
                                  className="doc-list-item-icon-btn doc-list-item-icon-btn--danger"
                                  title="删除文档"
                                  disabled={updatingDocId === doc.id || deletingDocId === doc.id}
                                  onClick={(e) => {
                                    e.preventDefault()
                                    e.stopPropagation()
                                    handleDelete(doc)
                                  }}
                                  aria-label="删除文档"
                                >
                                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/><line x1="10" x2="10" y1="11" y2="17"/><line x1="14" x2="14" y1="11" y2="17"/></svg>
                                </button>
                                <span className="doc-list-item-enable-label">{doc.enable ? '启用' : '关闭'}</span>
                                <button
                                  type="button"
                                  role="switch"
                                  aria-checked={doc.enable}
                                  aria-label={doc.enable ? '启用' : '关闭'}
                                  disabled={updatingDocId === doc.id}
                                  className={`kb-step2-switch kb-step2-switch--sm ${doc.enable ? 'kb-step2-switch--on' : ''}`}
                                  onClick={(e) => {
                                    e.preventDefault()
                                    e.stopPropagation()
                                    void handleToggleEnable(doc)
                                  }}
                                >
                                  <span className="kb-step2-switch-thumb" />
                                </button>
                              </div>
                            </div>
                            <div className="doc-list-item-meta">
                              <span>字数 {doc.word_count}</span>
                              {doc.index_status === 'done' && (
                                <>
                                  <span>Tokens {doc.tokens}</span>
                                  <span>索引耗时 {doc.indexing_latency}s</span>
                                </>
                              )}
                              <span>创建于 {formatDateTime(doc.created_at)}</span>
                            </div>
                          </Link>
                        </li>
                      ))}
                    </ul>

                    <div className="pagination pagination--in-card">
                      <button
                        type="button"
                        disabled={page <= 1 || totalPage <= 1}
                        onClick={() => setPage((p) => Math.max(1, p - 1))}
                      >
                        上一页
                      </button>

                      <div className="pagination-pages" aria-label="分页">
                        {(() => {
                          const safeTotalPage = Math.max(1, totalPage)
                          const items: Array<number | '...'> = []
                          const start = Math.max(1, page - 2)
                          const end = Math.min(safeTotalPage, page + 2)
                          if (start > 1) {
                            items.push(1)
                            if (start > 2) items.push('...')
                          }
                          for (let p = start; p <= end; p += 1) items.push(p)
                          if (end < safeTotalPage) {
                            if (end < safeTotalPage - 1) items.push('...')
                            items.push(safeTotalPage)
                          }
                          return items.map((it, idx) =>
                            it === '...' ? (
                              <span key={`e-${idx}`} className="pagination-ellipsis">
                                …
                              </span>
                            ) : (
                              <button
                                key={`p-${it}`}
                                type="button"
                                className={`pagination-page-btn ${it === page ? 'active' : ''}`}
                                onClick={() => setPage(it)}
                                disabled={safeTotalPage <= 1}
                                aria-current={it === page ? 'page' : undefined}
                              >
                                {it}
                              </button>
                            ),
                          )
                        })()}
                      </div>

                      <span className="pagination-info">
                        第 {page} / {Math.max(1, totalPage)} 页，共 {totalCount} 条
                      </span>

                      <button
                        type="button"
                        disabled={page >= totalPage || totalPage <= 1}
                        onClick={() => setPage((p) => Math.min(totalPage, p + 1))}
                      >
                        下一页
                      </button>
                    </div>
                  </>
                )}
              </section>
            )}

            {activeTab === 'hitTesting' && (
              <section className="section-block">
                <div className="section-title-row">
                  <h2 className="section-title">召回测试</h2>
                </div>
                <div className="hit-testing-layout">
                  <div className="hit-testing-left">
                    <div className="hit-card">
                      <div className="hit-card-head">
                        <span className="hit-card-title">召回文本</span>
                        <button
                          type="button"
                          className="btn btn-primary hit-run-btn"
                          disabled={hitLoading || hitConfigLoading || !hitQuery.trim()}
                          onClick={runHitTesting}
                        >
                          {hitLoading ? '检索中…' : '开始检索'}
                        </button>
                      </div>
                      <textarea
                        className="hit-textarea"
                        placeholder="输入文本，将返回召回的文档块。"
                        value={hitQuery}
                        onChange={(e) => setHitQuery(e.target.value)}
                        maxLength={2000}
                      />

                      <div className="hit-settings">
                        <h3 className="kb-step2-retrieval-title" style={{ marginTop: 0 }}>
                          检索设置
                        </h3>
                        <p className="kb-step2-desc">调整召回参数，便于快速对比效果。</p>
                        <KnowledgeBaseRetrievalForm
                          method={hitMethod}
                          setMethod={setHitMethod}
                          rerankerGroups={rerankerGroups}
                          rerankerModelMeta={rerankerModelMeta}
                          radioPrefix="hit"
                          onCreateRerankProvider={() => {
                            providerUpsertKindRef.current = 'reranker'
                            setProviderUpsertDefaultModelType('reranker')
                            setProviderUpsertOpen(true)
                          }}
                        />
                      </div>

                      <div className="hit-card-foot">
                        <span className="hit-count">
                          {hitQuery.length}/2000
                        </span>
                      </div>
                    </div>
                  </div>

                  <div className="hit-testing-right">
                    {hitResults.length === 0 ? (
                      <div className="hit-detail-empty">
                        <div className="hit-detail-empty-icon" aria-hidden="true">
                          <svg width="44" height="44" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
                            <path d="M21 21l-6-6" />
                            <circle cx="10" cy="10" r="6" />
                          </svg>
                        </div>
                        <div className="text-muted">暂无召回结果</div>
                      </div>
                    ) : (
                      <div className="kb-step2-preview hit-preview">
                        <div className="kb-step2-preview-header">
                          <span className="kb-step2-preview-title">召回结果</span>
                          <span className="kb-step2-preview-count">{hitResults.length} 条</span>
                        </div>
                        <div className="kb-step2-preview-body">
                          <ul className="kb-step2-chunk-list">
                            {hitResults.map((r, idx) => {
                              const score = typeof r.metadata?.score === 'number' ? r.metadata.score : undefined
                              const name = r.segment?.document?.name ?? '文档块'
                              const text = r.segment?.content ?? ''
                              return (
                                <li key={`${r.segment?.index_node_id ?? idx}-${idx}`} className="kb-step2-chunk-item">
                                  <div className="kb-step2-chunk-head">
                                    <span className="kb-step2-chunk-title">{name}</span>
                                    <span className="kb-step2-chunk-meta">
                                      {score != null ? `score ${score.toFixed(4)} · ` : ''}
                                      共 {text.length} 字符
                                    </span>
                                  </div>
                                  <div className="kb-step2-chunk-content hit-rich-content">
                                    {renderRichContent(text)}
                                  </div>
                                </li>
                              )
                            })}
                          </ul>
                        </div>
                      </div>
                    )}
                  </div>
                </div>
              </section>
            )}

            {activeTab === 'settings' && (
              <section className="section-block">
                <div className="section-title-row">
                  <h2 className="section-title">设置</h2>
                </div>
                <div className="settings-card">
                  <div className="settings-grid">
                    <div className="form-group">
                      <label>知识库名称</label>
                      <input
                        type="text"
                        value={settingsName}
                        onChange={(e) => setSettingsName(e.target.value)}
                        maxLength={100}
                        placeholder="请输入知识库名称"
                      />
                    </div>
                    <div className="form-group">
                      <label>Embedding 模型</label>
                      <GroupedSelect
                        value={settingsEmbeddingModel}
                        onChange={setSettingsEmbeddingModel}
                        placeholder="请选择 Embedding 模型"
                        groups={embeddingGroups}
                        footerAction={{
                          label: '创建新的模型供应',
                          onClick: () => {
                            providerUpsertKindRef.current = 'text-embedding'
                            setProviderUpsertDefaultModelType('text-embedding')
                            setProviderUpsertOpen(true)
                          },
                        }}
                      />
                    </div>
                  </div>

                  <div className="form-group">
                    <label>知识库描述</label>
                    <textarea
                      className="settings-textarea"
                      value={settingsDesc}
                      onChange={(e) => setSettingsDesc(e.target.value)}
                      maxLength={500}
                      placeholder="请输入知识库描述"
                    />
                    <div className="settings-count">{settingsDesc.length}/500</div>
                  </div>

                  <div className="settings-section">
                    <h3 className="kb-step2-retrieval-title">
                      检索设置
                    </h3>
                    <p className="kb-step2-desc">与召回测试一致，保存后将应用于该知识库。</p>
                    <KnowledgeBaseRetrievalForm
                      method={hitMethod}
                      setMethod={setHitMethod}
                      rerankerGroups={rerankerGroups}
                      rerankerModelMeta={rerankerModelMeta}
                      radioPrefix="settings"
                      onCreateRerankProvider={() => {
                        providerUpsertKindRef.current = 'reranker'
                        setProviderUpsertDefaultModelType('reranker')
                        setProviderUpsertOpen(true)
                      }}
                    />
                  </div>

                  <div className="settings-actions">
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={
                        settingsSaving ||
                        !settingsName.trim() ||
                        !settingsDesc.trim() ||
                        hitConfigLoading
                      }
                      onClick={saveSettings}
                    >
                      {settingsSaving ? '保存中…' : '保存设置'}
                    </button>
                  </div>
                </div>

                <div className="workspace-danger-zone">
                  <div className="settings-card">
                    <div className="settings-section-head">
                      <div className="settings-section-title">删除知识库</div>
                      <p className="settings-section-sub">
                        删除后，该知识库下的文档与分段将一并移除且不可恢复。
                      </p>
                    </div>
                    {deleteDatasetError ? (
                      <div className="error-msg" style={{ marginBottom: '0.75rem' }}>
                        {deleteDatasetError}
                      </div>
                    ) : null}
                    <div className="settings-actions">
                      <button
                        type="button"
                        className="btn btn-danger"
                        disabled={deletingDataset}
                        onClick={() => {
                          setDeleteDatasetError('')
                          setConfirmDeleteDataset(true)
                        }}
                      >
                        删除知识库
                      </button>
                    </div>
                  </div>
                </div>
              </section>
            )}

            {showProcessRuleModal && (
              <div
                className="modal-backdrop"
                onClick={() => !processRuleSaving && setShowProcessRuleModal(false)}
              >
                <div
                  className="modal doc-process-rule-modal"
                  onClick={(e) => e.stopPropagation()}
                >
                  <h3>设置分段规则</h3>
                  <p className="text-muted" style={{ marginBottom: '1rem' }}>
                    配置将保存到当前知识库，后续新增文档会按此规则处理。
                  </p>
                  <div className="kb-step2-section" style={{ padding: 0, border: 'none', background: 'transparent' }}>
                    <div className="form-group">
                      <label>分段标识符</label>
                      <input
                        type="text"
                        value={editingProcessRule.rules.segmentation.separator}
                        onChange={(e) => updateProcessSegmentation('separator', e.target.value)}
                        placeholder="\n\n"
                      />
                    </div>
                    <div className="form-group">
                      <label>分段最大长度（Token数）</label>
                      <input
                        type="number"
                        min={1}
                        value={editingProcessRule.rules.segmentation.max_tokens}
                        onChange={(e) =>
                          updateProcessSegmentation('max_tokens', parseInt(e.target.value, 10) || 500)
                        }
                      />
                    </div>
                    <div className="form-group">
                      <label>分段最小长度 / 重叠（Token数）</label>
                      <input
                        type="number"
                        min={0}
                        value={editingProcessRule.rules.segmentation.chunk_overlap}
                        onChange={(e) =>
                          updateProcessSegmentation('chunk_overlap', parseInt(e.target.value, 10) || 50)
                        }
                      />
                    </div>
                    <div className="kb-step2-checkboxes" style={{ marginBottom: 0 }}>
                      <label className="kb-step2-check">
                        <input
                          type="checkbox"
                          checked={
                            editingProcessRule.rules.pre_processing_rules.find(
                              (r) => r.rule === 'remove_extra_spaces',
                            )?.enabled ?? false
                          }
                          onChange={(e) => updateProcessPreRule('remove_extra_spaces', e.target.checked)}
                        />
                        <span>删除多余空格、换行符和制表符</span>
                      </label>
                      <label className="kb-step2-check">
                        <input
                          type="checkbox"
                          checked={
                            editingProcessRule.rules.pre_processing_rules.find(
                              (r) => r.rule === 'remove_urls_emails',
                            )?.enabled ?? false
                          }
                          onChange={(e) => updateProcessPreRule('remove_urls_emails', e.target.checked)}
                        />
                        <span>删除所有 URL 和电子邮件地址</span>
                      </label>
                    </div>
                  </div>
                  {processRuleError && <div className="error-msg" style={{ marginTop: '0.75rem' }}>{processRuleError}</div>}
                  <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => setEditingProcessRule(datasetProcessRule)}
                    >
                      重置
                    </button>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => setShowProcessRuleModal(false)}
                      disabled={processRuleSaving}
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={processRuleSaving}
                      onClick={saveProcessRule}
                    >
                      {processRuleSaving ? '保存中…' : '保存'}
                    </button>
                  </div>
                  <button
                    type="button"
                    className="modal-close"
                    onClick={() => !processRuleSaving && setShowProcessRuleModal(false)}
                  >
                    ×
                  </button>
                </div>
              </div>
            )}

            {showAddFileModal && (
              <div
                className="modal-backdrop"
                onClick={() => !addSubmitLoading && setShowAddFileModal(false)}
              >
                <div
                  className="modal doc-add-file-modal"
                  onClick={(e) => e.stopPropagation()}
                >
                <h3>上传文件</h3>
                <p className="text-muted" style={{ marginBottom: '1rem' }}>
                  上传后将添加为当前知识库的文档，仅支持 TXT 和 Word（.doc / .docx），单文件不超过 20 MB
                </p>
                <div className="kb-upload">
                  <div
                    className={`kb-upload-dropzone ${addDragOver ? 'drag-over' : ''}`}
                    onDragOver={(e) => {
                      e.preventDefault()
                      setAddDragOver(true)
                    }}
                    onDragLeave={(e) => {
                      e.preventDefault()
                      setAddDragOver(false)
                    }}
                    onDrop={(e) => {
                      e.preventDefault()
                      setAddDragOver(false)
                      const f = e.dataTransfer.files?.[0]
                      if (f) setAddSelectedFile(f)
                    }}
                    onClick={() =>
                      document.getElementById('doc-add-file-input')?.click()
                    }
                  >
                    <input
                      id="doc-add-file-input"
                      type="file"
                      accept=".txt,.doc,.docx"
                      onChange={(e) =>
                        setAddSelectedFile(e.target.files?.[0] ?? null)
                      }
                      disabled={addUploading}
                      style={{ display: 'none' }}
                    />
                    <div className="kb-upload-title-row">
                      <span className="kb-upload-title">
                        {addStorage
                          ? addStorage.name
                          : addFile
                            ? addFile.name
                            : '拖拽文件到此处，或点击选择文件'}
                      </span>
                      {addFile && (
                        <button
                          type="button"
                          className="kb-upload-remove"
                          onClick={(e) => {
                            e.stopPropagation()
                            setAddFile(null)
                            setAddStorage(null)
                            setAddProgress(0)
                            setAddError('')
                            setAddSuccess('')
                          }}
                          aria-label="删除文件"
                        >
                          ×
                        </button>
                      )}
                    </div>
                    <span className="kb-upload-hint">
                      仅支持 TXT 和 Word（.doc / .docx），单文件不超过 20 MB
                    </span>
                    {addStorage && (
                      <div className="kb-upload-meta">
                        <span>大小：{formatFileSize(addStorage.file_size)}</span>
                        <span>类型：{addStorage.mime_type}</span>
                      </div>
                    )}
                  </div>
                </div>
                {addProgress > 0 && (
                  <div className="kb-upload-progress">
                    <div className="kb-upload-bar">
                      <div
                        className="kb-upload-bar-inner"
                        style={{ width: `${addProgress}%` }}
                      />
                    </div>
                    <span>{addProgress}%</span>
                  </div>
                )}
                {addError && <div className="error-msg">{addError}</div>}
                {addSuccess && !addError && (
                  <p className="text-muted">{addSuccess}</p>
                )}
                {addStorage && !addUploading && (
                  <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      onClick={() => setShowAddFileModal(false)}
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={addSubmitLoading}
                      onClick={handleAddAsDocument}
                    >
                      {addSubmitLoading ? '添加中…' : '添加为文档'}
                    </button>
                  </div>
                )}
                <button
                  type="button"
                  className="modal-close"
                  onClick={() =>
                    !addSubmitLoading && setShowAddFileModal(false)
                  }
                >
                  ×
                </button>
                </div>
              </div>
            )}

            {editingDocId && (
              <div className="modal-backdrop" onClick={() => setEditingDocId(null)}>
                <div className="modal doc-edit-modal" onClick={(e) => e.stopPropagation()}>
                  <h3>编辑文档名称</h3>
                <p className="text-muted" style={{ marginBottom: '1rem' }}>
                  名称长度至少 2 个字符，最多 255 个字符
                </p>
                <input
                  type="text"
                  className="doc-edit-input"
                  value={editingName}
                  onChange={(e) => setEditingName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') handleSaveName()
                    if (e.key === 'Escape') setEditingDocId(null)
                  }}
                  placeholder="文档名称"
                  autoFocus
                />
                <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => setEditingDocId(null)}
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={editingName.trim().length < 2 || updatingDocId === editingDocId}
                    onClick={handleSaveName}
                  >
                    {updatingDocId === editingDocId ? '保存中…' : '确定'}
                  </button>
                </div>
                <button type="button" className="modal-close" onClick={() => setEditingDocId(null)}>
                  ×
                </button>
                </div>
              </div>
            )}

            <ConfirmDialog
              open={!!confirmDeleteDoc}
              title="确认删除文档？"
              description={
                confirmDeleteDoc
                  ? `将删除文档「${confirmDeleteDoc.name}」，此操作不可恢复。`
                  : ''
              }
              confirmText="删除"
              cancelText="取消"
              variant="danger"
              loading={!!deletingDocId}
              onCancel={() => setConfirmDeleteDoc(null)}
              onConfirm={confirmDelete}
            />

            <ConfirmDialog
              open={confirmDeleteDataset}
              title="确认删除知识库？"
              description={
                settingsName.trim()
                  ? `将永久删除「${settingsName.trim()}」及其全部文档与分段，此操作不可恢复。`
                  : '将永久删除该知识库及其全部文档与分段，此操作不可恢复。'
              }
              confirmText="删除"
              cancelText="取消"
              variant="danger"
              loading={deletingDataset}
              onCancel={() => !deletingDataset && setConfirmDeleteDataset(false)}
              onConfirm={() => void confirmDeleteDatasetAction()}
            />
          </div>

          <aside className="dataset-detail-side">
            <div className="side-card">
              <div className="side-card-title">操作栏</div>
              <div className="side-nav">
                <button
                  type="button"
                  className={`side-nav-item ${activeTab === 'documents' ? 'active' : ''}`}
                  onClick={() => setActiveTab('documents')}
                >
                  文档列表
                </button>
                <button
                  type="button"
                  className={`side-nav-item ${activeTab === 'hitTesting' ? 'active' : ''}`}
                  onClick={() => setActiveTab('hitTesting')}
                >
                  召回测试
                </button>
                <button
                  type="button"
                  className={`side-nav-item ${activeTab === 'settings' ? 'active' : ''}`}
                  onClick={() => setActiveTab('settings')}
                >
                  设置
                </button>
              </div>
            </div>
          </aside>
        </div>
      )}

      {workspaceId && (
        <ProviderUpsertModal
          workspaceId={workspaceId}
          open={providerUpsertOpen}
          mode="create"
          defaultModelTypeForNew={providerUpsertDefaultModelType}
          onClose={() => setProviderUpsertOpen(false)}
          onSuccess={({ createdModels }) => {
            if (providerUpsertKindRef.current === 'text-embedding') {
              const m = createdModels.find((x) => x.model_type === 'text-embedding')
              if (m) pendingEmbeddingModelId.current = m.id
            } else if (providerUpsertKindRef.current === 'reranker') {
              const m = createdModels.find((x) => x.model_type === 'reranker')
              if (m) pendingRerankerModelId.current = m.id
            }
            setProviderListKey((k) => k + 1)
          }}
        />
      )}
    </div>
  )
}
