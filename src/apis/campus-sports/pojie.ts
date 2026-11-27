import http from '@/utils/http'

export interface Project { id: string, name: string, price: string, announcement: string, enabled: boolean, needs_face?: boolean }
export interface Settings { projects: Project[] }
export interface OrderForm {
  platform: string
  user: string
  pass: string
  school: string
  school_id: string
  schoolno: string
  campus_id: string
  ra_id: string
  plan_code: string
  fence: string
  fence_code: string
  origin_lat: string
  origin_lng: string
  use_face: boolean
  distance: number
  run_times: number
  start_date: string
  start_time: string
  end_time: string
  run_days: number[]
  rule: string
  pace: string
}
export interface Order extends Omit<OrderForm, 'pass' | 'distance'> {
  id: number
  uid: number
  project_name: string
  distance: string
  done_times: number
  status: string
  info: string
  amount: string
  unit_price: string
  refund_amount: string
  state: 'pending' | 'confirmed' | 'rejected'
  refund_state: string
  created_at: string
  updated_at: string
  needs_face: boolean
}
export interface Quote { amount: string, unit_price: string, quote_token: string }
export interface Receipt { id: number, state: string, message: string }
export interface ListResult<T> { records: T[], total: number }
export interface School { id: string | number, name: string }
export interface Plan { code: string, name: string, start_time: string, end_time: string }
export interface Fence { value: string, label: string, fence_code: string, lat: string, lng: string, disabled: boolean }
export interface AccountInfo {
  name?: string
  school?: string
  school_id?: string | number
  schoolno?: string | number
  campus_id?: string | number
  ra_id?: string | number
  min_distance?: string | number
  rule_time?: string
  week_num?: string | number
  week_distance?: string | number
  class_name?: string
  face_registered?: boolean | number
  faceRegistered?: boolean | number
  rule?: { target_distance_m?: number }
  plans?: unknown[]
  plan_list?: unknown[]
  fences?: unknown[]
  fence?: string
}
export interface Ticket { id: number, order_id: number, content: string, status: number | string, state: 'pending' | 'confirmed' | 'rejected', created_at: string, updated_at: string }
export interface TicketMessage { id: string | number, content: string, is_admin?: number | boolean, is_source?: number | boolean, state: 'pending' | 'confirmed' | 'rejected', created_at: string }
export interface TicketDetail { ticket: Ticket, messages: TicketMessage[], can_reply: boolean, sync_failed: boolean }

const prefix = '/campus-sports/pojie'
export const getProjects = () => http.get<Project[]>(`${prefix}/projects`)
export const getSchools = () => http.get<School[]>(`${prefix}/schools`, { platform: 'yzyun' })
export const verifyAccount = (form: OrderForm) => http.post<AccountInfo>(`${prefix}/account/verify`, form, { timeout: 60000 })
export const quoteOrder = (form: OrderForm) => http.post<Quote>(`${prefix}/order/quote`, form)
export const addOrder = (form: OrderForm & { request_id: string, quote_token: string }) => http.post<Receipt>(`${prefix}/order/add`, form, { timeout: 60000 })
export const getOrders = (params: { page: number, pageSize: number, keyword?: string, platform?: string, status?: string, uid?: string }) => http.get<ListResult<Order>>(`${prefix}/orders`, params)
export const getOrder = (id: number) => http.get<Order>(`${prefix}/order/detail`, { id })
export const syncOrder = (id: number) => http.post<Order>(`${prefix}/order/sync`, { id }, { timeout: 60000 })
export const refundOrder = (id: number) => http.post<Order>(`${prefix}/order/refund`, { id }, { timeout: 60000 })
export const getOrderLogs = (id: number) => http.get<unknown[]>(`${prefix}/order/logs`, { id })
export const getFaceLink = (id: number) => http.post<{ url: string }>(`${prefix}/order/face-link`, { id })
export const getTickets = (orderId: number) => http.get<ListResult<Ticket>>(`${prefix}/tickets`, { order_id: orderId, page: 1, pageSize: 100 })
export const getTicket = (id: number, orderId: number) => http.get<TicketDetail>(`${prefix}/ticket/detail`, { id, order_id: orderId })
export const addTicket = (form: { order_id: number, content: string, request_id: string }) => http.post<Receipt>(`${prefix}/ticket/add`, form, { timeout: 60000 })
export const replyTicket = (form: { id: number, content: string, request_id: string }) => http.post<Receipt>(`${prefix}/ticket/reply`, form, { timeout: 60000 })
