import { useEffect, useState } from 'react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type Provider } from '@/api/workspace'
import { providerApi } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import ConfirmDialog from '@/components/ConfirmDialog'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { ProviderUpsertModal, ProviderModelsModal } from '@/plugins/provider-form'
import { showToast } from '@/utils/toast'

/** 与 api/app/define/define.go VisibleHidden 一致，列表侧更新供应时占位密钥需传 #HIDDEN# */
const MASKED_SECRET_PLACEHOLDER = '******************'

function credentialSettingsForUpdate(p: Provider): Record<string, unknown> {
  const raw = { ...(p.secret_config as Record<string, unknown> | undefined) }
  const sk = raw.secret_key
  if (typeof sk === 'string' && sk === MASKED_SECRET_PLACEHOLDER) {
    raw.secret_key = '#HIDDEN#'
  }
  return raw
}

function ProviderIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M4 4h16v6H4z" />
      <path d="M4 14h7v6H4z" />
      <path d="M13 14h7v6h-7z" />
    </svg>
  )
}

function EditIcon() {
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
      <path d="M12 20h9" />
      <path d="M16.5 3.5a2.121 2.121 0 0 1 3 3L7 19l-4 1 1-4Z" />
    </svg>
  )
}

function ModelsManageIcon() {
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
      <path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z" />
      <path d="M3.27 6.96 12 12.01l8.73-5.05" />
      <path d="M12 22.08V12" />
    </svg>
  )
}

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

export default function Providers() {
  const { currentId } = useWorkspace()
  const [providers, setProviders] = useState<Provider[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [showUpsertModal, setShowUpsertModal] = useState(false)
  const [editingProvider, setEditingProvider] = useState<Provider | null>(null)
  const [modelsModalProviderId, setModelsModalProviderId] = useState<string | null>(null)
  const [showDeleteId, setShowDeleteId] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [togglingProviderId, setTogglingProviderId] = useState<string | null>(null)

  const modelsModalProvider =
    modelsModalProviderId != null
      ? (providers.find((p) => p.id === modelsModalProviderId) ?? null)
      : null

  useEffect(() => {
    if (modelsModalProviderId != null && !modelsModalProvider) {
      setModelsModalProviderId(null)
    }
  }, [modelsModalProviderId, modelsModalProvider])

  useEffect(() => {
    if (!currentId) {
      setLoading(false)
      return
    }
    const load = async () => {
      setLoading(true)
      setError('')
      try {
        const { data } = await workspaceApi.getProviders(currentId)
        if (data.status === 0 && data.data) {
          setProviders(data.data ?? [])
        }
      } catch {
        setError('加载失败')
      } finally {
        setLoading(false)
      }
    }
    load()
  }, [currentId])

  const refreshProviders = async () => {
    if (!currentId) return
    try {
      const { data } = await workspaceApi.getProviders(currentId)
      if (data.status === 0 && data.data) {
        setProviders(data.data ?? [])
      }
    } catch {
      setError('加载失败')
    }
  }

  const openCreateModal = () => {
    if (!currentId) return
    setEditingProvider(null)
    setShowUpsertModal(true)
  }

  const openEditModal = (p: Provider) => {
    if (!currentId) return
    setEditingProvider(p)
    setShowUpsertModal(true)
  }

  const closeUpsertModal = () => {
    setShowUpsertModal(false)
    setEditingProvider(null)
  }

  const handleToggleProvider = async (p: Provider) => {
    if (!currentId || togglingProviderId === p.id) return
    const next = !p.is_available
    setTogglingProviderId(p.id)
    setProviders((prev) => prev.map((x) => (x.id === p.id ? { ...x, is_available: next } : x)))
    try {
      await providerApi.updateProvider(currentId, p.id, {
        provider: p.provider_name,
        settings: credentialSettingsForUpdate(p),
        remark: p.remark,
        is_available: next,
      })
    } catch (err) {
      setProviders((prev) =>
        prev.map((x) => (x.id === p.id ? { ...x, is_available: p.is_available } : x)),
      )
      const msg = getApiErrorMessage(err, '更新失败')
      setError(msg)
      showToast(msg, 'error')
    } finally {
      setTogglingProviderId(null)
    }
  }

  const handleDelete = async () => {
    if (!currentId || !showDeleteId) return
    setDeleting(true)
    try {
      await providerApi.deleteProvider(currentId, showDeleteId)
      setProviders((prev) => prev.filter((p) => p.id !== showDeleteId))
      setShowDeleteId(null)
    } catch (err) {
      setError(getApiErrorMessage(err, '删除失败'))
    } finally {
      setDeleting(false)
    }
  }

  if (!currentId) {
    return (
      <div className="page">
        <h1>模型供应</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  return (
    <div className="page">
      {loading || error || providers.length === 0 ? (
        <h1>模型供应</h1>
      ) : (
        <div className="page-header-row providers-page-toolbar">
          <h1>模型供应</h1>
          <button type="button" className="btn btn-primary" onClick={openCreateModal}>
            创建模型供应
          </button>
        </div>
      )}
      {loading ? (
        <p>加载中...</p>
      ) : error ? (
        <div className="error-msg">{error}</div>
      ) : providers.length === 0 ? (
        <div className="empty-state">
          <div className="empty-state-icon">
            <ProviderIcon />
          </div>
          <p className="text-muted">暂无模型供应</p>
          <button type="button" className="btn btn-primary" onClick={openCreateModal}>
            创建模型供应
          </button>
        </div>
      ) : (
        <div className="providers-table-wrap">
            <table className="providers-table">
              <thead>
                <tr>
                  <th scope="col">协议规范</th>
                  <th scope="col">备注</th>
                  <th scope="col" className="providers-table__col-num">
                    可用 / 已配置
                  </th>
                  <th scope="col" className="providers-table__col-models">
                    模型
                  </th>
                  <th scope="col" className="providers-table__col-status">
                    状态
                  </th>
                  <th scope="col" className="providers-table__col-actions">
                    操作
                  </th>
                </tr>
              </thead>
              <tbody>
                {providers.map((p) => {
                  const models = p.models ?? []
                  const availableModels = models.filter((m) => m.is_available)
                  return (
                    <tr key={p.id}>
                      <td>
                        <span className="providers-table__name" title={p.provider_name}>
                          {p.provider_name}
                        </span>
                      </td>
                      <td>
                        <span className="providers-table__remark" title={p.remark || undefined}>
                          {p.remark?.trim() ? p.remark : '—'}
                        </span>
                      </td>
                      <td className="providers-table__col-num">
                        {availableModels.length} / {models.length}
                      </td>
                      <td className="providers-table__cell-models">
                        {models.length === 0 ? (
                          <span className="providers-table__models-empty">—</span>
                        ) : (
                          <div className="providers-table__model-cards" role="list">
                            {models.map((m) => (
                              <div
                                key={m.id}
                                className={
                                  'providers-table__model-card' +
                                  (m.is_available ? '' : ' providers-table__model-card--off')
                                }
                                role="listitem"
                                title={
                                  m.is_available
                                    ? `${m.model_name} · ${getModelTypeLabel(m.model_type)}`
                                    : `${m.model_name}（未启用）`
                                }
                              >
                                <div className="providers-table__model-card-title-row">
                                  <span
                                    className={
                                      'providers-table__model-card-dot' +
                                      (m.is_available
                                        ? ' providers-table__model-card-dot--on'
                                        : ' providers-table__model-card-dot--off')
                                    }
                                    aria-hidden="true"
                                    title={m.is_available ? '已启用' : '未启用'}
                                  />
                                  <span className="providers-table__model-card-name">{m.model_name}</span>
                                </div>
                                <span className="providers-table__model-card-meta">
                                  <span className="providers-table__model-card-type">
                                    {getModelTypeLabel(m.model_type)}
                                  </span>
                                  {!m.is_available ? (
                                    <span className="providers-table__model-card-badge">未启用</span>
                                  ) : null}
                                </span>
                              </div>
                            ))}
                          </div>
                        )}
                      </td>
                      <td className="providers-table__col-status">
                        <div className="provider-model-enable-switch providers-table__provider-enable">
                          <span className="provider-model-enable-switch__label">
                            {p.is_available ? '启用' : '关闭'}
                          </span>
                          <button
                            type="button"
                            role="switch"
                            aria-checked={p.is_available}
                            aria-label={p.is_available ? '启用供应' : '关闭供应'}
                            disabled={togglingProviderId === p.id}
                            className={`kb-step2-switch kb-step2-switch--sm ${p.is_available ? 'kb-step2-switch--on' : ''}`}
                            onClick={() => void handleToggleProvider(p)}
                          >
                            <span className="kb-step2-switch-thumb" />
                          </button>
                        </div>
                      </td>
                      <td className="providers-table__col-actions">
                        <div className="providers-table__actions">
                          <button
                            type="button"
                            className="icon-btn"
                            onClick={() => openEditModal(p)}
                            aria-label="编辑"
                            title="编辑"
                          >
                            <EditIcon />
                          </button>
                          <button
                            type="button"
                            className="icon-btn"
                            onClick={() => setModelsModalProviderId(p.id)}
                            aria-label="管理模型"
                            title="管理模型"
                          >
                            <ModelsManageIcon />
                          </button>
                          <button
                            type="button"
                            className="icon-btn icon-btn--danger"
                            onClick={() => setShowDeleteId(p.id)}
                            aria-label="删除"
                            title="删除"
                          >
                            <TrashIcon />
                          </button>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
      )}

      {showUpsertModal && currentId && (
        <ProviderUpsertModal
          workspaceId={currentId}
          open={showUpsertModal}
          mode={editingProvider ? 'edit' : 'create'}
          editingProvider={editingProvider}
          omitModelSection
          onClose={closeUpsertModal}
          onSuccess={() => void refreshProviders()}
        />
      )}

      {modelsModalProviderId != null && currentId && (
        <ProviderModelsModal
          workspaceId={currentId}
          provider={modelsModalProvider}
          open={modelsModalProviderId != null}
          onClose={() => setModelsModalProviderId(null)}
          onSuccess={() => void refreshProviders()}
        />
      )}

      <ConfirmDialog
        open={showDeleteId != null}
        title="删除模型供应"
        description="删除后不可恢复，确认要删除该模型供应及其下的模型吗？"
        variant="danger"
        loading={deleting}
        confirmText="删除"
        cancelText="取消"
        onConfirm={handleDelete}
        onCancel={() => !deleting && setShowDeleteId(null)}
      />
    </div>
  )
}
