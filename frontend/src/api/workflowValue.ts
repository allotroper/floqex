export const fieldTypes = { string: '文本', int: '整数', float: '数值', bool: '布尔值', array: '数组', object: '对象' }

const formats = {
  string: '不含空字符的文本', int: '安全整数', float: '有限数字',
  bool: 'true 或 false', array: 'JSON 数组', object: 'JSON 对象',
}
const unsafeNumber = Symbol('unsafe JSON number')

function parseTyped(type: string, raw: string): unknown {
  if (type === 'string') return raw.includes('\0') ? undefined : raw
  if (type === 'int' && !/^-?(0|[1-9]\d*)$/.test(raw.trim())) return undefined
  try {
    const value: unknown = JSON.parse(raw.trim())
    if (type === 'int' && Number.isSafeInteger(value)) return value
    if (type === 'float' && Number.isFinite(value)) return value
    if (type === 'bool' && typeof value === 'boolean') return value
    if ((type === 'array' && Array.isArray(value)) ||
      (type === 'object' && value !== null && typeof value === 'object' && !Array.isArray(value))) {
      // Check every nested number before JSON would silently turn Infinity
      // into null. The same pass catches excessive nesting in request examples.
      let unsafe = false
      JSON.stringify({ inputs: { value } }, (_, item: unknown) => {
        if (typeof item === 'number' && (!Number.isFinite(item) || (Number.isInteger(item) && !Number.isSafeInteger(item)))) {
          unsafe = true
        }
        return item
      })
      return unsafe ? unsafeNumber : value
    }
  } catch {
    return undefined
  }
}

// Keep numeric IDs lossless and reject wrong JSON shapes instead of coercing.
export function parseValue({ name, type }: { name: string; type: string }, raw: string): unknown {
  const value = parseTyped(type, raw)
  if (value === undefined) throw new Error('参数「' + name + '」应为' + formats[type as keyof typeof formats] + '。')
  if (value === unsafeNumber) throw new Error('参数「' + name + '」中的数字超出安全范围，请将超长 ID 写成字符串。')
  return value
}

export function canonical(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(canonical)
  if (!value || typeof value !== 'object') return value
  return Object.fromEntries(Object.entries(value).sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0)
    .map(([key, v]) => [key, canonical(v)]))
}
