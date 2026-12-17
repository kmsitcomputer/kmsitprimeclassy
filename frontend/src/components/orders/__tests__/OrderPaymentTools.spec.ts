import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Order } from '@/api/types'

const api = vi.hoisted(() => ({ recordInstallment: vi.fn(), setOrderDueDate: vi.fn(), submitBankTransferProof: vi.fn() }))
vi.mock('@/api/payments', () => ({ recordInstallment: api.recordInstallment, setOrderDueDate: api.setOrderDueDate }))
vi.mock('@/api/orders', () => ({ submitBankTransferProof: api.submitBankTransferProof }))
vi.mock('@/api/client', () => ({ ApiError: class ApiError extends Error {} }))
vi.mock('@/components/ui/PrimeFileUpload.vue', () => ({
  default: {
    props: ['modelValue', 'testId'],
    emits: ['update:modelValue'],
    template: '<button type="button" :data-testid="testId" @click="$emit(\'update:modelValue\', [{ name: \'proof.png\', type: \'image/png\', size: 5 }])">Pilih bukti</button>',
  },
}))

import OrderPaymentTools from '../OrderPaymentTools.vue'

function order(): Order {
  return {
    id: 17,
    order_no: 'PC-17',
    status: 'terkirim',
    payment_method: { code: 'bank_transfer', name: 'Transfer', type: 'manual' },
    payment_summary: { remaining_balance: 250000, pending_verification_status: null },
  } as Order
}

describe('OrderPaymentTools transfer payoff', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.recordInstallment.mockResolvedValue({})
    api.submitBankTransferProof.mockResolvedValue({})
  })

  it.each([
    ['sales', 'sales'],
    ['korsal', 'korsal'],
    ['korsal-kurir-sub', 'korsal'],
  ])('%s can submit a payoff together with the transfer proof', async (role, paidBy) => {
    const wrapper = mount(OrderPaymentTools, { props: { order: order(), role } })
    expect(wrapper.get('[data-testid="installment-form"]')).toBeTruthy()
    const button = wrapper.get('[data-testid="installment-transfer-proof-upload"]')
    await button.trigger('click')
    await wrapper.get('input[type="number"]').setValue('250000')
    const submit = wrapper.findAll('button').find((candidate) => candidate.text().includes('Ajukan pembayaran'))!
    expect((submit.element as HTMLButtonElement).disabled).toBe(false)
    await submit.trigger('click')
    await flushPromises()

    expect(api.recordInstallment).toHaveBeenCalledWith(17, expect.objectContaining({ amount: 250000, channel: 'transfer' }))
    expect(api.submitBankTransferProof).toHaveBeenCalledWith(17, expect.objectContaining({ name: 'proof.png' }), paidBy)
    expect(wrapper.emitted('changed')).toHaveLength(1)
    expect(wrapper.text()).toContain('Pembayaran dan bukti transfer dikirim untuk diverifikasi Keuangan.')
  })

  it('requires proof for Sales/Korsal transfer submissions', async () => {
    const wrapper = mount(OrderPaymentTools, { props: { order: order(), role: 'sales' } })
    await wrapper.get('input[type="number"]').setValue('250000')
    const submit = wrapper.findAll('button').find((candidate) => candidate.text().includes('Ajukan pembayaran'))!
    expect((submit.element as HTMLButtonElement).disabled).toBe(true)
    expect(api.recordInstallment).not.toHaveBeenCalled()
  })
})
