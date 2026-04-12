import type { Dispatch, SetStateAction } from 'react'
import type { RetrievalMethodPayload } from '@/api/dataset'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import HybridRetrievalOptions from '@/components/HybridRetrievalOptions'

type RetrievalMeta = Record<string, { providerId: string; modelName: string }>

function withRerankerProviderMeta(
  next: RetrievalMethodPayload,
  rerankerModelMeta: RetrievalMeta,
): RetrievalMethodPayload {
  if (!next.reranking_enable || !next.reranking_model) return next
  const mid = next.reranking_model
  return {
    ...next,
    reranking_provider_id: rerankerModelMeta[mid]?.providerId ?? next.reranking_provider_id,
    reranking_provider_model_id: mid,
  }
}

export default function KnowledgeBaseRetrievalForm({
  method,
  setMethod,
  rerankerGroups,
  rerankerModelMeta,
  radioPrefix,
  onCreateRerankProvider,
}: {
  method: RetrievalMethodPayload
  setMethod: Dispatch<SetStateAction<RetrievalMethodPayload>>
  rerankerGroups: GroupedSelectGroup[]
  rerankerModelMeta: RetrievalMeta
  radioPrefix: string
  onCreateRerankProvider: () => void
}) {
  const pushMethod: Dispatch<SetStateAction<RetrievalMethodPayload>> = (action) => {
    setMethod((prev) => {
      const next = typeof action === 'function' ? action(prev) : action
      return withRerankerProviderMeta(next, rerankerModelMeta)
    })
  }

  return (
    <>
      <div className="form-group">
        <label>检索方式</label>
        <div className="kb-retrieval-cards">
          <label
            className={`kb-retrieval-card ${method.search_method === 'semantic_search' ? 'active' : ''}`}
          >
            <input
              type="radio"
              name={`${radioPrefix}-search`}
              checked={method.search_method === 'semantic_search'}
              onChange={() =>
                pushMethod((prev) => ({ ...prev, search_method: 'semantic_search' }))
              }
            />
            <span className="kb-retrieval-card-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8">
                <path d="M9 4a3 3 0 0 0-3 3v1a2 2 0 0 1-2 2v2a2 2 0 0 1 2 2v1a3 3 0 0 0 3 3h1v-6H8v-2h2V6H9z" />
                <path d="M15 4a3 3 0 0 1 3 3v1a2 2 0 0 0 2 2v2a2 2 0 0 0-2 2v1a3 3 0 0 1-3 3h-1v-6h2v-2h-2V6h1z" />
              </svg>
            </span>
            <span className="kb-retrieval-card-title">向量语义检索</span>
          </label>
          <label
            className={`kb-retrieval-card ${method.search_method === 'keywords_search' ? 'active' : ''}`}
          >
            <input
              type="radio"
              name={`${radioPrefix}-search`}
              checked={method.search_method === 'keywords_search'}
              onChange={() =>
                pushMethod((prev) => ({ ...prev, search_method: 'keywords_search' }))
              }
            />
            <span className="kb-retrieval-card-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8">
                <circle cx="11" cy="11" r="6" />
                <path d="m16 16 4 4" />
              </svg>
            </span>
            <span className="kb-retrieval-card-title">关键词检索</span>
          </label>
          <label
            className={`kb-retrieval-card ${method.search_method === 'hybrid_search' ? 'active' : ''}`}
          >
            <input
              type="radio"
              name={`${radioPrefix}-search`}
              checked={method.search_method === 'hybrid_search'}
              onChange={() =>
                pushMethod((prev) => ({ ...prev, search_method: 'hybrid_search' }))
              }
            />
            <span className="kb-retrieval-card-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8">
                <path d="M12 3v3" />
                <path d="M6 6h12" />
                <path d="M8 6 5 11h6L8 6z" />
                <path d="m16 6-3 5h6l-3-5z" />
                <path d="M12 6v12" />
                <path d="M7 18h10" />
              </svg>
            </span>
            <span className="kb-retrieval-card-title">混合检索</span>
          </label>
        </div>
      </div>

      {method.search_method === 'hybrid_search' && (
        <HybridRetrievalOptions
          method={method}
          setMethod={pushMethod}
          rerankerGroups={rerankerGroups}
          rerankerModelMeta={rerankerModelMeta}
          radioName={`${radioPrefix}-hybrid`}
          onCreateRerankProvider={onCreateRerankProvider}
        />
      )}

      {method.search_method !== 'hybrid_search' && (
        <div className="kb-step2-retrieval-row">
          <div className="kb-step2-toggle-row">
            <label className="kb-step2-toggle-label">
              <span>Rerank 模型</span>
            </label>
            <button
              type="button"
              role="switch"
              aria-checked={method.reranking_enable}
              className={`kb-step2-switch ${method.reranking_enable ? 'kb-step2-switch--on' : ''}`}
              onClick={() =>
                pushMethod((prev) => {
                  const nextEnable = !prev.reranking_enable
                  if (!nextEnable) {
                    return {
                      ...prev,
                      reranking_enable: false,
                      reranking_model: '',
                      reranking_model_name: '',
                      reranking_provider_id: '',
                      reranking_provider_model_id: '',
                    }
                  }
                  const flat = rerankerGroups.flatMap((g) => g.options)
                  const mid = prev.reranking_model || flat[0]?.value || ''
                  return {
                    ...prev,
                    reranking_enable: true,
                    reranking_model: mid,
                    reranking_model_name: rerankerModelMeta[mid]?.modelName ?? '',
                    reranking_provider_id: rerankerModelMeta[mid]?.providerId ?? '',
                    reranking_provider_model_id: mid,
                  }
                })
              }
            >
              <span className="kb-step2-switch-thumb" />
            </button>
          </div>
          {method.reranking_enable && (
            <div className="form-group">
              <GroupedSelect
                value={method.reranking_model}
                onChange={(v) =>
                  pushMethod((prev) => ({
                    ...prev,
                    reranking_model: v,
                    reranking_model_name: rerankerModelMeta[v]?.modelName ?? '',
                    reranking_provider_id: rerankerModelMeta[v]?.providerId ?? '',
                    reranking_provider_model_id: v,
                  }))
                }
                placeholder="请选择 Reranker 模型"
                groups={rerankerGroups}
                footerAction={{
                  label: '创建新的模型供应',
                  onClick: onCreateRerankProvider,
                }}
              />
            </div>
          )}
        </div>
      )}

      <div className="kb-step2-params-row">
        <div className="form-group kb-step2-param">
          <label className="kb-step2-param-label">Top K</label>
          <input
            type="number"
            min={1}
            max={20}
            value={method.top_k}
            onChange={(e) =>
              pushMethod((prev) => ({
                ...prev,
                top_k: Math.min(20, Math.max(1, parseInt(e.target.value, 10) || 3)),
              }))
            }
          />
        </div>
        <div className="form-group kb-step2-param">
          <label className="kb-step2-param-label">Score 阈值</label>
          <div className="kb-step2-threshold-row">
            <button
              type="button"
              role="switch"
              aria-checked={method.score_threshold_enabled}
              className={`kb-step2-switch kb-step2-switch--sm ${method.score_threshold_enabled ? 'kb-step2-switch--on' : ''}`}
              onClick={() =>
                pushMethod((prev) => ({
                  ...prev,
                  score_threshold_enabled: !prev.score_threshold_enabled,
                }))
              }
            >
              <span className="kb-step2-switch-thumb" />
            </button>
            <input
              type="number"
              min={0}
              max={1}
              step={0.1}
              value={method.score_threshold}
              onChange={(e) =>
                pushMethod((prev) => ({
                  ...prev,
                  score_threshold: Math.min(1, Math.max(0, parseFloat(e.target.value) || 0.5)),
                }))
              }
              disabled={!method.score_threshold_enabled}
            />
          </div>
        </div>
      </div>
    </>
  )
}
