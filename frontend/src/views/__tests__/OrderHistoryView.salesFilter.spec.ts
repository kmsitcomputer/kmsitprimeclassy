import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import OrderHistoryView from '@/views/OrderHistoryView.vue'

const state = vi.hoisted(() => ({ role: 'admin', query: {} as Record<string, string> }))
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
vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn().mockResolvedValue(undefined) }),
  useRoute: () => ({ query: state.query, fullPath: '/orders' }),
  onBeforeRouteLeave: vi.fn(),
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
    state.query = {}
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

  it('restores filters and the page from the URL on the FIRST request (Back/refresh)', async () => {
    state.query = { status: 'diproses', search: 'Budi', page: '3' }
    await mountPage()
    expect(api.listOrders).toHaveBeenCalledTimes(1)
    expect(api.listOrders).toHaveBeenCalledWith(3, expect.objectContaining({ status: 'diproses', search: 'Budi' }))
  })

  it('starts at page 1 with default filters for a pristine URL', async () => {
    await mountPage()
    expect(api.listOrders).toHaveBeenCalledWith(1, expect.objectContaining({ status: '', search: '' }))
  })
})
