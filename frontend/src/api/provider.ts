import { api, type ApiResponse } from './client'
import type { Provider, ProviderModel } from './workspace'

export type ProviderModelType = 'llm' | 'text-embedding' | 'reranker' | 'multimodal-embedding' | 'multimodal-reranker'
export interface ProviderModelInput {
  model_name: string
  model_type: string
  supports_vision?: boolean
  dimension?: number
}

export interface ProviderProtocol {
  value: string
  label: string
  baseUrl: string
  endpoint?: string
  modelTypes: ProviderModelType[]
}

// 顺序与展示名独立于服务端 JSON 键的排列。旧 openai 记录始终使用 Chat Completions。
export const PROVIDER_PROTOCOLS: ProviderProtocol[] = [
  {
    value: 'openai',
    label: 'OpenAI Chat Completions',
    baseUrl: 'https://api.openai.com/v1',
    endpoint: '/chat/completions',
    modelTypes: ['llm', 'text-embedding', 'reranker'],
  },
  {
    value: 'openai-responses',
    label: 'OpenAI Responses',
    baseUrl: 'https://api.openai.com/v1',
    endpoint: '/responses',
    modelTypes: ['llm'],
  },
  {
    value: 'anthropic',
    label: 'Anthropic Messages',
    baseUrl: 'https://api.anthropic.com/v1',
    endpoint: '/messages',
    modelTypes: ['llm'],
  },
  {
    value: 'gemini',
    label: 'Gemini API',
    baseUrl: 'https://generativelanguage.googleapis.com/v1beta',
    endpoint: '/models/{模型名称}:generateContent',
    modelTypes: ['llm'],
  },
  {
    value: 'dashscope',
    label: 'DashScope',
    baseUrl: 'https://dashscope.aliyuncs.com',
    modelTypes: ['llm', 'text-embedding', 'reranker', 'multimodal-embedding', 'multimodal-reranker'],
  },
]

export function canTestProviderModel(provider: string, type: string) {
  return type === 'llm' || provider === 'dashscope' &&
    PROVIDER_PROTOCOLS.find(protocol => protocol.value === provider)?.modelTypes.some(modelType => modelType === type) === true
}

export function providerLabel(name: string) {
  return PROVIDER_PROTOCOLS.find((protocol) => protocol.value === name)?.label ?? name
}

export const KEEP_PROVIDER_KEY = '#HIDDEN#'

type ProviderInput = {
  provider: string
  settings: { host: string; secret_key: string }
  remark: string
}

type PlateMap = Record<string, Record<string, string[]>>
const modalRequest = { skipSuccessToast: true, skipErrorToast: true }

export const providerApi = {
  async getProtocols() {
    const [credentials, models] = await Promise.all(
      ['credential', 'model'].map((base) =>
        api.get<ApiResponse<PlateMap>>(`/v1/providers/plates/${base}`, modalRequest),
      ),
    )
    return PROVIDER_PROTOCOLS.filter(({ value }) => {
      const credential = credentials.data.data?.[value]
      const model = models.data.data?.[value]
      return credential?.host && credential.secret_key && model?.model_name && model.model_type
    })
  },

  createProvider: (workspaceId: string, payload: ProviderInput & { models?: ProviderModelInput[] }) =>
    api.post<ApiResponse<Provider>>(`/v1/workspace/${workspaceId}/providers`, payload, modalRequest),

  addProviderModel: (workspaceId: string, providerId: string, payload: { model: ProviderModelInput }) =>
    api.post<ApiResponse<ProviderModel>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models`,
      payload,
      modalRequest,
    ),

  updateProviderModel: (
    workspaceId: string,
    providerId: string,
    modelId: string,
    payload: { model: ProviderModelInput; is_available?: boolean },
  ) =>
    api.put<ApiResponse<ProviderModel>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models/${modelId}`,
      payload,
      modalRequest,
    ),

  testProviderModel: (workspaceId: string, providerId: string, modelId: string, signal: AbortSignal) =>
    api.post<ApiResponse<{ latency_ms: number }>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models/${modelId}/test`,
      undefined,
      { ...modalRequest, signal, timeout: 35000 },
    ),

  deleteProviderModel: (workspaceId: string, providerId: string, modelId: string) =>
    api.delete<ApiResponse<unknown>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}/models/${modelId}`,
      modalRequest,
    ),

  updateProvider: (workspaceId: string, providerId: string, payload: ProviderInput & { is_available: boolean }) =>
    api.put<ApiResponse<Provider>>(
      `/v1/workspace/${workspaceId}/providers/${providerId}`,
      payload,
      modalRequest,
    ),

  deleteProvider: (workspaceId: string, providerId: string) =>
    api.delete<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/providers/${providerId}`),
}
