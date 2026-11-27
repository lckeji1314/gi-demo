import { onUnmounted, ref } from 'vue'

export interface PollOptions {
  intervalMs?: number
  maxAttempts?: number
}

// 轮询任务状态;status==completed/failed 时停止。fetcher 返回 { status }。
export function usePollTask(
  fetcher: (taskId: string) => Promise<{ status: string, [k: string]: any }>,
  opts: PollOptions = {}
) {
  const interval = opts.intervalMs ?? 3000
  const maxAttempts = opts.maxAttempts ?? 200
  const polling = ref(false)
  const lastData = ref<any>(null)
  let timer: ReturnType<typeof setTimeout> | null = null
  let attempts = 0

  const stop = () => {
    polling.value = false
    if (timer) {
      clearTimeout(timer)
      timer = null
    }
  }

  const start = (
    taskId: string,
    onDone: (data: any) => void,
    onFail: (data: any) => void,
    onProgress?: (data: any) => void
  ) => {
    stop()
    polling.value = true
    attempts = 0
    const tick = async () => {
      if (!polling.value) return
      attempts++
      try {
        const data = await fetcher(taskId)
        lastData.value = data
        if (data.status === 'completed') {
          stop()
          onDone(data)
          return
        }
        if (data.status === 'failed') {
          stop()
          onFail(data)
          return
        }
        // 非终态：把上游本拍的进度/消息回调给调用方（用于进度条平滑递增）。
        onProgress?.(data)
      } catch {
        /* 网络抖动忽略,继续轮询 */
      }
      if (attempts >= maxAttempts) {
        stop()
        onFail({ status: 'failed', message: '轮询超时' })
        return
      }
      timer = setTimeout(tick, interval)
    }
    tick()
  }

  onUnmounted(stop)
  return { polling, lastData, start, stop }
}
