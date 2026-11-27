export interface Project {
  id: string
  name: string
  price: string
  billing_method: number
  verification_method: number
  is_school: number
  is_identity: number
  is_device: number
  is_running: number
  is_activation: number
  activation_fee: string | null
  activation_fee_configured: boolean
  plan_name: number
  api_url: string
  announcement: string
}

export interface OrderForm {
  project_id: string
  account: string
  password: string
  school: string
  identity_info: string
  device_info: string
  plan_name: string
  distance: number
  count: number
  pace: number
  start_date: string
  run_days: number[]
  run_time_slot: string
  template_id: string
  template_name?: string
  calories: number
  cadence: number
  heart_rate: number
  elevation_gain: number
}

export interface Order extends Omit<OrderForm, 'distance' | 'pace' | 'calories' | 'elevation_gain'> {
  distance: string
  pace: string
  calories: string
  elevation_gain: string
  id: number
  uid: number
  project_name: string
  billing_method: number
  complete_count: number
  status: number
  state: 'pending' | 'confirmed' | 'rejected'
  amount: string
  refund_amount: string
  remarks: string
  created_at: string
  updated_at: string
  ticket_count: number
  edit_pending: boolean
}

export interface Quote {
  amount: string
  unit_price: string
  billing_method: number
  quote_token: string
}

export interface OrderEditForm {
  id: number
  count: number
  password: string
  run_days: number[]
  identity_info?: string
  device_info?: string
}

export interface OrderEditQuote { id: number, count: number, extra_fee: string, quote_token: string }

export interface Activation {
  required: boolean
  activated: boolean
  amount: string
  quote_token?: string
  pending?: boolean
}

export interface Track {
  id: string
  name: string
  distance?: string
}

export type ActivationIdentity = Pick<OrderForm, 'project_id' | 'school' | 'account' | 'password'>
export interface AccountVerification { school: string, records: Track[] }

export interface Ticket {
  id: number
  order_id: number
  account: string
  project_name: string
  content: string
  status: number
  created_at: string
  updated_at: string
}

export interface Reply {
  id: string
  content: string
  is_admin: number
  is_source?: number
  is_initial?: boolean
  created_at: string
  state: 'pending' | 'confirmed' | 'rejected'
  message?: string
}
export interface TicketDetail { ticket: Ticket, messages: Reply[], sync_failed: boolean }

export interface ListResult<T> { records: T[], total: number }
export interface TicketListResult extends ListResult<Ticket> { has_open_ticket: boolean }
export interface ListParams { page: number, pageSize: number, keyword?: string, uid?: string, status?: number, project_id?: string, order_id?: number }
export interface ProjectPrice { id: string, name: string, price: string, activationPrice: string, announcement: string }
export interface Settings { projects: ProjectPrice[] }
export interface Receipt { id: number, state: string, message: string }
