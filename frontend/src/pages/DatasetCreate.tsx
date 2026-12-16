import { useState, useRef, useEffect } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import type { WorkspaceFile } from '@/api/files'
import type { UploadStorage } from '@/api/datasetUpload'
import DatasetFileUpload from '@/components/DatasetFileUpload'
import { providerLabel } from '@/api/provider'
import { workspaceApi, type Provider } from '@/api/workspace'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import KnowledgeBaseRetrievalForm from '@/components/KnowledgeBaseRetrievalForm'
import {
  datasetApi,
  segmentationError,
  retrievalSearchMethodLabel,
  type ProcessRulePayload,
  type RetrievalMethodPayload,
  type IndexPreviewData,
} from '@/api/dataset'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { ProviderUpsertModal } from '@/plugins/provider-form'

const PREVIEW_CACHE_SIZE = 5

function previewCount(data: IndexPreviewData) {
  if (data.truncated) return `预览前 ${data.preview.length} 段`
  if (data.total > data.preview.length) return `前 ${data.preview.length} 段，共 ${data.total} 段`
  return `共 ${data.total} 段`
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

export default function DatasetCreate() {
  const { user } = useAuth()
  const { currentId, workspaces } = useWorkspace()
  const location = useLocation()
  const navigate = useNavigate()
  const file: Omit<WorkspaceFile, 'workspace_name' | 'user_name' | 'created_at'> | undefined = location.state?.file
  // The file manager passes only metadata. Discard it from the history
  // entry after the form consumes it, including on a scope mismatch.
  useEffect(() => {
    if (file) navigate(location.pathname, { replace: true, state: null })
  }, [file, location.pathname, navigate])
  if (!currentId || !workspaces.some(space => space.id === currentId)) {
    return (
      <div className="page">
        <h1>创建知识库</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }
  const selected = user && file?.user_id === user.id && file.workspace_id === currentId && file.archived === false &&
    typeof file.id === 'string' && file.id && typeof file.name === 'string' && typeof file.extension === 'string' &&
    Number.isFinite(file.file_size) && file.file_size > 0 ? file : null
  return <DatasetCreateForm key={`${user?.id}:${currentId}`} currentId={currentId} initialFile={selected} />
}

function DatasetCreateForm({ currentId, initialFile }: { currentId: string; initialFile: UploadStorage | null }) {
  const navigate = useNavigate()
  const [step, setStep] = useState<1 | 2 | 3>(initialFile ? 2 : 1)
  const [error, setError] = useState('')
  const [storage, setStorage] = useState<UploadStorage | null>(initialFile)

  // Step 2 表单状态（与 process_rule / retrieval 一致）
  const [processRule, setProcessRule] = useState<ProcessRulePayload>(DEFAULT_PROCESS_RULE)
  const [retrievalMethod, setRetrievalMethod] = useState<RetrievalMethodPayload>(DEFAULT_RETRIEVAL_METHOD)
  const [embeddingModel, setEmbeddingModel] = useState<string>('')
  const [embeddingProviderId, setEmbeddingProviderId] = useState<string>('')
  const [embeddingModelMeta, setEmbeddingModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [embeddingGroups, setEmbeddingGroups] = useState<GroupedSelectGroup[]>([])
  const [rerankerModelMeta, setRerankerModelMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [rerankerGroups, setRerankerGroups] = useState<GroupedSelectGroup[]>([])
  const [previewData, setPreviewData] = useState<IndexPreviewData | null>(null)
  const previewCache = useRef(new Map<string, IndexPreviewData>())
  const previewPanel = useRef<HTMLDivElement>(null)
  const saveRequest = useRef<AbortController | null>(null)
  const previewRequest = useRef<AbortController | null>(null)
  const [previewError, setPreviewError] = useState('')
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
                title: providerLabel(p.provider_name),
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
                title: providerLabel(p.provider_name),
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

  // 只在当前用户、工作空间和上传文件的表单内保留最近几组规则的预览。
  useEffect(() => {
    previewCache.current.clear()
  }, [storage?.id])

  useEffect(() => {
    setPreviewData(null)
    setPreviewError('')
    setPreviewLoading(false)
    return () => previewRequest.current?.abort()
  }, [step, storage?.id, processRule])

  useEffect(() => () => saveRequest.current?.abort(), [])

  const scrollToPreview = () => {
    if (window.matchMedia('(max-width: 900px)').matches) {
      previewPanel.current?.scrollIntoView({ block: 'nearest' })
    }
  }

  useEffect(() => {
    if (previewData) scrollToPreview()
  }, [previewData])

  const { max_tokens: maxTokens, chunk_overlap: chunkOverlap } = processRule.rules.segmentation
  const ruleError = segmentationError(processRule.rules.segmentation)

  const handlePreviewChunks = async () => {
    if (!storage || ruleError || previewLoading || saveLoading) return
    setError('')
    setPreviewError('')
    const body = {
      storage_type: 'upload_storage',
      storage_id: storage.id,
      indexing_method: 'expensive',
      process_rule: processRule,
    }
    const key = JSON.stringify(body)
    const cache = previewCache.current
    const cached = cache.get(key)
    if (cached) {
      cache.delete(key)
      cache.set(key, cached)
      if (cached === previewData) scrollToPreview()
      else setPreviewData(cached)
      return
    }

    const controller = new AbortController()
    previewRequest.current = controller
    setPreviewLoading(true)
    try {
      const { data } = await datasetApi.indexPreview(currentId, body, controller.signal)
      if (controller.signal.aborted) return
      if (
        data.status !== 0 ||
        !Array.isArray(data.data?.preview) ||
        !data.data.preview.length ||
        !Number.isSafeInteger(data.data.total) ||
        data.data.total < data.data.preview.length
      ) {
        setPreviewError('没有解析出可检索的文字，请检查文件内容或更换文件。')
        return
      }
      if (cache.size >= PREVIEW_CACHE_SIZE) {
        const oldest = cache.keys().next().value
        if (oldest !== undefined) cache.delete(oldest)
      }
      cache.set(key, data.data)
      setPreviewData(data.data)
    } catch (err) {
      if (!controller.signal.aborted) setPreviewError(getApiErrorMessage(err, '预览失败，请重试。'))
    } finally {
      if (!controller.signal.aborted) setPreviewLoading(false)
    }
  }

  const handleSaveAndProcess = async () => {
    if (!storage || ruleError || saveLoading || previewLoading) return
    if (!embeddingModel || !embeddingProviderId) {
      setError('请先选择 Embedding 模型')
      return
    }
    setError('')
    setSaveLoading(true)
    const controller = new AbortController()
    saveRequest.current = controller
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
      }, controller.signal)
      const data = res.data.data
      if (res.data.status === 0 && data?.dataset?.id && data?.document?.id) {
        setCreatedDataset(data.dataset)
        setSubmittedProcessRule(processRule)
        setSubmittedSearchMethod(retrievalMethod.search_method)
        setStep(3)
      } else {
        setError('未能确认创建结果，请返回知识库列表查看。')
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
          [field]: value,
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
          {step === 1 && '先上传一份文档，再设置分段和检索方式。'}
          {step === 2 && '配置文本分段、索引与检索方式后保存并处理。'}
          {step === 3 && '文档索引已提交，处理完成后可检索。'}
        </p>
      </div>
      <ol className="kb-create-steps" aria-label="创建步骤">
        {['上传文档', '分段与检索', '提交处理'].map((label, index) => (
          <li className="kb-step" key={label} aria-current={step === index + 1 ? 'step' : undefined}>
            <span className="kb-step-index">{index + 1}</span>
            {label}
          </li>
        ))}
      </ol>

      {step === 1 && (
        <div className="kb-create-card">
          <DatasetFileUpload workspaceId={currentId} storage={storage} onChange={setStorage} />
          {storage && (
            <div className="kb-next-row">
              <button type="button" className="btn btn-primary kb-next-btn" onClick={() => setStep(2)}>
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
                <label htmlFor="kb-max-tokens">分段最大长度（Token）</label>
                <input
                  id="kb-max-tokens"
                  type="number"
                  min={50}
                  value={Number.isNaN(maxTokens) ? '' : maxTokens}
                  onChange={(e) => updateSegmentation('max_tokens', e.target.valueAsNumber)}
                />
              </div>
              <div className="form-group">
                <label htmlFor="kb-chunk-overlap">相邻分段重叠长度（Token）</label>
                <input
                  id="kb-chunk-overlap"
                  type="number"
                  min={0}
                  max={maxTokens >= 50 ? maxTokens - 1 : undefined}
                  value={Number.isNaN(chunkOverlap) ? '' : chunkOverlap}
                  onChange={(e) => updateSegmentation('chunk_overlap', e.target.valueAsNumber)}
                />
              </div>
              {ruleError && <div className="error-msg" role="alert">{ruleError}</div>}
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
                  disabled={!!ruleError || previewLoading || saveLoading}
                >
                  {previewLoading ? '解析中…' : '预览分段'}
                </button>
                <button
                  type="button"
                  className="btn btn-secondary"
                  onClick={() => setProcessRule(DEFAULT_PROCESS_RULE)}
                >
                  重置
                </button>
              </div>
              {previewError && <div className="error-msg" role="alert">{previewError}</div>}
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
            ref={previewPanel}
            className="kb-step2-preview"
            style={leftFormHeight != null ? { height: leftFormHeight } : undefined}
          >
            <div className="kb-step2-preview-header">
              <span className="kb-step2-preview-title">{storage.name}</span>
              <span className="kb-step2-preview-count" role="status">
                {previewData && previewCount(previewData)}
              </span>
            </div>
            <div className="kb-step2-preview-body">
              {!previewData ? (
                <div className="kb-step2-preview-empty">
                  <span className="kb-step2-preview-empty-icon">🔍</span>
                  <p role="status">
                    {previewLoading ? '正在解析文档，文字识别可能需要几分钟。' : '最多预览前 10 段，保存后处理全文。'}
                  </p>
                </div>
              ) : (
                <ul className="kb-step2-chunk-list">
                  {previewData.preview.map((doc, i) => {
                    const text = doc.page_content ?? (doc as { content?: string }).content ?? ''
                    const charCount = text.length
                    return (
                      <li key={i} className="kb-step2-chunk-item">
                        <div className="kb-step2-chunk-head">
                          <span className="kb-step2-chunk-title">第 {i + 1} 段</span>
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
            <button
              type="button"
              className="btn btn-secondary"
              disabled={saveLoading}
              onClick={() => {
                setError('')
                setStep(1)
              }}
            >
              上一步
            </button>
            {storage && (
              <button
                type="button"
                className="btn btn-primary"
                onClick={handleSaveAndProcess}
                disabled={!!ruleError || saveLoading || previewLoading}
              >
                {saveLoading ? '正在解析文档…' : '保存并处理'}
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
                  {submittedProcessRule.rules.segmentation.max_tokens} Token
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
