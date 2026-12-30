import { useId } from 'react'
import type { RetrievalMethodPayload } from '@/api/dataset'

type RetrievalParameters = Pick<RetrievalMethodPayload, 'top_k' | 'score_threshold_enabled' | 'score_threshold'>

export default function KnowledgeBaseRetrievalParameters({
  value,
  onChange,
  thresholdStep = 0.1,
}: {
  value: RetrievalParameters
  onChange: (patch: Partial<RetrievalParameters>) => void
  thresholdStep?: number
}) {
  const id = useId()
  const thresholdEnabled = value.score_threshold_enabled

  return (
    <div className="kb-step2-params-row">
      <div className="form-group kb-step2-param">
        <label className="kb-step2-param-label" htmlFor={id + '-top-k'}>Top K</label>
        <input id={id + '-top-k'} type="number" min={1} max={20} value={value.top_k}
          onChange={event => {
            const topK = parseInt(event.target.value, 10)
            onChange({ top_k: Number.isNaN(topK) ? 3 : Math.min(20, Math.max(1, topK)) })
          }} />
      </div>
      <div className="form-group kb-step2-param">
        <label className="kb-step2-param-label" htmlFor={id + '-threshold'}>Score 阈值</label>
        <div className="kb-step2-threshold-row">
          <button
            type="button"
            role="switch"
            aria-label="启用分数阈值"
            aria-checked={thresholdEnabled}
            className={`kb-step2-switch kb-step2-switch--sm ${thresholdEnabled ? 'kb-step2-switch--on' : ''}`}
            onClick={() => onChange({ score_threshold_enabled: !thresholdEnabled })}
          >
            <span className="kb-step2-switch-thumb" />
          </button>
          <input id={id + '-threshold'} type="number" min={0} max={1} step={thresholdStep}
            value={value.score_threshold} disabled={!thresholdEnabled}
            onChange={event => {
              const threshold = event.target.valueAsNumber
              onChange({ score_threshold: Number.isNaN(threshold) ? 0.5 : Math.min(1, Math.max(0, threshold)) })
            }} />
        </div>
      </div>
    </div>
  )
}
