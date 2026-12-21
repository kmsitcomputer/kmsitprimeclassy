import { http } from './client'
import type { ApiEnvelope } from './client'
import { uploadConfig } from './payments'
import type { UploadOptions } from './payments'
import type { Order } from './types'

/**
 * Per-shipment delivery progress — "satu order bisa beberapa kurir" (an
 * order can have more than one shipment once an item is rescheduled), so
 * this always targets a specific shipment_id (see OrderItem.shipment_id),
 * never the order as a whole. Marking 'terkirim' as a kurir requires a
 * delivery proof photo — the backend enforces this regardless of what's sent.
 */
export async function updateShipmentStatus(shipmentId: number, status: 'dikirim' | 'terkirim', proof?: File, opts?: UploadOptions) {
  const form = new FormData()
  form.append('status', status)
  if (proof) form.append('proof', proof)
  form.append('_method', 'PATCH')

  const { data } = await http.post<ApiEnvelope<Order>>(`/shipments/${shipmentId}/status`, form, uploadConfig(opts))
  return data.data
}

/**
 * LOCKED courier work-unit model (Human UAT): per-ITEM progress. Transitions exactly ONE
 * canonical OrderItem — its shipment siblings keep their own state. Same role gate and executor
 * authorization as the bulk path; the backend additionally verifies the item still belongs to
 * this order and shipment under lock.
 */
export async function updateShipmentItemStatus(
  shipmentId: number,
  itemId: number,
  status: 'dikirim' | 'terkirim',
  proof?: File,
  opts?: UploadOptions,
) {
  const form = new FormData()
  form.append('status', status)
  if (proof) form.append('proof', proof)
  form.append('_method', 'PATCH')

  const { data } = await http.post<ApiEnvelope<Order>>(`/shipments/${shipmentId}/items/${itemId}/status`, form, uploadConfig(opts))
  return data.data
}

/**
 * Office-only (admin/agen/super_admin + koordinator-kurir dispatch) proactive
 * assignment — a kurir self-assigns instead by marking 'dikirim'.
 *
 * CR-SALES-KURIR-SUB-DELIVERY-001: besides a Courier row id, the target may be
 * `{ executor_user_id }` for an eligible profile-less Sales-Kurir-Sub — the
 * backend resolves (and safely creates) the profile on this write path. The
 * plain-number form stays for every existing caller (incl. the koordinator
 * `0` self-executor sentinel in the dispatch workspace).
 */
export async function assignCourier(
  shipmentId: number,
  target: number | { courier_id?: number; executor_user_id?: number },
) {
  const payload = typeof target === 'number' ? { courier_id: target } : target
  const { data } = await http.patch<ApiEnvelope<Order>>(`/shipments/${shipmentId}/courier`, payload)
  return data.data
}

/**
 * Admin records an order as delivered (Diproses -> Terkirim) in ONE server-side unit. `delivered_on` is the
 * actual delivery DATE (Asia/Jakarta, YYYY-MM-DD; historical allowed, never future); the courier is optional
 * only when every standard shipment already has one. The server runs the real shipment lifecycle.
 */
export async function adminMarkOrderDelivered(
  orderId: number,
  payload: { delivered_on: string; courier_id?: number; executor_user_id?: number },
) {
  const { data } = await http.post<ApiEnvelope<Order>>(`/orders/${orderId}/admin-mark-delivered`, payload)
  return data.data
}

/**
 * REM-003 (RajaOngkir): the Koordinator Kurir records the carrier handover — tracking number + evidence —
 * before the shipment may be marked 'dikirim'. The carrier must be the one chosen at checkout.
 */
export async function recordExpeditionHandover(
  shipmentId: number,
  payload: { carrier: string; tracking_number: string; evidence: File },
  opts?: UploadOptions,
) {
  const form = new FormData()
  form.append('carrier', payload.carrier)
  form.append('tracking_number', payload.tracking_number)
  form.append('evidence', payload.evidence)
  form.append('_method', 'PATCH')

  const { data } = await http.post<ApiEnvelope<Order>>(`/shipments/${shipmentId}/expedition-handover`, form, uploadConfig(opts))
  return data.data
}

export interface ShipmentReceiptItem {
  sku: string | null
  product_name: string
  variation_label: string | null
  quantity: number
}

export interface ShipmentReceiptPayment {
  is_cod: boolean
  cod_amount_due: string | number | null
  is_down_payment: boolean
  dp_paid_amount: string | number | null
  dp_outstanding_amount: string | number | null
  is_fully_paid: boolean
}

/**
 * Thermal shipping-receipt data — pure read. `mode` (pre_pickup/post_pickup)
 * is derived server-side from the shipment's actual state, never something
 * the caller picks; reprinting is just calling this again.
 */
export interface ShipmentReceipt {
  shipment_id: number
  mode: 'pre_pickup' | 'post_pickup'
  order_no: string
  order_date: string
  recipient_name: string
  recipient_phone: string
  address_line: string
  village: string | null
  district: string | null
  regency: string | null
  province: string | null
  delivery_date: string | null
  shipping_method_code: string | null
  shipping_method_label: string | null
  is_official_carrier_label: boolean
  courier_name: string | null
  picked_up_at: string | null
  items: ShipmentReceiptItem[]
  total_item_count: number
  notes: string | null
  payment: ShipmentReceiptPayment
}

export async function getShipmentReceipt(shipmentId: number) {
  const { data } = await http.get<ApiEnvelope<ShipmentReceipt>>(`/shipments/${shipmentId}/receipt`)
  return data.data
}
