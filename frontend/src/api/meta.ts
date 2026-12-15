import { api, type ApiResponse } from './client'

export interface Bootstrap {
  initialized: boolean
  registration_enabled: boolean
  email_verification_required: boolean
}

export async function fetchBootstrap(): Promise<Bootstrap> {
  const { data } = await api.get<ApiResponse<Bootstrap>>('/v1/meta/bootstrap', { timeout: 10000 })
  if (typeof data.data?.initialized !== 'boolean') throw new Error('无法获取系统初始化状态')
  return data.data
}

export interface AppMetaAbout {
  version: string
  github_url: string
}

export async function fetchAppMetaAbout(): Promise<AppMetaAbout> {
  const res = await api.get<ApiResponse<AppMetaAbout>>('/v1/meta/about')
  return res.data.data
}
