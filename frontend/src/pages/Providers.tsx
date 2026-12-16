import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, Box, Cpu, Pencil, Plus, Trash2 } from 'lucide-react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type Provider } from '@/api/workspace'
import { KEEP_PROVIDER_KEY, providerApi, providerLabel } from '@/api/provider'
import { getApiErrorMessage } from '@/api/client'
import ConfirmDialog from '@/components/ConfirmDialog'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'
import { ProviderUpsertModal, ProviderModelsModal } from '@/plugins/provider-form'
import { showToast } from '@/utils/toast'
import './resources.css'
import './management.css'

export default function Providers() {
  const { currentId } = useWorkspace()
  return <ProviderList key={currentId} />
}

function ProviderList() {
  const { currentId, workspaces } = useWorkspace()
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

  const requestVersion = useRef(0)
  const refreshProviders = useCallback(async () => {
    if (!currentId) return
    const version = ++requestVersion.current
    try {
      const { data } = await workspaceApi.getProviders(currentId)
      if (version !== requestVersion.current) return
      setError('')
      if (data.status !== 0 || (data.data != null && !Array.isArray(data.data))) throw new Error('供应列表无效')
      setProviders(data.data ?? [])
    } catch {
      if (version === requestVersion.current) setError('加载失败')
    } finally {
      if (version === requestVersion.current) setLoading(false)
    }
  }, [currentId])

  useEffect(() => {
    void refreshProviders()
    return () => { requestVersion.current++ }
  }, [refreshProviders])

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
    if (!currentId || togglingProviderId) return
    const next = !p.is_available
    setTogglingProviderId(p.id)
    setProviders((prev) => prev.map((x) => (x.id === p.id ? { ...x, is_available: next } : x)))
    try {
      await providerApi.updateProvider(currentId, p.id, {
        provider: p.provider_name,
        settings: {
          host: typeof p.secret_config?.host === 'string' ? p.secret_config.host : '',
          secret_key: KEEP_PROVIDER_KEY,
        },
        remark: p.remark,
        is_available: next,
      })
    } catch (err) {
      setProviders((prev) =>
        prev.map((x) => (x.id === p.id ? { ...x, is_available: p.is_available } : x)),
      )
      showToast(getApiErrorMessage(err, '更新失败'), 'error')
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

  return (
    <div className="page resource-list management-page providers-page">
      <header className="resource-header">
        <h1>模型供应</h1>
        {currentId && (
          <button type="button" className="btn btn-primary" onClick={openCreateModal}>
            <Plus size={17} aria-hidden />创建模型供应
          </button>
        )}
        <p>配置供应商凭证，管理智能体和知识库可用的模型。</p>
      </header>
      {!currentId ? (
        <div className="resource-empty">
          <span className="resource-icon"><Cpu size={30} strokeWidth={1.7} aria-hidden /></span>
          <h2>请先选择工作空间</h2>
          {workspaces.length ? (
            <Link to="/dashboard">选择工作空间 <ArrowRight size={15} aria-hidden /></Link>
          ) : (
            <Link to="/workspace" state={{ openJoin: true }}>通过邀请码加入 <ArrowRight size={15} aria-hidden /></Link>
          )}
        </div>
      ) : loading ? (
        <p className="text-muted" role="status">加载中…</p>
      ) : error ? (
        <div className="error-msg" role="alert">
          {error} <button type="button" className="btn-link" onClick={() => void refreshProviders()}>重试</button>
        </div>
      ) : providers.length === 0 ? (
        <div className="resource-empty">
          <span className="resource-icon"><Cpu size={30} strokeWidth={1.7} aria-hidden /></span>
          <h2>还没有模型供应</h2>
          <p>先添加供应商凭证，再为团队配置模型。</p>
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
                      <span className="providers-table__name" title={providerLabel(p.provider_name)}>
                        {providerLabel(p.provider_name)}
                      </span>
                    </td>
                    <td>
                      <span className="providers-table__remark" title={p.remark || undefined}>
                        {p.remark?.trim() ? p.remark : '—'}
                      </span>
                    </td>
                    <td className="providers-table__col-num" data-label="可用 / 已配置">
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
                          aria-label={`启用供应 ${p.remark || providerLabel(p.provider_name)}`}
                          disabled={!!togglingProviderId}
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
                          disabled={togglingProviderId === p.id}
                          onClick={() => openEditModal(p)}
                          aria-label="编辑"
                          title="编辑"
                        >
                          <Pencil size={16} aria-hidden />
                        </button>
                        <button
                          type="button"
                          className="icon-btn"
                          disabled={togglingProviderId === p.id}
                          onClick={() => setModelsModalProviderId(p.id)}
                          aria-label="管理模型"
                          title="管理模型"
                        >
                          <Box size={17} aria-hidden />
                        </button>
                        <button
                          type="button"
                          className="icon-btn icon-btn--danger"
                          disabled={togglingProviderId === p.id}
                          onClick={() => setShowDeleteId(p.id)}
                          aria-label="删除"
                          title="删除"
                        >
                          <Trash2 size={16} aria-hidden />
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
