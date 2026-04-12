export const MODEL_TYPE_LABELS: Record<string, string> = {
  llm: '对话',
  'text-embedding': '嵌入',
  reranker: '重排序',
}

export function getModelTypeLabel(type: string): string {
  const t = type.trim()
  if (!t) return ''
  return MODEL_TYPE_LABELS[t] ?? t
}
