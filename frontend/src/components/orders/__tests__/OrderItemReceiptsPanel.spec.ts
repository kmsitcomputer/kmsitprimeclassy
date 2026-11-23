import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import OrderItemReceiptsPanel from '../OrderItemReceiptsPanel.vue'

const { list, create } = vi.hoisted(() => ({ list: vi.fn(), create: vi.fn() }))
vi.mock('@/api/receipts', () => ({
  listOrderItemReceipts: list,
  createOrderItemReceipt: create,
}))

it('shows remaining fulfilled units after each partial receipt', async () => {
  const first = { id: 1, quantity: 1, received_on: '2026-11-23' }
  const second = { id: 2, quantity: 2, received_on: '2026-11-23' }
  list.mockResolvedValueOnce([first]).mockResolvedValueOnce([first, second])
  create.mockResolvedValueOnce(second)

  const panel = mount(OrderItemReceiptsPanel, {
    props: { orderItemId: 9, fulfilledQuantity: 3 },
  })
  await flushPromises()
  expect(panel.get('[data-testid="receipts-remaining"]').text()).toBe('2')
  expect(panel.get<HTMLInputElement>('input[type=number]').element.value).toBe('2')
  await panel.get('input[type=date]').setValue('2026-11-23')
  await panel.get('[data-testid="receipt-submit"]').trigger('click')
  await flushPromises()

  expect(create).toHaveBeenCalledWith(9, { quantity: 2, received_on: '2026-11-23' })
  expect(panel.get('[data-testid="receipts-total"]').text()).toBe('3')
  expect(panel.get('[data-testid="receipts-remaining"]').text()).toBe('0')
  expect(panel.get<HTMLInputElement>('input[type=number]').element.value).toBe('')
})
