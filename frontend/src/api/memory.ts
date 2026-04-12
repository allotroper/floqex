import type { AxiosRequestConfig } from 'axios'
import { api, type ApiResponse } from '@/api/client'

type SilentRequest = AxiosRequestConfig & { skipSuccessToast?: boolean }

export interface MemoryLibrary {
  id?: string
  workspace_id?: string
  app_id?: string
  scope?: string
  source_type?: string
  source_id?: string
  collection_name?: string
  enable?: boolean
  created_at?: string
  updated_at?: string
}

export interface MemoryLibrariesPager {
  CurrentPage: number
  PerPage: number
  TotalPage: number
  TotalCount: number
}

export interface MemoryLibrariesListData {
  libraries: MemoryLibrary[]
  pager: MemoryLibrariesPager
}

export interface MemorySegment {
  id?: string
  workspace_id?: string
  app_id?: string
  library_id?: string
  position?: number
  content?: string
  segment_type?: string
  memory_type?: string
  is_summary?: boolean
  memory_date?: string
  importance?: number
  word_count?: number
  tokens?: number
  keywords?: unknown
  index_node_id?: string | null
  enable?: boolean
  created_at?: string
  updated_at?: string
}

export interface MemorySegmentsListData {
  segments: MemorySegment[]
  pager: MemoryLibrariesPager
}

export interface AppMemoryConfig {
  id?: string
  workspace_id?: string
  app_id?: string
  embedding_provider_id?: string
  embedding_provider_model_id?: string
  embedding_model_name?: string
  created_at?: string
  updated_at?: string
}

export async function getMemoryConfig(workspaceId: string, appId: string) {
  return api.get<ApiResponse<AppMemoryConfig>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/config`,
  )
}

export async function updateMemoryEmbeddingModel(
  workspaceId: string,
  appId: string,
  body: { embedding_provider_id: string; embedding_provider_model_id: string },
) {
  return api.put<ApiResponse<AppMemoryConfig>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/embedding-model`,
    body,
  )
}

const LIBRARIES_DEFAULT_PER_PAGE = 15

export async function listMemoryLibraries(
  workspaceId: string,
  appId: string,
  params?: { page?: number; per_page?: number; source_id?: string },
) {
  const cfg: SilentRequest = {
    params: {
      page: params?.page ?? 1,
      per_page: params?.per_page ?? LIBRARIES_DEFAULT_PER_PAGE,
      ...(params?.source_id?.trim() ? { source_id: params.source_id.trim() } : {}),
    },
    skipSuccessToast: true,
  }
  return api.get<ApiResponse<MemoryLibrariesListData>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries`,
    cfg,
  )
}

export async function getMemoryLibrary(workspaceId: string, appId: string, libraryId: string) {
  const cfg: SilentRequest = { skipSuccessToast: true }
  return api.get<ApiResponse<MemoryLibrary>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries/${libraryId}`,
    cfg,
  )
}

const SEGMENTS_DEFAULT_PER_PAGE = 15

export async function listMemoryLibrarySegments(
  workspaceId: string,
  appId: string,
  libraryId: string,
  params?: { page?: number; per_page?: number },
) {
  const cfg: SilentRequest = {
    params: {
      page: params?.page ?? 1,
      per_page: params?.per_page ?? SEGMENTS_DEFAULT_PER_PAGE,
    },
    skipSuccessToast: true,
  }
  return api.get<ApiResponse<MemorySegmentsListData>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries/${libraryId}/segments`,
    cfg,
  )
}

export async function createMemoryLibrarySegment(
  workspaceId: string,
  appId: string,
  libraryId: string,
  body: {
    content: string
    keywords?: string[]
    segment_type?: string
    memory_type?: string
  },
) {
  return api.post<ApiResponse<MemorySegment>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries/${libraryId}/segments`,
    body,
  )
}

export async function updateMemoryLibrarySegment(
  workspaceId: string,
  appId: string,
  libraryId: string,
  segmentId: string,
  body: { content?: string; keywords?: string[] },
) {
  return api.put<ApiResponse<unknown>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries/${libraryId}/segments/${segmentId}`,
    body,
  )
}

export async function deleteMemoryLibrarySegment(
  workspaceId: string,
  appId: string,
  libraryId: string,
  segmentId: string,
) {
  return api.delete<ApiResponse<unknown>>(
    `/v1/workspace/${workspaceId}/apps/${appId}/memories/libraries/${libraryId}/segments/${segmentId}`,
  )
}
