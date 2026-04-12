import { api, type ApiResponse } from './client'

export interface AppMetaAbout {
  version: string
  github_url: string
}

export async function fetchAppMetaAbout(): Promise<AppMetaAbout> {
  const res = await api.get<ApiResponse<AppMetaAbout>>('/v1/meta/about')
  return res.data.data
}
