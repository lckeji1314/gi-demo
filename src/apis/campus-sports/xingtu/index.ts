import type { AccountVerification, Activation, ActivationIdentity, ListParams, ListResult, Order, OrderEditForm, OrderEditQuote, OrderForm, Project, Quote, Receipt, TicketDetail, TicketListResult, Track } from './type'
import http from '@/utils/http'

export * from './type'

const prefix = '/xingtu'
export const getProjects = () => http.get<Project[]>(`${prefix}/projects`)
export const getSourceProjects = () => http.get<Project[]>(`${prefix}/projects`, { configuration: 1 })
export const getSchools = (projectId: string) => http.get<string[]>(`${prefix}/schools`, { project_id: projectId })
export const getTracks = (params: { project_id: string, keyword: string }) => http.get<Track[]>(`${prefix}/tracks`, params)
export const verifyAccount = (form: Pick<OrderForm, 'project_id' | 'account' | 'password'>) => http.post<AccountVerification>(`${prefix}/account/verify`, form)
export const quoteOrder = (form: OrderForm) => http.post<Quote>(`${prefix}/order/quote`, form)
export const addOrder = (form: OrderForm & { request_id: string, quote_token: string }) => http.post<Receipt>(`${prefix}/order/add`, form, { timeout: 60000 })
export const getOrders = (params: ListParams) => http.get<ListResult<Order>>(`${prefix}/orders`, params)
export const syncOrder = (id: number) => http.post<Order>(`${prefix}/order/sync`, { id }, { timeout: 60000 })
export const quoteOrderEdit = (form: OrderEditForm) => http.post<OrderEditQuote>(`${prefix}/order/edit/quote`, form)
export const editOrder = (form: OrderEditForm & { request_id: string, quote_token: string }) => http.post<Receipt>(`${prefix}/order/edit`, form, { timeout: 60000 })
export const deleteOrder = (id: number) => http.post<Receipt>(`${prefix}/order/delete`, { id }, { timeout: 60000 })
export const checkActivation = (form: (ActivationIdentity | OrderForm) & { order_id?: number }) => http.post<Activation>(`${prefix}/activation/check`, form)
export const activateAccount = (form: OrderForm & { quote_token: string, order_id?: number }) => http.post<Activation>(`${prefix}/activation/confirm`, form, { timeout: 60000 })
export const getTickets = (params: ListParams & { order_id: number }) => http.get<TicketListResult>(`${prefix}/tickets`, params)
export const getTicket = (params: { id: number, order_id: number }) => http.get<TicketDetail>(`${prefix}/ticket/detail`, params)
export const addTicket = (form: { order_id: number, content: string, request_id: string }) => http.post<Receipt>(`${prefix}/ticket/add`, form, { timeout: 60000 })
export const replyTicket = (form: { id: number, content: string, request_id: string }) => http.post<Receipt>(`${prefix}/ticket/reply`, form, { timeout: 60000 })
