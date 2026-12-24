import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { providerLabel, type ProviderModelType } from '@/api/provider'
import { workspaceApi, type Provider } from '@/api/workspace'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import { ProviderUpsertModal, type CreatedProviderModelRef } from '@/plugins/provider-form'

export type ProviderModelSelection = {
  provider_id?: string
  model_id?: string
  provider_name?: string
  model_name?: string
}

export type WorkspaceModelType = ProviderModelType

function buildGroupsAndMeta(
  providers: Provider[],
  modelType: WorkspaceModelType,
): {
  groups: GroupedSelectGroup[]
  modelMeta: Record<string, { providerId: string; modelName: string; providerName: string }>
} {
  const modelMeta: Record<string, { providerId: string; modelName: string; providerName: string }> = {}
  for (const p of providers) {
    if (p?.is_available === false) continue
    for (const m of p.models ?? []) {
      if (m?.is_available === false) continue
      if (m.model_type !== modelType) continue
      modelMeta[m.id] = {
        providerId: p.id,
        modelName: m.model_name,
        providerName: p.provider_name,
      }
    }
  }

  const groups: GroupedSelectGroup[] = providers
    .filter((p) => p?.is_available !== false)
    .map((p) => {
      const opts =
        (p.models ?? [])
          .filter((m) => m?.is_available !== false && m.model_type === modelType)
          .map((m) => ({
            value: m.id,
            label: m.model_name + (m.supports_vision === true && modelType === 'llm' ? ' · 视觉' : ''),
          })) ?? []
      return {
        key: p.id,
        title: providerLabel(p.provider_name),
        subtitle: p.remark || undefined,
        options: opts,
      }
    })
    .filter((g) => g.options.length > 0)

  return { groups, modelMeta }
}

export interface WorkspaceGroupedModelSelectProps {
  workspaceId: string
  providers: Provider[]
  modelType: WorkspaceModelType
  value: ProviderModelSelection | undefined
  onChange: (next: ProviderModelSelection) => void
  onProvidersUpdated: (list: Provider[]) => void
  label?: string
  placeholder?: string
  createProviderFooterLabel?: string
  disabled?: boolean
  /** 与模型下拉同一行，置于右侧（例如参数配置按钮） */
  selectTrailing?: ReactNode
}

export default function WorkspaceGroupedModelSelect({
  workspaceId,
  providers,
  modelType,
  value,
  onChange,
  onProvidersUpdated,
  label = '模型',
  placeholder = '请选择模型',
  createProviderFooterLabel = '创建新的模型供应',
  disabled,
  selectTrailing,
}: WorkspaceGroupedModelSelectProps) {
  const { groups, modelMeta } = useMemo(
    () => buildGroupsAndMeta(providers, modelType),
    [providers, modelType],
  )

  const [providerUpsertOpen, setProviderUpsertOpen] = useState(false)
  const pendingModelIdRef = useRef<string | null>(null)
  const requestVersion = useRef(0)

  useEffect(() => {
    pendingModelIdRef.current = null
    setProviderUpsertOpen(false)
    return () => { requestVersion.current++ }
  }, [workspaceId, modelType])

  useEffect(() => {
    const id = pendingModelIdRef.current
    if (!id) return
    const meta = modelMeta[id]
    if (!meta) return
    pendingModelIdRef.current = null
    onChange({
      provider_id: meta.providerId,
      provider_name: meta.providerName,
      model_id: id,
      model_name: meta.modelName,
    })
  }, [modelMeta, onChange])

  const handleCreated = async ({ createdModels }: { createdModels: CreatedProviderModelRef[] }) => {
    const version = ++requestVersion.current
    const m = createdModels.find((x) => x.model_type === modelType)
    if (m) pendingModelIdRef.current = m.id
    try {
      const { data } = await workspaceApi.getProviders(workspaceId, { model_type: modelType })
      if (version === requestVersion.current && Array.isArray(data.data)) {
        onProvidersUpdated(data.data)
      }
    } catch {
      /* ignore */
    }
  }

  const groupedSelect = (
    <GroupedSelect
      value={value?.model_id ?? ''}
      placeholder={placeholder}
      groups={groups}
      disabled={disabled}
      onChange={(modelId) => {
        const meta = modelMeta[modelId]
        onChange({
          ...value,
          provider_id: meta?.providerId ?? '',
          provider_name: meta?.providerName ?? '',
          model_id: modelId,
          model_name: meta?.modelName ?? '',
        })
      }}
      footerAction={
        workspaceId
          ? {
              label: createProviderFooterLabel,
              onClick: () => setProviderUpsertOpen(true),
            }
          : undefined
      }
    />
  )

  return (
    <>
      <div className="form-group">
        {label ? <label>{label}</label> : null}
        {selectTrailing ? (
          <div className="wf-model-select-with-trailing">
            <div className="wf-model-select-with-trailing__select">{groupedSelect}</div>
            <div className="wf-model-select-with-trailing__trailing">{selectTrailing}</div>
          </div>
        ) : (
          groupedSelect
        )}
      </div>

      {workspaceId ? (
        <ProviderUpsertModal
          workspaceId={workspaceId}
          open={providerUpsertOpen}
          mode="create"
          defaultModelTypeForNew={modelType}
          onClose={() => setProviderUpsertOpen(false)}
          onSuccess={handleCreated}
        />
      ) : null}
    </>
  )
}
