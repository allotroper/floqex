import { useCallback, useEffect, useState } from 'react'
import { providerApi } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import { showToast } from '@/utils/toast'
import type { Provider, ProviderModel } from '@/api/workspace'
import Select from '@/components/Select'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import ConfirmDialog from '@/components/ConfirmDialog'

function TrashIcon() {
  return (
    <svg
      width="14"
      height="14"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M3 6h18" />
      <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6" />
      <path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
      <path d="M10 11v6" />
      <path d="M14 11v6" />
    </svg>
  )
}

const PROVIDER_TYPE_OPTIONS = [
  { value: 'llm', label: getModelTypeLabel('llm') },
  { value: 'text-embedding', label: getModelTypeLabel('text-embedding') },
  { value: 'reranker', label: getModelTypeLabel('reranker') },
]

function renderFieldLabel(key: string) {
  if (key === 'model_name') return '模型名称'
  if (key === 'model_type') return '模型类型'
  return key
}

function fieldStr(row: ModelFormRow, key: string): string {
  const v = row[key]
  return typeof v === 'string' ? v : ''
}

/** 动态字段（model_name、model_type 等）为 string，元数据为 boolean */
interface ModelFormRow {
  id?: string
  is_available?: boolean
  [key: string]: string | boolean | undefined
}

function modelToFormRow(m: ProviderModel, modelKeys: string[]): ModelFormRow {
  return {
    id: m.id,
    is_available: m.is_available,
    ...modelKeys.reduce<Record<string, string>>((acc, key) => {
      if (key === 'model_name') acc[key] = m.model_name ?? ''
      else if (key === 'model_type') acc[key] = m.model_type ?? ''
      else
        acc[key] =
          (m.configs && typeof (m.configs as Record<string, unknown>)[key] === 'string'
            ? (m.configs as Record<string, string>)[key]
            : '') ?? ''
      return acc
    }, {}),
  }
}

function emptyRow(modelKeys: string[]): ModelFormRow {
  return modelKeys.reduce<ModelFormRow>((acc, key) => {
    acc[key] = ''
    return acc
  }, { is_available: true })
}

export interface ProviderModelsModalProps {
  workspaceId: string
  provider: Provider | null
  open: boolean
  onClose: () => void
  onSuccess?: () => void
}

export default function ProviderModelsModal({
  workspaceId,
  provider,
  open,
  onClose,
  onSuccess,
}: ProviderModelsModalProps) {
  const [platesLoading, setPlatesLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [deletingId, setDeletingId] = useState<string | null>(null)
  const [removeTarget, setRemoveTarget] = useState<{ id: string; name: string } | null>(null)
  const [error, setError] = useState('')
  const [modelFields, setModelFields] = useState<string[]>([])
  const [modelForms, setModelForms] = useState<ModelFormRow[]>([])

  useEffect(() => {
    if (!open || !workspaceId || !provider) return
    let cancelled = false
    const load = async () => {
      setError('')
      setModelForms([])
      setModelFields([])
      setPlatesLoading(true)
      try {
        const modelRes = await providerApi.getPlates('model')
        if (cancelled) return
        const modelData = modelRes.data.data
        const protocolKey = provider.provider_name
        const modelFieldsMap = modelData[protocolKey] ?? {}
        const modelKeys = Object.keys(modelFieldsMap)
        setModelFields(modelKeys)
        const models = provider.models ?? []
        if (models.length > 0) {
          setModelForms(models.map((m) => modelToFormRow(m, modelKeys)))
        } else {
          setModelForms([emptyRow(modelKeys)])
        }
      } catch (err) {
        if (!cancelled) setError(getApiErrorMessage(err, '加载规则失败'))
      } finally {
        if (!cancelled) setPlatesLoading(false)
      }
    }
    void load()
    return () => {
      cancelled = true
    }
  }, [open, workspaceId, provider?.id, provider?.provider_name])

  const addModelCard = useCallback(() => {
    setModelForms((prev) => [...prev, emptyRow(modelFields)])
  }, [modelFields])

  const removeDraftCard = (index: number) => {
    setModelForms((prev) => prev.filter((_, i) => i !== index))
  }

  const setModelFormAt = (index: number, key: string, value: string) => {
    setModelForms((prev) => {
      const next = [...prev]
      next[index] = { ...next[index], [key]: value }
      return next
    })
  }

  const setAvailableAt = (index: number, value: boolean) => {
    setModelForms((prev) => {
      const next = [...prev]
      next[index] = { ...next[index], is_available: value }
      return next
    })
  }

  const confirmRemoveExisting = async () => {
    if (!provider || !removeTarget) return
    setDeletingId(removeTarget.id)
    setError('')
    try {
      await providerApi.deleteProviderModel(workspaceId, provider.id, removeTarget.id)
      showToast('已删除模型', 'success')
      setModelForms((prev) => {
        const next = prev.filter((row) => row.id !== removeTarget.id)
        return next.length > 0 ? next : [emptyRow(modelFields)]
      })
      setRemoveTarget(null)
      onSuccess?.()
    } catch (err) {
      setError(getApiErrorMessage(err, '删除失败'))
    } finally {
      setDeletingId(null)
    }
  }

  const handleSave = async () => {
    if (!provider) return
    setError('')
    setSaving(true)
    try {
      for (const form of modelForms) {
        const modelPayload = modelFields.reduce<Record<string, string>>((acc, key) => {
          acc[key] = fieldStr(form, key)
          return acc
        }, {})
        if (!modelPayload.model_name?.trim()) continue

        if (form.id) {
          await providerApi.updateProviderModel(workspaceId, provider.id, form.id, {
            model: modelPayload,
            is_available: form.is_available !== false,
          })
        } else {
          await providerApi.addProviderModel(workspaceId, provider.id, {
            model: modelPayload,
          })
        }
      }
      showToast('保存成功', 'success')
      onSuccess?.()
      onClose()
    } catch (err) {
      setError(getApiErrorMessage(err, '保存失败'))
    } finally {
      setSaving(false)
    }
  }

  if (!open || !provider) return null

  const titleRemark = provider.remark?.trim() ? provider.remark : provider.provider_name

  return (
    <>
      <div className="modal-backdrop" onClick={() => !saving && onClose()}>
        <div className="modal" onClick={(e) => e.stopPropagation()}>
          <h2>管理模型</h2>
          <p className="modal-subtitle text-muted">{titleRemark}</p>
          <div className="modal-body">
            <p className="text-muted">协议规范为「{provider.provider_name}」，以下字段由该规范决定。</p>
            {error ? (
              <div className="error-msg provider-modal-summary-error" role="alert">
                {error}
              </div>
            ) : null}

            <div className="model-config-header">
              <h3>模型列表</h3>
              <button
                type="button"
                className="btn-add-model"
                onClick={addModelCard}
                title="增加模型"
                aria-label="增加模型"
                disabled={platesLoading || modelFields.length === 0}
              >
                +
              </button>
            </div>
            {platesLoading ? (
              <p>加载规则中...</p>
            ) : modelFields.length === 0 ? (
              <p className="text-muted">当前协议未定义模型字段，无法配置。</p>
            ) : (
              <div className="model-config-cards">
                {modelForms.map((form, index) => (
                  <div key={form.id ?? `new-${index}`} className="model-config-card">
                    <div className="model-config-card-head">
                      <span className="model-config-card-title">
                        {form.id ? '已配置模型' : '新模型'} {index + 1}
                      </span>
                      <div className="model-config-card-head-actions">
                        {form.id ? (
                          <div className="provider-model-enable-switch">
                            <span className="provider-model-enable-switch__label">
                              {form.is_available !== false ? '启用' : '关闭'}
                            </span>
                            <button
                              type="button"
                              role="switch"
                              aria-checked={form.is_available !== false}
                              aria-label={form.is_available !== false ? '启用' : '关闭'}
                              disabled={saving}
                              className={`kb-step2-switch kb-step2-switch--sm ${form.is_available !== false ? 'kb-step2-switch--on' : ''}`}
                              onClick={() =>
                                setAvailableAt(index, form.is_available === false)
                              }
                            >
                              <span className="kb-step2-switch-thumb" />
                            </button>
                          </div>
                        ) : null}
                        {form.id ? (
                          <button
                            type="button"
                            className="icon-btn icon-btn--danger model-config-card-remove"
                            onClick={() =>
                              setRemoveTarget({
                                id: form.id!,
                                name: fieldStr(form, 'model_name').trim() || '该模型',
                              })
                            }
                            aria-label="删除该模型"
                            title="删除"
                            disabled={deletingId === form.id}
                          >
                            <TrashIcon />
                          </button>
                        ) : modelForms.length > 1 ? (
                          <button
                            type="button"
                            className="icon-btn icon-btn--danger model-config-card-remove"
                            onClick={() => removeDraftCard(index)}
                            aria-label="移除此行"
                            title="移除"
                          >
                            <TrashIcon />
                          </button>
                        ) : null}
                      </div>
                    </div>
                    {modelFields.map((field) => (
                      <div key={field} className="form-group">
                        <label>{renderFieldLabel(field)}</label>
                        {field === 'model_type' ? (
                          <Select
                            value={fieldStr(form, field)}
                            options={[{ value: '', label: '请选择类型' }, ...PROVIDER_TYPE_OPTIONS]}
                            placeholder="请选择类型"
                            onChange={(v) => setModelFormAt(index, field, v)}
                          />
                        ) : (
                          <input
                            type="text"
                            value={fieldStr(form, field)}
                            onChange={(e) => setModelFormAt(index, field, e.target.value)}
                          />
                        )}
                      </div>
                    ))}
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="modal-actions">
            <button type="button" className="btn btn-secondary" onClick={onClose} disabled={saving}>
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => void handleSave()}
              disabled={saving || platesLoading || modelFields.length === 0}
            >
              {saving ? '保存中…' : '保存'}
            </button>
          </div>
          <button
            type="button"
            className="modal-close"
            onClick={onClose}
            aria-label="关闭"
            disabled={saving}
          >
            ×
          </button>
        </div>
      </div>

      <ConfirmDialog
        open={removeTarget != null}
        title="删除模型"
        description={`确定删除「${removeTarget?.name ?? ''}」吗？引用该模型的配置可能失效。`}
        variant="danger"
        loading={deletingId != null}
        confirmText="删除"
        cancelText="取消"
        onConfirm={() => void confirmRemoveExisting()}
        onCancel={() => !deletingId && setRemoveTarget(null)}
      />
    </>
  )
}
