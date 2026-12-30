import { useId, type ReactNode } from 'react'
import { Plus, Trash2 } from 'lucide-react'
import type { ProviderModelInput, ProviderModelType, ProviderProtocol } from '@/api/provider'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'

export interface ModelRow extends ProviderModelInput {
  id?: string
  is_available?: boolean
  configs?: Record<string, unknown>
}

export function modelDimension(row: ModelRow) {
  return row.dimension ?? (typeof row.configs?.dimension === 'number' ? row.configs.dimension : 2560)
}

export function modelInput(row: ModelRow): ProviderModelInput {
  return {
    model_name: row.model_name.trim(), model_type: row.model_type,
    supports_vision: row.model_type === 'llm' && row.supports_vision === true,
    ...(row.model_type === 'multimodal-embedding' && { dimension: modelDimension(row) }),
  }
}

export function sameModel(row: ModelRow, saved: ModelRow) {
  return saved.model_type === row.model_type && saved.model_name === row.model_name &&
    saved.is_available === row.is_available && !!saved.supports_vision === !!row.supports_vision &&
    (row.model_type !== 'multimodal-embedding' || modelDimension(saved) === modelDimension(row))
}

interface ModelEditorProps {
  rows: ModelRow[]
  protocol: ProviderProtocol
  initialType?: ProviderModelType
  optional?: boolean
  onChange: (rows: ModelRow[]) => void
  onRemove?: (id: string, name: string) => void
  renderFooter?: (row: ModelRow) => ReactNode
}

export default function ModelEditor({
  rows, protocol, initialType = 'llm', optional, onChange, onRemove, renderFooter,
}: ModelEditorProps) {
  const prefix = useId()
  const rowType = protocol.modelTypes.includes(initialType) ? initialType : protocol.modelTypes[0]

  const update = (index: number, next: Partial<ModelRow>) =>
    onChange(rows.map((row, i) => (i === index ? { ...row, ...next } : row)))

  return (
    <>
      <div className="model-config-header">
        <h3>模型配置{optional && '（选填）'}</h3>
        <button
          type="button"
          className="btn-add-model"
          title="增加模型"
          aria-label="增加模型"
          onClick={() => onChange([...rows, { model_name: '', model_type: rowType }])}
        >
          <Plus size={17} aria-hidden />
        </button>
      </div>
      <div className="model-config-cards">
        {rows.map((row, index) => {
          const id = `${prefix}-${index}`
          const enabled = row.is_available !== false
          return (
            <div key={row.id ?? id} className="model-config-card">
              <div className="model-config-card-head">
                <span className="model-config-card-title">模型 {index + 1}</span>
                <div className="model-config-card-head-actions">
                  {row.id && (
                    <div className="provider-model-enable-switch">
                      <span className="provider-model-enable-switch__label">{enabled ? '启用' : '关闭'}</span>
                      <button
                        type="button"
                        role="switch"
                        aria-checked={enabled}
                        aria-label={`启用模型 ${index + 1}`}
                        className={`kb-step2-switch kb-step2-switch--sm ${enabled ? 'kb-step2-switch--on' : ''}`}
                        onClick={() => update(index, { is_available: !enabled })}
                      >
                        <span className="kb-step2-switch-thumb" />
                      </button>
                    </div>
                  )}
                  {(row.id || rows.length > 1) && (
                    <button
                      type="button"
                      className="icon-btn icon-btn--danger model-config-card-remove"
                      aria-label={row.id ? '删除该模型' : '移除该模型'}
                      title={row.id ? '删除该模型' : '移除该模型'}
                      onClick={() => {
                        if (row.id) onRemove?.(row.id, row.model_name)
                        else onChange(rows.filter((_, i) => i !== index))
                      }}
                    >
                      <Trash2 size={15} aria-hidden />
                    </button>
                  )}
                </div>
              </div>
              <div className="form-group">
                <label htmlFor={`${id}-name`}>模型名称</label>
                <input
                  id={`${id}-name`}
                  type="text"
                  value={row.model_name}
                  placeholder="供应商提供的模型 ID"
                  onChange={(event) => update(index, { model_name: event.target.value })}
                />
              </div>
              {row.model_type === 'multimodal-embedding' && <div className="form-group">
                <label htmlFor={`${id}-dimension`}>向量维度</label>
                <input id={`${id}-dimension`} type="number" min={1} max={4096} step={1}
                  value={Number.isNaN(modelDimension(row)) ? '' : modelDimension(row)}
                  onChange={(event) => update(index, { dimension: event.target.valueAsNumber })} />
              </div>}
              <div className="form-group">
                <label htmlFor={`${id}-type`}>模型类型</label>
                <Select
                  id={`${id}-type`}
                  value={row.model_type}
                  options={protocol.modelTypes.map((value) => ({ value, label: getModelTypeLabel(value) }))}
                  disabled={protocol.modelTypes.length === 1}
                  onChange={(model_type) => update(index, { model_type, supports_vision: false })}
                />
              </div>
              {row.model_type === 'llm' && <div className="provider-vision">
                <Checkbox label="支持图片输入" checked={row.supports_vision === true}
                  onChange={supports_vision => update(index, { supports_vision })} />
                <small>仅为可识别图片的模型开启。连接测试只验证文本请求。</small>
              </div>}
              {renderFooter?.(row)}
            </div>
          )
        })}
      </div>
    </>
  )
}
