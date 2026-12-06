import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import OrderHistoryView from '@/views/OrderHistoryView.vue'

const state = vi.hoisted(() => ({ role: 'admin' }))
const api = vi.hoisted(() => ({ listOrders: vi.fn(), listOrderRegionOptions: vi.fn() }))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get user() { return { role: state.role } },
    get isKonsumen() { return state.role === 'konsumen' },
  }),
}))
vi.mock('@/api/orders', () => ({
  listOrders: api.listOrders,
  listOrderRegionOptions: api.listOrderRegionOptions,
}))
vi.mock('@/layouts/ShopLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/ui/AppIcon.vue', () => ({ default: { template: '<span />' } }))
vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))

describe('OrderHistoryView Sales name filter', () => {
  beforeEach(() => {
    state.role = 'admin'
    api.listOrders.mockReset().mockResolvedValue({ orders: [], meta: null })
    api.listOrderRegionOptions.mockReset().mockResolvedValue({ provinces: [], regencies: [], districts: [], villages: [] })
  })

  async function mountPage() {
    const wrapper = mount(OrderHistoryView, {
      global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } },
    })
    await flushPromises()
    return wrapper
  }

  it.each(['admin', 'korsal'])('shows and submits the Sales filter for %s', async (role) => {
    state.role = role
    const wrapper = await mountPage()
    const input = wrapper.get('[data-testid="orders-sales-filter"]')
    await input.setValue('Rina')
    await wrapper.get('form').trigger('submit')
    await flushPromises()

    expect(api.listOrders).toHaveBeenLastCalledWith(1, expect.objectContaining({ sales_name: 'Rina' }))
    wrapper.unmount()
  })

  it('does not show the Sales filter to other roles', async () => {
    state.role = 'sales'
    const wrapper = await mountPage()
    expect(wrapper.find('[data-testid="orders-sales-filter"]').exists()).toBe(false)
    wrapper.unmount()
  })
})
