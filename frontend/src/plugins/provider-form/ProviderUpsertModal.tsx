import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { providerApi } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import { showToast } from '@/utils/toast'
import type { Provider } from '@/api/workspace'
import Select from '@/components/Select'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { validateCredentialForm } from './plateValidation'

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

type PlateMap = Record<string, Record<string, string[]>>

function renderFieldLabel(key: string) {
  if (key === 'host') return 'Host'
  if (key === 'secret_key') return 'Secret Key'
  if (key === 'model_name') return '模型名称'
  if (key === 'model_type') return '模型类型'
  return key
}

export type ProviderUpsertMode = 'create' | 'edit'

export interface CreatedProviderModelRef {
  id: string
  model_type: string
}

export interface ProviderUpsertModalProps {
  workspaceId: string
  open: boolean
  mode: ProviderUpsertMode
  editingProvider?: Provider | null
  onClose: () => void
  onSuccess?: (result: { createdModels: CreatedProviderModelRef[] }) => void
  defaultModelTypeForNew?: 'llm' | 'text-embedding' | 'reranker'
  omitModelSection?: boolean
}

export default function ProviderUpsertModal({
  workspaceId,
  open,
  mode,
  editingProvider = null,
  onClose,
  onSuccess,
  defaultModelTypeForNew,
  omitModelSection = false,
}: ProviderUpsertModalProps) {
  const skipModelSection = Boolean(omitModelSection) && mode === 'edit'

  const [platesLoading, setPlatesLoading] = useState(false)
  const [createError, setCreateError] = useState('')
  const [creating, setCreating] = useState(false)
  const [plateCredentialMap, setPlateCredentialMap] = useState<PlateMap>({})
  const [plateModelMap, setPlateModelMap] = useState<PlateMap>({})
  const [providerName, setProviderName] = useState('')
  const [remark, setRemark] = useState('')
  const [credentialFields, setCredentialFields] = useState<string[]>([])
  const [credentialPlateTypes, setCredentialPlateTypes] = useState<Record<string, string[]>>({})
  const [modelFields, setModelFields] = useState<string[]>([])
  const [credentialForm, setCredentialForm] = useState<Record<string, string>>({})
  const [credentialDirty, setCredentialDirty] = useState<Set<string>>(new Set())
  const [credentialErrors, setCredentialErrors] = useState<Record<string, string>>({})
  const [remarkError, setRemarkError] = useState('')
  const [modelForms, setModelForms] = useState<Array<Record<string, string> & { id?: string }>>([])
  const remarkGroupRef = useRef<HTMLDivElement>(null)
  const remarkInputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    if (!open || !remarkError) return
    const id = requestAnimationFrame(() => {
      remarkGroupRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' })
      remarkInputRef.current?.focus()
    })
    return () => cancelAnimationFrame(id)
  }, [open, remarkError])

  useEffect(() => {
    if (!open) return
    const first = credentialFields.find((f) => credentialErrors[f])
    if (!first) return
    const id = requestAnimationFrame(() => {
      document.getElementById(`provider-upsert-cred-${first}`)?.scrollIntoView({
        behavior: 'smooth',
        block: 'center',
      })
    })
    return () => cancelAnimationFrame(id)
  }, [open, credentialErrors, credentialFields])

  useEffect(() => {
    if (!open || !workspaceId) return
    let cancelled = false
    const load = async () => {
      setCreateError('')
      setRemark(editingProvider?.remark ?? '')
      setCredentialForm({})
      setCredentialDirty(new Set())
      setModelForms([])
      setCredentialFields([])
      setCredentialPlateTypes({})
      setCredentialErrors({})
      setRemarkError('')
      setModelFields([])
      setPlateCredentialMap({})
      setPlateModelMap({})
      setPlatesLoading(true)
      try {
        const credRes = await providerApi.getPlates('credential')
        if (cancelled) return
        const credData = credRes.data.data
        setPlateCredentialMap(credData)

        let modelData: PlateMap = {}
        if (!skipModelSection) {
          const modelRes = await providerApi.getPlates('model')
          if (cancelled) return
          modelData = modelRes.data.data
        }
        setPlateModelMap(modelData)

        const protocolKeys = Object.keys(credData)
        const fromEdit =
          mode === 'edit' &&
          editingProvider?.provider_name &&
          protocolKeys.includes(editingProvider.provider_name)
        const providerKey = fromEdit
          ? editingProvider!.provider_name
          : (protocolKeys[0] ?? 'openai')
        setProviderName(providerKey)
        const credFieldsMap = credData[providerKey] ?? {}
        const modelFieldsMap = modelData[providerKey] ?? {}
        const credKeys = Object.keys(credFieldsMap)
        const modelKeys = Object.keys(modelFieldsMap)
        setCredentialFields(credKeys)
        setCredentialPlateTypes(
          credKeys.reduce<Record<string, string[]>>((acc, key) => {
            const spec = credFieldsMap[key]
            acc[key] = Array.isArray(spec) ? spec : ['string']
            return acc
          }, {}),
        )
        setModelFields(modelKeys)

        const secret = editingProvider?.secret_config as Record<string, string> | undefined
        setCredentialForm(
          credKeys.reduce<Record<string, string>>((acc, key) => {
            const v = secret && typeof secret[key] === 'string' ? secret[key] : ''
            acc[key] = v
            return acc
          }, {}),
        )
        if (skipModelSection) {
          setModelForms([])
        } else {
          const models = editingProvider?.models ?? []
          if (mode === 'edit' && editingProvider) {
            if (models.length > 0) {
              setModelForms(
                models.map((m) => ({
                  id: m.id,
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
                })),
              )
            } else {
              setModelForms([
                modelKeys.reduce<Record<string, string>>((acc, key) => {
                  acc[key] = ''
                  return acc
                }, {}),
              ])
            }
          } else {
            setModelForms([
              modelKeys.reduce<Record<string, string>>((acc, key) => {
                if (key === 'model_type' && defaultModelTypeForNew) acc[key] = defaultModelTypeForNew
                else acc[key] = ''
                return acc
              }, {}),
            ])
          }
        }
      } catch (err) {
        if (!cancelled) setCreateError(getApiErrorMessage(err, '加载规则失败'))
      } finally {
        if (!cancelled) setPlatesLoading(false)
      }
    }
    void load()
    return () => {
      cancelled = true
    }
  }, [
    open,
    workspaceId,
    mode,
    editingProvider?.id,
    editingProvider?.provider_name,
    defaultModelTypeForNew,
    skipModelSection,
  ])

  const protocolOptions = useMemo(
    () => Object.keys(plateCredentialMap).map((k) => ({ value: k, label: k })),
    [plateCredentialMap],
  )

  const handleProtocolChange = useCallback(
    (nextKey: string) => {
      if (!nextKey || nextKey === providerName) return
      setProviderName(nextKey)
      setCredentialDirty(new Set())
      setCredentialErrors({})
      setCreateError('')
      const credFieldsMap = plateCredentialMap[nextKey] ?? {}
      const credKeys = Object.keys(credFieldsMap)
      setCredentialFields(credKeys)
      setCredentialPlateTypes(
        credKeys.reduce<Record<string, string[]>>((acc, key) => {
          const spec = credFieldsMap[key]
          acc[key] = Array.isArray(spec) ? spec : ['string']
          return acc
        }, {}),
      )
      setCredentialForm(
        credKeys.reduce<Record<string, string>>((acc, key) => {
          acc[key] = ''
          return acc
        }, {}),
      )
      if (skipModelSection) {
        setModelFields([])
        setModelForms([])
        return
      }
      const modelFieldsMap = plateModelMap[nextKey] ?? {}
      const modelKeys = Object.keys(modelFieldsMap)
      setModelFields(modelKeys)
      setModelForms([
        modelKeys.reduce<Record<string, string>>((acc, key) => {
          if (key === 'model_type' && defaultModelTypeForNew) acc[key] = defaultModelTypeForNew
          else acc[key] = ''
          return acc
        }, {}),
      ])
    },
    [defaultModelTypeForNew, skipModelSection, plateCredentialMap, plateModelMap, providerName],
  )

  const addModelCard = () => {
    setModelForms((prev) => [
      ...prev,
      modelFields.reduce<Record<string, string>>((acc, key) => {
        acc[key] = ''
        return acc
      }, {}),
    ])
  }

  const removeModelCard = (index: number) => {
    setModelForms((prev) => prev.filter((_, i) => i !== index))
  }

  const setModelFormAt = (index: number, key: string, value: string) => {
    setModelForms((prev) => {
      const next = [...prev]
      const card = { ...next[index], [key]: value }
      next[index] = card
      return next
    })
  }

  const handleSubmit = async () => {
    if (!workspaceId) return
    setCreateError('')
    setRemarkError('')
    setCredentialErrors({})

    if (!remark.trim()) {
      const msg = '请填写备注（必填，最多 50 字）'
      setRemarkError(msg)
      setCreateError(msg)
      return
    }

    const credErrs = validateCredentialForm(credentialForm, credentialFields, credentialPlateTypes, {
      mode,
      credentialDirty,
    })
    if (Object.keys(credErrs).length > 0) {
      setCredentialErrors(credErrs)
      const credSummary = credentialFields
        .filter((f) => credErrs[f])
        .map((f) => `${renderFieldLabel(f)}：${credErrs[f]}`)
        .join('；')
      setCreateError(credSummary)
      return
    }

    setCreating(true)
    const createdModels: CreatedProviderModelRef[] = []
    try {
      if (mode === 'edit' && editingProvider) {
        const settings = Object.fromEntries(
          Object.entries(credentialForm).map(([k, v]) => [
            k,
            k === 'secret_key' && !credentialDirty.has(k) ? '#HIDDEN#' : v,
          ]),
        )
        await providerApi.updateProvider(workspaceId, editingProvider.id, {
          provider: providerName,
          settings,
          remark: remark.trim(),
          is_available: editingProvider.is_available,
        })
        if (!skipModelSection) {
          for (const form of modelForms) {
            const modelPayload = Object.fromEntries(
              Object.entries(form).filter(([k]) => k !== 'id'),
            ) as Record<string, string>
            if (form.id) {
              await providerApi.updateProviderModel(workspaceId, editingProvider.id, form.id, {
                model: modelPayload,
                is_available: true,
              })
            } else if (modelPayload.model_name?.trim()) {
              const res = await providerApi.addProviderModel(workspaceId, editingProvider.id, {
                model: modelPayload,
              })
              const m = res.data.data
              if (m?.id && m?.model_type) {
                createdModels.push({ id: m.id, model_type: m.model_type })
              }
            }
          }
        }
      } else {
        const providerRes = await providerApi.createProvider(workspaceId, {
          provider: providerName,
          settings: credentialForm,
          remark: remark.trim(),
        })
        const created = providerRes.data.data
        if (created?.id && !skipModelSection) {
          for (const form of modelForms) {
            const modelPayload = Object.fromEntries(
              Object.entries(form).filter(([k]) => k !== 'id'),
            ) as Record<string, string>
            if (modelPayload.model_name?.trim()) {
              const res = await providerApi.addProviderModel(workspaceId, created.id, {
                model: modelPayload,
              })
              const m = res.data.data
              if (m?.id && m?.model_type) {
                createdModels.push({ id: m.id, model_type: m.model_type })
              }
            }
          }
        }
      }
      showToast(mode === 'edit' ? '保存成功' : '创建成功', 'success')
      onSuccess?.({ createdModels })
      onClose()
    } catch (err) {
      setCreateError(getApiErrorMessage(err, mode === 'edit' ? '更新失败' : '创建失败'))
    } finally {
      setCreating(false)
    }
  }

  if (!open) return null

  return (
    <div className="modal-backdrop" onClick={() => !creating && onClose()}>
      <div className="modal" onClick={(e) => e.stopPropagation()}>
        <h2>{mode === 'edit' ? '编辑模型供应' : '创建模型供应'}</h2>
        <div className="modal-body">
          <p className="text-muted">
            {skipModelSection
              ? '协议规范决定凭证字段，请按实际对接方式选择。模型请在保存供应后通过「管理模型」单独配置。'
              : '协议规范决定凭证与模型配置字段，请按实际对接方式选择。'}
          </p>
          {createError ? (
            <div className="error-msg provider-modal-summary-error" role="alert">
              {createError}
            </div>
          ) : null}

          <div className="form-group">
            <label>协议规范</label>
            <Select
              value={providerName}
              options={protocolOptions}
              placeholder={platesLoading ? '加载中…' : '请选择协议'}
              disabled={platesLoading || protocolOptions.length === 0}
              onChange={handleProtocolChange}
            />
          </div>

          <h3>凭证配置</h3>
          {platesLoading ? (
            <p>加载规则中...</p>
          ) : (
            credentialFields.map((field) => {
              const hints = credentialPlateTypes[field] ?? []
              const useUrlInput = hints.some((h) => String(h).toLowerCase() === 'url')
              const err = credentialErrors[field]
              return (
                <div
                  key={field}
                  id={`provider-upsert-cred-${field}`}
                  className={`form-group${err ? ' form-group--error' : ''}`}
                >
                  <label>{renderFieldLabel(field)}</label>
                  <input
                    type={field === 'secret_key' ? 'password' : useUrlInput ? 'url' : 'text'}
                    value={credentialForm[field] ?? ''}
                    onChange={(e) => {
                      const val = e.target.value
                      setCredentialForm((prev) => ({ ...prev, [field]: val }))
                      setCredentialErrors((prev) => {
                        if (!prev[field]) return prev
                        const next = { ...prev }
                        delete next[field]
                        return next
                      })
                      setCreateError('')
                      if (mode === 'edit') {
                        setCredentialDirty((prev) => new Set(prev).add(field))
                      }
                    }}
                    aria-invalid={Boolean(err)}
                    autoComplete={field === 'secret_key' ? 'off' : undefined}
                  />
                  {err ? <span className="form-field-error">{err}</span> : null}
                </div>
              )
            })
          )}

          {!skipModelSection ? (
            <>
              <div className="model-config-header">
                <h3>模型配置</h3>
                <button
                  type="button"
                  className="btn-add-model"
                  onClick={addModelCard}
                  title="增加模型"
                  aria-label="增加模型"
                >
                  +
                </button>
              </div>
              {platesLoading ? (
                <p>加载规则中...</p>
              ) : (
                <div className="model-config-cards">
                  {modelForms.map((form, index) => (
                    <div key={form.id ?? index} className="model-config-card">
                      <div className="model-config-card-head">
                        <span className="model-config-card-title">模型 {index + 1}</span>
                        {modelForms.length > 1 && (
                          <button
                            type="button"
                            className="icon-btn icon-btn--danger model-config-card-remove"
                            onClick={() => removeModelCard(index)}
                            aria-label="移除该模型"
                            title="移除该模型"
                          >
                            <TrashIcon />
                          </button>
                        )}
                      </div>
                      {modelFields.map((field) => (
                        <div key={field} className="form-group">
                          <label>{renderFieldLabel(field)}</label>
                          {field === 'model_type' ? (
                            <Select
                              value={form[field] ?? ''}
                              options={[{ value: '', label: '请选择类型' }, ...PROVIDER_TYPE_OPTIONS]}
                              placeholder="请选择类型"
                              onChange={(v) => setModelFormAt(index, field, v)}
                            />
                          ) : (
                            <input
                              type="text"
                              value={form[field] ?? ''}
                              onChange={(e) => setModelFormAt(index, field, e.target.value)}
                            />
                          )}
                        </div>
                      ))}
                    </div>
                  ))}
                </div>
              )}
            </>
          ) : null}

          <div
            ref={remarkGroupRef}
            className={`form-group${remarkError ? ' form-group--error' : ''}`}
          >
            <label>
              备注
              <span className="form-label-required" aria-hidden="true">
                *
              </span>
            </label>
            <input
              ref={remarkInputRef}
              type="text"
              value={remark}
              maxLength={50}
              required
              aria-required="true"
              aria-invalid={Boolean(remarkError)}
              onChange={(e) => {
                setRemark(e.target.value)
                setRemarkError('')
                setCreateError('')
              }}
              placeholder="用于区分不同的模型供应，例如：本地模型、在线模型（必填）"
            />
            {remarkError ? <span className="form-field-error">{remarkError}</span> : null}
          </div>
        </div>

        <div className="modal-actions">
          <button type="button" className="btn btn-secondary" onClick={onClose} disabled={creating}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => void handleSubmit()}
            disabled={creating || platesLoading}
          >
            {creating ? '处理中…' : mode === 'edit' ? '保存' : '创建'}
          </button>
        </div>
        <button type="button" className="modal-close" onClick={onClose} aria-label="关闭" disabled={creating}>
          ×
        </button>
      </div>
    </div>
  )
}
