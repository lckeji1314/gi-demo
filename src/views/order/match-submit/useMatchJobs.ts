import type { MatchJob, MatchJobInput, MatchJobItem, MatchJobItemFilter, MatchJobStatus } from '@/apis/order/match-job'
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref, watch } from 'vue'
import { createMatchJob, getMatchJob, listMatchJobs, retryMatchJob } from '@/apis/order/match-job'

export const matchJobStatusLabels: Record<MatchJobStatus, string> = {
  queued: '排队中',
  running: '处理中',
  completed: '已完成',
  paused: '已暂停',
  failed: '处理失败'
}

export function isMatchJobActive(job: MatchJob | null) {
  return job?.status === 'queued' || job?.status === 'running'
}

function errorMessage(error: unknown, fallback: string) {
  const response = (error as { response?: { data?: { message?: string } } })?.response
  return response?.data?.message || fallback
}

function requestID() {
  if (globalThis.crypto?.randomUUID) return globalThis.crypto.randomUUID()
  if (globalThis.crypto?.getRandomValues) {
    const bytes = globalThis.crypto.getRandomValues(new Uint8Array(16))
    return Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('')
  }
  return `match-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
}

// 本地仅记录不可逆摘要和请求标识，不保存提交资料或密码。
async function payloadDigest(payload: string): Promise<string> {
  if (!globalThis.crypto?.subtle) return ''
  const digest = await globalThis.crypto.subtle.digest('SHA-256', new TextEncoder().encode(payload))
  return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, '0')).join('')
}

export function useMatchJobs(getUID: () => number) {
  const jobs = ref<MatchJob[]>([])
  const job = ref<MatchJob | null>(null)
  const selectedJobId = ref('')
  const results = ref<MatchJobItem[]>([])
  const resultTotal = ref(0)
  const resultStatus = ref<MatchJobItemFilter>('')
  const page = ref(1)
  const pageSize = ref(50)
  const loading = ref(false)
  const listLoading = ref(false)
  const submitting = ref(false)
  const retrying = ref(false)
  const queryError = ref('')
  const listError = ref('')
  const submitError = ref('')
  const retryError = ref('')
  const progress = computed(() => job.value?.total ? Math.min(1, job.value.processed / job.value.total) : 0)
  const active = computed(() => isMatchJobActive(job.value))
  const canRetry = computed(() => job.value?.status === 'paused'
    || (!!job.value && ['completed', 'failed'].includes(job.value.status) && job.value.failedCnt > 0))

  let pollingTimer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  let listController: AbortController | undefined
  let revision = 0
  let screenActive = true
  let initialized = false
  let failures = 0
  let submissionRevision = 0
  let pendingSubmission: { payload: string, id: string, uid: number } | undefined

  const storageKey = (suffix: string, uid = getUID()) => `gi_match_job_${uid}_${suffix}`
  const readStored = (suffix: string, uid = getUID()) => {
    try {
      return sessionStorage.getItem(storageKey(suffix, uid)) || ''
    } catch {
      return ''
    }
  }
  const writeStored = (suffix: string, value: string, uid = getUID()) => {
    try {
      sessionStorage.setItem(storageKey(suffix, uid), value)
    } catch { /* 隐私模式下仍可正常处理。 */ }
  }

  function rememberJob(value: MatchJob) {
    jobs.value = [value, ...jobs.value.filter((item) => item.jobId !== value.jobId)]
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
      .slice(0, 20)
  }

  function stopPolling() {
    revision++
    clearTimeout(pollingTimer)
    pollingTimer = undefined
    controller?.abort()
    controller = undefined
    loading.value = false
  }

  function schedulePoll(delay: number) {
    clearTimeout(pollingTimer)
    if (screenActive && selectedJobId.value) pollingTimer = setTimeout(() => void refresh(), delay)
  }

  async function refresh() {
    if (!screenActive || !selectedJobId.value) return
    stopPolling()
    const thisRevision = revision
    const thisJobID = selectedJobId.value
    controller = new AbortController()
    const signal = controller.signal
    loading.value = true
    let nextDelay = 0
    try {
      const { data } = await getMatchJob(thisJobID, page.value, pageSize.value, resultStatus.value, signal)
      if (signal.aborted || revision !== thisRevision || !screenActive) return
      job.value = data.job
      resultTotal.value = data.total
      rememberJob(data.job)
      queryError.value = ''
      failures = 0
      if (page.value > Math.max(1, Math.ceil(data.total / pageSize.value))) {
        page.value = 1
        results.value = []
        nextDelay = 1
        return
      }
      results.value = data.results || []
      if (isMatchJobActive(data.job)) nextDelay = 2000
    } catch (error) {
      if (signal.aborted || revision !== thisRevision || !screenActive) return
      failures++
      queryError.value = errorMessage(error, '暂时无法获取进度，后台任务会继续处理。正在自动重新连接。')
      nextDelay = Math.min(30000, 2000 * 2 ** Math.min(failures, 4))
    } finally {
      if (revision === thisRevision) {
        loading.value = false
        controller = undefined
        if (nextDelay) schedulePoll(nextDelay)
      }
    }
  }

  function selectJob(id: string) {
    stopPolling()
    selectedJobId.value = id
    job.value = jobs.value.find((item) => item.jobId === id) || null
    results.value = []
    resultTotal.value = 0
    resultStatus.value = ''
    page.value = 1
    failures = 0
    queryError.value = ''
    retryError.value = ''
    writeStored('selected', id)
    void refresh()
  }

  async function loadRecent(restore = false) {
    listController?.abort()
    listController = new AbortController()
    const signal = listController.signal
    listLoading.value = true
    try {
      const { data } = await listMatchJobs(signal)
      if (signal.aborted || !screenActive) return
      jobs.value = data || []
      listError.value = ''
      if (restore && !selectedJobId.value && jobs.value.length) {
        const remembered = readStored('selected')
        const candidate = jobs.value.find((item) => item.jobId === remembered)
          || jobs.value.find(isMatchJobActive) || jobs.value[0]
        selectJob(candidate.jobId)
      }
    } catch (error) {
      if (!signal.aborted && screenActive) listError.value = errorMessage(error, '最近任务暂时无法加载，请点击刷新。')
    } finally {
      if (!signal.aborted) listLoading.value = false
    }
  }

  async function identityFor(payload: string, uid: number) {
    if (pendingSubmission?.payload === payload && pendingSubmission.uid === uid) return pendingSubmission.id
    const digest = await payloadDigest(payload)
    let id = requestID()
    if (digest) {
      try {
        const saved = JSON.parse(readStored('request', uid) || '{}')
        if (saved.digest === digest && typeof saved.id === 'string' && saved.id.length > 0 && saved.id.length <= 96) id = saved.id
      } catch { /* 忽略过期或损坏的缓存。 */ }
      writeStored('request', JSON.stringify({ digest, id }), uid)
    }
    if (uid === getUID()) pendingSubmission = { payload, id, uid }
    return id
  }

  async function submit(cid: number, inputs: MatchJobInput[]) {
    if (submitting.value) return null
    submitting.value = true
    submitError.value = ''
    const uid = getUID()
    const thisSubmission = ++submissionRevision
    try {
      const requestId = await identityFor(JSON.stringify({ cid, inputs }), uid)
      if (uid !== getUID() || thisSubmission !== submissionRevision) return null
      const { data } = await createMatchJob({ cid, inputs, requestId })
      if (uid !== getUID() || thisSubmission !== submissionRevision) return null
      rememberJob(data)
      selectJob(data.jobId)
      return data
    } catch (error) {
      if (uid !== getUID() || thisSubmission !== submissionRevision) return null
      submitError.value = errorMessage(error, '尚未确认任务是否已接收。请先查看最近任务；也可用相同资料再次提交核对，不会重复创建任务。')
      void loadRecent(false)
      return null
    } finally {
      if (thisSubmission === submissionRevision) submitting.value = false
    }
  }

  async function retry() {
    if (!canRetry.value || retrying.value || !selectedJobId.value) return false
    retrying.value = true
    retryError.value = ''
    const id = selectedJobId.value
    const uid = getUID()
    try {
      const { data } = await retryMatchJob(id)
      if (uid !== getUID()) return false
      rememberJob(data)
      if (selectedJobId.value === id) {
        job.value = data
        page.value = 1
        results.value = []
        await refresh()
      }
      return true
    } catch (error) {
      if (uid === getUID() && selectedJobId.value === id) {
        retryError.value = errorMessage(error, '未能确认恢复结果，正在重新获取任务状态。')
        void refresh()
      }
      return false
    } finally {
      if (uid === getUID()) retrying.value = false
    }
  }

  function changePage(value: number) {
    page.value = value
    results.value = []
    void refresh()
  }

  function changePageSize(value: number) {
    pageSize.value = value
    changePage(1)
  }

  function changeResultStatus(value: unknown) {
    if (value !== '' && value !== 'failed') return
    if (resultStatus.value === value) return
    resultStatus.value = value
    resultTotal.value = 0
    changePage(1)
  }

  function deactivate() {
    screenActive = false
    stopPolling()
    listController?.abort()
    listLoading.value = false
  }

  // KeepAlive 页面可能跨登录会话保留，切换用户时立即清除旧资料和未完成响应。
  const stopUserWatch = watch(getUID, (uid) => {
    stopPolling()
    listController?.abort()
    submissionRevision++
    pendingSubmission = undefined
    jobs.value = []
    job.value = null
    selectedJobId.value = ''
    results.value = []
    resultTotal.value = 0
    resultStatus.value = ''
    page.value = 1
    failures = 0
    submitting.value = false
    retrying.value = false
    listLoading.value = false
    queryError.value = ''
    listError.value = ''
    submitError.value = ''
    retryError.value = ''
    if (uid > 0 && screenActive && initialized) void loadRecent(true)
  }, { flush: 'sync' })

  onMounted(() => {
    initialized = true
    void loadRecent(true)
  })
  onActivated(() => {
    if (screenActive || !initialized) return
    screenActive = true
    void loadRecent(true)
    void refresh()
  })
  onDeactivated(deactivate)
  onUnmounted(() => {
    deactivate()
    stopUserWatch()
  })

  return {
    jobs,
    job,
    selectedJobId,
    results,
    resultTotal,
    resultStatus,
    page,
    pageSize,
    loading,
    listLoading,
    submitting,
    retrying,
    queryError,
    listError,
    submitError,
    retryError,
    progress,
    active,
    canRetry,
    loadRecent,
    refresh,
    selectJob,
    submit,
    retry,
    changePage,
    changePageSize,
    changeResultStatus
  }
}
