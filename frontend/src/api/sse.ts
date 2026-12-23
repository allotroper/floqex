// 服务端按 SSE 事件写入。网络分块可能切开 UTF-8 字符、换行或同一事件的多条 data 行。
export async function* streamEvents<T>(body: ReadableStream<Uint8Array>, onChunk?: () => void) {
  const reader = body.getReader()
  const decoder = new TextDecoder('utf-8', { fatal: true })
  let buffer = ''
  let lines: string[] = []
  let name = ''
  try {
    while (true) {
      const { done, value } = await reader.read()
      onChunk?.()
      buffer += decoder.decode(value, { stream: !done })
      const parts = buffer.split('\n')
      buffer = done ? '' : parts.pop() ?? ''
      for (const line of parts) {
        if (line.startsWith('data:')) lines.push(line.slice(5).trimStart())
        if (line.startsWith('event:')) name = line.slice(6).trim()
        if (!line.trim()) {
          if (lines.length) {
            yield { name, event: JSON.parse(lines.join('\n')) as T }
            lines = []
          }
          name = ''
        }
      }
      if (done) return
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
