import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ getSubStockRequest: vi.fn(), subStockAction: vi.fn() }))
vi.mock('@/api/subStock', () => api)
vi.mock('@/layouts/DashboardLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { role: 'sales-kurir-sub' } }) }))
vi.mock('vue-router', () => ({ useRouter: () => ({ push: vi.fn() }) }))

import SubStockRequestDetailView from '../SubStockRequestDetailView.vue'

describe('SubStockRequestDetailView quantity projection', () => {
  it('shows requested, approved, and actually received quantities separately', async () => {
    api.getSubStockRequest.mockResolvedValue({
      id: 8,
      request_number: 'SSR-8',
      direction: 'replenish',
      status: 'received',
      items: [{
        id: 80,
        product_id: 1,
        product_variation_id: null,
        quantity: 3,
        admin_approved_quantity: 2,
        executed_quantity: 2,
        product: { id: 1, name: 'Bolu Pandan', sku: 'SP-7' },
        variation: null,
      }],
    })
    const wrapper = mount(SubStockRequestDetailView, { props: { id: 8 } })
    await flushPromises()

    expect(wrapper.text()).toContain('Diminta')
    expect(wrapper.text()).toContain('Disetujui')
    expect(wrapper.text()).toContain('Diterima')
    const cells = wrapper.findAll('tbody tr td')
    expect(cells.map((cell) => cell.text())).toEqual(['Bolu Pandan', '-', 'SKU: SP-7', '3', '2', '2'])
  })
})
