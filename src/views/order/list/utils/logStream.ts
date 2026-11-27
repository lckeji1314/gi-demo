export interface OrderLogEntry {
  id: string | number
  timestamp: string
  level: string
  orderId: string
  message: string
}

export interface LogStreamEvent {
  type: string
  id: string
  data: string
}

/** 将后端 ISO 时间显示为后台常用的本地日期格式，不展示 T、时区和毫秒。 */
export function formatOrderLogTimestamp(value: string): string {
  const text = String(value || '').trim()
  const matched = text.match(/^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2}:\d{2})/)
  if (matched) return `${matched[1]} ${matched[2]}`
  return text
}

// 按完整 SSE 帧分发，兼容网络分片、CRLF、多行 data 和注释心跳。
export function createLogStreamParser(onEvent: (event: LogStreamEvent) => void) {
  let buffer = ''
  let type = 'message'
  let id = ''
  let data: string[] = []
  return (chunk: string) => {
    buffer += chunk
    while (buffer.includes('\n')) {
      const end = buffer.indexOf('\n')
      const line = buffer.slice(0, end).replace(/\r$/, '')
      buffer = buffer.slice(end + 1)
      if (!line) {
        const event = { type, id, data: data.join('\n') }
        type = 'message'
        id = ''
        data = []
        if (event.data) onEvent(event)
        continue
      }
      if (line.startsWith(':')) continue
      const colon = line.indexOf(':')
      const field = colon < 0 ? line : line.slice(0, colon)
      const value = colon < 0 ? '' : line.slice(colon + 1).replace(/^ /, '')
      if (field === 'event') type = value || 'message'
      if (field === 'id') id = value
      if (field === 'data') data.push(value)
    }
  }
}

export function getOrderLogEntries(data: unknown, orderId: string): OrderLogEntry[] {
  if (!data || typeof data !== 'object') return []
  const payload = data as Record<string, unknown>
  const entries = Array.isArray(payload.entries) ? payload.entries : [payload]
  return entries.filter((entry): entry is OrderLogEntry =>
    !!entry && typeof entry === 'object'
    && String(entry.orderId) === orderId
    && (typeof entry.id === 'string' || typeof entry.id === 'number')
    && typeof entry.message === 'string'
  )
}
