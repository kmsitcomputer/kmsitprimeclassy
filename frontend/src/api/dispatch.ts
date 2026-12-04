import { http } from './client'
import type { ApiEnvelope } from './client'
import type { PaginationMeta } from './types'

/**
 * IMP-003 — dispatch workspace (koordinator-kurir).
 *
 * The backend serves the SAME diproses/no-courier invariant as Gudang's
 * queue, scoped to one agent branch. These rows are operational: recipient
 * + destination + delivery date + a coarse `paid_in_full` boolean for
 * planning — never financial amounts.
 */
export interface DispatchRowItem {
  id: number
  product_name: string
  variation_label: string | null
  sku: string | null
  quantity: number
  status: string
  requested_delivery_date: string | null
}

/** REM-001/002: warehouse demand state of the row's order (operational counts only). */
export interface DispatchFulfillment {
  status: string
  outstanding_qty: number
  accepted_qty: number
  coordinator_requested_at: string | null
}

export interface DispatchRow {
  fulfillment?: DispatchFulfillment | null
  id: number
  shipment_id: number
  order_id: number
  order_no: string
  status: string
  delivery_mode: string
  self_delivered_by_user_id: number | null
  courier_id: number | null
  // A1-01: explicit capability flag — a Koordinator-Kurir may assign this
  // shipment to THEMSELVES (becoming the actual executor). Never a financial
  // or cross-branch signal; the backend re-enforces it on the assign route.
  self_assignable: boolean
  courier: { id: number; name: string } | null
  recipient_name: string | null
  recipient_phone: string | null
  address_line: string | null
  village_name: string | null
  district_name: string | null
  regency_name: string | null
  province_name: string | null
  province_id: string | null
  regency_id: string | null
  district_id: string | null
  village_id: string | null
  delivery_date: string[]
  /** UAT-005: canonical items riding THIS shipment (product + qty + date + status). */
  items: DispatchRowItem[]
  paid_in_full: boolean
  created_at: string | null
}

export interface DispatchCourier {
  id: number
  name: string
}

/**
 * CR-SALES-KURIR-SUB-DELIVERY-001 — one assignable candidate for a specific
 * shipment. A profile-less eligible Sales-Kurir-Sub carries `courier_id: null`
 * plus `user_id`; the office assigns them via `executor_user_id` and the
 * backend resolves the profile on the write path — never on GET.
 */
export interface EligibleCourier {
  courier_id: number | null
  user_id: number | null
  name: string
  executor_role?: string | null
}

export interface DispatchFilters {
  customer_name?: string
  delivery_date?: string
  province_id?: string
  regency_id?: string
  district_id?: string
  village_id?: string
  paid?: 'paid' | 'unpaid'
  agent_id?: number
}

export interface DispatchRegionOption {
  id: string
  name: string
}

export interface DispatchRegionOptions {
  provinces: DispatchRegionOption[]
  regencies: DispatchRegionOption[]
  districts: DispatchRegionOption[]
  villages: DispatchRegionOption[]
}

export interface RegionOptionFilters {
  customer_name?: string
  delivery_date?: string
  paid?: 'paid' | 'unpaid'
  province_id?: string
  regency_id?: string
  district_id?: string
  agent_id?: number
}

export async function listDispatchQueue(page = 1, filters: DispatchFilters = {}) {
  const { data } = await http.get<ApiEnvelope<DispatchRow[]>>('/dispatch', {
    params: { page, ...clean(filters) },
  })
  return { rows: data.data, meta: data.meta as unknown as PaginationMeta }
}

export async function listDispatchCouriers(agentId?: number, forReturns = false) {
  const { data } = await http.get<ApiEnvelope<DispatchCourier[]>>('/dispatch/couriers', {
    params: { agent_id: agentId, for_returns: forReturns ? 1 : undefined },
  })
  return data.data
}

/**
 * CR-SALES-KURIR-SUB-DELIVERY-001 — couriers assignable to THIS shipment: the
 * branch's active kurir/koordinator-kurir plus the Sales-Kurir-Sub executors
 * eligible for this exact order (own purchase / own sale / current referral
 * scope, same branch). Scoping is server-side per shipment — the caller never
 * passes a branch. READ-ONLY: the endpoint never creates rows.
 */
export async function listEligibleCouriers(shipmentId: number) {
  const { data } = await http.get<ApiEnvelope<EligibleCourier[]>>(
    `/shipments/${shipmentId}/eligible-couriers`,
  )
  return data.data
}

/**
 * UAT consolidated Q–W — cascading region options derived ONLY from the current eligible
 * Dispatch queue (GET /dispatch/regions). The frontend never loads the Indonesian master.
 */
export async function listDispatchRegionOptions(filters: RegionOptionFilters = {}): Promise<DispatchRegionOptions> {
  const { data } = await http.get<ApiEnvelope<DispatchRegionOptions>>('/dispatch/regions', {
    params: { ...clean(filters) },
  })
  return data.data
}

function clean(filters: DispatchFilters | RegionOptionFilters | DispatchHistoryFilters): Record<string, string | number> {
  return Object.fromEntries(
    Object.entries(filters).filter(([, v]) => v !== undefined && v !== null && v !== ''),
  ) as Record<string, string | number>
}

/** COURIER-002 — one delivered shipment in the branch-wide history (operational data only, no money fields). */
export interface DispatchHistoryRow {
  id: number
  shipment_id: number
  order_id: number
  order_no: string | null
  status: string
  delivery_mode: string
  executor: { type: 'courier' | 'sks' | 'unavailable'; name: string | null; courier_id?: number }
  delivered_at: string | null
  recipient_name: string | null
  village_name: string | null
  district_name: string | null
  regency_name: string | null
  province_name: string | null
  proof_available: boolean
  proof_url: string | null
}

export interface DispatchHistoryFilters {
  delivered_from?: string
  delivered_to?: string
  courier_id?: number | ''
  search?: string
  per_page?: number
  agent_id?: number
}

export async function listDispatchHistory(page = 1, filters: DispatchHistoryFilters = {}) {
  const { data } = await http.get<ApiEnvelope<DispatchHistoryRow[]>>('/dispatch/history', {
    params: { page, ...clean(filters) },
  })
  return { rows: data.data, meta: data.meta as unknown as PaginationMeta }
}

export interface DispatchReturnRow {
  id: number
  order_id: number
  order_no: string
  product_name: string
  quantity: number
  pickup_scheduled_for: string | null
  courier_id: number | null
  courier_name: string | null
  assignment_status: 'unassigned' | 'assigned'
}

export async function listDispatchReturns(page = 1, agentId?: number) {
  const { data } = await http.get<ApiEnvelope<DispatchReturnRow[]>>('/dispatch/returns', {
    params: { page, agent_id: agentId },
  })
  return { rows: data.data, meta: data.meta as unknown as PaginationMeta }
}

export async function assignReturnCourier(row: DispatchReturnRow, courierId: number) {
  await http.patch(`/return-items/${row.id}/courier`, {
    courier_id: courierId, expected_courier_id: row.courier_id,
  })
}
