/**
 * IMP-006 slice 1 — CrmCustomersView: write controls follow the viewer's role, and empty/error
 * states render. The backend remains the authority (OD-01); this pins the UI hints only.
 */
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/api/errors'
import CrmCustomersView from '@/views/dashboard/CrmCustomersView.vue'

const api = vi.hoisted(() => ({ listCrmCustomers: vi.fn(), createCrmCustomer: vi.fn(), updateCrmCustomer: vi.fn() }))
vi.mock('@/api/crm', () => ({ ...api, PROSPECT_PERCENTS: [0, 25, 50, 75, 90, 100] }))

const auth = vi.hoisted(() => ({ user: { id: 1, role: 'sales' } as { id: number; role: string } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))

// The layout pulls the whole app shell; the view only needs its slot.
vi.mock('@/layouts/DashboardLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

const row = (over = {}) => ({
  id: 1, agent_id: 9, owner_user_id: 1, owner: { id: 1, name: 'Sales A' }, name: 'Ibu Rina', phone: '0812', email: null,
  customer_type: 'reseller', relation: null, address: null, prospect_percent: 50, note: null,
  archived_at: null, created_at: '', ...over,
})
const page = (items: unknown[]) => ({ items, currentPage: 1, lastPage: 1, total: items.length })

const stubs = { RouterLink: { props: ['to'], template: '<a><slot /></a>' } }

async function mountView() {
  const wrapper = mount(CrmCustomersView, { global: { stubs } })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  Object.values(api).forEach((fn) => fn.mockReset())
  auth.user = { id: 1, role: 'sales' }
})

describe('CrmCustomersView', () => {
  it('lets the owning sales add customers and lists rows without an owner column', async () => {
    api.listCrmCustomers.mockResolvedValue(page([row()]))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Ibu Rina')
    expect(wrapper.text()).toContain('50%')
    expect(wrapper.text()).toContain('Tambah Pelanggan')
    expect(wrapper.text()).not.toContain('Pemilik')
  })

  it('owner can edit CRM fields and updated row persists in list without refreshing', async () => {
    const customer = row()
    api.listCrmCustomers.mockResolvedValue(page([customer]))
    api.updateCrmCustomer.mockImplementation(async (_id, payload) => ({ ...customer, ...payload }))
    const wrapper = await mountView()
    await wrapper.findAll('button').find((button) => button.text() === 'Edit')!.trigger('click')
    expect(wrapper.text()).toContain('Edit Pelanggan CRM')
    expect((wrapper.find('input[type="text"]').element as HTMLInputElement).value).toBe('Ibu Rina')
    await wrapper.find('input[type="tel"]').setValue('08129999')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(api.updateCrmCustomer).toHaveBeenCalledWith(1, expect.objectContaining({ name: 'Ibu Rina', phone: '08129999' }))
    expect(wrapper.text()).toContain('Perubahan pelanggan berhasil disimpan.')
    expect(wrapper.text()).toContain('08129999')
  })

  it('does not show edit for a different owner to Sales', async () => {
    api.listCrmCustomers.mockResolvedValue(page([row({ owner_user_id: 22 })]))
    const wrapper = await mountView()
    expect(wrapper.findAll('button').some((button) => button.text() === 'Edit')).toBe(false)
  })

  it('shows owner name and allows Korsal edit action while server remains authority', async () => {
    auth.user = { id: 2, role: 'korsal' }
    api.listCrmCustomers.mockResolvedValue(page([row({ owner: { id: 1, name: 'Sales Downline' } })]))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Sales Downline')
    expect(wrapper.findAll('button').some((button) => button.text() === 'Edit')).toBe(true)
  })

  it('is read-only for agen: no create button, owner column shown', async () => {
    auth.user = { id: 2, role: 'agen' }
    api.listCrmCustomers.mockResolvedValue(page([row()]))
    const wrapper = await mountView()
    expect(wrapper.text()).not.toContain('Tambah Pelanggan')
    expect(wrapper.text()).toContain('Pemilik')
  })

  it('FU and D are filters over the existing follow-up/deal data (stage param), not stored statuses', async () => {
    api.listCrmCustomers.mockResolvedValue(page([row()]))
    const wrapper = await mountView()
    expect(api.listCrmCustomers.mock.calls[0][0]).toMatchObject({ stage: undefined })

    await wrapper.findAll('button').find((b) => b.text() === 'FU (Follow Up)')!.trigger('click')
    await flushPromises()
    expect(api.listCrmCustomers.mock.calls.at(-1)![0]).toMatchObject({ stage: 'FU' })

    await wrapper.findAll('button').find((b) => b.text() === 'D (Deal)')!.trigger('click')
    await flushPromises()
    expect(api.listCrmCustomers.mock.calls.at(-1)![0]).toMatchObject({ stage: 'D' })

    await wrapper.findAll('button').find((b) => b.text() === 'Semua')!.trigger('click')
    await flushPromises()
    expect(api.listCrmCustomers.mock.calls.at(-1)![0]).toMatchObject({ stage: undefined })
  })

  it('renders the empty state', async () => {
    api.listCrmCustomers.mockResolvedValue(page([]))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Belum ada pelanggan CRM.')
  })

  it('renders a load error with retry', async () => {
    api.listCrmCustomers.mockRejectedValueOnce(new ApiError('Server error', 500, null))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Server error')
    api.listCrmCustomers.mockResolvedValue(page([row()]))
    await wrapper.find('button.underline').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Ibu Rina')
  })

  it('shows a server validation error in the create form and keeps it open', async () => {
    api.listCrmCustomers.mockResolvedValue(page([]))
    api.createCrmCustomer.mockRejectedValue(new ApiError('Validasi gagal', 422, { phone: ['Nomor sudah dipakai.'] }))
    const wrapper = await mountView()
    await wrapper.findAll('button').find((b) => b.text() === 'Tambah Pelanggan')!.trigger('click')
    await wrapper.find('input[type="text"]').setValue('Pak Budi')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Nomor sudah dipakai.')
    expect(wrapper.find('form').exists()).toBe(true)
  })
})
