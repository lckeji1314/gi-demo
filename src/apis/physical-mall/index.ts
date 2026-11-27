import http from '@/utils/http'

export type PhysicalProductStatus = 0 | 1

export type PhysicalOrderStatus =
  | 'pending_pay'
  | 'pending_ship'
  | 'shipped'
  | 'completed'
  | 'rejected'
  | 'refunding'
  | 'refunded'
  | 'return_requested'
  | 'returning'
  | 'closed'

export interface PhysicalProduct {
  id: number
  name: string
  description: string
  price: string
  stock: number
  status: PhysicalProductStatus
  images: string[]
  sales: number
  created_at: string
  updated_at: string
}

export interface PhysicalOrder {
  id: number
  order_no: string
  uid: number
  product_id: number
  product_name: string
  product_image: string
  quantity: number
  unit_price: string
  original_amount: string
  pay_amount: string
  paid_amount: string
  price_edited: number
  status: PhysicalOrderStatus
  consignee: string
  address: string
  phone: string
  remark: string
  express_company: string
  tracking_no: string
  admin_remark: string
  after_sale_type: string
  after_sale_reason: string
  after_sale_status: string
  after_sale_reply: string
  refund_amount: string
  paid_at: string
  shipped_at: string
  completed_at: string
  created_at: string
  updated_at: string
}

export interface PhysicalProductPayload {
  id?: number
  name: string
  description: string
  price: string
  stock: number
  status: PhysicalProductStatus
  images: string[]
}

export interface PhysicalOrderAddressPayload {
  product_id: number
  quantity: number
  consignee: string
  address: string
  phone: string
  remark: string
}

export interface PhysicalPageParams {
  page?: number
  pageSize?: number
  keyword?: string
  status?: string | number
}

export const physicalMallStatusMap: Record<PhysicalOrderStatus, { label: string, color: string }> = {
  pending_pay: { label: '待改价/待付款', color: 'gold' },
  pending_ship: { label: '待发货', color: 'orange' },
  shipped: { label: '已发货', color: 'arcoblue' },
  completed: { label: '已完成', color: 'green' },
  rejected: { label: '已驳回', color: 'red' },
  refunding: { label: '退款审核中', color: 'purple' },
  refunded: { label: '已退款', color: 'gray' },
  return_requested: { label: '退货审核中', color: 'purple' },
  returning: { label: '退货中', color: 'cyan' },
  closed: { label: '已关闭', color: 'gray' }
}

export const adminPhysicalMallAPI = {
  getProducts(params?: PhysicalPageParams) {
    return http.get<{ records: PhysicalProduct[], total: number }>('/system/physical-mall/product/list', params)
  },
  addProduct(data: PhysicalProductPayload) {
    return http.post<{ id: number }>('/system/physical-mall/product/add', data)
  },
  updateProduct(data: PhysicalProductPayload & { id: number }) {
    return http.post('/system/physical-mall/product/update', data)
  },
  deleteProducts(ids: number[]) {
    return http.post('/system/physical-mall/product/delete', { ids })
  },
  uploadProductImages(files: File[]) {
    const formData = new FormData()
    files.forEach((file) => formData.append('files', file))
    return http.post<{ paths: string[], uploaded: number, total: number }>('/system/physical-mall/product/upload', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    })
  },
  getOrders(params?: PhysicalPageParams) {
    return http.get<{ records: PhysicalOrder[], total: number }>('/system/physical-mall/order/list', params)
  },
  adjustPrice(data: { order_no: string, pay_amount: string, admin_remark?: string }) {
    return http.post('/system/physical-mall/order/adjust-price', data)
  },
  shipOrder(data: { order_no: string, express_company?: string, tracking_no: string, admin_remark?: string }) {
    return http.post('/system/physical-mall/order/ship', data)
  },
  updateOrderStatus(data: { order_no: string, status: PhysicalOrderStatus, admin_remark?: string }) {
    return http.post('/system/physical-mall/order/update-status', data)
  },
  deleteOrder(order_no: string) {
    return http.post('/system/physical-mall/order/delete', { order_no })
  },
  auditAfterSale(data: { order_no: string, action: 'approve' | 'reject', refund_amount?: string, reply?: string }) {
    return http.post('/system/physical-mall/order/after-sale/audit', data)
  }
}

export const userPhysicalMallAPI = {
  getProducts(params?: PhysicalPageParams) {
    return http.get<{ records: PhysicalProduct[], total: number }>('/extras/physical-mall/product/list', params)
  },
  getOrders(params?: PhysicalPageParams) {
    return http.get<{ records: PhysicalOrder[], total: number }>('/extras/physical-mall/order/list', params)
  },
  createOrder(data: PhysicalOrderAddressPayload) {
    return http.post<{ order_no: string }>('/extras/physical-mall/order/create', data)
  },
  preorder(data: PhysicalOrderAddressPayload) {
    return http.post<{ order_no: string }>('/extras/physical-mall/order/preorder', data)
  },
  payOrder(order_no: string) {
    return http.post('/extras/physical-mall/order/pay', { order_no })
  },
  applyAfterSale(data: { order_no: string, type: 'refund' | 'return', reason: string }) {
    return http.post('/extras/physical-mall/order/after-sale', data)
  }
}
