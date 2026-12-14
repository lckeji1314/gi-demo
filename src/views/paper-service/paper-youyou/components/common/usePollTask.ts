import { onUnmounted, ref } from 'vue'

export interface PollOptions {
  intervalMs?: number
  /** 达到次数后降低查询频率，只有上游明确返回 failed 才判定任务失败。 */
  maxAttempts?: number
}

interface TaskStatus {
  status: string
  [key: string]: any
}

// 一个模块可以同时有多个任务。限制同时在途的请求数，等待下一轮的任务不占用名额。
export function usePollTask(fetcher: (taskId: string) => Promise<TaskStatus>, opts: PollOptions = {}) {
  const interval = opts.intervalMs ?? 3000
  const maxAttempts = opts.maxAttempts ?? 200
  const polling = ref(false)
  const lastData = ref<TaskStatus | null>(null)
  const tasks = new Map<string, { timer?: ReturnType<typeof setTimeout> }>()
  const ready = new Map<string, () => Promise<void>>()
  let inFlight = 0
  let disposed = false

  function drain() {
    while (inFlight < 4 && ready.size) {
      const [id, tick] = ready.entries().next().value!
      ready.delete(id)
      inFlight++
      void tick().finally(() => {
        inFlight--
        drain()
      })
    }
  }

  function stop(taskId?: string) {
    if (taskId === undefined) {
      for (const task of tasks.values()) clearTimeout(task.timer)
      tasks.clear()
      ready.clear()
    } else {
      clearTimeout(tasks.get(taskId)?.timer)
      tasks.delete(taskId)
      ready.delete(taskId)
    }
    polling.value = tasks.size > 0
  }

  function start(
    taskId: string,
    onDone: (data: TaskStatus) => void,
    onFail: (data: TaskStatus) => void,
    onProgress?: (data: TaskStatus) => void
  ) {
    // 提交后的回调和历史列表可能同时请求跟踪同一任务，保留最先注册的回调。
    if (disposed || !taskId || tasks.has(taskId)) return
    const task: { timer?: ReturnType<typeof setTimeout> } = {}
    tasks.set(taskId, task)
    polling.value = true
    let attempts = 0
    let errors = 0

    function enqueue() {
      if (tasks.get(taskId) !== task) return
      ready.set(taskId, tick)
      drain()
    }

    async function tick() {
      attempts++
      let data: TaskStatus | undefined
      try {
        data = await fetcher(taskId)
      } catch {
        // 网络异常只影响当前任务，稍后重试。
      }
      // 已停止、重新启动同一 ID 或组件已卸载时，丢弃迟到的响应。
      if (tasks.get(taskId) !== task) return
      if (data?.status) {
        lastData.value = data
        if (data.status === 'completed' || data.status === 'failed') {
          stop(taskId)
          if (data.status === 'completed') onDone(data)
          else onFail(data)
          return
        }
        errors = 0
        onProgress?.(data)
      } else {
        errors++
      }
      if (tasks.get(taskId) !== task) return
      const delay = attempts >= maxAttempts ? 30000 : Math.min(30000, interval * 2 ** Math.min(errors, 4))
      task.timer = setTimeout(enqueue, delay)
    }
    enqueue()
  }

  onUnmounted(() => {
    disposed = true
    stop()
  })
  return { polling, lastData, start, stop }
}
