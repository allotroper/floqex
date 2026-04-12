import { api, type ApiResponse } from './client'
import type { Provider, ProviderModel } from './workspace'

export type PlateBase = 'credential' | 'model'

export type PlateMap = Record<string, Record<string, string[]>>

export const providerApi = {
  getPlates: (base: PlateBase) =>
    api.get<ApiResponse<PlateMap>>(`/v1/providers/plates/${base}`),

  createProvider: (
    workspaceId: string,
    payload: { provider: string; settings: Record<string, unknown>; remark: string },
  ) =>
    api.post<ApiResponse<Provider>>(
      `/v1/workspace/${workspaceId}/providers`,
      payload,
      { skipSuccessToast: true },
    ),

  addProviderModel: (
    workspaceId: string,
    providerId: string,
    payload: { model: Record<string, unknown> },
  ) =>
    api.post<ApiResponse<ProviderModel>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models`,
      payload,
      { skipSuccessToast: true },
    ),

  updateProviderModel: (
    workspaceId: string,
    providerId: string,
    modelId: string,
    payload: { model: Record<string, unknown>; is_available?: boolean },
  ) =>
    api.put<ApiResponse<ProviderModel>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models/${modelId}`,
      payload,
      { skipSuccessToast: true },
    ),

  deleteProviderModel: (workspaceId: string, providerId: string, modelId: string) =>
    api.delete<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models/${modelId}`,
      { skipSuccessToast: true },
    ),

  updateProvider: (
    workspaceId: string,
    providerId: string,
    payload: {
      provider: string
      settings: Record<string, unknown>
      remark: string
      is_available: boolean
    },
  ) =>
    api.put<ApiResponse<Provider>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}`,
      payload,
      { skipSuccessToast: true },
    ),

  deleteProvider: (workspaceId: string, providerId: string) =>
    api.delete<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/providers/${providerId}`),
}

