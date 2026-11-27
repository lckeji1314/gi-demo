function messageText(value: unknown): string {
  if (typeof value === 'string') return value
  if (!value || typeof value !== 'object') return ''
  const payload = value as Record<string, unknown>
  for (const field of ['message', 'msg', 'error']) {
    const text = messageText(payload[field])
    if (text) return text
  }
  return ''
}

function resultText(value: unknown): string {
  if (typeof value === 'string') return value
  if (!value || typeof value !== 'object') return ''
  const payload = value as Record<string, unknown>
  for (const field of ['reportContent', 'content', 'text', 'data']) {
    const text = resultText(payload[field])
    if (text) return text
  }
  return ''
}

export interface ZhiwenPaperOrderReceipt {
  id: string
  mapping_pending: boolean
}

export interface ZhiwenStreamOptions {
  /** 后端在下单成功后补发的 event: paper_order 回执（本地订单号 + 是否尚未匹配到源台单号） */
  onPaperOrder?: (receipt: ZhiwenPaperOrderReceipt) => void
}

export async function readZhiwenTextStream(
  response: Response,
  onChunk: (chunk: string) => void,
  onStatus: (status: string) => void,
  options: ZhiwenStreamOptions = {}
): Promise<string> {
  if (!response.ok) {
    let message = `请求失败: ${response.status}`
    try {
      message = messageText(await response.json()) || message
    } catch {}
    throw new Error(message)
  }
  if (response.headers.get('content-type')?.includes('application/json')) {
    const payload = await response.json()
    throw new Error(messageText(payload) || '接口未返回文本处理结果，请在订单列表查看')
  }

  const reader = response.body?.getReader()
  if (!reader) throw new Error('未收到处理结果，请在订单列表查看')
  const decoder = new TextDecoder('utf-8')
  let buffer = ''
  let receivedText = false
  let completionMessage = ''

  const consumeEvent = (event: string) => {
    let eventName = 'message'
    const data: string[] = []
    for (const line of event.split(/\r?\n/)) {
      const separator = line.indexOf(':')
      if (separator < 0) continue
      const field = line.slice(0, separator)
      const value = line.slice(separator + 1).replace(/^ /, '')
      if (field === 'event') eventName = value
      else if (field === 'data') data.push(value)
    }
    if (!data.length) return
    // 后端下单成功后会补发一条 paper_order 回执（handler_zhiwen.go 的 SSE 事件），
    // 原先直接丢弃；这里透出给调用方，正文事件的处理逻辑完全不变。
    if (eventName === 'paper_order') {
      if (options.onPaperOrder) {
        let payload: unknown
        try {
          payload = JSON.parse(data.join('\n'))
        } catch {
          payload = null
        }
        const receipt = payload && typeof payload === 'object' ? payload as Record<string, unknown> : null
        const id = receipt?.id
        if (typeof id === 'string' && id) {
          options.onPaperOrder({ id, mapping_pending: receipt?.mapping_pending === true })
        }
      }
      return
    }
    const raw = data.join('\n')
    if (raw === '[DONE]') return
    let payload: unknown
    try {
      payload = JSON.parse(raw)
    } catch {
      payload = raw
    }
    const object = payload && typeof payload === 'object' ? payload as Record<string, unknown> : null
    if (eventName === 'error' || object?.success === false || object?.error
      || (object?.code !== undefined && Number(object.code) !== 200 && Number(object.code) !== 0)) {
      throw new Error(messageText(payload) || '文本处理失败，请在订单列表查看')
    }
    if (['done', 'complete', 'success'].includes(eventName)) {
      completionMessage = messageText(payload)
      // Some providers send the complete result only in the final receipt.
      if (!receivedText && object) {
        const text = resultText(object)
        if (text) {
          onChunk(text)
          receivedText = true
        }
      }
    } else if (eventName === 'chunk' || eventName === 'content' || eventName === 'message') {
      const text = resultText(payload)
      if (text) {
        onChunk(text)
        receivedText = true
      }
    } else {
      const message = messageText(payload)
      if (message) onStatus(message)
    }
  }

  try {
    while (true) {
      const { done, value } = await reader.read()
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true })
      const events = buffer.split(/\r?\n\r?\n/)
      buffer = events.pop() || ''
      for (const event of events) consumeEvent(event)
      if (done) {
        if (buffer.trim()) consumeEvent(buffer)
        break
      }
    }
    if (!receivedText) throw new Error('未收到处理结果，请在订单列表查看')
    return completionMessage
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}
