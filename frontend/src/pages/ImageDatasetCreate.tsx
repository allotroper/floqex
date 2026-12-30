import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate, type To } from 'react-router-dom'
import { Database, Images, Plus } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { datasetImages } from '@/api/datasetImages'
import { providerLabel } from '@/api/provider'
import { workspaceApi } from '@/api/workspace'
import GroupedSelect, { type GroupedSelectGroup } from '@/components/GroupedSelect'
import { ProviderUpsertModal } from '@/plugins/provider-form'
import './image-dataset-create.css'

export default function ImageDatasetCreate({ workspaceId, returnTo }: { workspaceId: string; returnTo: To }) {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [model, setModel] = useState('')
  const [groups, setGroups] = useState<GroupedSelectGroup[]>([])
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [providersVersion, setProvidersVersion] = useState(0)
  const [providerOpen, setProviderOpen] = useState(false)
  const pendingModel = useRef('')
  const request = useRef<AbortController | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setLoadError('')
    void workspaceApi.getProviders(workspaceId, { model_type: 'multimodal-embedding', signal: controller.signal })
      .then(({ data }) => {
        if (controller.signal.aborted) return
        const next = (data.data ?? []).flatMap(provider => {
          const options = provider.is_available ? (provider.models ?? []).filter(item =>
            item.is_available && item.model_type === 'multimodal-embedding',
          ).map(item => ({ value: item.id, label: item.model_name })) : []
          return options.length ? [{ key: provider.id, title: providerLabel(provider.provider_name), subtitle: provider.remark, options }] : []
        })
        setGroups(next)
        const options = next.flatMap(group => group.options)
        const created = pendingModel.current
        pendingModel.current = ''
        setModel(current => options.some(option => option.value === created) ? created
          : options.some(option => option.value === current) ? current : options[0]?.value ?? '')
      })
      .catch(err => {
        if (!controller.signal.aborted) setLoadError(getApiErrorMessage(err, '无法加载多模态嵌入模型'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [workspaceId, providersVersion])
  useEffect(() => () => request.current?.abort(), [])

  async function create(event: FormEvent) {
    event.preventDefault()
    const provider = groups.find(group => group.options.some(option => option.value === model))?.key
    if (!name.trim() || !provider || request.current || loading) return
    const controller = new AbortController()
    request.current = controller
    setSaving(true)
    setError('')
    try {
      const { data } = await datasetImages.create(workspaceId, {
        name: name.trim(), description: description.trim(),
        embedding_provider_id: provider, embedding_provider_model_id: model,
      }, controller.signal)
      if (controller.signal.aborted) return
      if (!data.data?.dataset?.id) throw new Error('未能确认知识库已经创建')
      navigate(`/workspaces/${workspaceId}/datasets/${data.data.dataset.id}`, { replace: true })
    } catch (err) {
      if (!controller.signal.aborted) setError(getApiErrorMessage(err, '创建图片知识库失败'))
    } finally {
      request.current = null
      if (!controller.signal.aborted) {
        setSaving(false)
      }
    }
  }

  return <div className="image-library-create">
    <form className="image-library-create__form" onSubmit={create}>
      <section className="image-library-create__section" aria-labelledby="image-dataset-basic">
        <h2 id="image-dataset-basic">基本信息</h2>
        <div className="image-library-create__field">
          <label htmlFor="image-dataset-name">名称</label>
          <input id="image-dataset-name" value={name} onChange={event => setName(event.target.value)}
            maxLength={120} placeholder="例如：产品实拍图" required disabled={saving} />
        </div>
        <div className="image-library-create__field">
          <label htmlFor="image-dataset-description">描述 <span>选填</span></label>
          <textarea id="image-dataset-description" value={description} onChange={event => setDescription(event.target.value)}
            maxLength={255} rows={3} placeholder="说明图片内容或用途" disabled={saving} />
        </div>
      </section>

      <section className="image-library-create__section" aria-labelledby="image-dataset-index">
        <h2 id="image-dataset-index"><Database size={17} aria-hidden />索引模型</h2>
        <p className="image-library-create__intro">同一个多模态嵌入模型会编码原图和查询。更换模型需要新建知识库并重新索引。</p>
        <div className="image-library-create__field">
          <label id="image-dataset-model-label">多模态嵌入模型</label>
          <GroupedSelect value={model} onChange={setModel} groups={groups} disabled={loading || saving || !!loadError || !groups.length}
            aria-labelledby="image-dataset-model-label" placeholder={loading ? '正在加载模型…' : groups.length ? '请选择模型' : '暂无可用模型'}
            footerAction={{ label: '创建模型供应', onClick: () => setProviderOpen(true) }} />
          {!loading && !loadError && !groups.length && (
            <div className="image-library-create__notice">
              <button type="button" className="btn btn-secondary" onClick={() => setProviderOpen(true)}>
                <Plus size={15} aria-hidden />创建模型供应
              </button>
            </div>
          )}
          {loadError && <div className="error-msg image-library-create__notice" role="alert">
            <span>{loadError}</span>
            <button type="button" className="btn btn-secondary" onClick={() => setProvidersVersion(value => value + 1)}>重试</button>
          </div>}
        </div>
      </section>

      <footer className="image-library-create__actions">
        {error && <p className="error-msg" role="alert">{error}</p>}
        <div className="image-library-create__action-buttons">
          {saving ? <button type="button" className="btn btn-secondary" disabled>取消</button>
            : <Link to={returnTo} replace className="btn btn-secondary">取消</Link>}
          <button type="submit" className="btn btn-primary" disabled={!name.trim() || !model || saving || loading || !!loadError}>
            {saving ? '创建中…' : '创建图片知识库'}
          </button>
        </div>
      </footer>
    </form>

    <aside className="image-library-create__guide" aria-labelledby="image-dataset-next">
      <div className="image-library-create__guide-icon"><Images size={21} aria-hidden /></div>
      <h2 id="image-dataset-next">创建后如何使用</h2>
      <ol>
        <li>上传要检索的图片。</li>
        <li>等待图片完成索引。</li>
        <li>在命中测试中输入文字或上传参考图片。</li>
      </ol>
    </aside>
    <ProviderUpsertModal open={providerOpen} workspaceId={workspaceId} mode="create"
      defaultModelTypeForNew="multimodal-embedding" onClose={() => setProviderOpen(false)}
      onSuccess={({ createdModels }) => {
        pendingModel.current = createdModels.find(item => item.model_type === 'multimodal-embedding')?.id ?? ''
        setProvidersVersion(value => value + 1)
      }} />
  </div>
}
