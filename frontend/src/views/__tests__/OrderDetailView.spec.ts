/**
 * FIX-COURIER-ASSIGNMENT-422 + CR-SALES-KURIR-SUB-DELIVERY-001 — focused
 * regression for OrderDetailView.vue.
 *
 * Covers the R-1 lifecycle/stale-response remediation at the component level
 * (jsdom + @vue/test-utils, all API modules mocked — no backend, no network).
 *
 * The assignment dropdown source is the PER-SHIPMENT eligible list
 * (GET /shipments/{id}/eligible-couriers): branch kurir/koordinator plus the
 * Sales-Kurir-Sub executors eligible for the viewed order only. Scoping is
 * server-side per shipment — the component never sends a branch param
 * (the FIX-422 super_admin branch-scope remediation holds structurally).
 *
 * Scenario map (task §3–§7):
 *  1. A → B navigation fetches B's shipment candidates and clears A's.
 *  2. A late order-A response never overwrites B (and triggers no fetch).
 *  3. A late eligible-list response from the previous order is discarded.
 *  4. getOrder() failure renders a safe error (ApiError + generic) with no fetch.
 *  5. super_admin/agen/admin fetch per shipment id with no branch param.
 *  6. Eligible-list failure keeps the detail with an empty dropdown.
 *  7. self_sub shipments never offer courier assignment (and trigger no fetch).
 *  8. Two standard shipments fetch independently per shipment.
 *  9. Same-order double refresh keeps loaded lists; stale in-flight
 *      eligible responses are discarded.
 *  10. A Sales-Kurir-Sub operates only its assigned standard shipment or its
 *      owned self_sub shipment — never unassigned or another courier's work.
 */
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/api/errors'
import type { EligibleCourier } from '@/api/dispatch'
import type { Order, OrderItem } from '@/api/types'
import OrderDetailView from '@/views/OrderDetailView.vue'

/* ------------------------------------------------------------------ */
/* Mocked modules                                                      */
/* ------------------------------------------------------------------ */

const api = vi.hoisted(() => ({
  getOrder: vi.fn(),
  cancelOrder: vi.fn(),
  submitBankTransferProof: vi.fn(),
  updateOrderStatus: vi.fn(),
  verifyBankTransfer: vi.fn(),
  markCodPayment: vi.fn(),
  submitCodPaymentProof: vi.fn(),
  confirmCodPayment: vi.fn(),
  requestDpSettlement: vi.fn(),
  updateShipmentStatus: vi.fn(),
  assignCourier: vi.fn(),
  listEligibleCouriers: vi.fn(),
  recordDeliveryVerification: vi.fn(),
  adjustItemFulfillment: vi.fn(),
  rescheduleOrderItem: vi.fn(),
  addOrderItem: vi.fn(),
  getCancellationEligibility: vi.fn(),
  cancelUndeliveredQuantity: vi.fn(),
  downloadInvoice: vi.fn(),
  listProducts: vi.fn(),
  requestReturn: vi.fn(),
}))

vi.mock('@/api/orders', () => ({
  getOrder: api.getOrder,
  cancelOrder: api.cancelOrder,
  submitBankTransferProof: api.submitBankTransferProof,
  updateOrderStatus: api.updateOrderStatus,
}))
vi.mock('@/api/payments', () => ({
  verifyBankTransfer: api.verifyBankTransfer,
  markCodPayment: api.markCodPayment,
  submitCodPaymentProof: api.submitCodPaymentProof,
  confirmCodPayment: api.confirmCodPayment,
  requestDpSettlement: api.requestDpSettlement,
}))
vi.mock('@/api/shipments', () => ({
  updateShipmentStatus: api.updateShipmentStatus,
  assignCourier: api.assignCourier,
}))
vi.mock('@/api/dispatch', () => ({ listEligibleCouriers: api.listEligibleCouriers }))
vi.mock('@/api/deliveries', () => ({ recordDeliveryVerification: api.recordDeliveryVerification }))
vi.mock('@/api/orderAdjustments', () => ({
  adjustItemFulfillment: api.adjustItemFulfillment,
  rescheduleOrderItem: api.rescheduleOrderItem,
  addOrderItem: api.addOrderItem,
  getCancellationEligibility: api.getCancellationEligibility,
  cancelUndeliveredQuantity: api.cancelUndeliveredQuantity,
}))
vi.mock('@/api/invoice', () => ({ downloadInvoice: api.downloadInvoice }))
vi.mock('@/api/catalog', () => ({ listProducts: api.listProducts }))
vi.mock('@/api/returns', () => ({ requestReturn: api.requestReturn }))
// REM-005: the embedded ConsentPanel is out of scope here — keep it inert (no network).
vi.mock('@/api/crm', () => ({
  getConsentContext: vi.fn().mockResolvedValue({ can_capture: false, purposes: [] }),
  listConsentEvents: vi.fn().mockResolvedValue([]),
  issueConsentOtp: vi.fn(),
  verifyConsentOtp: vi.fn(),
  captureConsent: vi.fn(),
  consentAction: vi.fn(),
}))

// The component only needs ApiError from here; mocking it cuts the real
// client → connectivity → i18n import chain (no backend, no network).
vi.mock('@/api/client', () => ({ ApiError }))

const authState = vi.hoisted(() => ({
  user: { id: 900, role: 'koordinator-kurir', agent_id: null } as {
    id: number
    role: string
    agent_id: number | null
  } | null,
  permissions: [] as string[],
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get user() {
      return authState.user
    },
    can: (capability: string) => authState.permissions.includes(capability),
    get isKonsumen() {
      return authState.user?.role === 'konsumen'
    },
  }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  // Partial mock: the real i18n setup (createI18n) keeps working for any
  // evaluated module, while the component under test gets a key-echo t().
  return { ...actual, useI18n: () => ({ t: (key: string) => key }) }
})
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: {} }),
  useRouter: () => ({ resolve: () => ({ href: '/' }), push: vi.fn() }),
}))

/* ------------------------------------------------------------------ */
/* Fixtures + helpers                                                  */
/* ------------------------------------------------------------------ */

const OFFICE_PERMISSIONS = [
  'orders.manage.status',
  'orders.manage.shipment',
  'orders.manage.fulfillment',
]

function stdItem(overrides: Partial<OrderItem> = {}): OrderItem {
  return {
    id: 101,
    product_id: 1,
    product_variation_id: null,
    product_name: 'Produk A',
    variation_label: null,
    sku: 'SKU-A',
    unit_price: '10000',
    original_quantity: 2,
    fulfilled_quantity: 2,
    cancelled_quantity: 0,
    returned_quantity: 0,
    refund_quantity: 0,
    additional_quantity: 0,
    subtotal: '20000',
    status: 'diproses',
    requested_delivery_date: null,
    shipment_id: 12,
    delivery_mode: 'standard',
    self_delivered_by_user_id: null,
    courier: null,
    delivery_proof_url: null,
    ...overrides,
  }
}

function orderFixture(overrides: Partial<Order> = {}): Order {
  return {
    id: 1,
    order_no: 'ORD-1',
    status: 'diproses',
    payment_status: 'unpaid',
    subtotal_amount: '20000',
    shipping_fee_amount: '0',
    admin_fee_amount: '0',
    total_amount: '20000',
    recipient_name: 'Budi',
    recipient_phone: '081000',
    address: 'Jl. Merdeka 1',
    latitude: null,
    longitude: null,
    agent_id: 10,
    delivery_date_estimate: null,
    cancellation_reason: null,
    konsumen: null,
    sales: null,
    korsal: null,
    couriers: [],
    returns: [],
    items: [stdItem()],
    payment_method: null,
    payment_transaction: null,
    payment_summary: {
      grand_total: 20000,
      requested_dp: 0,
      verified_dp: 0,
      submitted_dp: 0,
      total_paid: 0,
      remaining_balance: 20000,
      overpaid_amount: 0,
      payment_status: 'unpaid',
      is_fully_paid: false,
      pending_verification_status: null,
      has_pending_proof: false,
      additional_payment_amount: 0,
      additional_payment_status: null,
      refund_amount: 0,
      refund_status: null,
    },
    created_at: '2026-10-14T00:00:00Z',
    ...overrides,
  }
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function mountDetail(orderId: number) {
  return mount(OrderDetailView, {
    props: { id: orderId },
    global: {
      stubs: {
        ShopLayout: { template: '<div class="shop-stub"><slot /></div>' },
        MapLibreMapView: true,
      },
    },
  })
}

/** The courier-assignment dropdown (placeholder option = mocked i18n key). */
function courierSelect(wrapper: VueWrapper) {
  return wrapper
    .findAll('select')
    .find((s) => s.html().includes('orders.chooseCourier'))
}

function courierOptions(wrapper: VueWrapper): string[] {
  const select = courierSelect(wrapper)
  if (!select) return []
  return select.findAll('option').map((o) => o.text())
}

function assignButton(wrapper: VueWrapper) {
  return wrapper.findAll('button').find((b) => b.text() === 'orders.assignCourierButton')
}

function changeCourierButton(wrapper: VueWrapper) {
  return wrapper.findAll('button').find((b) => b.text() === 'orders.changeCourierButton')
}

/* ------------------------------------------------------------------ */
/* Tests                                                               */
/* ------------------------------------------------------------------ */

describe('OrderDetailView courier assignment (FIX-COURIER-ASSIGNMENT-422 + SKS-DELIVERY-001)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    authState.user = { id: 900, role: 'koordinator-kurir', agent_id: null }
    authState.permissions = [...OFFICE_PERMISSIONS]
    api.adjustItemFulfillment.mockResolvedValue(undefined)
  })

  it('follows shipment B after A → B navigation and clears A immediately', async () => {
    const orderA = orderFixture({ id: 1, order_no: 'ORD-A', agent_id: 10, items: [stdItem({ shipment_id: 12 })] })
    const orderB = orderFixture({ id: 2, order_no: 'ORD-B', agent_id: 20, items: [stdItem({ shipment_id: 13 })] })
    const orderBRequest = deferred<Order>()
    api.getOrder.mockImplementation((id: number) =>
      id === 1 ? Promise.resolve(orderA) : orderBRequest.promise,
    )
    api.listEligibleCouriers.mockImplementation((shipmentId: number) =>
      Promise.resolve(shipmentId === 12 ? [{ courier_id: 1, user_id: 11, name: 'Kurir A' }] : [{ courier_id: 2, user_id: 22, name: 'Kurir B' }]),
    )

    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-A')
    expect(courierOptions(wrapper)).toContain('Kurir A')

    await wrapper.setProps({ id: 2 })
    // New order still in flight: the previous detail must already be gone.
    expect(wrapper.html()).not.toContain('ORD-A')
    expect(wrapper.html()).not.toContain('Kurir A')

    orderBRequest.resolve(orderB)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-B')
    expect(courierOptions(wrapper)).toContain('Kurir B')
    expect(courierOptions(wrapper)).not.toContain('Kurir A')
    expect(api.listEligibleCouriers).toHaveBeenLastCalledWith(13)
  })

  it('discards a late order-A response after navigating to B', async () => {
    const orderA = orderFixture({ id: 1, order_no: 'ORD-A', agent_id: 10, items: [stdItem({ shipment_id: 12 })] })
    const orderB = orderFixture({ id: 2, order_no: 'ORD-B', agent_id: 20, items: [stdItem({ shipment_id: 13 })] })
    const orderARequest = deferred<Order>()
    api.getOrder.mockImplementation((id: number) =>
      id === 1 ? orderARequest.promise : Promise.resolve(orderB),
    )
    api.listEligibleCouriers.mockResolvedValue([{ courier_id: 2, user_id: 22, name: 'Kurir B' }])

    const wrapper = mountDetail(1)
    await wrapper.setProps({ id: 2 })
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-B')

    orderARequest.resolve(orderA)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-B')
    expect(wrapper.html()).not.toContain('ORD-A')
    // Order A never resolved while active, so its shipment was never fetched.
    expect(api.listEligibleCouriers).not.toHaveBeenCalledWith(12)
  })

  it('discards a late eligible-list response from the previous order', async () => {
    const orderA = orderFixture({ id: 1, order_no: 'ORD-A', agent_id: 10, items: [stdItem({ shipment_id: 12 })] })
    const orderB = orderFixture({ id: 2, order_no: 'ORD-B', agent_id: 20, items: [stdItem({ shipment_id: 13 })] })
    const staleCouriers = deferred<EligibleCourier[]>()
    api.getOrder.mockImplementation((id: number) =>
      Promise.resolve(id === 1 ? orderA : orderB),
    )
    api.listEligibleCouriers.mockImplementation((shipmentId: number) =>
      shipmentId === 12 ? staleCouriers.promise : Promise.resolve([{ courier_id: 2, user_id: 22, name: 'Kurir B' }]),
    )

    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-A')

    await wrapper.setProps({ id: 2 })
    await flushPromises()
    expect(courierOptions(wrapper)).toContain('Kurir B')

    staleCouriers.resolve([{ courier_id: 1, user_id: 11, name: 'Kurir STALE' }])
    await flushPromises()
    expect(courierOptions(wrapper)).toContain('Kurir B')
    expect(courierOptions(wrapper)).not.toContain('Kurir STALE')
  })

  it('renders a safe error when getOrder fails and never offers assignment', async () => {
    api.getOrder.mockRejectedValueOnce(new ApiError('Sesi berakhir.', 401, null))
    const wrapper = mountDetail(7)
    await flushPromises()
    expect(wrapper.html()).toContain('Sesi berakhir.')
    expect(wrapper.html()).not.toContain('orders.assignCourierButton')
    expect(courierSelect(wrapper)).toBeUndefined()
    expect(api.listEligibleCouriers).not.toHaveBeenCalled()
  })

  it('falls back to a generic message for non-API order failures', async () => {
    api.getOrder.mockRejectedValueOnce(new Error('boom'))
    const wrapper = mountDetail(8)
    await flushPromises()
    expect(wrapper.html()).toContain('orders.errors.loadOrder')
    expect(courierSelect(wrapper)).toBeUndefined()
  })

  it.each(['super_admin', 'agen'] as const)(
    '%s never sees or fetches courier assignment (Koordinator Kurir and branch Admin only)',
    async (role) => {
      authState.user = { id: 11, role, agent_id: role === 'super_admin' ? 999 : 10 }
      api.getOrder.mockResolvedValue(orderFixture({ agent_id: 10, items: [stdItem({ shipment_id: 12 })] }))
      const wrapper = mountDetail(1)
      await flushPromises()
      expect(api.listEligibleCouriers).not.toHaveBeenCalled()
      expect(courierSelect(wrapper)).toBeUndefined()
      expect(wrapper.html()).not.toContain('orders.assignCourierButton')
    },
  )

  it.each(['koordinator-kurir', 'admin'] as const)(
    '%s fetches candidates per shipment id with no branch param',
    async (role) => {
      authState.user = { id: 11, role, agent_id: 10 }
      api.getOrder.mockResolvedValue(orderFixture({ agent_id: 10, items: [stdItem({ shipment_id: 12 })] }))
      api.listEligibleCouriers.mockResolvedValue([{ courier_id: 3, user_id: 33, name: 'Kurir Cabang' }])
      const wrapper = mountDetail(1)
      await flushPromises()
      // Branch scoping is server-side per shipment — no branch arg by construction.
      expect(api.listEligibleCouriers).toHaveBeenCalledTimes(1)
      expect(api.listEligibleCouriers).toHaveBeenCalledWith(12)
      expect(api.listEligibleCouriers.mock.calls[0]).toHaveLength(1)
      expect(courierOptions(wrapper)).toContain('Kurir Cabang')
    },
  )

  it('offers courier replacement for an assigned pending shipment while the order is still processing', async () => {
    authState.user = { id: 11, role: 'koordinator-kurir', agent_id: 10 }
    api.getOrder.mockResolvedValue(orderFixture({
      status: 'diproses',
      agent_id: 10,
      items: [stdItem({ courier: { name: 'Kurir Lama', phone: null, user_id: 22 } })],
    }))
    api.listEligibleCouriers.mockResolvedValue([{ courier_id: 33, user_id: 44, name: 'Kurir Baru' }])
    api.assignCourier.mockResolvedValue(orderFixture({
      status: 'diproses',
      agent_id: 10,
      items: [stdItem({ courier: { name: 'Kurir Baru', phone: null, user_id: 44 } })],
    }))

    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.text()).toContain('orders.currentCourier: Kurir Lama')
    expect(courierOptions(wrapper)).toContain('Kurir Baru')
    expect(changeCourierButton(wrapper)).toBeTruthy()
    await courierSelect(wrapper)!.setValue('c:33')
    await changeCourierButton(wrapper)!.trigger('click')
    await flushPromises()
    expect(api.assignCourier).toHaveBeenCalledWith(12, { courier_id: 33 })
    expect(wrapper.text()).toContain('orders.currentCourier: Kurir Baru')
  })

  it.each(['dikirim', 'terkirim'])('does not offer courier replacement after order status %s', async (status) => {
    authState.user = { id: 11, role: 'koordinator-kurir', agent_id: 10 }
    api.getOrder.mockResolvedValue(orderFixture({
      status,
      agent_id: 10,
      items: [stdItem({ courier: { name: 'Kurir Lama', phone: null, user_id: 22 } })],
    }))
    const wrapper = mountDetail(1)
    await flushPromises()
    expect(api.listEligibleCouriers).not.toHaveBeenCalled()
    expect(changeCourierButton(wrapper)).toBeUndefined()
  })

  it('keeps the order detail with an empty dropdown when the eligible list fails', async () => {
    api.getOrder.mockResolvedValue(orderFixture())
    api.listEligibleCouriers.mockRejectedValueOnce(new Error('offline'))
    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-1')
    expect(wrapper.html()).toContain('orders.errors.courierList')
    expect(courierOptions(wrapper)).toEqual(['orders.chooseCourier'])
    expect(courierSelect(wrapper)?.attributes('disabled')).not.toBeUndefined()
  })

  it('never offers courier assignment for self_sub shipments', async () => {
    api.getOrder.mockResolvedValue(
      orderFixture({
        items: [
          stdItem({ delivery_mode: 'self_sub', self_delivered_by_user_id: 777 }),
        ],
      }),
    )
    api.listEligibleCouriers.mockResolvedValue([{ courier_id: 1, user_id: 11, name: 'Kurir A' }])
    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.html()).toContain('ORD-1')
    expect(courierSelect(wrapper)).toBeUndefined()
    expect(assignButton(wrapper)).toBeUndefined()
    expect(api.listEligibleCouriers).not.toHaveBeenCalled()
  })

  it('fetches each standard shipment independently within one order', async () => {
    api.getOrder.mockResolvedValue(
      orderFixture({
        items: [stdItem({ shipment_id: 12 }), stdItem({ id: 102, shipment_id: 13 })],
      }),
    )
    api.listEligibleCouriers.mockImplementation((shipmentId: number) =>
      Promise.resolve(shipmentId === 12 ? [{ courier_id: 1, user_id: 11, name: 'Kurir A' }] : [{ courier_id: 2, user_id: 44, name: 'SKS B', executor_role: 'sales-kurir-sub' }]),
    )
    const wrapper = mountDetail(1)
    await flushPromises()
    expect(api.listEligibleCouriers).toHaveBeenCalledWith(12)
    expect(api.listEligibleCouriers).toHaveBeenCalledWith(13)
    const selects = wrapper.findAll('select').filter((s) => s.html().includes('orders.chooseCourier'))
    expect(selects).toHaveLength(2)
    const texts = selects.map((s) => s.findAll('option').map((o) => o.text()))
    expect(texts[0]).toContain('Kurir A')
    expect(texts[1]).toContain('SKS B')
  })

  it('same-order refresh keeps the loaded list and discards the stale in-flight request', async () => {
    api.getOrder.mockResolvedValue(orderFixture({ id: 1, order_no: 'ORD-1', agent_id: 10 }))
    const firstCouriers = deferred<EligibleCourier[]>()
    const secondCouriers = deferred<EligibleCourier[]>()
    api.listEligibleCouriers
      .mockImplementationOnce(() => firstCouriers.promise)
      .mockImplementationOnce(() => secondCouriers.promise)

    const wrapper = mountDetail(1)
    await flushPromises()
    expect(api.listEligibleCouriers).toHaveBeenCalledTimes(1)

    // Same-order refresh via the fulfillment-adjust action while the first
    // eligible request is still in flight.
    const openForm = wrapper.findAll('button').find((b) => b.text() === 'orders.changeFulfillment')
    expect(openForm).not.toBeUndefined()
    await openForm!.trigger('click')
    const reason = wrapper.find('input[placeholder="orders.reason"]')
    await reason.setValue('penyesuaian UAT')
    const save = wrapper.findAll('button').find((b) => b.text() === 'orders.save')
    await save!.trigger('click')
    await flushPromises()
    expect(api.getOrder).toHaveBeenCalledTimes(2)
    expect(api.listEligibleCouriers).toHaveBeenCalledTimes(2)

    firstCouriers.resolve([{ courier_id: 1, user_id: 11, name: 'Kurir STALE' }])
    await flushPromises()
    expect(courierOptions(wrapper)).toEqual(['orders.chooseCourier'])

    secondCouriers.resolve([{ courier_id: 2, user_id: 22, name: 'Kurir BARU' }])
    await flushPromises()
    expect(courierOptions(wrapper)).toContain('Kurir BARU')
    expect(courierOptions(wrapper)).not.toContain('Kurir STALE')

    // A further same-order refresh must not refetch the loaded list.
    const reopen = wrapper.findAll('button').find((b) => b.text() === 'orders.changeFulfillment')
    await reopen!.trigger('click')
    await wrapper.find('input[placeholder="orders.reason"]').setValue('cek ulang')
    await wrapper
      .findAll('button')
      .find((b) => b.text() === 'orders.save')!
      .trigger('click')
    await flushPromises()
    expect(api.listEligibleCouriers).toHaveBeenCalledTimes(2)
    expect(courierOptions(wrapper)).toContain('Kurir BARU')
  })

  it('a sales-kurir-sub operates only its assigned standard or owned self_sub work', async () => {
    authState.user = { id: 777, role: 'sales-kurir-sub', agent_id: 10 }
    authState.permissions = [...OFFICE_PERMISSIONS]
    api.getOrder.mockResolvedValue(
      orderFixture({
        items: [
          // Assigned to this SKS → actionable pickup.
          stdItem({ id: 101, product_name: 'Milik SKS', shipment_id: 12, courier: { name: 'SKS', phone: null, user_id: 777 } }),
          // Another courier's shipment → rendered but without any action.
          stdItem({ id: 102, product_name: 'Milik Lain', shipment_id: 13, courier: { name: 'Lain', phone: null, user_id: 888 } }),
          // Own self_sub shipment → actionable pickup.
          stdItem({ id: 103, product_name: 'Self Sub', shipment_id: 14, delivery_mode: 'self_sub', self_delivered_by_user_id: 777, courier: null }),
        ],
      }),
    )
    api.listEligibleCouriers.mockResolvedValue([])
    const wrapper = mountDetail(1)
    await flushPromises()
    // Office dropdowns never render for a sales-kurir-sub viewer.
    expect(courierSelect(wrapper)).toBeUndefined()
    const pickups = wrapper.findAll('button').filter((b) => b.text() === 'orders.pickupAndDeliver')
    expect(pickups).toHaveLength(2)
    expect(wrapper.html()).toContain('Milik Lain')
  })

  it('assigns a profile-less candidate by user id and a regular courier by courier id', async () => {
    api.getOrder.mockResolvedValue(orderFixture({ items: [stdItem({ shipment_id: 12 })] }))
    api.listEligibleCouriers.mockResolvedValue([
      { courier_id: 5, user_id: 55, name: 'Kurir A' },
      { courier_id: null, user_id: 777, name: 'SKS Tanpa Profil', executor_role: 'sales-kurir-sub' },
    ])
    api.assignCourier.mockResolvedValue(orderFixture())
    const wrapper = mountDetail(1)
    await flushPromises()

    const select = courierSelect(wrapper)
    expect(select).not.toBeUndefined()
    await select!.setValue('u:777')
    await assignButton(wrapper)!.trigger('click')
    await flushPromises()
    expect(api.assignCourier).toHaveBeenCalledWith(12, { executor_user_id: 777 })

    await select!.setValue('c:5')
    await assignButton(wrapper)!.trigger('click')
    await flushPromises()
    expect(api.assignCourier).toHaveBeenCalledWith(12, { courier_id: 5 })
  })
})

/* ------------------------------------------------------------------ */
/* PEMENUHAN KURANG on the Admin's Order detail                        */
/* ------------------------------------------------------------------ */

describe('OrderDetailView PEMENUHAN KURANG', () => {
  const shortage = {
    order_no: 'ORD-1', fulfillment_status: 'partial', has_open_shortage: true, open_lines: 1, ordered_qty: 4, handed_over_qty: 2, short_qty: 2,
    last_reported_at: '2026-11-11T03:00:00Z', coordinator: { id: 9, name: 'Koord Rina' }, coordinator_requested_at: null, proofs: [],
    items: [{
      stock_request_item_id: 1, order_item_id: 102, product_name: 'Produk A', variation_label: null, sku: 'SKU-A', unit: null, ordered_qty: 4, handed_over_qty: 2,
      awaiting_receipt_qty: 0, short_qty: 2, reason: 'Produksi baru 2 unit', reported_at: '2026-11-11T03:00:00Z', reported_by: { id: 5, name: 'Gudang Budi' },
      status: 'pending_decision' as const, decision: null,
    }],
  }
  /** Partial shipment: the shipped 2 (101) and the not-yet-handed-over 2 (102) on a courier-online order already `dikirim`. */
  const shippedOrder = (withShortage: boolean) => orderFixture({
    status: 'dikirim',
    reschedule_allowed: true,
    items: [stdItem({ id: 101, status: 'dikirim', fulfilled_quantity: 2 }), stdItem({ id: 102, status: 'diproses', fulfilled_quantity: 2, shipment_id: 13, reschedule_allowed: true })],
    ...(withShortage ? { fulfillment_shortage: shortage } : {}),
  })

  beforeEach(() => {
    vi.clearAllMocks()
    authState.user = { id: 1, role: 'admin', agent_id: 10 }
    authState.permissions = [...OFFICE_PERMISSIONS]
    api.listEligibleCouriers.mockResolvedValue([])
  })

  const rescheduleButtons = (w: VueWrapper) => w.findAll('button').filter((b) => b.text() === 'orders.rescheduleItem')

  it('shows the notification with the per-product detail on the order page', async () => {
    api.getOrder.mockResolvedValue(shippedOrder(true))
    const w = mountDetail(1)
    await flushPromises()
    const panel = w.get('[data-testid="fulfillment-shortage"]')
    expect(panel.text()).toContain('PEMENUHAN KURANG')
    expect(panel.text()).toContain('Produksi baru 2 unit')
    expect(panel.get('[data-testid="shortage-short"]').text()).toBe('2')
  })

  it('shows nothing when Gudang reported no shortage', async () => {
    api.getOrder.mockResolvedValue(shippedOrder(false))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="fulfillment-shortage"]').exists()).toBe(false)
  })

  it('opens the reschedule form for the remainder line only, even though the order already shipped', async () => {
    api.getOrder.mockResolvedValue(shippedOrder(true))
    const w = mountDetail(1)
    await flushPromises()
    // Only the shortage remainder (102) keeps a reschedule control after dispatch; the shipped line (101) has none.
    expect(rescheduleButtons(w)).toHaveLength(1)
    await w.get('[data-testid="shortage-reschedule-102"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="reschedule-date-102"]').exists()).toBe(true)
    expect(w.find('[data-testid="reschedule-date-101"]').exists()).toBe(false)
  })

  it('allows an Admin to reschedule a past-dated historical line with zero fulfilled quantity without claiming fulfillment', async () => {
    api.getOrder.mockResolvedValue(orderFixture({
      reschedule_allowed: true,
      items: [stdItem({ fulfilled_quantity: 0, original_quantity: 1, requested_delivery_date: '2026-11-30', reschedule_allowed: true })],
    }))
    api.rescheduleOrderItem.mockResolvedValue(stdItem({ fulfilled_quantity: 0, requested_delivery_date: '2026-12-10' }))
    const w = mountDetail(1)
    await flushPromises()
    await rescheduleButtons(w)[0].trigger('click')
    await w.get('[data-testid="reschedule-date-101"]').setValue('2026-12-10')
    await w.get('[data-testid="reschedule-reason-101"]').setValue('Jadwal pengiriman baru')
    const save = w.findAll('button').find((button) => button.text() === 'orders.save')
    expect(save?.attributes('disabled')).toBeUndefined()
    await save?.trigger('click')
    await flushPromises()
    expect(api.rescheduleOrderItem).toHaveBeenCalledWith(1, 101, '2026-12-10', 'Jadwal pengiriman baru', undefined)
  })

  it('gates rescheduling per item so an ineligible shipment does not block an eligible line', async () => {
    api.getOrder.mockResolvedValue(orderFixture({
      reschedule_allowed: false,
      items: [
        stdItem({ id: 101, reschedule_allowed: false }),
        stdItem({ id: 102, shipment_id: 13, reschedule_allowed: true }),
      ],
    }))
    const w = mountDetail(1)
    await flushPromises()
    expect(rescheduleButtons(w)).toHaveLength(1)
    await rescheduleButtons(w)[0].trigger('click')
    expect(w.find('[data-testid="reschedule-date-102"]').exists()).toBe(true)
    expect(w.find('[data-testid="reschedule-date-101"]').exists()).toBe(false)
  })

  it('keeps the original window for an order that shipped without a reported shortage', async () => {
    api.getOrder.mockResolvedValue(shippedOrder(false))
    const w = mountDetail(1)
    await flushPromises()
    expect(rescheduleButtons(w)).toHaveLength(0)
  })

  it('checks the cancellation eligibility of the remainder line when the Admin chooses Cancel sisa', async () => {
    api.getOrder.mockResolvedValue(shippedOrder(true))
    api.getCancellationEligibility.mockResolvedValue({ eligible: true, max_quantity: 2, active_quantity: 2 })
    const w = mountDetail(1)
    await flushPromises()
    await w.get('[data-testid="shortage-cancel-102"]').trigger('click')
    await flushPromises()
    expect(api.getCancellationEligibility).toHaveBeenCalledWith(1, 102)
  })
})

describe('OrderDetailView order cancellation', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.listEligibleCouriers.mockResolvedValue([])
  })

  it.each(['admin', 'agen', 'korsal', 'korsal-kurir-sub', 'sales', 'sales-kurir-sub', 'konsumen'])('%s can cancel an eligible order with a normalized reason', async (role) => {
    authState.user = { id: 7, role, agent_id: 10 }
    authState.permissions = role === 'admin' || role === 'agen' ? [...OFFICE_PERMISSIONS] : []
    api.getOrder.mockResolvedValue(orderFixture({ status: 'diterima', items: [] }))
    api.cancelOrder.mockResolvedValue(orderFixture({ status: 'dibatalkan', items: [] }))

    const wrapper = mountDetail(1)
    await flushPromises()
    await wrapper.findAll('button').find((button) => button.text() === 'orders.cancelOrder')!.trigger('click')
    const reason = wrapper.get('textarea')
    await reason.setValue('   ')
    expect((wrapper.findAll('button').find((button) => button.text() === 'orders.confirmCancel')!.element as HTMLButtonElement).disabled).toBe(true)
    await reason.setValue('  Pembeli meminta batal  ')
    await wrapper.findAll('button').find((button) => button.text() === 'orders.confirmCancel')!.trigger('click')
    await flushPromises()

    expect(api.cancelOrder).toHaveBeenCalledWith(1, 'Pembeli meminta batal')
  })

  it('does not show cancellation to roles that cannot call the cancellation route', async () => {
    authState.user = { id: 8, role: 'keuangan', agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({ status: 'diterima', items: [] }))
    const wrapper = mountDetail(1)
    await flushPromises()
    expect(wrapper.findAll('button').some((button) => button.text() === 'orders.cancelOrder')).toBe(false)
  })
})

/* ------------------------------------------------------------------ */
/* UAT-03: the one COD invoice is reachable by Pemesan, Sales, Korsal  */
/* ------------------------------------------------------------------ */

describe('OrderDetailView invoice access', () => {
  const invoiceButton = (w: VueWrapper) => w.findAll('button').find((b) => b.text() === 'orders.invoiceDownload')

  beforeEach(() => {
    vi.clearAllMocks()
    api.listEligibleCouriers.mockResolvedValue([])
    api.downloadInvoice.mockResolvedValue(new Blob(['%PDF'], { type: 'application/pdf' }))
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:x'), revokeObjectURL: vi.fn() }))
  })

  const as = (role: string, flag?: boolean) => {
    authState.user = { id: 7, role, agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture((flag === undefined ? {} : { viewer_can_download_invoice: flag }) as Partial<Order>))
  }

  it.each(['konsumen', 'sales', 'korsal'])('shows the invoice action to a %s when the server says they may', async (role) => {
    as(role, true)
    const w = mountDetail(1)
    await flushPromises()
    expect(invoiceButton(w), role).toBeTruthy()
    await invoiceButton(w)!.trigger('click')
    await flushPromises()
    expect(api.downloadInvoice).toHaveBeenCalledTimes(1)
  })

  it.each(['konsumen', 'sales', 'korsal', 'koordinator-kurir', 'gudang'])('hides it from a %s when the server does not allow it', async (role) => {
    as(role, false)
    const w = mountDetail(1)
    await flushPromises()
    expect(invoiceButton(w), role).toBeUndefined()
  })

  it('keeps the existing Admin action unchanged', async () => {
    as('admin')
    authState.permissions = [...OFFICE_PERMISSIONS]
    const w = mountDetail(1)
    await flushPromises()
    expect(invoiceButton(w)).toBeTruthy()
  })
})

/* ------------------------------------------------------------------ */
/* Payment card + proof form follow the role/server verdict for every  */
/* on-behalf role — korsal-kurir-sub was missing from the role list.   */
/* ------------------------------------------------------------------ */

describe('OrderDetailView payment card for on-behalf roles', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.listEligibleCouriers.mockResolvedValue([])
  })

  it.each(['sales', 'sales-kurir-sub', 'korsal', 'korsal-kurir-sub'])('renders the payment card and the server-approved transfer proof form for %s', async (role) => {
    authState.user = { id: 7, role, agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'bank_transfer', name: 'Transfer Bank', type: 'manual' },
      payment_actions: { can_submit_proof: true, proof_kind: 'bank_transfer' },
    } as Partial<Order>))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="transfer-proof-upload"]').exists(), role).toBe(true)
  })

  it('hides the proof form when the server says the viewer may not submit', async () => {
    authState.user = { id: 7, role: 'korsal-kurir-sub', agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'bank_transfer', name: 'Transfer Bank', type: 'manual' },
      payment_actions: { can_submit_proof: false, proof_kind: null },
    } as Partial<Order>))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="transfer-proof-upload"]').exists()).toBe(false)
  })
})

/* ------------------------------------------------------------------ */
/* Universal payment proof: COD form with no payment transaction yet,  */
/* evidence for an already-recorded (historical) payment.              */
/* ------------------------------------------------------------------ */

describe('OrderDetailView universal payment proof', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    api.listEligibleCouriers.mockResolvedValue([])
  })

  it.each(['konsumen', 'sales', 'sales-kurir-sub', 'korsal', 'korsal-kurir-sub', 'agen'])('COD order without any payment transaction still shows the COD proof form to %s', async (role) => {
    authState.user = { id: 7, role, agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'cod', name: 'COD', type: 'cod' },
      payment_transaction: null,
      payment_actions: { can_submit_proof: true, proof_kind: 'cod', can_attach_evidence: false, evidence_transaction_id: null },
    } as Partial<Order>))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="cod-proof-upload"]').exists(), role).toBe(true)
  })

  it('offers the evidence form for a paid order lacking proof and lists existing evidence', async () => {
    authState.user = { id: 7, role: 'sales', agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'bank_transfer', name: 'Transfer Bank', type: 'manual' },
      payment_actions: { can_submit_proof: false, proof_kind: null, can_attach_evidence: true, evidence_transaction_id: 55 },
    } as Partial<Order>))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="payment-evidence-upload"]').exists()).toBe(true)
    expect(w.find('[data-testid="transfer-proof-upload"]').exists()).toBe(false)
  })

  it('hides the evidence form when the server does not offer it', async () => {
    authState.user = { id: 7, role: 'sales', agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'bank_transfer', name: 'Transfer Bank', type: 'manual' },
      payment_actions: { can_submit_proof: false, proof_kind: null, can_attach_evidence: false, evidence_transaction_id: null },
    } as Partial<Order>))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="payment-evidence-upload"]').exists()).toBe(false)
  })
})

/* ------------------------------------------------------------------ */
/* Keuangan payment verification on the order detail page              */
/* ------------------------------------------------------------------ */

describe('OrderDetailView Keuangan payment verification', () => {
  const finance = () => {
    authState.user = { id: 18, role: 'keuangan', agent_id: 10 }
    authState.permissions = ['finance.payment.verify', 'finance.cod.settle']
  }
  const transfer = (verification: Record<string, unknown> | null, actions: Record<string, unknown>) => orderFixture({
    status: 'diterima',
    payment_status: verification ? 'pending_verification' : 'unpaid',
    payment_method: { code: 'bank_transfer', name: 'Transfer Bank', type: 'manual' },
    payment_transaction: { id: 9, type: 'payment', amount: '35000.00', status: 'pending', bank_transfer_verification: verification },
    payment_actions: actions,
  } as unknown as Partial<Order>)
  const pending = (extra: Record<string, unknown> = {}) => ({
    id: 1, status: 'pending', channel: 'transfer', paid_by: 'konsumen', submitted_amount: '35000.00', proof_url: null, proof_private: false,
    submitted_by: { id: 99, name: 'Konsumen', role: 'konsumen' }, ...extra,
  })

  beforeEach(() => {
    vi.clearAllMocks()
    api.listEligibleCouriers.mockResolvedValue([])
  })

  it('shows Approve/Reject on a Diterima order with a pending proof', async () => {
    finance()
    api.getOrder.mockResolvedValue(transfer(pending(), { can_submit_proof: false, proof_kind: null }))
    const w = mountDetail(1)
    await flushPromises()
    const labels = w.findAll('button').map((b) => b.text())
    expect(labels).toContain('orders.approve')
    expect(labels).toContain('orders.reject')
    expect(w.find('[data-testid="finance-awaiting-proof"]').exists()).toBe(false)
  })

  it('explains that nothing can be verified yet when no proof exists (never a silently missing section)', async () => {
    finance()
    api.getOrder.mockResolvedValue(transfer(null, { can_submit_proof: true, proof_kind: 'bank_transfer' }))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="finance-awaiting-proof"]').exists()).toBe(true)
    // Keuangan never gets the upload form on the order page, even though the server would accept an upload.
    expect(w.find('[data-testid="transfer-proof-upload"]').exists()).toBe(false)
  })

  it('never offers Keuangan any upload form (COD proof, evidence) but keeps it for the orderer roles', async () => {
    finance()
    api.getOrder.mockResolvedValue(orderFixture({
      payment_method: { code: 'cod', name: 'COD', type: 'cod' },
      payment_transaction: null,
      payment_actions: { can_submit_proof: true, proof_kind: 'cod', can_attach_evidence: true, evidence_transaction_id: 5 },
    } as Partial<Order>))
    let w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="cod-proof-upload"]').exists()).toBe(false)
    expect(w.find('[data-testid="payment-evidence-upload"]').exists()).toBe(false)
    expect(w.find('[data-testid="finance-awaiting-cod-proof"]').exists()).toBe(true)
    authState.user = { id: 7, role: 'sales', agent_id: 10 }
    authState.permissions = []
    w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="cod-proof-upload"]').exists()).toBe(true)
    expect(w.find('[data-testid="payment-evidence-upload"]').exists()).toBe(true)
  })

  it('shows the proof viewer to Keuangan when the orderer uploaded a proof', async () => {
    finance()
    api.getOrder.mockResolvedValue(transfer(pending({ proof_url: '/api/v1/payment-proofs/5', proof_private: true }), { can_submit_proof: false, proof_kind: null }))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.text()).toContain('orders.viewTransferProof')
  })

  it('does not show the awaiting-proof notice to a non-verifier', async () => {
    authState.user = { id: 7, role: 'sales', agent_id: 10 }
    authState.permissions = []
    api.getOrder.mockResolvedValue(transfer(null, { can_submit_proof: true, proof_kind: 'bank_transfer' }))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="finance-awaiting-proof"]').exists()).toBe(false)
  })

  it('disables Approve (the server would answer 403) when the verifier submitted the proof, but still allows Reject', async () => {
    finance()
    api.getOrder.mockResolvedValue(transfer(pending({ submitted_by: { id: 18, name: 'Andre', role: 'keuangan' } }), { can_submit_proof: false, proof_kind: null }))
    const w = mountDetail(1)
    await flushPromises()
    expect(w.find('[data-testid="finance-own-submission"]').exists()).toBe(true)
    const approve = w.findAll('button').find((b) => b.text() === 'orders.approve')!
    const reject = w.findAll('button').find((b) => b.text() === 'orders.reject')!
    expect(approve.attributes('disabled')).toBeDefined()
    expect(reject.attributes('disabled')).toBeUndefined()
  })
})
