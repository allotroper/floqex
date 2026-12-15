import { useNavigate } from 'react-router-dom'
import { workspaceApi } from '@/api/workspace'
import ResourceList from '@/components/ResourceList'

async function loadDatasets(workspaceId: string, page: number) {
  const { data } = await workspaceApi.getDatasets(workspaceId, page, 10)
  return {
    pager: data.data?.pager,
    items: (data.data?.datasets ?? []).map((dataset) => ({
      id: dataset.id,
      to: `/workspaces/${workspaceId}/datasets/${dataset.id}`,
      name: dataset.name || '未命名知识库',
      detail: typeof dataset.document_count === 'number' ? `${dataset.document_count} 个文档` : '知识库',
      creator: dataset.creator_name?.trim(),
      date: dataset.updated_at ?? dataset.updatedAt,
    })),
  }
}

export default function Datasets() {
  const navigate = useNavigate()
  return <ResourceList kind="datasets" loadPage={loadDatasets} onCreate={() => navigate('/datasets/new')} />
}
