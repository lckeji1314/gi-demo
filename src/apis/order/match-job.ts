import http from '@/utils/http'

export interface MatchJobInput {
  school: string
  account: string
  password: string
  course: string
}

export type MatchJobStatus = 'queued' | 'running' | 'completed' | 'paused' | 'failed'
export type MatchJobItemFilter = '' | 'failed'

export interface MatchJob {
  jobId: string
  cid: number
  status: MatchJobStatus
  total: number
  processed: number
  successCnt: number
  failedCnt: number
  totalCost: string
  message: string
  createdAt: string
  updatedAt: string
}

export interface MatchJobItem {
  index: number
  school: string
  account: string
  inputCourse: string
  status: 'pending' | 'success' | 'failed'
  matchedCourse: string
  matchedKcid: string
  similarity: number
  msg: string
  oid: string
}

export interface MatchJobDetail {
  job: MatchJob
  results: MatchJobItem[]
  total: number
  page: number
  pageSize: number
}

export interface MatchJobSubmission {
  cid: number
  requestId: string
  inputs: MatchJobInput[]
}

export const createMatchJob = (payload: MatchJobSubmission) =>
  http.post<MatchJob>('/order/match_create', payload, { silent: true })

export const listMatchJobs = (signal?: AbortSignal) =>
  http.get<MatchJob[]>('/order/match_jobs', undefined, { silent: true, signal })

export const getMatchJob = (jobId: string, page: number, pageSize: number, status: MatchJobItemFilter = '', signal?: AbortSignal) =>
  http.get<MatchJobDetail>(`/order/match_jobs/${encodeURIComponent(jobId)}`, { page, pageSize, status: status || undefined }, { silent: true, signal })

export const retryMatchJob = (jobId: string) =>
  http.post<MatchJob>(`/order/match_jobs/${encodeURIComponent(jobId)}/retry`, {}, { silent: true })
