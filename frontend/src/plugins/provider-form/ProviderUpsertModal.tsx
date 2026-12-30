import { useId, useState } from 'react'
import { KEEP_PROVIDER_KEY, providerApi, type ProviderModelType } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import type { Provider } from '@/api/workspace'
import Select from '@/components/Select'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { showToast } from '@/utils/toast'
import ModelEditor, { modelDimension, modelInput, type ModelRow } from './ModelEditor'
import ProviderDialog from './ProviderDialog'
import { normalizeHost, supportsModelDrafts, validateHost, validateKey, validateModels } from './plateValidation'
import { useProviderProtocols } from './useProviderProtocols'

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
  defaultModelTypeForNew?: ProviderModelType
}

export default function ProviderUpsertModal(props: ProviderUpsertModalProps) {
  if (!props.open || !props.workspaceId) return null
  if (props.mode === 'edit' && props.editingProvider?.workspace_id !== props.workspaceId) return null
  // 关闭或切换工作空间时销毁表单，避免在下一次打开时保留凭证。
  return <ProviderForm key={`${props.workspaceId}:${props.editingProvider?.id ?? 'new'}`} {...props} />
}

function ProviderForm({
  workspaceId, mode, editingProvider, onClose, onSuccess, defaultModelTypeForNew,
}: ProviderUpsertModalProps) {
  const id = useId()
  const existing = mode === 'edit' ? editingProvider : null
  const originalHost = existing?.secret_config?.host
  const { protocols, active, loadError } = useProviderProtocols()
  const [selected, setSelected] = useState(existing?.provider_name ?? '')
  const [host, setHost] = useState(typeof originalHost === 'string' ? originalHost : '')
  const [key, setKey] = useState('')
  const [remark, setRemark] = useState(existing?.remark ?? '')
  const [rows, setRows] = useState<ModelRow[]>([
    { model_name: '', model_type: defaultModelTypeForNew ?? 'llm' },
  ])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [submitted, setSubmitted] = useState(false)

  const options = protocols?.filter(p =>
    (!defaultModelTypeForNew || p.modelTypes.includes(defaultModelTypeForNew)) &&
    supportsModelDrafts(p, existing?.models ?? rows),
  )
  const protocol = protocols?.find(p => p.value === selected) ?? options?.[0]
  const canReuse = !!existing && protocol?.value === existing.provider_name &&
    typeof originalHost === 'string' && normalizeHost(host) === normalizeHost(originalHost)
  const hostError = submitted && validateHost(host)
  const keyError = submitted && validateKey(key, canReuse)
  const remarkError = submitted && !remark.trim()
  const setupError = loadError || (protocols && !protocol ? '当前供应没有可用的协议规范' : '')

  function changeProtocol(value: string) {
    if (value === protocol?.value || !options?.some((p) => p.value === value)) return
    setSelected(value)
    const next = options?.find(p => p.value === value)
    if (next && !existing) setRows(current => current.map(row => next.modelTypes.some(t => t === row.model_type)
      ? row : { ...row, model_type: next.modelTypes[0] }))
    setHost(value === existing?.provider_name && typeof originalHost === 'string' ? originalHost : '')
    setKey('')
    setSubmitted(false)
    setError('')
  }

  async function save() {
    if (saving || !protocol) return
    setSubmitted(true)
    setError('')
    if (validateHost(host) || validateKey(key, canReuse) || !remark.trim()) {
      requestAnimationFrame(() => document.getElementById(id)?.querySelector<HTMLInputElement>('[aria-invalid="true"]')?.focus())
      return
    }

    const models = rows.length === 1 && !rows[0].model_name.trim() && !defaultModelTypeForNew
      ? []
      : rows.map(modelInput)
    const invalid = validateModels(existing?.models ?? models, protocol)
    if (invalid) {
      setError(invalid)
      return
    }
    if (defaultModelTypeForNew && !models.some((m) => m.model_type === defaultModelTypeForNew)) {
      setError(`请至少添加一个${getModelTypeLabel(defaultModelTypeForNew)}模型`)
      return
    }

    const payload = {
      provider: protocol.value,
      settings: { host: normalizeHost(host), secret_key: key.trim() || KEEP_PROVIDER_KEY },
      remark: remark.trim(),
    }
    setSaving(true)
    try {
      let createdModels: CreatedProviderModelRef[] = []
      let matches = true
      if (existing) {
        await providerApi.updateProvider(workspaceId, existing.id, {
          ...payload, is_available: existing.is_available,
        })
      } else {
        const { data } = await providerApi.createProvider(workspaceId, { ...payload, models })
        if (data.status !== 0 || !data.data?.id) throw new Error('未收到供应 ID，请刷新后核对')
        const saved = data.data.models ?? []
        matches = saved.length === models.length && models.every(model => saved.some(item =>
          item.model_name === model.model_name && item.model_type === model.model_type &&
          !!item.supports_vision === model.supports_vision &&
          (model.dimension === undefined || modelDimension(item) === model.dimension)))
        createdModels = saved.map(({ id, model_type }) => ({ id, model_type }))
      }
      if (!active.current) return
      if (!matches) {
        showToast('供应已创建，请在「管理模型」中核对模型配置', 'error')
      } else {
        showToast(existing ? '保存成功' : '创建成功', 'success')
      }
      onSuccess?.({ createdModels })
      onClose()
    } catch (err) {
      if (active.current) setError(getApiErrorMessage(err, '保存失败'))
    } finally {
      if (active.current) setSaving(false)
    }
  }

  return (
    <ProviderDialog
      title={existing ? '编辑模型供应' : '创建模型供应'}
      submitLabel={existing ? '保存' : '创建'}
      busy={saving}
      ready={!!protocol}
      error={setupError || error}
      onClose={onClose}
      onSave={() => void save()}
    >
      {!protocols && !loadError && <p role="status">正在加载协议规范…</p>}
      {protocol && (
        <div id={id} onChange={() => setError('')}>
          <div className="form-group">
            <label htmlFor={`${id}-protocol`}>协议规范</label>
            <Select
              id={`${id}-protocol`}
              value={protocol.value}
              options={options ?? []}
              disabled={saving}
              onChange={changeProtocol}
            />
            {options?.length !== protocols?.length && (
              <span className="provider-hint">仅显示支持当前模型类型的协议</span>
            )}
          </div>
          <div className={`form-group${hostError ? ' form-group--error' : ''}`}>
            <label htmlFor={`${id}-host`}>API 地址（Base URL）</label>
            <input
              id={`${id}-host`}
              type="url"
              value={host}
              placeholder={protocol.baseUrl}
              autoComplete="off"
              spellCheck={false}
              required
              aria-invalid={!!hostError}
              aria-describedby={`${id}-host-hint`}
              onChange={(event) => {
                if (normalizeHost(host) !== normalizeHost(event.target.value)) setKey('')
                setHost(event.target.value)
              }}
            />
            <span id={`${id}-host-hint`} className="provider-hint">
              {protocol.value === 'dashscope' ? (
                <>请填写 DashScope 服务根地址，可使用带路径前缀的兼容网关。请求会根据模型类型追加对应路径。</>
              ) : (
                <>可填写兼容网关地址。对话请求会自动追加 <code>{protocol.endpoint}</code>
                  {protocol.value === 'gemini' && '，流式请求使用 :streamGenerateContent'}</>
              )}
            </span>
            {hostError && <span className="form-field-error">{hostError}</span>}
          </div>
          <div className={`form-group${keyError ? ' form-group--error' : ''}`}>
            <label htmlFor={`${id}-key`}>API 密钥</label>
            <input
              id={`${id}-key`}
              type="password"
              autoComplete="off"
              value={key}
              required={!canReuse}
              placeholder={canReuse ? '已配置，留空保留原密钥' : '填写供应商提供的密钥'}
              aria-invalid={!!keyError}
              onChange={(event) => setKey(event.target.value)}
            />
            {existing && !canReuse && <span className="provider-hint">更改协议或地址后，请重新填写密钥</span>}
            {keyError && <span className="form-field-error">{keyError}</span>}
          </div>
          <div className={`form-group${remarkError ? ' form-group--error' : ''}`}>
            <label htmlFor={`${id}-remark`}>备注</label>
            <input
              id={`${id}-remark`}
              type="text"
              placeholder="用于区分不同供应，最多 50 字"
              maxLength={50}
              required
              value={remark}
              aria-invalid={remarkError}
              onChange={(event) => setRemark(event.target.value)}
            />
            {remarkError && <span className="form-field-error">请填写备注</span>}
          </div>
          {!existing && (
            <ModelEditor
              protocol={protocol}
              rows={rows}
              initialType={defaultModelTypeForNew}
              optional={!defaultModelTypeForNew}
              onChange={(next) => {
                setRows(next)
                setError('')
              }}
            />
          )}
        </div>
      )}
    </ProviderDialog>
  )
}
