import { useCallback } from 'react'
import { useNavigate } from 'react-router-dom'
import { CircleCheck, CircleDashed } from 'lucide-react'
import { workspaceApi, type DatasetListOptions } from '@/api/workspace'
import ResourceList from '@/components/ResourceList'
import { useResourceFilters } from '@/components/useResourceFilters'

const filters = [
  {
    value: 'ready', label: '已就绪', Icon: CircleCheck,
    empty: '还没有已就绪的知识库',
    hint: '请检查文档和分段是否已启用，以及分段是否已完成索引。',
  },
  {
    value: 'unready', label: '未就绪', Icon: CircleDashed,
    empty: '没有未就绪的知识库',
    hint: '切换到「全部」查看所有知识库。',
  },
] as const

async function loadDatasets(workspaceId: string, page: number, options: DatasetListOptions) {
  const { data } = await workspaceApi.getDatasets(workspaceId, page, 10, options)
  const byCreation = options.sort === 'created_at'
  return {
    pager: data.data?.pager,
    items: (data.data?.datasets ?? []).map((dataset) => ({
      id: dataset.id,
      to: `/workspaces/${workspaceId}/datasets/${dataset.id}`,
      name: dataset.name || '未命名知识库',
      detail: typeof dataset.document_count === 'number' ? `${dataset.document_count} 个文档` : '知识库',
      status: typeof dataset.searchable === 'boolean' ? {
        active: dataset.searchable,
        label: dataset.searchable ? '已就绪' : '未就绪',
        title: dataset.searchable
          ? '至少有一个启用的文档包含已启用且索引完成的分段'
          : '启用的文档中暂无已启用且索引完成的分段',
      } : undefined,
      creator: dataset.creator_name?.trim(),
      date: byCreation ? dataset.created_at : dataset.updated_at ?? dataset.updatedAt,
      dateLabel: byCreation ? '创建' : '更新',
    })),
  }
}

export default function Datasets() {
  const navigate = useNavigate()
  const { value: status, sort, q, listProps } = useResourceFilters('知识库', 'status', filters)
  const loadPage = useCallback(
    (id: string, page: number, signal: AbortSignal) => loadDatasets(id, page, { status, sort, q, signal }),
    [status, sort, q],
  )
  return <ResourceList kind="datasets" loadPage={loadPage} onCreate={() => navigate('/datasets/new')} {...listProps} />
}
