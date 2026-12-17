import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AuthUser } from '@/api/types'

const mocks = vi.hoisted(() => ({
  actor: { id: 10, role: 'agen', agent_id: 10 } as { id: number; role: string; agent_id: number },
  listUsers: vi.fn(),
  convertKorsalToKorsalKurirSub: vi.fn(),
  convertToSalesKurir: vi.fn(),
  createUser: vi.fn(),
  updateUser: vi.fn(),
  deleteUser: vi.fn(),
  reassignReferral: vi.fn(),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ user: mocks.actor }),
}))
vi.mock('@/api/users', () => ({
  listUsers: mocks.listUsers,
  convertKorsalToKorsalKurirSub: mocks.convertKorsalToKorsalKurirSub,
  convertToSalesKurir: mocks.convertToSalesKurir,
  createUser: mocks.createUser,
  updateUser: mocks.updateUser,
  deleteUser: mocks.deleteUser,
  reassignReferral: mocks.reassignReferral,
}))
vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})
vi.mock('@/layouts/DashboardLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))
vi.mock('@/components/ui/PasswordInput.vue', () => ({ default: { template: '<input />' } }))

import UserManagementView from '../UserManagementView.vue'

const korsal = (id: number, agentID: number): AuthUser => ({
  id,
  name: `Korsal ${id}`,
  email: `korsal-${id}@test.invalid`,
  phone: '',
  role: 'korsal',
  status: 'active',
  agent_id: agentID,
  parent_id: 10,
} as AuthUser)

const sales = (id: number, agentID: number): AuthUser => ({
  id,
  name: `Sales ${id}`,
  email: `sales-${id}@test.invalid`,
  phone: '',
  role: 'sales',
  status: 'active',
  agent_id: agentID,
  parent_id: 10,
} as AuthUser)

const kks = (id: number, agentID: number): AuthUser => ({
  id,
  name: `KKS ${id}`,
  email: `kks-${id}@test.invalid`,
  phone: '',
  role: 'korsal-kurir-sub',
  status: 'active',
  agent_id: agentID,
  parent_id: 10,
} as AuthUser)

describe('UserManagementView KKS conversion', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.actor = { id: 10, role: 'agen', agent_id: 10 }
    mocks.listUsers.mockResolvedValue({
      users: [korsal(21, 10), korsal(22, 11), sales(23, 10)],
      meta: { current_page: 1, last_page: 1, total: 3 },
    })
    mocks.convertKorsalToKorsalKurirSub.mockResolvedValue({})
    vi.stubGlobal('confirm', vi.fn(() => true))
  })

  it('shows the conversion only for a Korsal in the Agen branch and reloads after conversion', async () => {
    const wrapper = mount(UserManagementView)
    await flushPromises()

    const conversionButtons = wrapper.findAll('button').filter((button) => button.text().includes('Jadikan Korsal Kurir Sub'))
    expect(conversionButtons).toHaveLength(1)
    expect(wrapper.text()).toContain('Korsal 21')
    expect(wrapper.text()).toContain('Korsal 22')

    await conversionButtons[0].trigger('click')
    await flushPromises()

    expect(mocks.convertKorsalToKorsalKurirSub).toHaveBeenCalledWith(21)
    expect(mocks.listUsers).toHaveBeenCalledTimes(2)
    expect(wrapper.get('[role="status"]').text()).toContain('Korsal 21 sekarang memiliki role Korsal Kurir Sub.')
  })

  it('hides the conversion action from non-Agen actors', async () => {
    mocks.actor = { id: 11, role: 'korsal', agent_id: 10 }
    const wrapper = mount(UserManagementView)
    await flushPromises()

    expect(wrapper.findAll('button').some((button) => button.text().includes('Jadikan Korsal Kurir Sub'))).toBe(false)
  })

  it('loads every same-branch Korsal page and Korsal Kurir Sub as Sales reassignment targets', async () => {
    const firstPage = Array.from({ length: 100 }, (_, i) => korsal(100 + i, 10))
    mocks.listUsers.mockImplementation(async (page: number, filters: { role?: string } = {}) => {
      if (!filters.role) return { users: [sales(23, 10)], meta: { current_page: 1, last_page: 1, total: 1 } }
      if (filters.role === 'korsal' && page === 1) return { users: firstPage, meta: { current_page: 1, last_page: 2, total: 101 } }
      if (filters.role === 'korsal' && page === 2) return { users: [korsal(250, 10)], meta: { current_page: 2, last_page: 2, total: 101 } }
      if (filters.role === 'korsal-kurir-sub') return { users: [kks(300, 10)], meta: { current_page: 1, last_page: 1, total: 1 } }
      return { users: [], meta: { current_page: 1, last_page: 1, total: 0 } }
    })

    const wrapper = mount(UserManagementView)
    await flushPromises()
    await wrapper.findAll('button').find((button) => button.text().includes('Pindah Korsal'))!.trigger('click')
    await flushPromises()

    const candidateSelect = wrapper.findAll('select').at(-1)!
    const options = candidateSelect.findAll('option').map((option) => option.text())
    expect(options).toContain('Korsal 250')
    expect(options).toContain('KKS 300')
    expect(options).toHaveLength(103)
    expect(mocks.listUsers).toHaveBeenCalledWith(2, expect.objectContaining({ role: 'korsal', per_page: 100 }))
  })
})
