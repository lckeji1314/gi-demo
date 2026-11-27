import http from '@/utils/http'

export type Service = 'ttts' | 'tsn' | 'tsn2' | 'yyd' | 'hqt'
export interface Project { id: Service, name: string, billing: 'times' | 'km', price: string, announcement: string, enabled: boolean }
export interface SchoolOption { name: string, distances: string[], fences: string[] }
export interface School { id: string, name: string, value: string, province?: string, city?: string, district?: string }
export interface Drill { drillKey: string, name: string, gradeOptions: string[], defaultGrade: string, enabled: boolean, freePractice: boolean | null, kindText: string }
export interface DrillPlanItem { key: string, grade: string, name?: string }
export interface ServiceInfo { service: Service, schools: string[], schoolOptions: SchoolOption[], schoolSearch: boolean, canOrder: boolean, today: string, unitPrice: string, notice: string }
export interface OrderForm {
  service: Service
  school: string
  user: string
  pass: string
  sportNum: number
  startDate: string
  workMode: 'run' | 'run_homework' | 'homework'
  drillPlan?: DrillPlanItem[]
  distance: string
  fence: string
  runWeekDay: string[]
  norunWeekDay: string[]
  runWeekTimes: number
  speedRange: [number, number]
  startTimeRange: string
}
export interface PendingOperation { kind: string, state: string, requestId: string }
export interface Order extends Omit<OrderForm, 'pass'> {
  id: number
  uid: number
  yid: number
  service_name: string
  quantity: number
  finished: number
  amount: string
  unit_price: string
  refund_amount: string
  state: 'pending' | 'confirmed' | 'rejected'
  status: string
  today_status: string
  detail: Record<string, unknown>
  created_at: string
  updated_at: string
  pending_operation: PendingOperation | null
  can_manage: boolean
  can_renew: boolean
}
export interface Quote { amount: string, unitPrice: string, quoteToken: string, backfill: boolean }
export interface Receipt { id: number, state: string, message: string }
export interface ListResult<T> { records: T[], total: number }

const prefix = '/juzi'
export const getProjects = () => http.get<Project[]>(`${prefix}/projects`)
export const getInfo = (service: Service) => http.get<ServiceInfo>(`${prefix}/info`, { service }, { timeout: 60000 })
export const getSchools = (query: string, region: string) => http.get<{ schools: School[], hasMore: boolean }>(`${prefix}/schools`, { service: 'ttts', query, region }, { timeout: 60000 })
export const getDrills = () => http.get<Drill[]>(`${prefix}/drill`, { service: 'ttts' }, { timeout: 60000 })
export const quoteOrder = (form: OrderForm) => http.post<Quote>(`${prefix}/order/quote`, form, { timeout: 60000 })
export const addOrder = (form: OrderForm & { requestId: string, quoteToken: string }) => http.post<Receipt>(`${prefix}/order/add`, form, { timeout: 150000 })
export const getOrders = (params: { page: number, pageSize: number, keyword?: string, service?: Service, status?: string, uid?: string }) => http.get<ListResult<Order>>(`${prefix}/orders`, params)
export const getOrder = (id: number) => http.get<Order>(`${prefix}/order/detail`, { id })
export const syncOrder = (id: number) => http.post<Order>(`${prefix}/order/sync`, { id }, { timeout: 60000 })
export const refundOrder = (id: number, requestId: string) => http.post<Order>(`${prefix}/order/refund`, { id, requestId }, { timeout: 150000 })
export const quoteRenewal = (id: number, addTimes: number) => http.post<Quote>(`${prefix}/order/renew/quote`, { id, addTimes }, { timeout: 60000 })
export const renewOrder = (data: { id: number, addTimes: number, requestId: string, quoteToken: string }) => http.post<Order>(`${prefix}/order/renew`, data, { timeout: 150000 })
export const updatePassword = (id: number, pass: string) => http.post<Order>(`${prefix}/order/password`, { id, pass }, { timeout: 60000 })
export const updateStatus = (id: number, status: '未登录' | '待跑步') => http.post<Order>(`${prefix}/order/status`, { id, status }, { timeout: 60000 })
export const recoverOrder = (id: number, requestId?: string) => http.post<Order>(`${prefix}/order/recover`, { id, requestId }, { timeout: 150000 })
export const getFaceRecords = (id: number) => http.get<unknown[]>(`${prefix}/order/facerecord`, { id }, { timeout: 60000 })
export const operationError = (error: unknown) => {
  const response = (error as { response?: { status?: number, data?: { data?: { operation_state?: string } } } })?.response
  const state = response?.data?.data?.operation_state
  return { state, rejected: state === 'rejected' || state === 'not_submitted' }
}
