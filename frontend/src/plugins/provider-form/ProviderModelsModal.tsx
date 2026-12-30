import { useEffect, useRef, useState } from 'react'
import { canTestProviderModel, providerApi } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import type { Provider } from '@/api/workspace'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import ModelEditor, { modelDimension, modelInput, sameModel, type ModelRow } from './ModelEditor'
import ProviderDialog from './ProviderDialog'
import { validateModels } from './plateValidation'
import { useProviderProtocols } from './useProviderProtocols'

interface ConnectionTest {
  id: string
  state: 'testing' | 'success' | 'error'
  message: string
}

export interface ProviderModelsModalProps {
  workspaceId: string
  provider: Provider | null
  open: boolean
  onClose: () => void
  onSuccess?: () => void
}

export default function ProviderModelsModal(props: ProviderModelsModalProps) {
  const { open, workspaceId, provider } = props
  if (!open || !workspaceId || !provider || provider.workspace_id !== workspaceId) return null
  return <ModelsForm key={`${workspaceId}:${provider.id}`} {...props} provider={provider} />
}

function initialRows(provider: Provider): ModelRow[] {
  return provider.models?.length ? provider.models : [{ model_name: '', model_type: 'llm' }]
}

function ModelsForm({
  workspaceId, provider, onClose, onSuccess,
}: ProviderModelsModalProps & { provider: Provider }) {
  const { protocols, active, loadError } = useProviderProtocols()
  const protocol = protocols?.find((p) => p.value === provider.provider_name)
  const [rows, setRows] = useState(() => initialRows(provider))
  const [saving, setSaving] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<{ id: string; name: string } | null>(null)
  const [error, setError] = useState('')
  const [test, setTest] = useState<ConnectionTest | null>(null)
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  const setupError = loadError || (protocols && !protocol ? '当前协议无法配置模型' : '')

  function testUnavailable(row: ModelRow) {
    const saved = provider.models?.find((m) => m.id === row.id)
    if (!provider.is_available) return '请先启用供应'
    if (!saved || !sameModel(row, saved)) return '请先保存更改'
    if (!saved.is_available) return '请先启用模型'
    return ''
  }

  async function testConnection(row: ModelRow) {
    const id = row.id
    if (!id || !canTestProviderModel(provider.provider_name, row.model_type) || request.current || saving || removeTarget || testUnavailable(row)) return
    const controller = new AbortController()
    request.current = controller
    setTest({ id, state: 'testing', message: '正在测试…' })
    try {
      const { data } = await providerApi.testProviderModel(workspaceId, provider.id, id, controller.signal)
      if (!active.current || controller.signal.aborted) return
      const latency = data.data?.latency_ms
      if (data.status !== 0 || !Number.isFinite(latency) || latency < 0) throw new Error('测试结果无效')
      setTest({ id, state: 'success', message: `连接成功，用时 ${latency} ms` })
    } catch (err) {
      if (active.current && !controller.signal.aborted) {
        setTest({ id, state: 'error', message: getApiErrorMessage(err, '连接失败，请重试') })
      }
    } finally {
      request.current = null
    }
  }

  function renderTest(row: ModelRow) {
    if (!row.id || !canTestProviderModel(provider.provider_name, row.model_type)) return null
    const reason = testUnavailable(row)
    const result = test?.id === row.id ? test : null
    return (
      <div className="provider-connection-test">
        <button
          type="button"
          className="btn btn-secondary"
          disabled={!!reason || test?.state === 'testing'}
          onClick={() => void testConnection(row)}
        >
          测试连接
        </button>
        <span role="status" data-state={result?.state}>
          {reason || result?.message || (row.model_type === 'multimodal-embedding' ? '会分别测试文字与图片向量，可能产生费用' : '会发起一次简短请求，可能产生费用')}
        </span>
      </div>
    )
  }

  async function confirmRemove() {
    if (!removeTarget || deleting) return
    setDeleting(true)
    setError('')
    try {
      await providerApi.deleteProviderModel(workspaceId, provider.id, removeTarget.id)
      if (!active.current) return
      const remaining = rows.filter((row) => row.id !== removeTarget.id)
      setRows(remaining.length ? remaining : [{ model_name: '', model_type: protocol?.modelTypes[0] ?? 'llm' }])
      showToast('已删除模型', 'success')
      onSuccess?.()
    } catch (err) {
      if (active.current) setError(getApiErrorMessage(err, '删除失败'))
    } finally {
      if (active.current) {
        setDeleting(false)
        setRemoveTarget(null)
      }
    }
  }

  async function save() {
    if (saving || !protocol || removeTarget || request.current) return
    const invalid = validateModels(rows, protocol)
    if (invalid) {
      setError(invalid)
      return
    }
    setError('')
    setSaving(true)
    let changed = false
    let index = 0
    try {
      for (const row of rows) {
        index++
        const model = modelInput(row)
        if (row.id) {
          const original = provider.models?.find((m) => m.id === row.id)
          if (original && sameModel({ ...row, ...model }, original)) continue
          const { data } = await providerApi.updateProviderModel(workspaceId, provider.id, row.id, {
            model, is_available: row.is_available !== false,
          })
          if (data.data?.id !== row.id || !!data.data.supports_vision !== model.supports_vision ||
            model.dimension !== undefined && modelDimension(data.data) !== model.dimension)
            throw new Error('模型保存结果不一致，请刷新后核对配置')
        } else {
          const { data } = await providerApi.addProviderModel(workspaceId, provider.id, { model })
          if (!active.current) return
          if (!data.data?.id) throw new Error('未收到模型 ID，请刷新后核对')
          // 中途失败后重试时使用已成功写入的模型 ID，避免再次创建。
          setRows((current) => current.map((item) => item === row ? { ...data.data, ...model } : item))
          if (!!data.data.supports_vision !== model.supports_vision ||
            model.dimension !== undefined && modelDimension(data.data) !== model.dimension)
            throw new Error('模型已创建，请刷新后核对配置')
        }
        if (!active.current) return
        changed = true
      }
      showToast('保存成功', 'success')
      if (changed) onSuccess?.()
      onClose()
    } catch (err) {
      if (active.current) {
        if (changed) onSuccess?.()
        setError(`${changed ? '前面的更改已保存。' : ''}模型 ${index} 保存失败，${getApiErrorMessage(err)}`)
      }
    } finally {
      if (active.current) setSaving(false)
    }
  }

  return (
    <ProviderDialog
      title="管理模型"
      submitLabel="保存"
      busy={saving || deleting}
      ready={!!protocol && !removeTarget && test?.state !== 'testing'}
      error={setupError || error}
      onClose={removeTarget ? () => setRemoveTarget(null) : onClose}
      onSave={() => void save()}
      confirmation={
        <ConfirmDialog
          open={!!removeTarget}
          title="删除模型"
          description={`确定删除「${removeTarget?.name || '该模型'}」吗？引用该模型的配置可能失效。`}
          variant="danger"
          loading={deleting}
          confirmText="删除"
          cancelText="取消"
          onConfirm={() => void confirmRemove()}
          onCancel={() => !deleting && setRemoveTarget(null)}
        />
      }
    >
      {!protocols && !loadError && <p role="status">正在加载协议规范…</p>}
      {protocol && (
        <>
          <p className="modal-subtitle text-muted">{protocol.label} · {provider.remark}</p>
          <ModelEditor
            protocol={protocol}
            rows={rows}
            onChange={(next) => {
              setError('')
              setTest(null)
              setRows(next)
            }}
            renderFooter={renderTest}
            onRemove={(id, name) => setRemoveTarget({ id, name })}
          />
        </>
      )}
    </ProviderDialog>
  )
}
