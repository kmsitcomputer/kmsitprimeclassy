import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ listSubStockRequests: vi.fn(), subStockAction: vi.fn() }))
vi.mock('@/api/subStock', () => api)
vi.mock('@/layouts/DashboardLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

import SubStockApprovalsView from '../SubStockApprovalsView.vue'

const request = {
  id: 42,
  request_number: 'SSR-42',
  direction: 'replenish',
  status: 'requested',
  note: null,
  sub_location: { id: 3, code: 'S-3', name: 'Sub Tiga' },
  requester: { id: 7, name: 'SKS' },
  items: [
    { id: 100, product_id: 1, product_variation_id: null, quantity: 8, admin_approved_quantity: null, executed_quantity: null, product: { name: 'Produk A', sku: 'A' }, variation: null },
    { id: 101, product_id: 2, product_variation_id: null, quantity: 5, admin_approved_quantity: null, executed_quantity: null, product: { name: 'Produk B', sku: 'B' }, variation: null },
  ],
}

describe('SubStockApprovalsView per-item quantities', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.listSubStockRequests.mockResolvedValue({ requests: [structuredClone(request)], meta: { current_page: 1, last_page: 1, total: 1 } })
    api.subStockAction.mockResolvedValue({})
  })

  it('submits one admin decision for every item, including zero and a reduced quantity', async () => {
    const wrapper = mount(SubStockApprovalsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    const quantities = wrapper.findAll('input[type="number"]')
    await quantities[0].setValue(3)
    await quantities[1].setValue(0)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(api.subStockAction).toHaveBeenCalledWith(42, 'approve', {
      items: [
        { id: 100, approved_quantity: 3 },
        { id: 101, approved_quantity: 0 },
      ],
    })
  })

  it('shows the saved values and allows an Admin to adjust them before execution', async () => {
    const approved = structuredClone(request)
    approved.status = 'approved'
    approved.items[0].admin_approved_quantity = 3
    approved.items[1].admin_approved_quantity = 0
    api.listSubStockRequests.mockResolvedValue({ requests: [approved], meta: { current_page: 1, last_page: 1, total: 1 } })
    const wrapper = mount(SubStockApprovalsView, { global: { stubs: { RouterLink: true } } })
    await flushPromises()
    const quantities = wrapper.findAll('input[type="number"]')
    expect((quantities[0].element as HTMLInputElement).value).toBe('3')
    await quantities[0].setValue(4)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(api.subStockAction).toHaveBeenCalledWith(42, 'approve', {
      items: [
        { id: 100, approved_quantity: 4 },
        { id: 101, approved_quantity: 0 },
      ],
    })
  })
})
