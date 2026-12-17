import { http } from './client'

const filterKey = 'primeclassy:network-transaction-filters'
export interface NetworkTransactionFilterState { from?: string; to?: string; status?: string; agent_id?: number }

export function readNetworkTransactionFilters(): NetworkTransactionFilterState {
  if (typeof window === 'undefined') return {}
  try { return JSON.parse(sessionStorage.getItem(filterKey) ?? '{}') as NetworkTransactionFilterState } catch { return {} }
}

export function saveNetworkTransactionFilters(filters: NetworkTransactionFilterState): void {
  if (typeof window !== 'undefined') sessionStorage.setItem(filterKey, JSON.stringify(filters))
}

export interface NetworkTransactionSeriesPoint {
  date: string
  order_count: number
  quantity_sold: number
  total_amount: number | null
  paid_amount: number | null
  outstanding_amount: number | null
}

export interface NetworkTransactionLifetimeTotals {
  order_count: number
  quantity_sold: number
}

export async function getNetworkTransactionSeries(filters: {
  from?: string
  to?: string
  status?: string
  agent_id?: number
}) {
  const { data } = await http.get<{ data: { series: NetworkTransactionSeriesPoint[]; financial: boolean; lifetime_totals: NetworkTransactionLifetimeTotals } }>(
    '/reports/network-transaction-series', { params: filters },
  )
  return data.data
}
