import { workspaceApi } from '@/api/workspace'
import ResourceList from '@/components/ResourceList'

async function loadReleasedApps(workspaceId: string) {
  const { data } = await workspaceApi.getReleasedApps(workspaceId)
  return {
    items: (data.data?.apps ?? []).map((app) => ({
      id: app.id,
      to: `/plaza/apps/${app.app_id}/chat`,
      name: app.name || app.app_id,
      detail: app.mode === 'harness' ? 'Harness' : '工作流',
      description: app.description?.trim() || '暂无描述',
      creator: app.creator_name?.trim(),
      date: app.last_release_at,
    })),
  }
}

export default function Plaza() {
  return <ResourceList kind="plaza" loadPage={loadReleasedApps} />
}
