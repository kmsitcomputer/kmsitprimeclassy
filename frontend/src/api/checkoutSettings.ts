import { http } from './client'
import type { ApiEnvelope } from './client'

export interface CheckoutSettings {
  checkout_self_order_sales: boolean
  checkout_self_order_korsal: boolean
  checkout_self_order_sks: boolean
  checkout_self_order_kks: boolean
}

export async function getCheckoutSettings() {
  const { data } = await http.get<ApiEnvelope<CheckoutSettings>>('/admin/checkout-settings')
  return data.data
}

export async function saveCheckoutSettings(settings: CheckoutSettings) {
  const { data } = await http.put<ApiEnvelope<CheckoutSettings>>('/admin/checkout-settings', settings)
  return data.data
}
