import { useState, useRef, useEffect } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { api, getApiErrorMessage, type ApiResponse } from '@/api/client'
import { workspaceApi, type Provider } from '@/api/workspace'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import KnowledgeBaseRetrievalForm from '@/components/KnowledgeBaseRetrievalForm'
import {
  datasetApi,
  retrievalSearchMethodLabel,
  type ProcessRulePayload,
  type RetrievalMethodPayload,
  type IndexPreviewDoc,
} from '@/api/dataset'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { ProviderUpsertModal } from '@/plugins/provider-form'

const CHUNK_SIZE = 5 * 1024 * 1024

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

const DEFAULT_RETRIEVAL_METHOD: RetrievalMethodPayload = {
  search_method: 'semantic_search',
  reranking_enable: false,
  reranking_model: '',
  reranking_mode: 'weighted_score',
  top_k: 3,
  score_threshold_enabled: false,
  score_threshold: 0.5,
  weights: {
    weight_type: 'customized',
    weight_vector: { vector_weight: 0.7, embedding_model: '', embedding_model_name: '' },
    weight_keyword: { weight: 0.3 },
  },
}

function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  if (bytes < 1024) return `${bytes} bytes`
  const kb = bytes / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  const mb = kb / 1024
  return `${mb.toFixed(2)} MB`
}

export default function DatasetCreate() {
  const navigate = useNavigate()
  const { currentId } = useWorkspace()
  const [step, setStep] = useState<1 | 2 | 3>(1)
  const [file, setFile] = useState<File | null>(null)
  const [uploading, setUploading] = useState(false)
  const [progress, setProgress] = useState(0)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [isDragOver, setIsDragOver] = useState(false)
  const [storage, setStorage] = useState<UploadStorage | null>(null)

  // Step 2 表单状态（与 process_rule / retrieval 一致）
  const [processRule, setProcessRule] = useState<ProcessRulePayload>(DEFAULT_PROCESS_RULE)
  const [retrievalMethod, setRetrievalMethod] = useState<RetrievalMethodPayload>(DEFAULT_RETRIEVAL_METHOD)
  const [embeddingModel, setEmbeddingModel] = useState<string>('')
  const [embeddingProviderId, setEmbeddingProviderId] = useState<string>('')
  const [embeddingModelMeta, setEmbeddingModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [embeddingGroups, setEmbeddingGroups] = useState<GroupedSelectGroup[]>([])
  const [rerankerModelMeta, setRerankerModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [rerankerGroups, setRerankerGroups] = useState<GroupedSelectGroup[]>([])
  const [previewChunks, setPreviewChunks] = useState<IndexPreviewDoc[]>([])
  const [previewTotal, setPreviewTotal] = useState(0)
  const [previewLoading, setPreviewLoading] = useState(false)
  const [saveLoading, setSaveLoading] = useState(false)
  const leftFormRef = useRef<HTMLDivElement>(null)
  const [leftFormHeight, setLeftFormHeight] = useState<number | null>(null)
  const pendingEmbeddingModelId = useRef<string | null>(null)
  const pendingRerankerModelId = useRef<string | null>(null)
  const providerUpsertKindRef = useRef<'text-embedding' | 'reranker'>('text-embedding')
  const [providerUpsertOpen, setProviderUpsertOpen] = useState(false)
  const [providerUpsertDefaultModelType, setProviderUpsertDefaultModelType] = useState<
    'text-embedding' | 'reranker'
  >('text-embedding')
  const [providerListKey, setProviderListKey] = useState(0)

  // Step 3：创建成功后的数据（custom-store 响应）
  const [createdDataset, setCreatedDataset] = useState<{
    id: string
    name: string
    indexing_method: string
    [key: string]: unknown
  } | null>(null)
  const [_createdDocument, setCreatedDocument] = useState<{
    id: string
    name: string
    index_status: string
    [key: string]: unknown
  } | null>(null)
  const [submittedProcessRule, setSubmittedProcessRule] = useState<ProcessRulePayload | null>(null)
  const [submittedSearchMethod, setSubmittedSearchMethod] =
    useState<RetrievalMethodPayload['search_method']>('semantic_search')

  useEffect(() => {
    if (step !== 2 || !leftFormRef.current) return
    const el = leftFormRef.current
    const ro = new ResizeObserver((entries) => {
      const entry = entries[0]
      if (entry) setLeftFormHeight(entry.contentRect.height)
    })
    ro.observe(el)
    setLeftFormHeight(el.getBoundingClientRect().height)
    return () => ro.disconnect()
  }, [step])

  useEffect(() => {
    if (!currentId || step !== 2) return
    let cancelled = false
    const loadProviders = async () => {
      try {
        const { data } = await workspaceApi.getProviders(currentId, { model_type: 'text-embedding' })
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

        setEmbeddingModel((prev) => {
          const flat = groups.flatMap((g) => g.options)
          const pend = pendingEmbeddingModelId.current
          if (pend && flat.some((o) => o.value === pend)) {
            pendingEmbeddingModelId.current = null
            return pend
          }
          if (prev && flat.some((o) => o.value === prev)) return prev
          const next = flat[0]?.value ?? ''
          return next
        })
      } catch {
        if (cancelled) return
        setEmbeddingGroups([])
        setEmbeddingModelMeta({})
        setEmbeddingModel('')
      }
    }
    const loadRerankers = async () => {
      try {
        const { data } = await workspaceApi.getProviders(currentId, { model_type: 'reranker' })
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

        setRetrievalMethod((prev) => {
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
  }, [currentId, step, providerListKey])

  useEffect(() => {
    if (!embeddingModel) return
    const meta = embeddingModelMeta[embeddingModel]
    if (!meta) return
    setEmbeddingProviderId(meta.providerId)
    setRetrievalMethod((prev) => ({
      ...prev,
      weights: {
        ...prev.weights,
        weight_vector: {
          ...prev.weights.weight_vector,
          embedding_model: embeddingModel,
          embedding_model_name: meta.modelName,
          embedding_provider_id: meta.providerId,
          embedding_provider_model_id: embeddingModel,
        },
      },
    }))
  }, [embeddingModel, embeddingModelMeta])

  if (!currentId) {
    return (
      <div className="page">
        <h1>创建知识库</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  const setSelectedFile = (f: File | null) => {
    if (f && !/\.(txt|docx?|DOCX?)$/.test(f.name)) {
      setError('仅支持上传 TXT 和 Word（.doc/.docx）文件')
      setFile(null)
      setSuccess('')
      setProgress(0)
      return
    }
    setFile(f)
    setStorage(null)
    setError('')
    setSuccess('')
    setProgress(0)
    if (f) {
      void handleUpload(f)
    }
  }

  const handleFileChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0] ?? null
    setSelectedFile(f)
  }

  const handleDrop = (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    e.stopPropagation()
    setIsDragOver(false)
    const f = e.dataTransfer.files?.[0]
    if (f) {
      setSelectedFile(f)
    }
  }

  const handleUpload = async (targetFile: File | null = file) => {
    if (!targetFile || !currentId) return
    setError('')
    setSuccess('')
    setUploading(true)
    setProgress(0)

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
          {
            headers: { 'Content-Type': 'multipart/form-data' },
          },
        )

        const payload = res.data.data
        if (payload?.upload_id) uploadId = payload.upload_id
        if (payload?.key) key = payload.key
        if (payload?.storage) lastStorage = payload.storage

        setProgress(Math.round(((i + 1) / total) * 100))
      }

      if (lastStorage) {
        setStorage(lastStorage)
        setSuccess('文件上传成功，已生成上传记录，后续可用于创建知识库。')
      } else {
        setSuccess('文件上传成功。')
      }
    } catch (err) {
      setError(getApiErrorMessage(err, '上传失败'))
    } finally {
      setUploading(false)
    }
  }

  const goNext = () => {
    setError('')
    setPreviewChunks([])
    setPreviewTotal(0)
    setStep(2)
  }

  const goPrev = () => {
    setError('')
    setStep(1)
  }

  const handlePreviewChunks = async () => {
    if (!currentId || !storage) return
    setError('')
    setPreviewLoading(true)
    try {
      const res = await datasetApi.indexPreview(currentId, {
        storage_type: 'upload_storage',
        storage_id: storage.id,
        indexing_method: 'expensive',
        process_rule: processRule,
      })
      const data = res.data.data
      setPreviewChunks(data?.preview ?? [])
      setPreviewTotal(data?.total ?? 0)
    } catch (err) {
      setError(getApiErrorMessage(err, '预览失败'))
    } finally {
      setPreviewLoading(false)
    }
  }

  const handleSaveAndProcess = async () => {
    if (!currentId || !storage) return
    if (!embeddingModel || !embeddingProviderId) {
      setError('请先选择 Embedding 模型')
      return
    }
    setError('')
    setSaveLoading(true)
    try {
      const res = await datasetApi.customStore(currentId, {
        source_type: 'upload_storage',
        source_id: storage.id,
        indexing_method: 'expensive',
        embedding_provider_id: embeddingProviderId,
        embedding_provider_model_id: embeddingModel,
        process_rule: processRule,
        retrieval_method: {
          ...retrievalMethod,
          reranking_model_name: retrievalMethod.reranking_enable
            ? (rerankerModelMeta[retrievalMethod.reranking_model]?.modelName ?? '')
            : '',
          reranking_provider_id: retrievalMethod.reranking_enable
            ? (rerankerModelMeta[retrievalMethod.reranking_model]?.providerId ?? '')
            : '',
          reranking_provider_model_id: retrievalMethod.reranking_enable
            ? retrievalMethod.reranking_model
            : '',
        },
      })
      const data = res.data.data as {
        dataset?: { id: string; name: string; indexing_method: string; [key: string]: unknown }
        document?: { id: string; name: string; index_status: string; [key: string]: unknown }
      } | undefined
      if (data?.dataset) {
        setCreatedDataset(data.dataset)
        setCreatedDocument(data.document ?? null)
        setSubmittedProcessRule(processRule)
        setSubmittedSearchMethod(retrievalMethod.search_method)
        setStep(3)
      } else {
        navigate('/datasets')
      }
    } catch (err) {
      setError(getApiErrorMessage(err, '创建知识库失败'))
    } finally {
      setSaveLoading(false)
    }
  }

  const updatePreRule = (ruleKey: string, enabled: boolean) => {
    setProcessRule((prev) => ({
      ...prev,
      rules: {
        ...prev.rules,
        pre_processing_rules: prev.rules.pre_processing_rules.map((r) =>
          r.rule === ruleKey ? { ...r, enabled } : r,
        ),
      },
    }))
  }

  const updateSegmentation = (field: 'separator' | 'max_tokens' | 'chunk_overlap', value: string | number) => {
    setProcessRule((prev) => ({
      ...prev,
      rules: {
        ...prev.rules,
        segmentation: {
          ...prev.rules.segmentation,
          [field]: typeof value === 'number' ? value : value,
        },
      },
    }))
  }

  return (
    <div className="page">
      <div className="page-header">
        <Link to="/datasets" className="back-link">
          ← 返回知识库
        </Link>
        <h1>创建知识库</h1>
        <p className="text-muted">
          {step === 1 && '上传文件并创建知识库，空知识库暂未开放。'}
          {step === 2 && '配置文本分段、索引与检索方式后保存并处理。'}
          {step === 3 && '知识库已创建，可前往文档查看或继续配置。'}
        </p>
      </div>
      <div className="kb-create-steps">
        <div className={`kb-step ${step === 1 ? 'kb-step--active' : ''}`}>
          <span className="kb-step-index">STEP 1</span>
          <span className="kb-step-title">选择数据源</span>
        </div>
        <div className={`kb-step ${step === 2 ? 'kb-step--active' : ''}`}>
          <span className="kb-step-index">STEP 2</span>
          <span className="kb-step-title">文本分段与检索</span>
        </div>
        <div className={`kb-step ${step === 3 ? 'kb-step--active' : ''}`}>
          <span className="kb-step-index">STEP 3</span>
          <span className="kb-step-title">处理并完成</span>
        </div>
      </div>

      {step === 1 && (
        <div className="kb-create-card">
          <h2>上传文档文件</h2>
          <div className="kb-upload">
            <div
              className={`kb-upload-dropzone ${isDragOver ? 'drag-over' : ''}`}
              onDragOver={(e) => {
                e.preventDefault()
                setIsDragOver(true)
              }}
              onDragLeave={(e) => {
                e.preventDefault()
                setIsDragOver(false)
              }}
              onDrop={handleDrop}
              onClick={() => document.getElementById('kb-upload-input')?.click()}
            >
              <input
                id="kb-upload-input"
                type="file"
                accept=".txt,.doc,.docx"
                onChange={handleFileChange}
                disabled={uploading}
                style={{ display: 'none' }}
              />
              <div className="kb-upload-title-row">
                <span className="kb-upload-title">
                  {storage ? storage.name : file ? file.name : '拖拽文件到此处，或点击选择文件'}
                </span>
                {file && (
                  <button
                    type="button"
                    className="kb-upload-remove"
                    onClick={() => {
                      setFile(null)
                      setStorage(null)
                      setProgress(0)
                      setError('')
                      setSuccess('')
                    }}
                    aria-label="删除文件"
                  >
                    ×
                  </button>
                )}
              </div>
              <span className="kb-upload-hint">仅支持 TXT 和 Word（.doc / .docx），单文件不超过 20 MB</span>
              {storage && (
                <div className="kb-upload-meta">
                  <span>大小：{formatFileSize(storage.file_size)}</span>
                  <span>类型：{storage.mime_type}</span>
                </div>
              )}
            </div>
          </div>
          {progress > 0 && (
            <div className="kb-upload-progress">
              <div className="kb-upload-bar">
                <div className="kb-upload-bar-inner" style={{ width: `${progress}%` }} />
              </div>
              <span>{progress}%</span>
            </div>
          )}
          {error && <div className="error-msg">{error}</div>}
          {success && !error && <p className="text-muted">{success}</p>}
          {storage && !uploading && (
            <div className="kb-next-row">
              <button type="button" className="btn btn-primary kb-next-btn" onClick={goNext}>
                下一步
              </button>
            </div>
          )}
        </div>
      )}

      {step === 2 && storage && (
        <div className="kb-step2-layout">
          <div ref={leftFormRef} className="kb-step2-form">
            <section className="kb-step2-section">
              <h3>分段设置</h3>
              <p className="kb-step2-desc">通过自定义分段标识符、最大长度和重叠长度，实现更精确的文本分段。</p>
              <div className="form-group">
                <label>分段标识符</label>
                <input
                  type="text"
                  value={processRule.rules.segmentation.separator}
                  onChange={(e) => updateSegmentation('separator', e.target.value)}
                  placeholder="\n\n"
                />
              </div>
              <div className="form-group">
                <label>分段最大长度（字符数）</label>
                <input
                  type="number"
                  min={1}
                  value={processRule.rules.segmentation.max_tokens}
                  onChange={(e) => updateSegmentation('max_tokens', parseInt(e.target.value, 10) || 500)}
                />
              </div>
              <div className="form-group">
                <label>分段最小长度 / 重叠（字符数）</label>
                <input
                  type="number"
                  min={0}
                  value={processRule.rules.segmentation.chunk_overlap}
                  onChange={(e) => updateSegmentation('chunk_overlap', parseInt(e.target.value, 10) || 50)}
                />
              </div>
              <div className="kb-step2-checkboxes">
                <label className="kb-step2-check">
                  <input
                    type="checkbox"
                    checked={
                      processRule.rules.pre_processing_rules.find((r) => r.rule === 'remove_extra_spaces')
                        ?.enabled ?? false
                    }
                    onChange={(e) => updatePreRule('remove_extra_spaces', e.target.checked)}
                  />
                  <span>删除多余空格、换行符和制表符</span>
                </label>
                <label className="kb-step2-check">
                  <input
                    type="checkbox"
                    checked={
                      processRule.rules.pre_processing_rules.find((r) => r.rule === 'remove_urls_emails')
                        ?.enabled ?? false
                    }
                    onChange={(e) => updatePreRule('remove_urls_emails', e.target.checked)}
                  />
                  <span>删除所有 URL 和电子邮件地址</span>
                </label>
              </div>
              <div className="kb-step2-actions">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={handlePreviewChunks}
                  disabled={previewLoading}
                >
                  {previewLoading ? '加载中…' : '预览块'}
                </button>
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => setProcessRule(DEFAULT_PROCESS_RULE)}
                >
                  重置
                </button>
              </div>
            </section>

            <section className="kb-step2-section">
              <h3>Embedding 模型</h3>
              <p className="kb-step2-desc">
                从当前工作空间的模型供应者中选择「{getModelTypeLabel('text-embedding')}」类型的模型。
              </p>
              <div className="form-group">
                <label>模型</label>
                <GroupedSelect
                  value={embeddingModel}
                  onChange={setEmbeddingModel}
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
            </section>

            <section className="kb-step2-section">
              <h3 className="kb-step2-retrieval-title">检索设置</h3>
              <p className="kb-step2-desc">
                向量语义检索基于嵌入相似度；关键词检索基于全文（BM25）；混合检索结合二者，权重比例由下方「向量 / 关键词」权重决定。
              </p>
              <KnowledgeBaseRetrievalForm
                method={retrievalMethod}
                setMethod={setRetrievalMethod}
                rerankerGroups={rerankerGroups}
                rerankerModelMeta={rerankerModelMeta}
                radioPrefix="kb-create"
                onCreateRerankProvider={() => {
                  providerUpsertKindRef.current = 'reranker'
                  setProviderUpsertDefaultModelType('reranker')
                  setProviderUpsertOpen(true)
                }}
              />
            </section>
          </div>

          <div
            className="kb-step2-preview"
            style={leftFormHeight != null ? { height: leftFormHeight } : undefined}
          >
            <div className="kb-step2-preview-header">
              <span className="kb-step2-preview-title">{storage.name}</span>
              <span className="kb-step2-preview-count">
                {previewTotal > 0 ? `${previewTotal} 词块` : '0 词块'}
              </span>
            </div>
            <div className="kb-step2-preview-body">
              {previewChunks.length === 0 ? (
                <div className="kb-step2-preview-empty">
                  <span className="kb-step2-preview-empty-icon">🔍</span>
                  <p>点击左侧的「预览块」，加载预览</p>
                </div>
              ) : (
                <ul className="kb-step2-chunk-list">
                  {previewChunks.map((doc, i) => {
                    const text =
                      (doc as IndexPreviewDoc).page_content ??
                      (doc as { content?: string }).content ??
                      ''
                    const charCount = text.length
                    return (
                      <li key={i} className="kb-step2-chunk-item">
                        <div className="kb-step2-chunk-head">
                          <span className="kb-step2-chunk-title">第 {i + 1} 块</span>
                          <span className="kb-step2-chunk-meta">共 {charCount} 字符</span>
                        </div>
                        <pre className="kb-step2-chunk-content">{text}</pre>
                      </li>
                    )
                  })}
                </ul>
              )}
            </div>
          </div>
        </div>
      )}

      {step === 2 && (
        <>
          {error && <div className="error-msg kb-step2-error">{error}</div>}
          <div className="kb-step2-footer">
            <button type="button" className="btn btn-secondary" onClick={goPrev}>
              上一步
            </button>
            {storage && (
              <button
                type="button"
                className="btn btn-primary"
                onClick={handleSaveAndProcess}
                disabled={saveLoading}
              >
                {saveLoading ? '处理中…' : '保存并处理'}
              </button>
            )}
          </div>
        </>
      )}

      {step === 3 && createdDataset && currentId && (
        <div className="kb-step3-card">
          <h2 className="kb-step3-title">知识库已创建</h2>
          <p className="kb-step3-subtitle">我们自动为该知识库起了个名称，您也可以随时修改</p>

          <div className="kb-step3-field">
            <label>知识库名称</label>
            <input
              type="text"
              className="kb-step3-input"
              value={createdDataset.name}
              readOnly
              aria-label="知识库名称"
            />
          </div>

          {submittedProcessRule && (
            <div className="kb-step3-params">
              <div className="kb-step3-param">
                <span className="kb-step3-param-label">分段模式</span>
                <span className="kb-step3-param-value">自定义</span>
              </div>
              <div className="kb-step3-param">
                <span className="kb-step3-param-label">最大分段长度</span>
                <span className="kb-step3-param-value">
                  {submittedProcessRule.rules.segmentation.max_tokens}
                </span>
              </div>
              <div className="kb-step3-param">
                <span className="kb-step3-param-label">文本预处理规则</span>
                <span className="kb-step3-param-value">
                  {submittedProcessRule.rules.pre_processing_rules
                    .filter((r) => r.enabled)
                    .map((r) =>
                      r.rule === 'remove_extra_spaces'
                        ? '替换掉连续的空格、换行符和制表符'
                        : r.rule === 'remove_urls_emails'
                          ? '删除所有 URL 和电子邮件地址'
                          : r.rule,
                    )
                    .join('；') || '—'}
                </span>
              </div>
              <div className="kb-step3-param">
                <span className="kb-step3-param-label">检索设置</span>
                <span className="kb-step3-param-value kb-step3-param-value--icon">
                  {retrievalSearchMethodLabel(submittedSearchMethod)}
                </span>
              </div>
            </div>
          )}

          <div className="kb-step3-actions">
            <button
              type="button"
              className="btn btn-primary kb-step3-btn-primary"
              onClick={() => navigate(`/workspaces/${currentId}/datasets/${createdDataset.id}`)}
            >
              前往文档 →
            </button>
          </div>
        </div>
      )}

      {currentId && (
        <ProviderUpsertModal
          workspaceId={currentId}
          open={providerUpsertOpen}
          mode="create"
          defaultModelTypeForNew={providerUpsertDefaultModelType}
          onClose={() => {
            setProviderUpsertOpen(false)
          }}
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
