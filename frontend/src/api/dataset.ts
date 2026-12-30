import { api, type ApiResponse } from './client'

export interface PreProcessingRule {
  rule: string
  enabled: boolean
}

export interface SegmentationRule {
  separator: string
  max_tokens: number
  chunk_overlap: number
}

export interface ProcessRulePayload {
  rules: {
    pre_processing_rules: PreProcessingRule[]
    segmentation: SegmentationRule
  }
  mode: 'manual' | 'automatic'
}

export interface UpdateProcessRuleBody {
  process_rule: ProcessRulePayload
}

export interface RetrievalMethodPayload {
  search_method: 'semantic_search' | 'keywords_search' | 'hybrid_search'
  reranking_enable: boolean
  reranking_model: string
  reranking_model_name?: string
  reranking_provider_id?: string
  reranking_provider_model_id?: string
  reranking_mode: string
  top_k: number
  score_threshold_enabled: boolean
  score_threshold: number
  weights: {
    weight_type: string
    weight_vector: {
      vector_weight: number
      embedding_model: string
      embedding_model_id?: string
      embedding_model_name?: string
      embedding_provider_id?: string
      embedding_provider_model_id?: string
    }
    weight_keyword: { weight: number }
  }
}

export interface CreateCustomDatasetBody {
  source_type: string
  source_id: string
  indexing_method: 'expensive'
  process_rule: ProcessRulePayload
  retrieval_method: RetrievalMethodPayload
  embedding_model?: string
  embedding_provider_id: string
  embedding_provider_model_id: string
}

export interface IndexPreviewBody {
  storage_type: string
  storage_id: string
  indexing_method: string
  process_rule: ProcessRulePayload
}

export interface IndexPreviewDoc {
  page_content: string
  meta_data?: {
    source?: string
    start_index?: number
    document_id?: string
    document_hash?: string
    score?: number
  }
  vector?: unknown
  provider?: unknown
}

export interface IndexPreviewData {
  preview: IndexPreviewDoc[]
  /** 截断时仅统计本次预览的段数，旧版接口始终返回全文段数。 */
  total: number
  truncated?: boolean
}

export interface DatasetDocument {
  id: string
  workspace_id: string
  user_id: string
  dataset_id: string
  position: number
  name: string
  source_type: string
  source_info?: { upload_storage_id?: string; [k: string]: unknown }
  storage_id: string | null
  process_rule_id: string
  batch: string
  process_run_at: string
  process_done_at: string
  word_count: number
  tokens: number
  indexing_latency: number
  index_status: string
  enable: boolean
  created_at: string
  updated_at: string
}

export interface DocumentsPager {
  CurrentPage: number
  PerPage: number
  TotalPage: number
  TotalCount: number
  NextPageURL: string
  PrevPageURL: string
}

export interface DocumentsData {
  documents: DatasetDocument[]
  pager: DocumentsPager
}

export interface DocumentSegment {
  id?: string
  index_node_id?: string
  document_id?: string
  content: string
  keywords?: string[]
  position?: number
  word_count?: number
  tokens?: number
  created_at?: string
  updated_at?: string
  [k: string]: unknown
}

export interface DocumentSegmentsData {
  segments: DocumentSegment[]
  pager?: DocumentsPager
}

export interface DatasetProcessRuleResponse {
  dataset: {
    dataset_type?: 'document' | 'image'
    id: string
    workspace_id: string
    name: string
    description?: string
    indexing_method?: 'expensive'
    model?: string
    model_id?: string
    embedding_model?: string
    embedding_model_id?: string
    retrieval_method?: unknown
  }
  process_rule?: unknown
}

export interface HitTestingResult {
  metadata: {
    source?: string
    start_index?: number
    document_id?: string
    document_hash?: string
    score?: number
    [k: string]: unknown
  }
  segment: {
    content: string
    position?: number
    word_count?: number
    tokens?: number
    document_id?: string
    index_node_id?: string
    document?: { id: string; name?: string } | null
    [k: string]: unknown
  }
}

function normalizeSearchMethodForBackend(
  m: RetrievalMethodPayload['search_method'],
): 'semantic_search' | 'keywords_search' | 'hybrid_search' {
  return m
}

export function normalizeRetrievalSearchMethod(
  m: string | undefined,
): RetrievalMethodPayload['search_method'] {
  if (m === 'semantic_search' || m === 'keywords_search' || m === 'hybrid_search') return m
  return 'semantic_search'
}

export function retrievalSearchMethodLabel(m: RetrievalMethodPayload['search_method']): string {
  switch (m) {
    case 'semantic_search':
      return '向量语义检索'
    case 'keywords_search':
      return '关键词检索'
    case 'hybrid_search':
      return '混合检索'
    default:
      return String(m)
  }
}

export const DEFAULT_RETRIEVAL_METHOD: RetrievalMethodPayload = {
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

type RetrievalMeta = Record<string, { providerId: string; modelName: string }>

export function parseRetrievalMethodFromApi(
  rm: unknown,
  embeddingModelMeta: RetrievalMeta,
  rerankerModelMeta: RetrievalMeta,
  prev: RetrievalMethodPayload,
): RetrievalMethodPayload {
  if (!rm || typeof rm !== 'object') return prev
  const r = rm as {
    search_method?: string
    top_k?: number
    rerank_enable?: boolean
    reranking_enable?: boolean
    rerank_model?: string
    rerank_model_id?: string
    reranking_model_name?: string
    rerank_mode?: string
    reranking_mode?: string
    score_threshold_enable?: boolean
    score_threshold_enabled?: boolean
    score_threshold?: number
    weights?: {
      weight_type?: string
      weight_vector?: {
        vector_weight?: number
        weight?: number
        embedding_model?: string
        embedding_model_id?: string
      }
      weight_keyword?: { weight?: number }
    }
  }
  const rerankModelRaw = (r.rerank_model_id ?? '') as string
  const rerankModelId =
    typeof rerankModelRaw === 'string'
      ? rerankerModelMeta[rerankModelRaw]
        ? rerankModelRaw
        : (Object.entries(rerankerModelMeta).find(([, meta]) => meta.modelName === rerankModelRaw)?.[0] ?? '')
      : ''
  const vectorEmbeddingRaw =
    r.weights?.weight_vector?.embedding_model_id ?? r.weights?.weight_vector?.embedding_model
  const vectorEmbeddingModelId =
    typeof vectorEmbeddingRaw === 'string'
      ? embeddingModelMeta[vectorEmbeddingRaw]
        ? vectorEmbeddingRaw
        : (Object.entries(embeddingModelMeta).find(([, meta]) => meta.modelName === vectorEmbeddingRaw)?.[0] ?? '')
      : ''
  return {
    ...prev,
    search_method: normalizeRetrievalSearchMethod(r.search_method),
    top_k: r.top_k ?? prev.top_k,
    reranking_enable: r.rerank_enable ?? r.reranking_enable ?? prev.reranking_enable,
    reranking_model:
      rerankModelId ||
      (typeof rerankModelRaw === 'string' && rerankModelRaw ? rerankModelRaw : prev.reranking_model),
    reranking_model_name:
      (rerankModelId && rerankerModelMeta[rerankModelId]?.modelName) ||
      (typeof r.rerank_model === 'string' && r.rerank_model) ||
      (typeof r.reranking_model_name === 'string' && r.reranking_model_name) ||
      (typeof rerankModelRaw === 'string' && rerankModelRaw && !rerankerModelMeta[rerankModelRaw]
        ? rerankModelRaw
        : '') ||
      prev.reranking_model_name,
    reranking_mode: r.rerank_mode ?? r.reranking_mode ?? prev.reranking_mode,
    score_threshold_enabled:
      r.score_threshold_enable ?? r.score_threshold_enabled ?? prev.score_threshold_enabled,
    score_threshold: r.score_threshold ?? prev.score_threshold,
    weights: {
      weight_type: r.weights?.weight_type ?? prev.weights.weight_type,
      weight_vector: {
        vector_weight:
          r.weights?.weight_vector?.vector_weight ??
          r.weights?.weight_vector?.weight ??
          prev.weights.weight_vector.vector_weight,
        embedding_model:
          typeof vectorEmbeddingModelId === 'string' && vectorEmbeddingModelId
            ? vectorEmbeddingModelId
            : typeof vectorEmbeddingRaw === 'string' && vectorEmbeddingRaw
              ? vectorEmbeddingRaw
              : prev.weights.weight_vector.embedding_model,
        embedding_model_id:
          typeof vectorEmbeddingModelId === 'string' && vectorEmbeddingModelId
            ? vectorEmbeddingModelId
            : prev.weights.weight_vector.embedding_model_id,
        embedding_model_name:
          (vectorEmbeddingModelId && embeddingModelMeta[vectorEmbeddingModelId]?.modelName) ||
          (typeof r.weights?.weight_vector?.embedding_model === 'string' &&
          r.weights.weight_vector.embedding_model
            ? r.weights.weight_vector.embedding_model
            : '') ||
          prev.weights.weight_vector.embedding_model_name,
        embedding_provider_id:
          vectorEmbeddingModelId && embeddingModelMeta[vectorEmbeddingModelId]
            ? embeddingModelMeta[vectorEmbeddingModelId].providerId
            : prev.weights.weight_vector.embedding_provider_id,
        embedding_provider_model_id:
          vectorEmbeddingModelId || prev.weights.weight_vector.embedding_provider_model_id,
      },
      weight_keyword: {
        weight: r.weights?.weight_keyword?.weight ?? prev.weights.weight_keyword.weight,
      },
    },
  }
}

export function segmentationError({ max_tokens, chunk_overlap }: SegmentationRule): string {
  if (!Number.isSafeInteger(max_tokens) || max_tokens < 50) {
    return '分段最大长度须为整数，至少 50 个 Token。'
  }
  if (!Number.isSafeInteger(chunk_overlap) || chunk_overlap < 0 || chunk_overlap >= max_tokens) {
    return `重叠长度须为 0 到 ${max_tokens - 1} 之间的整数，填 0 表示不重叠。`
  }
  return ''
}

function toBackendProcessRule({ mode, rules }: ProcessRulePayload) {
  return {
    mode,
    rules: {
      ...rules,
      pre_processing_rules: rules.pre_processing_rules.map(({ rule, enabled }) => ({ rule, enable: enabled })),
    },
  }
}

function toBackendRetrievalMethod(rm: RetrievalMethodPayload) {
  return {
    search_method: normalizeSearchMethodForBackend(rm.search_method),
    top_k: rm.top_k,
    rerank_enable: rm.reranking_enable,
    rerank_model: rm.reranking_model || null,
    rerank_model_id: rm.reranking_model || null,
    rerank_provider_id: rm.reranking_provider_id || null,
    rerank_provider_model_id: rm.reranking_provider_model_id || null,
    rerank_mode: rm.reranking_mode || null,
    score_threshold_enable: rm.score_threshold_enabled,
    score_threshold: rm.score_threshold,
    weights: {
      weight_type: rm.weights.weight_type,
      weight_vector: {
        weight: rm.weights.weight_vector.vector_weight,
        embedding_model: rm.weights.weight_vector.embedding_model || null,
        embedding_model_id: rm.weights.weight_vector.embedding_model || null,
        embedding_provider_id: rm.weights.weight_vector.embedding_provider_id || null,
        embedding_provider_model_id: rm.weights.weight_vector.embedding_provider_model_id || null,
      },
      weight_keyword: {
        weight: rm.weights.weight_keyword.weight,
      },
    },
  }
}

/** 转为与 Go knowledge.RetrievalMethod 一致的 JSON，用于工作流知识库节点持久化 */
export function retrievalMethodPayloadToGoShape(rm: RetrievalMethodPayload) {
  return toBackendRetrievalMethod(rm)
}

// 上传后的第一次预览或提交可能需要同步完成 OCR。
const conversionTimeout = 150_000
const submitOptions = {
  timeout: conversionTimeout,
  timeoutErrorMessage: '文档处理超时，请先刷新列表确认结果，避免重复提交。',
  skipSuccessToast: true,
  skipErrorToast: true,
}

export const datasetApi = {
  /** 保存并处理：创建知识库 */
  customStore: (workspaceId: string, body: CreateCustomDatasetBody, signal?: AbortSignal) =>
    api.post<ApiResponse<{ dataset: { id: string; name: string; indexing_method: string }; document: DatasetDocument }>>(
      `/v1/workspace/${workspaceId}/datasets/custom-store`,
      {
        ...body,
        process_rule: toBackendProcessRule(body.process_rule),
        retrieval_method: toBackendRetrievalMethod(body.retrieval_method),
      },
      { ...submitOptions, signal },
    ),

  /** 预览块：根据当前分段与预处理规则预览分块结果 */
  indexPreview: (workspaceId: string, body: IndexPreviewBody, signal?: AbortSignal) =>
    api.post<ApiResponse<IndexPreviewData>>(
      `/v1/workspace/${workspaceId}/datasets/index-preview`,
      { ...body, process_rule: toBackendProcessRule(body.process_rule) },
      {
        signal,
        timeout: conversionTimeout,
        timeoutErrorMessage: '文档预览超时，请稍后重试或拆分文件。',
        skipErrorToast: true,
      },
    ),

  createDocument: (
    workspaceId: string,
    datasetId: string,
    body: { source_type: string; source_id: string },
    signal?: AbortSignal,
  ) =>
    api.post<ApiResponse<DatasetDocument>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents`,
      body,
      { ...submitOptions, signal },
    ),

  getProcessRule: (workspaceId: string, datasetId: string) =>
    api.get<ApiResponse<DatasetProcessRuleResponse>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/process-rule`
    ),

  updateProcessRule: (workspaceId: string, datasetId: string, body: UpdateProcessRuleBody) =>
    api.put<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/process-rule`,
      { process_rule: toBackendProcessRule(body.process_rule) },
    ),

  hitTesting: (
    workspaceId: string,
    datasetId: string,
    body: { query: string; retrieval_method: RetrievalMethodPayload }
  ) =>
    api.post<ApiResponse<HitTestingResult[]>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/hit-testing`,
      { ...body, retrieval_method: toBackendRetrievalMethod(body.retrieval_method) }
    ),

  updateDataset: (
    workspaceId: string,
    datasetId: string,
    body: {
      name: string
      description: string
      embedding_model?: string
      embedding_provider_id: string
      embedding_provider_model_id: string
      indexing_method: 'expensive'
      retrieval_method: RetrievalMethodPayload
    }
  ) =>
    api.put<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}`,
      { ...body, retrieval_method: toBackendRetrievalMethod(body.retrieval_method) }
    ),

  deleteDataset: (workspaceId: string, datasetId: string) =>
    api.delete<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/datasets/${datasetId}`),

  getDocuments: (
    workspaceId: string,
    datasetId: string,
    params?: { page?: number; per_page?: number; name?: string },
    signal?: AbortSignal,
  ) =>
    api.get<ApiResponse<DocumentsData>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents`,
      { params, signal, skipErrorToast: !!signal }
    ),

  getDocumentSegments: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    params?: { page?: number; per_page?: number }
  ) =>
    api.get<ApiResponse<DocumentSegmentsData>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/segments`,
      { params }
    ),

  createDocumentSegment: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    body: { content: string; keywords?: string[] }
  ) =>
    api.post<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/segments`,
      body
    ),

  deleteDocumentSegment: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    segmentId: string
  ) =>
    api.delete<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/segments/${segmentId}`
    ),

  updateDocumentSegment: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    segmentId: string,
    body: { content?: string; keywords?: string[] }
  ) =>
    api.put<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/segments/${segmentId}`,
      body
    ),

  updateDocumentStatus: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    body: { enable: boolean }
  ) =>
    api.put<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/status`,
      body
    ),

  updateDocumentName: (
    workspaceId: string,
    datasetId: string,
    documentId: string,
    body: { name: string }
  ) =>
    api.put<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}/name`,
      body
    ),

  deleteDocument: (
    workspaceId: string,
    datasetId: string,
    documentId: string
  ) =>
    api.delete<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/datasets/${datasetId}/documents/${documentId}`
    ),
}
