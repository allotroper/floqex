import { KEEP_PROVIDER_KEY, type ProviderModelInput, type ProviderProtocol } from '@/api/provider'

export function normalizeHost(raw: string) {
  return raw.trim().replace(/\/+$/, '')
}

export function validateHost(raw: string): string | null {
  const host = raw.trim()
  if (!host) return '请填写 API 地址'
  try {
    const url = new URL(host)
    const authority = /^https?:\/\/([^/]+)/i.exec(host)?.[1]
    if (
      authority && !authority.includes('@') && !authority.endsWith(':') &&
      !/[\s\\?#\p{Cc}]/u.test(host) &&
      url.port !== '0' &&
      url.hostname
    ) return null
  } catch {
    // 与服务端一致，要求提供带协议的完整地址。
  }
  return '请填写以 http:// 或 https:// 开头的地址，去掉账号、密码、查询参数和片段'
}

export function validateKey(raw: string, canReuse: boolean): string | null {
  const key = raw.trim()
  if (!key) return canReuse ? null : '请填写 API 密钥'
  if (key === KEEP_PROVIDER_KEY || key === '******************' || /\p{Cc}/u.test(key)) {
    return '请填写有效的 API 密钥'
  }
  return null
}

export function validateModels(models: ProviderModelInput[], protocol: ProviderProtocol) {
  const seen = new Set<string>()
  for (const [index, model] of models.entries()) {
    const name = model.model_name.trim()
    const type = model.model_type
    if (!name || [...name].length > 255) return `请为模型 ${index + 1} 填写 1 至 255 个字符的名称`
    if (protocol.value === 'gemini') {
      const id = name.replace(/^models\//, '')
      if (!id || id === '.' || id === '..' || /[\s\\/?#%]/.test(id)) {
        return `模型 ${index + 1} 请填写 Gemini 模型 ID，可带 models/ 前缀`
      }
    }
    if (!protocol.modelTypes.some((t) => t === type)) return `模型 ${index + 1} 的类型与协议不匹配`
    const id = `${type}:${name}`
    if (seen.has(id)) return `模型 ${index + 1} 与已有配置重复，请修改名称或类型`
    seen.add(id)
  }
  return null
}
