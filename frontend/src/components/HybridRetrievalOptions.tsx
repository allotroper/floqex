import type { ChangeEvent, Dispatch, SetStateAction } from 'react'
import type { RetrievalMethodPayload } from '@/api/dataset'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'

function hybridSliderPosition(method: RetrievalMethodPayload): number {
  const v = method.weights.weight_vector.vector_weight
  const k = method.weights.weight_keyword.weight
  const sum = v + k
  if (!Number.isFinite(sum) || sum <= 0) return 0.7
  return Math.min(1, Math.max(0, v / sum))
}

export default function HybridRetrievalOptions({
  method,
  setMethod,
  rerankerGroups,
  rerankerModelMeta,
  radioName,
  onCreateRerankProvider,
}: {
  method: RetrievalMethodPayload
  setMethod: Dispatch<SetStateAction<RetrievalMethodPayload>>
  rerankerGroups: GroupedSelectGroup[]
  rerankerModelMeta: Record<string, { providerId: string; modelName: string }>
  radioName: string
  onCreateRerankProvider: () => void
}) {
  const rerankActive = method.reranking_enable
  const sliderPos = hybridSliderPosition(method)
  const displayVector = sliderPos
  const displayKeyword = 1 - sliderPos

  const selectLinear = () => {
    setMethod((prev) => {
      const pos = hybridSliderPosition(prev)
      const vv = Math.round(pos * 100) / 100
      const kw = Math.round((1 - pos) * 100) / 100
      return {
        ...prev,
        reranking_enable: false,
        reranking_model: '',
        reranking_model_name: '',
        reranking_provider_id: '',
        reranking_provider_model_id: '',
        weights: {
          ...prev.weights,
          weight_vector: {
            ...prev.weights.weight_vector,
            vector_weight: vv,
          },
          weight_keyword: {
            ...prev.weights.weight_keyword,
            weight: kw,
          },
        },
      }
    })
  }

  const selectRerank = () => {
    setMethod((prev) => {
      const flat = rerankerGroups.flatMap((g) => g.options)
      const nextId = prev.reranking_model || flat[0]?.value || ''
      return {
        ...prev,
        reranking_enable: true,
        reranking_model: nextId,
        reranking_model_name: rerankerModelMeta[nextId]?.modelName ?? '',
        reranking_provider_id: rerankerModelMeta[nextId]?.providerId ?? '',
        reranking_provider_model_id: nextId,
      }
    })
  }

  const onSliderChange = (e: ChangeEvent<HTMLInputElement>) => {
    const pos = Math.min(1, Math.max(0, parseFloat(e.target.value) || 0))
    const vv = Math.round(pos * 100) / 100
    const kw = Math.round((1 - pos) * 100) / 100
    setMethod((prev) => ({
      ...prev,
      weights: {
        ...prev.weights,
        weight_vector: {
          ...prev.weights.weight_vector,
          vector_weight: vv,
        },
        weight_keyword: {
          ...prev.weights.weight_keyword,
          weight: kw,
        },
      },
    }))
  }

  return (
    <div className="kb-hybrid-options">
      <div className="form-group" style={{ marginBottom: '0.35rem' }}>
        <label className="kb-step2-param-label">混合策略</label>
      </div>
      <div className="kb-hybrid-subcards">
        <label className={`kb-hybrid-subcard ${!rerankActive ? 'active' : ''}`}>
          <input
            type="radio"
            name={`${radioName}-hybrid-mode`}
            checked={!rerankActive}
            onChange={selectLinear}
          />
          <span className="kb-hybrid-subcard-title">线性加权</span>
          <span className="kb-hybrid-subcard-desc">向量与关键词得分按比例融合</span>
        </label>
        <label className={`kb-hybrid-subcard ${rerankActive ? 'active' : ''}`}>
          <input
            type="radio"
            name={`${radioName}-hybrid-mode`}
            checked={rerankActive}
            onChange={selectRerank}
          />
          <span className="kb-hybrid-subcard-title">Rerank 模型</span>
          <span className="kb-hybrid-subcard-desc">由重排模型对候选结果排序</span>
        </label>
      </div>

      {!rerankActive && (
        <div className="kb-hybrid-linear">
          <div className="kb-hybrid-slider-track">
            <span className="kb-hybrid-slider-end" aria-hidden="true">
              <span>向量 {Math.round(displayVector * 100)}%</span>
            </span>
            <input
              type="range"
              className="kb-hybrid-slider"
              min={0}
              max={1}
              step={0.01}
              value={sliderPos}
              onChange={onSliderChange}
              aria-label="向量与关键词权重比例"
            />
            <span className="kb-hybrid-slider-end" aria-hidden="true">
            <span>关键词 {Math.round(displayKeyword * 100)}%</span>
            </span>
          </div>
        </div>
      )}

      {rerankActive && (
        <div className="form-group" style={{ marginTop: '0.75rem' }}>
          <GroupedSelect
            value={method.reranking_model}
            onChange={(v) =>
              setMethod((prev) => ({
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
  )
}
