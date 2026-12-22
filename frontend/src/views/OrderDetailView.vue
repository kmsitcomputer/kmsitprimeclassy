<script setup lang="ts">
import { ref, reactive, computed, nextTick, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ShopLayout from '@/layouts/ShopLayout.vue'
import AppButton from '@/components/ui/AppButton.vue'
import PrimeFileUpload from '@/components/ui/PrimeFileUpload.vue'
import ConsentPanel from '@/components/dashboard/ConsentPanel.vue'
import RefundRecipientPanel from '@/components/dashboard/RefundRecipientPanel.vue'
import OrderPaymentTools from '@/components/orders/OrderPaymentTools.vue'
import FulfillmentShortagePanel from '@/components/orders/FulfillmentShortagePanel.vue'
import OrderRefundLedgerPanel from '@/components/orders/OrderRefundLedgerPanel.vue'
import OrderItemReceiptsPanel from '@/components/orders/OrderItemReceiptsPanel.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { getOrder, cancelOrder, submitBankTransferProof, attachPaymentEvidence, updateOrderStatus } from '@/api/orders'
import { verifyBankTransfer, markCodPayment, submitCodPaymentProof, confirmCodPayment, requestDpSettlement } from '@/api/payments'
import { updateShipmentStatus, assignCourier, adminMarkOrderDelivered } from '@/api/shipments'
import { listEligibleCouriers, type EligibleCourier } from '@/api/dispatch'
import { recordDeliveryVerification } from '@/api/deliveries'
import { adjustItemFulfillment, rescheduleOrderItem, addOrderItem, getCancellationEligibility, cancelUndeliveredQuantity } from '@/api/orderAdjustments'
import { downloadInvoice } from '@/api/invoice'
import { listProducts } from '@/api/catalog'
import {
  clearPendingAddLine,
  isAmbiguousAddLineFailure,
  loadPendingAddLine,
  newAddLineSubmission,
  normalizeAddLinePayload,
  savePendingAddLine,
  type PendingAddLine,
} from '@/utils/addLineSubmission'
import type { AddOrderItemPayload } from '@/api/orderAdjustments'
import { requestReturn } from '@/api/returns'
import { useAuthStore } from '@/stores/auth'
import type { DeliveryVerificationOutcome, Order, OrderItem, Product } from '@/api/types'
import { formatRupiah, formatDate, orderStatusLabel, paymentStatusLabel } from '@/utils/format'
import { secureUuid } from '@/utils/uuid'
import { ApiError } from '@/api/client'
import ProtectedFileViewer from '@/components/ui/ProtectedFileViewer.vue'
import MapLibreMapView from '@/components/maps/MapLibreMapView.vue'

const props = defineProps<{ id: number }>()
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const order = ref<Order | null>(null)
const loading = ref(true)
/** Order-detail load failure (safe, displayable message) — set when getOrder() rejects. */
const orderError = ref<string | null>(null)
const cancelling = ref(false)
const cancelReason = ref('')
const showCancelForm = ref(false)
const cancelError = ref<string | null>(null)

const proofFile = ref<File | null>(null)
// Shared transport state for the evidence uploads below (Universal Upload Standard): real axios
// progress + safe cancellation. Uploading evidence is never approval — verification stays server-side.
const uploadProgress = ref<number | null>(null)
let uploadAbort: AbortController | null = null
function beginUpload() {
  uploadAbort = new AbortController()
  uploadProgress.value = null
  return { signal: uploadAbort.signal, onProgress: (p: number) => { uploadProgress.value = p } }
}
function cancelUpload() {
  uploadAbort?.abort()
}
function isUploadCancelled(e: unknown): boolean {
  return (e as { code?: string } | null)?.code === 'ERR_CANCELED'
}
const uploadingProof = ref(false)
const paymentActionError = ref<string | null>(null)
const verifying = ref(false)
const codUpdating = ref(false)
const rejectionReason = ref('')
/** Finance: money actually received (blank = confirm the submitted nominal) and why it differs. */
const verifiedAmountInput = ref('')
const adjustmentReason = ref('')
/** Pembayar — who actually supplied the money (Konsumen by default; Sales/Korsal only when they paid). */
const paidBy = ref<'konsumen' | 'sales' | 'korsal'>('konsumen')
const paidByOptions = computed(() => {
  const role = auth.user?.role
  const opts: { value: 'konsumen' | 'sales' | 'korsal'; label: string }[] = [{ value: 'konsumen', label: 'Konsumen' }]
  if (role === 'sales' || role === 'sales-kurir-sub') opts.push({ value: 'sales', label: 'Sales' })
  if (role === 'korsal' || role === 'korsal-kurir-sub') opts.push({ value: 'korsal', label: 'Korsal' })
  return opts
})
const paidByLabel = (v?: string | null) => ({ konsumen: 'Konsumen', sales: 'Sales', korsal: 'Korsal' } as Record<string, string>)[v ?? ''] ?? '-'
const roleLabel = (r?: string | null) => ({ konsumen: 'Konsumen', sales: 'Sales', 'sales-kurir-sub': 'Sales', korsal: 'Korsal', keuangan: 'Keuangan', admin: 'Admin', agen: 'Agen', super_admin: 'Super Admin' } as Record<string, string>)[r ?? ''] ?? (r ?? '')

/**
 * REMEDIATION R-1 — lifecycle + stale-response protection.
 * Vue reuses this component when navigating order A → order B (props.id changes,
 * onMounted does NOT refire), so the courier-assignment state must reset per order
 * and a late response for A must never overwrite B. orderLoadSeq is the guard:
 * every load() mints a new sequence number and any response whose seq is stale
 * is discarded before touching reactive state.
 */
let orderLoadSeq = 0

function resetCourierAssignmentState() {
  for (const key of Object.keys(eligibleCouriersByShipment)) delete eligibleCouriersByShipment[key as unknown as number]
  for (const key of Object.keys(eligibleCouriersLoaded)) delete eligibleCouriersLoaded[key as unknown as number]
  courierListError.value = null
  assignCourierError.value = null
  for (const key of Object.keys(assignTargets)) delete assignTargets[key as unknown as number]
}

async function load(orderId: number = props.id) {
  const seq = ++orderLoadSeq
  // A new order id invalidates the previous order's detail BEFORE fetching, so
  // branch-A data can never render while branch-B loads (or fails to load).
  // Same-order refreshes (payment/shipment/verification actions) keep the loaded
  // order and courier list.
  const isNewOrder = orderId !== order.value?.id
  if (isNewOrder) {
    order.value = null
    resetCourierAssignmentState()
  }
  orderError.value = null
  loading.value = true
  try {
    const fetched = await getOrder(orderId)
    if (seq !== orderLoadSeq) return
    order.value = fetched
  } catch (e) {
    // A handled failure: the (already cleared, for a new order) detail stays
    // empty and a safe message renders instead of an unhandled rejection.
    if (seq !== orderLoadSeq) return
    orderError.value = e instanceof ApiError ? e.message : t('orders.errors.loadOrder')
    return
  } finally {
    if (seq === orderLoadSeq) loading.value = false
  }
  if (seq !== orderLoadSeq) return
  // The per-shipment eligible-courier lists need the loaded items (shipment ids +
  // delivery modes), so they load only after the order detail succeeds.
  await loadAssignableCouriers(seq)
}

// load() never rejects (getOrder/courier-list failures are caught above), so
// neither onMounted nor the props.id watcher can produce an unhandled rejection.
onMounted(() => {
  void load()
})

// R-1: props.id change (A → B without browser reload) reloads the new order detail.
watch(
  () => props.id,
  (newId, oldId) => {
    if (newId !== oldId) void load(newId)
  },
)

/* ---------- Payment verification/settlement — Keuangan's authority (separation of duties), super_admin override.
   Admin/agen may submit proof and view status but must never settle it (backend routes are super_admin,keuangan only). */
/** IMP-001: Korsal/Sales may submit a proof on behalf of an in-scope konsumen — the backend (OrderPolicy::payOnBehalf) decides. */
const canPayOnBehalf = computed(() => ['korsal', 'korsal-kurir-sub', 'sales', 'sales-kurir-sub'].includes(auth.user?.role ?? ''))
const canSubmitTransferProof = computed(() => auth.isKonsumen || canPayOnBehalf.value || ['agen', 'admin', 'keuangan', 'super_admin'].includes(auth.user?.role ?? ''))
/**
 * Proof-upload forms follow the SERVER verdict (`payment_actions`, the same policy the endpoints enforce) so the
 * form can never be offered where the API would refuse, nor hidden where it would accept. Responses without the
 * key (older servers) fall back to the previous client-side rule.
 */
/** Keuangan verifies and views proofs on the order page; it never uploads them here (Owner, 2026-12-22). Backend authority is unchanged. */
const isKeuangan = computed(() => auth.user?.role === 'keuangan')
const showTransferProofForm = computed(() => {
  const o = order.value
  if (!o || isKeuangan.value) return false
  if (o.payment_actions) return o.payment_actions.can_submit_proof && o.payment_actions.proof_kind === 'bank_transfer'
  const v = o.payment_transaction?.bank_transfer_verification
  return !v || (v.status === 'rejected' && canSubmitTransferProof.value)
})
const showCodProofForm = computed(() => {
  const o = order.value
  if (!o || isKeuangan.value) return false
  if (o.payment_actions) return o.payment_actions.can_submit_proof && o.payment_actions.proof_kind === 'cod'
  return (auth.isKonsumen || canPayOnBehalf.value) && o.payment_status !== 'paid'
})
/** Sales/Korsal are NOT payment approvers: only super_admin / Keuangan verify (backend re-enforces). */
const canVerifyBankTransfer = computed(() => auth.user?.role === 'super_admin' || auth.can('finance.payment.verify'))
/** Business rule (docs/05 §29): whoever submitted or received the payment cannot approve it (the server refuses with 403). */
const ownSubmission = computed(() => {
  const v = order.value?.payment_transaction?.bank_transfer_verification
  const me = auth.user?.id
  if (!v || me == null) return false
  return v.submitted_by?.id === me || v.cash_received_by?.id === me
})
const canSettleCod = computed(() => auth.user?.role === 'super_admin' || auth.can('finance.cod.settle'))
/** UAT-008: COD proof approve/reject is part of the scoped verification path (unlike the direct paid/unpaid toggle above, which stays Keuangan-only). */
const canConfirmCodProof = computed(() => auth.user?.role === 'super_admin' || auth.can('finance.cod.settle'))
const canRequestDpSettlement = computed(() => auth.user?.role === 'super_admin' || auth.can('finance.dp.settle'))

/**
 * "Minta Pelunasan" is only offered once the DP itself is actually
 * verified (never while its proof is still pending) and there's a real
 * balance left — mirrors PaymentService::requestSettlement's own guard
 * (remaining_amount > 0) plus the extra "not mid-review" check the backend
 * doesn't need but the UI does, so Keuangan can't fire two settlement
 * requests back-to-back before the first is resolved.
 */
const canOfferDpSettlement = computed(() => {
  if (!order.value || !canRequestDpSettlement.value) return false
  if (order.value.payment_method?.code !== 'down_payment') return false
  if (order.value.payment_status !== 'partially_paid') return false
  const verification = order.value.payment_transaction?.bank_transfer_verification
  return !verification || verification.status === 'verified'
})
const requestingSettlement = ref(false)

function additionalPaymentStatusLabel(status: string): string {
  const map: Record<string, string> = {
    pending: t('orders.additionalPaymentStatus.pending'),
    paid: t('orders.additionalPaymentStatus.paid'),
    failed: t('orders.additionalPaymentStatus.failed'),
  }
  return map[status] ?? status
}
function refundStatusLabel(status: string): string {
  const map: Record<string, string> = {
    pending: t('orders.refundStatus.pending'),
    processed: t('orders.refundStatus.processed'),
    failed: t('orders.refundStatus.failed'),
  }
  return map[status] ?? status
}

async function requestSettlement() {
  if (!order.value) return
  requestingSettlement.value = true
  paymentActionError.value = null
  try {
    order.value = (await requestDpSettlement(order.value.id)).order
  } catch (e) {
    paymentActionError.value = e instanceof ApiError ? e.message : t('orders.errors.requestSettlement')
  } finally {
    requestingSettlement.value = false
  }
}

/* ---------- Office: advance the order out of 'diterima' into 'diproses' ---------- */
const canManageStatus = computed(() => auth.can('orders.manage.status'))
const processingOrder = ref(false)
const processOrderError = ref<string | null>(null)

async function processOrder() {
  if (!order.value) return
  processingOrder.value = true
  processOrderError.value = null
  try {
    order.value = await updateOrderStatus(order.value.id, 'diproses')
  } catch (e) {
    processOrderError.value = e instanceof ApiError ? e.message : 'Gagal memproses pesanan.'
  } finally {
    processingOrder.value = false
  }
}

/* ---------- Map: only for admin/agen/kurir, only when shipping used "Kurir Online" (openroute) ---------- */
const canSeeDeliveryMap = computed(() => auth.can('orders.manage.shipment'))
const showDeliveryMap = computed(
  () => canSeeDeliveryMap.value && order.value?.shipping_provider === 'openroute' && !!order.value?.latitude && !!order.value?.longitude,
)
const deliveryLat = computed(() => Number(order.value?.latitude))
const deliveryLng = computed(() => Number(order.value?.longitude))
const openStreetMapUrl = computed(() => {
  if (!order.value?.latitude || !order.value?.longitude) return ''
  return `https://www.openstreetmap.org/?mlat=${order.value.latitude}&mlon=${order.value.longitude}#map=17/${order.value.latitude}/${order.value.longitude}`
})

/* ---------- Shipment status: kurir picks up (diproses -> dikirim), then delivers with proof (dikirim -> terkirim) ---------- */
const canManageShipment = computed(() => auth.can('orders.manage.shipment'))
const shipmentBusy = ref<number | null>(null)
const shipmentError = ref<string | null>(null)
const deliveryProofFiles = reactive<Record<number, File | null>>({})

/** One action row per distinct shipment, never per item — several items can share one shipment. */
const shipmentGroups = computed(() => {
  if (!order.value) return []
  const groups = new Map<
    number,
    { shipmentId: number; status: string; productNames: string[]; courierUserId: number | null; courierName: string | null; deliveryMode: string | null; selfDeliveredByUserId: number | null }
  >()
  for (const item of order.value.items ?? []) {
    if (!item.shipment_id || !['diterima', 'diproses', 'dikirim'].includes(item.status)) continue
    const existing = groups.get(item.shipment_id)
    if (existing) {
      existing.productNames.push(item.product_name)
    } else {
      groups.set(item.shipment_id, {
        shipmentId: item.shipment_id,
        status: item.status,
        productNames: [item.product_name],
        courierUserId: item.courier?.user_id ?? null,
        courierName: item.courier?.name ?? null,
        deliveryMode: item.delivery_mode ?? null,
        selfDeliveredByUserId: item.self_delivered_by_user_id ?? null,
      })
    }
  }
  return Array.from(groups.values())
})

const isSubRole = computed(() => auth.user?.role === 'sales-kurir-sub')

function isSelfSubGroup(group: { deliveryMode: string | null }): boolean {
  return group.deliveryMode === 'self_sub'
}

/** A kurir must never see another kurir's already-picked-up shipment rendered as actionable — office roles still can. */
function shipmentActionableByViewer(group: { courierUserId: number | null }): boolean {
  if (auth.user?.role === 'koordinator-kurir') return group.courierUserId === auth.user.id
  if (auth.user?.role !== 'kurir') return true
  return group.courierUserId === null || group.courierUserId === auth.user?.id
}

/**
 * R-03 UX gating (the backend stays authoritative): a self_sub shipment is operated ONLY by its
 * recorded Sales-Kurir-Sub owner; a standard shipment assigned to a Sales-Kurir-Sub executor is
 * operated ONLY by that assignee (mirrors ShipmentPolicy::updateStatus + CourierService —
 * unassigned or another courier's standard work is never actionable for them, no self-claim).
 */
function canOperateShipmentGroup(group: { deliveryMode: string | null; selfDeliveredByUserId: number | null; courierUserId: number | null }): boolean {
  if (!canManageShipment.value) return false
  if (isSelfSubGroup(group)) {
    return isSubRole.value && auth.user?.id === group.selfDeliveredByUserId
  }
  if (isSubRole.value) return auth.user?.id === group.courierUserId && group.courierUserId !== null
  return shipmentActionableByViewer(group)
}

/**
 * Every shipment eligible for a thermal receipt — unlike shipmentGroups
 * above (which drops out once 'terkirim', since there's no more pickup/
 * deliver action left to take), a receipt must stay printable/reprintable
 * even after delivery. A kurir only sees this for shipments actually
 * assigned to them; a Sales-Kurir-Sub only for their own self_sub shipments
 * (mirrors ShipmentPolicy::printReceipt server-side).
 */
const printableShipmentGroups = computed(() => {
  if (!order.value) return []
  const groups = new Map<
    number,
    {
      shipmentId: number
      productNames: string[]
      courierUserId: number | null
      deliveryMode: string | null
      selfDeliveredByUserId: number | null
      // UAT-005 LOCKED: the shipment IS the delivery-date unit, so its row must show the date.
      // Read from the server-derived map (OrderResource.shipment_delivery_dates) — never computed
      // here from the first item, so a shipment whose items disagree shows no date instead of a guess.
      deliveryDate: string | null
    }
  >()
  for (const item of order.value.items ?? []) {
    if (!item.shipment_id || ['diterima', 'dibatalkan'].includes(item.status)) continue
    const existing = groups.get(item.shipment_id)
    if (existing) {
      existing.productNames.push(item.product_name)
    } else {
      groups.set(item.shipment_id, {
        shipmentId: item.shipment_id,
        productNames: [item.product_name],
        courierUserId: item.courier?.user_id ?? null,
        deliveryMode: item.delivery_mode ?? null,
        selfDeliveredByUserId: item.self_delivered_by_user_id ?? null,
        deliveryDate: order.value.shipment_delivery_dates?.[String(item.shipment_id)]?.delivery_date ?? null,
      })
    }
  }
  return Array.from(groups.values()).filter((g) => {
    if (isSelfSubGroup(g)) {
      // Mirrors ShipmentPolicy::printReceipt: the owning Sales-Kurir-Sub, super_admin, and the
      // same-Agent agen/admin may print a self_sub receipt; a normal Kurir may not.
      if (['super_admin', 'agen', 'admin'].includes(auth.user?.role ?? '')) return true
      return isSubRole.value && auth.user?.id === g.selfDeliveredByUserId
    }
    // A Sales-Kurir-Sub prints only the standard shipment explicitly assigned to them
    // (mirrors ShipmentPolicy::printReceipt's courier-ownership rule).
    if (isSubRole.value) return auth.user?.id === g.courierUserId && g.courierUserId !== null
    if (['kurir', 'koordinator-kurir'].includes(auth.user?.role ?? '')) return g.courierUserId === auth.user?.id
    return true
  })
})

function openReceipt(shipmentId: number) {
  const target = router.resolve({ name: 'shipment-receipt-print', params: { id: shipmentId } })
  window.open(target.href, '_blank')
}

/* IMP-002 invoice — order-level PDF. Pemesan (any role buying for themselves), same-branch financial
 * roles (super_admin/agen/admin/keuangan) and the Sales/Korsal in scope, per OrderPolicy::viewInvoice. The owner
 * half uses the server-derived capability (A1-15): konsumen_id is never
 * serialized, so previously the consumer button was permanently hidden. */
const canDownloadInvoice = computed(() => {
  if (!order.value) return false
  const role = auth.user?.role
  // Office roles: unchanged. Everyone else (Pemesan, Sales, Korsal in scope) follows the SERVER capability, which is
  // derived from the same rule the download endpoint enforces (OrderPolicy::viewInvoice) — never a client-side role list.
  if (['super_admin', 'agen', 'admin', 'keuangan'].includes(role ?? '')) return true
  return order.value.viewer_can_download_invoice === true
})
const invoiceBusy = ref(false)

async function downloadInvoicePdf() {
  if (!order.value) return
  invoiceBusy.value = true
  try {
    const blob = await downloadInvoice(order.value.id)
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `invoice-${order.value.order_no}.pdf`
    a.click()
    URL.revokeObjectURL(url)
  } catch (e) {
    shipmentError.value = e instanceof ApiError ? e.message : t('orders.errors.invoiceDownload')
  } finally {
    invoiceBusy.value = false
  }
}

async function pickupShipment(shipmentId: number) {
  shipmentBusy.value = shipmentId
  shipmentError.value = null
  try {
    const updated = await updateShipmentStatus(shipmentId, 'dikirim')
    if (auth.user?.role === 'koordinator-kurir') await load()
    else order.value = updated
  } catch (e) {
    shipmentError.value = e instanceof ApiError ? e.message : t('orders.errors.shipmentStatus')
  } finally {
    shipmentBusy.value = null
  }
}

async function deliverShipment(shipmentId: number) {
  const proof = deliveryProofFiles[shipmentId]
  if (!proof) return
  shipmentBusy.value = shipmentId
  shipmentError.value = null
  try {
    const updated = await updateShipmentStatus(shipmentId, 'terkirim', proof, beginUpload())
    if (auth.user?.role === 'koordinator-kurir') await load()
    else order.value = updated
  } catch (e) {
    shipmentError.value = isUploadCancelled(e) ? 'Upload dibatalkan.' : e instanceof ApiError ? e.message : t('orders.errors.delivered')
  } finally {
    shipmentBusy.value = null
  }
}

/* ---------- Admin: final delivery verification (append-only, R-03) ---------- */
const canVerifyDelivery = computed(() => ['super_admin', 'admin'].includes(auth.user?.role ?? ''))
const verificationBusy = ref<number | null>(null)
const verificationError = ref<string | null>(null)
const verificationForms = reactive<Record<number, { outcome: DeliveryVerificationOutcome; note: string }>>({})
/**
 * The idempotency key for the CURRENT logical verification action per shipment. It is retained
 * across a failed/unknown-result retry (so the backend replays instead of duplicating history) and
 * only replaced after a success — a fresh key means a new intentional action.
 */
const verificationKeys = reactive<Record<number, string>>({})

function keyFor(shipmentId: number) {
  if (!verificationKeys[shipmentId]) verificationKeys[shipmentId] = secureUuid()
  return verificationKeys[shipmentId]
}

/** Guarantees a writable default form for a shipment — safe to call from v-model getters. */
function formFor(shipmentId: number) {
  if (!verificationForms[shipmentId]) verificationForms[shipmentId] = { outcome: 'received', note: '' }
  return verificationForms[shipmentId]
}

/** Shipments whose items have actually been delivered — the only ones eligible for verification. */
const deliveredShipmentGroups = computed(() => {
  if (!order.value) return []
  const groups = new Map<number, { shipmentId: number; productNames: string[] }>()
  for (const item of order.value.items ?? []) {
    if (!item.shipment_id || !['terkirim', 'pengembalian', 'kembali'].includes(item.status)) continue
    const existing = groups.get(item.shipment_id)
    if (existing) existing.productNames.push(item.product_name)
    else groups.set(item.shipment_id, { shipmentId: item.shipment_id, productNames: [item.product_name] })
  }
  return Array.from(groups.values())
})

function latestVerification(shipmentId: number) {
  const rows = (order.value?.delivery_verifications ?? []).filter((v) => v.shipment_id === shipmentId)
  return rows.length ? rows[rows.length - 1] : null
}

function verificationOutcomeLabel(outcome: string): string {
  const map: Record<string, string> = {
    received: t('orders.verification.received'),
    not_received: t('orders.verification.notReceived'),
    return: t('orders.verification.return'),
  }
  return map[outcome] ?? outcome
}

async function submitVerification(shipmentId: number) {
  const form = verificationForms[shipmentId]
  if (!form) return
  verificationBusy.value = shipmentId
  verificationError.value = null
  try {
    await recordDeliveryVerification(shipmentId, form.outcome, form.note || null, keyFor(shipmentId))
    delete verificationKeys[shipmentId]
    await load()
  } catch (e) {
    verificationError.value = e instanceof ApiError ? e.message : t('orders.errors.verification')
  } finally {
    verificationBusy.value = null
  }
}

/* ---------- Office: proactively assign/reassign a courier to a shipment (a kurir otherwise self-assigns via pickupShipment) ---------- */
// REM-003 + Owner decision 2026-12-21: the Koordinator Kurir and the Admin of the branch assign Kurir Toko —
// the API refuses every other role, so the assignment control and its eligible-courier fetch are shown/performed
// for them only. (Name kept: it gates exactly the assignment UI.)
const isOfficeRole = computed(() => ['koordinator-kurir', 'admin'].includes(auth.user?.role ?? ''))

/* ---------- Admin: record Diproses -> Terkirim (one atomic server action) ---------- */
const canAdminMarkDelivered = computed(() =>
  auth.user?.role === 'admin' && !!order.value && ['diproses', 'dikirim'].includes(order.value.status))
/** Business "today" in Asia/Jakarta, YYYY-MM-DD — the form can never pick a future day. */
const jakartaToday = () => new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Jakarta' })
const deliveredOn = ref('')
const deliveredCourierKey = ref('')
const markingDelivered = ref(false)
const markDeliveredError = ref<string | null>(null)
/** Candidates for the standard (non-self_sub) shipments of this order; self_sub keeps its own executor. */
const deliveredCourierCandidates = computed(() => {
  const seen = new Map<string, EligibleCourier>()
  for (const item of order.value?.items ?? []) {
    if (!item.shipment_id || (item.delivery_mode ?? null) === 'self_sub') continue
    for (const c of eligibleCouriersByShipment[item.shipment_id] ?? []) seen.set(eligibleCandidateKey(c), c)
  }
  return [...seen.values()]
})
const deliveredNeedsCourier = computed(() =>
  (order.value?.items ?? []).some((i) => i.shipment_id && (i.delivery_mode ?? null) !== 'self_sub' && ['diproses', 'diterima'].includes(i.status)))
async function submitAdminMarkDelivered() {
  if (!order.value || !deliveredOn.value) return
  const candidate = deliveredCourierCandidates.value.find((c) => eligibleCandidateKey(c) === deliveredCourierKey.value)
  if (deliveredNeedsCourier.value && !candidate) { markDeliveredError.value = 'Pilih kurir yang mengirim pesanan ini.'; return }
  markingDelivered.value = true
  markDeliveredError.value = null
  try {
    order.value = await adminMarkOrderDelivered(order.value.id, {
      delivered_on: deliveredOn.value,
      ...(candidate ? (candidate.courier_id !== null ? { courier_id: candidate.courier_id } : { executor_user_id: candidate.user_id ?? undefined }) : {}),
    })
    void load()
  } catch (e) {
    markDeliveredError.value = e instanceof ApiError ? e.message : 'Gagal mencatat pengiriman.'
  } finally {
    markingDelivered.value = false
  }
}
/** R-04: operational roles (gudang/kurir) receive no financial projection — hide money UI for them. */
const seesFinancials = computed(() => ['super_admin', 'agen', 'admin', 'keuangan', 'konsumen', 'sales', 'sales-kurir-sub', 'korsal', 'korsal-kurir-sub'].includes(auth.user?.role ?? ''))
/**
 * Refund ledger (RefundLedgerController) is a money-out control: super_admin/agen/admin/keuangan only.
 * `seesFinancials` also covers konsumen/sales, so it cannot be reused here.
 */
const canSeeRefundLedger = computed(() => ['super_admin', 'agen', 'admin', 'keuangan'].includes(auth.user?.role ?? ''))
/** REM-07 per-item receiving is admin-only (or super_admin) in the backend's itemReceiptAuthorized. */
const canRecordItemReceipts = computed(() => ['super_admin', 'admin'].includes(auth.user?.role ?? ''))
const assignTargets = reactive<Record<number, string | null>>({})
const assigningCourierId = ref<number | null>(null)
const assignCourierError = ref<string | null>(null)
/**
 * CR-SALES-KURIR-SUB-DELIVERY-001: the assignment dropdown offers ONLY couriers the
 * backend will actually accept for the shipment being viewed — per-shipment eligible
 * candidates (branch kurir/koordinator-kurir + the Sales-Kurir-Sub executors eligible
 * for THIS order), never the whole branch roster. GET /shipments/{id}/eligible-couriers
 * scopes server-side per shipment (the branch derives from the order itself, so no
 * branch param is ever sent — the FIX-422 super_admin branch-scope remediation holds
 * structurally); CourierService::assignCourier re-validates on write. A self_sub
 * shipment lists no Sales-Kurir-Sub candidate and keeps no dropdown at all.
 */
const eligibleCouriersByShipment = reactive<Record<number, EligibleCourier[]>>({})
const eligibleCouriersLoaded = reactive<Record<number, boolean>>({})
const courierListError = ref<string | null>(null)

function eligibleCouriersFor(shipmentId: number): EligibleCourier[] {
  return eligibleCouriersByShipment[shipmentId] ?? []
}

/** Stable select key: a Courier row id, or the user id for a profile-less candidate. */
function eligibleCandidateKey(c: EligibleCourier): string {
  return c.courier_id !== null ? `c:${c.courier_id}` : `u:${c.user_id}`
}

async function loadAssignableCouriers(seq: number = orderLoadSeq) {
  if (!isOfficeRole.value || !order.value || !['diterima', 'diproses'].includes(order.value.status)) return
  // One fetch per standard, actionable shipment group — an already-loaded
  // shipment is never refetched (same-order refreshes keep their lists), and a
  // late response for a previous order is discarded via the load sequence.
  const targets = new Set<number>()
  for (const item of order.value.items ?? []) {
    if (!item.shipment_id || !['diterima', 'diproses'].includes(item.status)) continue
    if ((item.delivery_mode ?? null) === 'self_sub') continue
    if (!eligibleCouriersLoaded[item.shipment_id]) targets.add(item.shipment_id)
  }
  await Promise.all([...targets].map(async (shipmentId) => {
    try {
      const rows = await listEligibleCouriers(shipmentId)
      if (seq !== orderLoadSeq) return
      // A newer order load cleared this map mid-flight — its reset wins.
      if (!order.value) return
      eligibleCouriersByShipment[shipmentId] = rows
      eligibleCouriersLoaded[shipmentId] = true
    } catch {
      if (seq !== orderLoadSeq) return
      // Separate failure path: the order detail above already rendered — a courier-list
      // failure leaves that shipment's dropdown empty instead of breaking the page.
      // Not marked loaded, so a later refresh may still recover.
      if (!eligibleCouriersByShipment[shipmentId]?.length) courierListError.value = t('orders.errors.courierList')
    }
  }))
}

async function submitAssignCourier(shipmentId: number) {
  const key = assignTargets[shipmentId]
  if (!key) return
  const candidate = eligibleCouriersFor(shipmentId).find((c) => eligibleCandidateKey(c) === key)
  if (!candidate) return
  assigningCourierId.value = shipmentId
  assignCourierError.value = null
  try {
    if (candidate.courier_id !== null) {
      order.value = await assignCourier(shipmentId, { courier_id: candidate.courier_id })
    } else if (candidate.user_id !== null) {
      // A profile-less eligible Sales-Kurir-Sub is assigned by user id; the backend
      // resolves the Courier profile on this write path (never on GET).
      order.value = await assignCourier(shipmentId, { executor_user_id: candidate.user_id })
    } else {
      return
    }
  } catch (e) {
    assignCourierError.value = e instanceof ApiError ? e.message : t('orders.errors.assignCourier')
  } finally {
    assigningCourierId.value = null
  }
}

/* ---------- COD payment proof: konsumen uploads photo, requests Admin mark it paid ---------- */
const codProofFile = ref<File | null>(null)
const codAmount = ref<number | null>(null) // REM-004: nominal handed to the courier (blank = whole open amount)
const submittingCodProof = ref(false)
const confirmingCodProof = ref(false)
const codRejectionReason = ref('')

async function uploadCodProof() {
  if (!codProofFile.value) return
  submittingCodProof.value = true
  paymentActionError.value = null
  try {
    await submitCodPaymentProof(props.id, codProofFile.value, paidBy.value, beginUpload(), codAmount.value ?? undefined)
    codAmount.value = null
    await load()
  } catch (e) {
    paymentActionError.value = isUploadCancelled(e) ? 'Upload dibatalkan.' : e instanceof ApiError ? e.message : t('orders.errors.codProofUpload')
  } finally {
    submittingCodProof.value = false
  }
}

async function actOnCodProof(proofId: number, confirmed: boolean) {
  confirmingCodProof.value = true
  paymentActionError.value = null
  try {
    order.value = await confirmCodPayment(proofId, confirmed, confirmed ? undefined : codRejectionReason.value)
  } catch (e) {
    paymentActionError.value = e instanceof ApiError ? e.message : t('orders.errors.codConfirm')
  } finally {
    confirmingCodProof.value = false
  }
}

async function submitCancel() {
  const reason = cancelReason.value.trim()
  if (!reason || reason.length > 255) return
  cancelling.value = true
  cancelError.value = null
  try {
    order.value = await cancelOrder(props.id, reason)
    showCancelForm.value = false
  } catch (e) {
    cancelError.value = e instanceof ApiError ? e.message : t('orders.errors.cancel')
  } finally {
    cancelling.value = false
  }
}

/* ---------- Evidence for a payment that is already recorded as paid (historical/imported): never changes money ---------- */
const evidenceFile = ref<File | null>(null)
const uploadingEvidence = ref(false)
const showEvidenceForm = computed(() => !isKeuangan.value && !!order.value?.payment_actions?.can_attach_evidence)
async function uploadEvidence() {
  if (!evidenceFile.value || !order.value) return
  uploadingEvidence.value = true
  paymentActionError.value = null
  try {
    await attachPaymentEvidence(props.id, evidenceFile.value, order.value.payment_actions?.evidence_transaction_id ?? null, beginUpload())
    evidenceFile.value = null
    await load()
  } catch (e) {
    paymentActionError.value = isUploadCancelled(e) ? 'Upload dibatalkan.' : e instanceof ApiError ? e.message : t('orders.paymentEvidenceError')
  } finally {
    uploadingEvidence.value = false
  }
}

async function uploadProof() {
  if (!proofFile.value) return
  uploadingProof.value = true
  paymentActionError.value = null
  try {
    await submitBankTransferProof(props.id, proofFile.value, paidBy.value, beginUpload())
    await load()
  } catch (e) {
    paymentActionError.value = isUploadCancelled(e) ? 'Upload dibatalkan.' : e instanceof ApiError ? e.message : t('orders.errors.transferProofUpload')
  } finally {
    uploadingProof.value = false
  }
}

async function actOnVerification(approved: boolean) {
  verifying.value = true
  paymentActionError.value = null
  try {
    await verifyBankTransfer(
      props.id,
      approved,
      approved ? undefined : rejectionReason.value,
      approved && verifiedAmountInput.value !== '' ? { verifiedAmount: Number(verifiedAmountInput.value), reason: adjustmentReason.value } : undefined,
    )
    verifiedAmountInput.value = ''
    adjustmentReason.value = ''
    await load()
  } catch (e) {
    paymentActionError.value = e instanceof ApiError ? e.message : t('orders.errors.verify')
  } finally {
    verifying.value = false
  }
}

async function toggleCodPaid(paid: boolean) {
  codUpdating.value = true
  paymentActionError.value = null
  try {
    order.value = await markCodPayment(props.id, paid)
  } catch (e) {
    paymentActionError.value = e instanceof ApiError ? e.message : t('orders.errors.codToggle')
  } finally {
    codUpdating.value = false
  }
}

/** COD may still be cancelled while 'diproses'; every other method only while 'diterima'. */
const canCancelOrder = computed(() => ['konsumen', 'agen', 'admin', 'korsal', 'korsal-kurir-sub', 'sales', 'sales-kurir-sub', 'super_admin'].includes(auth.user?.role ?? ''))
const canShowCancel = computed(() => {
  if (!order.value) return false
  if (!canCancelOrder.value) return false
  if (order.value.status === 'diterima') return true
  return order.value.status === 'diproses' && order.value.payment_method?.type === 'cod'
})

/* ---------- Admin: per-item fulfillment adjustment (only while order is 'diproses') ---------- */
const adjustingItemId = ref<number | null>(null)
const adjustForm = reactive({ fulfilled_quantity: 0, reason: '', additional_payment_method: 'transfer' as 'transfer' | 'cod' })
const adjusting = ref(false)
const adjustError = ref<string | null>(null)

function openAdjustForm(item: OrderItem) {
  adjustingItemId.value = item.id
  adjustForm.fulfilled_quantity = item.fulfilled_quantity
  adjustForm.reason = ''
  adjustError.value = null
}

async function submitAdjust(item: OrderItem) {
  adjusting.value = true
  adjustError.value = null
  try {
    await adjustItemFulfillment(props.id, item.id, adjustForm.fulfilled_quantity, adjustForm.reason, adjustForm.additional_payment_method)
    adjustingItemId.value = null
    await load()
  } catch (e) {
    adjustError.value = e instanceof ApiError ? e.message : t('orders.errors.adjustFulfillment')
  } finally {
    adjusting.value = false
  }
}

/* ---------- Admin: cancel the undelivered / undispatched remainder (REM-003, also after first dispatch) ---------- */
const undeliveredCancellingItemId = ref<number | null>(null)
const undeliveredCancelForm = reactive({ quantity: 1, max: 0, active: 0, reason: '', confirmed: false })
const undeliveredCancelling = ref(false)
const undeliveredCancelError = ref<string | null>(null)
const undeliveredCancelBlocked = ref<string | null>(null)

async function openUndeliveredCancel(item: OrderItem) {
  undeliveredCancelError.value = null
  undeliveredCancelBlocked.value = null
  try {
    const el = await getCancellationEligibility(props.id, item.id)
    if (!el.eligible) {
      undeliveredCancellingItemId.value = item.id
      undeliveredCancelBlocked.value = el.reason_code ?? 'not_eligible'
      return
    }
    undeliveredCancelForm.quantity = 1
    undeliveredCancelForm.max = el.max_quantity
    undeliveredCancelForm.active = el.active_quantity
    undeliveredCancelForm.reason = ''
    undeliveredCancelForm.confirmed = false
    undeliveredCancellingItemId.value = item.id
  } catch (e) {
    undeliveredCancellingItemId.value = item.id
    undeliveredCancelError.value = e instanceof ApiError ? e.message : 'Gagal memeriksa kelayakan pembatalan.'
  }
}

async function submitUndeliveredCancel(item: OrderItem) {
  if (!undeliveredCancelForm.confirmed || !undeliveredCancelForm.reason.trim()) return
  undeliveredCancelling.value = true
  undeliveredCancelError.value = null
  try {
    await cancelUndeliveredQuantity(props.id, item.id, undeliveredCancelForm.quantity, undeliveredCancelForm.active, undeliveredCancelForm.reason.trim())
    undeliveredCancellingItemId.value = null
    await load()
  } catch (e) {
    undeliveredCancelError.value = e instanceof ApiError ? e.message : 'Gagal membatalkan sisa barang.'
  } finally {
    undeliveredCancelling.value = false
  }
}

/* ---------- Office: reschedule an item's requested delivery date (only while order is 'diproses') ---------- */
/* ---------- PEMENUHAN KURANG: the Admin's decision on the remainder reuses the item forms below ---------- */
/** Order lines holding a reported-shortage remainder: the only lines whose reschedule stays open once the order shipped. */
const shortageLineIds = computed(() => new Set(
  (order.value?.fulfillment_shortage?.items ?? []).filter((l) => l.short_qty > 0 && l.order_item_id).map((l) => l.order_item_id as number),
))

function scrollToItem(itemId: number) {
  void nextTick(() => document.getElementById(`order-item-${itemId}`)?.scrollIntoView({ behavior: 'smooth', block: 'center' }))
}

function onShortageReschedule(orderItemId: number) {
  const item = order.value?.items?.find((i) => i.id === orderItemId)
  if (!item) return
  openRescheduleForm(item)
  scrollToItem(orderItemId)
}

async function onShortageCancel(orderItemId: number) {
  const item = order.value?.items?.find((i) => i.id === orderItemId)
  if (!item) return
  await openUndeliveredCancel(item)
  scrollToItem(orderItemId)
}

const reschedulingItemId = ref<number | null>(null)
const rescheduleForm = reactive({ requested_delivery_date: '', reason: '', quantity: null as number | null })
const rescheduling = ref(false)
const rescheduleError = ref<string | null>(null)

function openRescheduleForm(item: OrderItem) {
  reschedulingItemId.value = item.id
  rescheduleForm.requested_delivery_date = item.requested_delivery_date ?? ''
  rescheduleForm.reason = ''
  // Historical admitted lines can be active processing lines while their fulfillment counter is 0.
  // Omit quantity in that case so the backend reschedules the whole line without inventing fulfillment.
  rescheduleForm.quantity = item.fulfilled_quantity > 0 ? item.fulfilled_quantity : null
  rescheduleError.value = null
}

async function submitReschedule(item: OrderItem) {
  rescheduling.value = true
  rescheduleError.value = null
  try {
    await rescheduleOrderItem(props.id, item.id, rescheduleForm.requested_delivery_date, rescheduleForm.reason, rescheduleForm.quantity ?? undefined)
    reschedulingItemId.value = null
    await load()
  } catch (e) {
    rescheduleError.value = e instanceof ApiError ? e.message : t('orders.errors.reschedule')
  } finally {
    rescheduling.value = false
  }
}

/* ---------- Package C / SC-03: ADMIN ONLY add a NEW product/variation line (only while 'diproses') ---------- */
// Deliberately role === 'admin' (not auth.can(...)): the backend rule is Admin-only and narrower than
// the shared fulfillment capability. Server remains authoritative; this only shows the control.
const canAddLine = computed(() => auth.user?.role === 'admin' && order.value?.status === 'diproses'
  && !order.value.items.some((item) => item.courier || item.self_delivered_by_user_id != null))
const showingAddForm = ref(false)
const ADD_PAGE_SIZE = 30
const addProducts = ref<Product[]>([])
const addSearch = ref('')
const addPage = ref(1)
const addLastPage = ref(1)
const addLoading = ref(false)
const addSelected = ref<Product | null>(null)
let addSearchTimer: ReturnType<typeof setTimeout> | null = null
const addForm = reactive({
  product_id: '' as number | '',
  product_variation_id: '' as number | '',
  quantity: 1,
  requested_delivery_date: '',
  reason: '',
  additional_payment_method: 'transfer' as 'transfer' | 'cod',
})
const addSubmitting = ref(false)
const addError = ref<string | null>(null)
// REV-005: unresolved submission (key + payload) that survives dismiss/reopen; null = next submit is NEW.
const addPending = ref<PendingAddLine | null>(null)

const addSelectedProduct = computed(() => addSelected.value)
// The picked product stays selectable even after a new search no longer lists it.
const addOptions = computed(() =>
  addSelected.value && !addProducts.value.some((p) => p.id === addSelected.value!.id)
    ? [addSelected.value, ...addProducts.value]
    : addProducts.value,
)

// REV-008: server-side search + pagination (existing /products `search`, `page`, `per_page`) so every
// active product is reachable, not just the first page.
async function loadAddProducts(reset: boolean) {
  addLoading.value = true
  addError.value = null
  try {
    const page = reset ? 1 : addPage.value + 1
    const { products, meta } = await listProducts({
      per_page: ADD_PAGE_SIZE,
      page,
      ...(addSearch.value.trim() ? { search: addSearch.value.trim() } : {}),
    })
    addProducts.value = reset ? products : [...addProducts.value, ...products.filter((p) => !addProducts.value.some((x) => x.id === p.id))]
    addPage.value = meta?.current_page ?? page
    addLastPage.value = meta?.last_page ?? page
  } catch (e) {
    addError.value = e instanceof ApiError ? e.message : t('orders.errors.addProductLoad')
  } finally {
    addLoading.value = false
  }
}

function onAddSearchInput() {
  if (addSearchTimer) clearTimeout(addSearchTimer)
  addSearchTimer = setTimeout(() => loadAddProducts(true), 300)
}

// REV-006: a product change always invalidates the variation choice (never a hidden stale id).
function onAddProductChange() {
  addForm.product_variation_id = ''
  addSelected.value = addOptions.value.find((p) => p.id === Number(addForm.product_id)) ?? null
}

function resetAddForm() {
  addForm.product_id = ''
  addForm.product_variation_id = ''
  addForm.quantity = 1
  addForm.requested_delivery_date = order.value?.delivery_date_estimate ?? ''
  addForm.reason = ''
  addForm.additional_payment_method = 'transfer'
  addSelected.value = null
}

async function openAddForm() {
  showingAddForm.value = true
  addError.value = null
  // REV-005: reopening restores an unresolved submission (same key + payload) instead of minting a new key.
  addPending.value = loadPendingAddLine(props.id)
  if (addPending.value) return
  resetAddForm()
  if (addProducts.value.length === 0) await loadAddProducts(true)
}

function dismissAddForm() {
  showingAddForm.value = false // the unresolved record (if any) is intentionally kept
}

function discardPendingAdd() {
  clearPendingAddLine(props.id)
  addPending.value = null
  addError.value = null
  resetAddForm()
  if (addProducts.value.length === 0) void loadAddProducts(true)
}

function buildAddPayload(): AddOrderItemPayload {
  const product = addSelectedProduct.value
  // Only a variation that belongs to the selected variation-product is ever submitted.
  const variation = product?.has_variations ? (product.variations ?? []).find((v) => v.id === Number(addForm.product_variation_id)) : undefined
  return normalizeAddLinePayload({
    product_id: Number(addForm.product_id),
    product_variation_id: variation?.id ?? null,
    quantity: addForm.quantity,
    requested_delivery_date: addForm.requested_delivery_date || null,
    reason: addForm.reason,
    additional_payment_method: addForm.additional_payment_method,
  })
}

async function submitAddProduct() {
  if (!order.value) return
  // NEW logical submission mints a key; an unresolved one re-sends its stored key + stored payload.
  if (!addPending.value) {
    const variation = addSelectedProduct.value?.variations?.find((v) => v.id === Number(addForm.product_variation_id))
    const label = [addSelectedProduct.value?.name, variation ? variation.label || variation.sku : null, `x${addForm.quantity}`].filter(Boolean).join(' · ')
    addPending.value = newAddLineSubmission(buildAddPayload(), label)
  }
  savePendingAddLine(props.id, addPending.value)
  const submission = addPending.value
  addSubmitting.value = true
  addError.value = null
  try {
    await addOrderItem(props.id, submission.payload, submission.key)
    clearPendingAddLine(props.id)
    addPending.value = null
    showingAddForm.value = false
    await load()
  } catch (e) {
    addError.value = e instanceof ApiError ? e.message : t('orders.errors.addProduct')
    const status = e instanceof ApiError ? e.status : 0
    if (!isAmbiguousAddLineFailure(status)) {
      // Definitive rejection: nothing was applied, so the next submit is a NEW logical submission.
      clearPendingAddLine(props.id)
      addPending.value = null
    }
    // Ambiguous failure: keep the same key + payload so a retry/reopen cannot duplicate the line.
  } finally {
    addSubmitting.value = false
  }
}

/* ---------- Konsumen: request a return (only once the item is 'terkirim') ---------- */
const returningItemId = ref<number | null>(null)
const returnForm = reactive({ quantity: 1, reason: '', restock: true })
const returnEvidence = ref<File | null>(null)
const submittingReturn = ref(false)
const returnError = ref<string | null>(null)
const returnSubmitted = ref<Set<number>>(new Set())

function openReturnForm(item: OrderItem) {
  returningItemId.value = item.id
  returnForm.quantity = 1
  returnForm.reason = ''
  returnError.value = null
}

async function submitReturn(item: OrderItem) {
  if (!returnEvidence.value) {
    returnError.value = t('orders.returnReasonRequired')
    return
  }
  submittingReturn.value = true
  returnError.value = null
  try {
    await requestReturn(
      props.id, returnForm.reason,
      [{ order_item_id: item.id, quantity: returnForm.quantity, restock: returnForm.restock }],
      returnEvidence.value,
    )
    returningItemId.value = null
    returnSubmitted.value.add(item.id)
    await load()
  } catch (e) {
    returnError.value = e instanceof ApiError ? e.message : t('orders.errors.requestReturn')
  } finally {
    submittingReturn.value = false
  }
}
</script>

<template>
  <ShopLayout>
    <div v-if="route.query.justPlaced" class="mb-4 flex items-center gap-2 rounded-xl bg-emerald-50 p-4 text-sm text-emerald-700 dark:bg-emerald-950 dark:text-emerald-400">
      <AppIcon name="check" :size="18" />
      {{ t('orders.justPlaced') }}
    </div>

    <div v-if="loading" class="h-64 animate-pulse rounded-2xl bg-stone-100 dark:bg-stone-800" />

    <div v-else-if="orderError && !order" class="rounded-2xl border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-400">
      {{ orderError }}
    </div>

    <div v-else-if="order" class="space-y-4">
      <p v-if="orderError" class="rounded-lg bg-red-50 p-2.5 text-xs text-red-700 dark:bg-red-950 dark:text-red-400">{{ orderError }}</p>
      <!-- PEMENUHAN KURANG (Admin/Agen): per-product shortage reported by Gudang + the Admin's decision on the remainder. -->
      <FulfillmentShortagePanel
        v-if="order.fulfillment_shortage"
        :shortage="order.fulfillment_shortage"
        :can-decide="auth.can('orders.manage.fulfillment')"
        @reschedule="onShortageReschedule"
        @cancel="onShortageCancel"
      />
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <div class="flex items-center justify-between">
          <h1 class="font-display text-lg font-semibold text-stone-800 dark:text-stone-100">{{ order.order_no }}</h1>
          <span class="rounded-full bg-brand-50 px-3 py-1 text-xs font-medium text-brand-700 dark:bg-brand-950 dark:text-brand-300">
            {{ orderStatusLabel(order.status) }}
          </span>
        </div>
        <p class="mt-1 text-xs text-stone-400">{{ t('orders.orderedOn', { date: formatDate(order.created_at) }) }}</p>

        <div v-if="order.status === 'diterima' && canManageStatus" class="mt-3 border-t border-stone-100 pt-3 dark:border-stone-800">
          <p v-if="processOrderError" class="mb-2 text-xs text-red-600 dark:text-red-400">{{ processOrderError }}</p>
          <p class="mb-2 text-xs text-stone-400">{{ t('orders.processOrderHint') }}</p>
          <AppButton size="sm" :disabled="processingOrder" @click="processOrder">
            {{ t('orders.processOrder') }}
          </AppButton>
        </div>
      </div>

      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.items') }}</h2>

        <!-- Package C / SC-03: ADMIN ONLY — add a NEW product/variation line (only while 'diproses'). -->
        <div v-if="canAddLine" class="mb-3 rounded-xl border border-stone-200 bg-stone-50 p-3 dark:border-stone-700 dark:bg-stone-800/60">
          <button
            v-if="!showingAddForm"
            type="button"
            class="text-xs font-medium text-brand-600 dark:text-brand-400"
            @click="openAddForm"
          >
            + {{ t('orders.addProduct') }}
          </button>
          <div v-else-if="addPending" class="space-y-2">
            <p class="text-xs text-amber-700 dark:text-amber-400">{{ t('orders.addProductPending') }}</p>
            <p class="text-xs font-medium text-stone-700 dark:text-stone-200">{{ addPending.label }}</p>
            <p v-if="addError" class="text-xs text-red-600 dark:text-red-400">{{ addError }}</p>
            <div class="flex gap-2">
              <AppButton size="sm" :disabled="addSubmitting" @click="submitAddProduct">{{ t('orders.addProductRetry') }}</AppButton>
              <AppButton size="sm" variant="ghost" :disabled="addSubmitting" @click="discardPendingAdd">{{ t('orders.addProductStartNew') }}</AppButton>
              <AppButton size="sm" variant="ghost" @click="dismissAddForm">{{ t('orders.cancel') }}</AppButton>
            </div>
          </div>
          <div v-else class="space-y-2">
            <p v-if="addError" class="text-xs text-red-600 dark:text-red-400">{{ addError }}</p>
            <input
              v-model="addSearch"
              type="search"
              :placeholder="t('orders.addProductSearch')"
              class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950"
              @input="onAddSearchInput"
            />
            <select v-model="addForm.product_id" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" @change="onAddProductChange">
              <option value="">{{ t('orders.selectProduct') }}</option>
              <option v-for="p in addOptions" :key="p.id" :value="p.id">{{ p.name }}</option>
            </select>
            <button v-if="addPage < addLastPage" type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" :disabled="addLoading" @click="loadAddProducts(false)">
              {{ t('orders.addProductLoadMore') }}
            </button>
            <select
              v-if="addSelectedProduct?.has_variations"
              v-model="addForm.product_variation_id"
              class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950"
            >
              <option value="">{{ t('orders.selectVariation') }}</option>
              <option v-for="v in addSelectedProduct.variations" :key="v.id" :value="v.id">{{ v.label || v.sku }}</option>
            </select>
            <div class="flex items-center gap-2">
              <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.quantity') }}</label>
              <input v-model.number="addForm.quantity" type="number" min="1" class="w-20 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
            </div>
            <div class="flex items-center gap-2">
              <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.deliveryDateEstimate') }}</label>
              <input v-model="addForm.requested_delivery_date" type="date" class="rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
            </div>
            <input v-model="addForm.reason" type="text" :placeholder="t('orders.reason')" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
            <div class="flex gap-2">
              <AppButton
                size="sm"
                :disabled="!addForm.product_id || (addSelectedProduct?.has_variations && !addForm.product_variation_id) || !addForm.reason || addForm.quantity < 1 || addSubmitting"
                @click="submitAddProduct"
              >
                {{ t('orders.save') }}
              </AppButton>
              <AppButton size="sm" variant="ghost" @click="dismissAddForm">{{ t('orders.cancel') }}</AppButton>
            </div>
          </div>
        </div>

        <ul class="divide-y divide-stone-100 dark:divide-stone-800">
          <li v-for="item in order.items" :id="`order-item-${item.id}`" :key="item.id" class="py-2.5 text-sm">
            <div class="flex items-center justify-between">
              <div>
                <p class="font-medium text-stone-700 dark:text-stone-200">{{ item.product_name }}</p>
                <p v-if="item.variation_label" class="text-xs text-stone-400">{{ item.variation_label }}</p>
                <p class="text-xs text-stone-400">SKU: {{ item.sku || '-' }}</p>
                <p class="text-xs text-stone-400">
                  {{ item.fulfilled_quantity }}<span v-if="item.fulfilled_quantity !== item.original_quantity">/{{ item.original_quantity }}</span>
                  <template v-if="item.unit_price !== undefined">&times; {{ formatRupiah(item.unit_price) }}</template>
                  <span v-if="item.status !== order.status" class="ml-1 rounded-full bg-stone-100 px-1.5 py-0.5 text-[10px] dark:bg-stone-800">{{ orderStatusLabel(item.status) }}</span>
                </p>
                <!-- This product's own delivery date — items on the same order can differ once rescheduled. -->
                <p v-if="item.requested_delivery_date" class="mt-0.5 text-xs text-stone-400">
                  {{ t('orders.deliveryDateEstimate') }}: {{ formatDate(item.requested_delivery_date) }}
                </p>
                <!-- Which courier is handling this specific product, once one is assigned. -->
                <p v-if="item.courier" class="mt-0.5 text-xs text-stone-400">
                  {{ t('orders.itemCourier', { name: item.courier.name }) }}
                </p>
              </div>
              <span v-if="item.subtotal !== undefined" class="font-medium text-stone-700 dark:text-stone-200">{{ formatRupiah(item.subtotal) }}</span>
            </div>

            <!-- REM-003: cancel the undelivered/undispatched remainder — also once the order is 'dikirim'.
                 Delivered quantity and goods in a courier's custody are never offered (server-authoritative). -->
            <div v-if="['diproses', 'dikirim'].includes(order.status) && item.status === 'diproses' && auth.can('orders.manage.fulfillment') && item.delivery_mode !== 'self_sub'" class="mt-1.5">
              <button v-if="undeliveredCancellingItemId !== item.id" type="button" class="text-xs font-medium text-red-600" @click="openUndeliveredCancel(item)">
                Batalkan sisa yang belum dikirim
              </button>
              <div v-else class="mt-1.5 space-y-2 rounded-lg bg-red-50 p-2.5 dark:bg-stone-800/60">
                <p v-if="undeliveredCancelError" role="alert" class="text-xs text-red-600">{{ undeliveredCancelError }}</p>
                <p v-if="undeliveredCancelBlocked" class="text-xs text-amber-700">Bagian ini tidak dapat dibatalkan ({{ undeliveredCancelBlocked }}). Hanya sisa yang belum dikirim dan tidak dalam penolakan terbuka yang boleh dibatalkan.</p>
                <template v-else-if="!undeliveredCancelError || undeliveredCancelForm.max > 0">
                  <div class="flex items-center gap-2">
                    <label class="text-xs text-stone-500">Jumlah dibatalkan (maks. {{ undeliveredCancelForm.max }})</label>
                    <input v-model.number="undeliveredCancelForm.quantity" type="number" min="1" :max="undeliveredCancelForm.max" class="w-20 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" data-testid="cancel-qty" />
                  </div>
                  <input v-model="undeliveredCancelForm.reason" type="text" maxlength="255" placeholder="Alasan pembatalan" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                  <label class="flex items-center gap-2 text-xs text-stone-600"><input v-model="undeliveredCancelForm.confirmed" type="checkbox" /> Saya mengonfirmasi pembatalan ini; barang yang sudah dikirim/terkirim tidak terpengaruh.</label>
                  <AppButton size="sm" :disabled="undeliveredCancelling || !undeliveredCancelForm.confirmed || !undeliveredCancelForm.reason.trim() || undeliveredCancelForm.quantity < 1 || undeliveredCancelForm.quantity > undeliveredCancelForm.max" @click="submitUndeliveredCancel(item)">
                    {{ undeliveredCancelling ? 'Memproses…' : 'Batalkan' }}
                  </AppButton>
                </template>
                <AppButton size="sm" variant="ghost" @click="undeliveredCancellingItemId = null">Tutup</AppButton>
              </div>
            </div>

            <!-- Admin: adjust fulfilled quantity, only while order is 'diproses' -->
            <div v-if="order.status === 'diproses' && auth.can('orders.manage.fulfillment')" class="mt-1.5">
              <button v-if="adjustingItemId !== item.id" type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" @click="openAdjustForm(item)">
                {{ t('orders.changeFulfillment') }}
              </button>
              <div v-else class="mt-1.5 space-y-2 rounded-lg bg-stone-50 p-2.5 dark:bg-stone-800/60">
                <p v-if="adjustError" class="text-xs text-red-600">{{ adjustError }}</p>
                <div class="flex items-center gap-2">
                  <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.fulfilledQuantity') }}</label>
                  <input v-model.number="adjustForm.fulfilled_quantity" type="number" min="0" class="w-20 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                </div>
                <input v-model="adjustForm.reason" type="text" :placeholder="t('orders.reason')" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                <select
                  v-if="adjustForm.fulfilled_quantity > item.fulfilled_quantity && order.payment_method?.type !== 'cod'"
                  v-model="adjustForm.additional_payment_method"
                  class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950"
                >
                  <option value="transfer">{{ t('orders.additionalPaymentTransfer') }}</option>
                  <option value="cod">{{ t('orders.additionalPaymentCod') }}</option>
                </select>
                <p v-else-if="adjustForm.fulfilled_quantity > item.fulfilled_quantity" class="text-[11px] text-stone-400">
                  {{ t('orders.additionalCodNote') }}
                </p>
                <div class="flex gap-2">
                  <AppButton size="sm" :disabled="!adjustForm.reason || adjusting" @click="submitAdjust(item)">{{ t('orders.save') }}</AppButton>
                  <AppButton size="sm" variant="ghost" @click="adjustingItemId = null">{{ t('orders.cancel') }}</AppButton>
                </div>
              </div>
            </div>

            <!-- Admin: reschedule requested delivery date, only while order is 'diproses'.
                 LOCKED rule (Human 2026-10-07): a requested delivery date may be changed for
                 KURIR ONLINE and for SELF DELIVERY / Sub; Ekspedisi/RajaOngkir and Pickup/Ambil di
                 Tempat may not. `reschedule_allowed` is the server-derived capability
                 (OrderResource -> Shipment::isDeliveryDateReschedulable), so this gate never
                 re-derives provider/mode logic and stays correct for self_delivery orders.
                 Convenience only: OrderFulfillmentService::rescheduleItemDeliveryDate is
                 authoritative and refuses forbidden methods server-side too. -->
            <div
              v-if="(order.status === 'diproses' || (order.status === 'dikirim' && shortageLineIds.has(item.id))) && auth.can('orders.manage.fulfillment') && item.reschedule_allowed"
              class="mt-1.5"
            >
              <button v-if="reschedulingItemId !== item.id" type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" @click="openRescheduleForm(item)">
                {{ t('orders.rescheduleItem') }}
              </button>
              <div v-else class="mt-1.5 space-y-2 rounded-lg bg-stone-50 p-2.5 dark:bg-stone-800/60">
                <p v-if="rescheduleError" class="text-xs text-red-600">{{ rescheduleError }}</p>
                <div class="flex items-center gap-2">
                  <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.newDeliveryDate') }}</label>
                  <input v-model="rescheduleForm.requested_delivery_date" :data-testid="`reschedule-date-${item.id}`" type="date" class="rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                </div>
                <div v-if="item.fulfilled_quantity > 1" class="flex items-center gap-2">
                  <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.rescheduleQuantity') }}</label>
                  <input
                    v-model.number="rescheduleForm.quantity"
                    type="number"
                    min="1"
                    :max="item.fulfilled_quantity"
                    class="w-20 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950"
                  />
                  <span class="text-[11px] text-stone-400">/ {{ item.fulfilled_quantity }}</span>
                </div>
                <p v-if="item.fulfilled_quantity > 1 && rescheduleForm.quantity !== null && rescheduleForm.quantity < item.fulfilled_quantity" class="text-[11px] text-stone-400">
                  {{ t('orders.rescheduleSplitNote') }}
                </p>
                <input v-model="rescheduleForm.reason" :data-testid="`reschedule-reason-${item.id}`" type="text" :placeholder="t('orders.reason')" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                <div class="flex gap-2">
                  <AppButton
                    size="sm"
                    :disabled="!rescheduleForm.reason || !rescheduleForm.requested_delivery_date || (rescheduleForm.quantity !== null && (rescheduleForm.quantity < 1 || rescheduleForm.quantity > item.fulfilled_quantity)) || rescheduling"
                    @click="submitReschedule(item)"
                  >
                    {{ t('orders.save') }}
                  </AppButton>
                  <AppButton size="sm" variant="ghost" @click="reschedulingItemId = null">{{ t('orders.cancel') }}</AppButton>
                </div>
              </div>
            </div>

            <!-- Konsumen: request a return, only once the item is 'terkirim' -->
            <div v-if="item.status === 'terkirim' && auth.user?.role === 'konsumen' && !returnSubmitted.has(item.id)" class="mt-1.5">
              <button v-if="returningItemId !== item.id" type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" @click="openReturnForm(item)">
                {{ t('orders.requestReturn') }}
              </button>
              <div v-else class="mt-1.5 space-y-2 rounded-lg bg-stone-50 p-2.5 dark:bg-stone-800/60">
                <p v-if="returnError" class="text-xs text-red-600">{{ returnError }}</p>
                <div class="flex items-center gap-2">
                  <label class="text-xs text-stone-500 dark:text-stone-400">{{ t('orders.quantity') }}</label>
                  <input v-model.number="returnForm.quantity" type="number" min="1" :max="item.fulfilled_quantity" class="w-20 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                </div>
                <input v-model="returnForm.reason" type="text" :placeholder="t('orders.returnReason')" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
                <div>
                  <label class="mb-1 block text-[11px] font-medium text-stone-500 dark:text-stone-400">{{ t('orders.evidencePhoto') }}</label>
                  <PrimeFileUpload
                    :model-value="returnEvidence ? [returnEvidence] : []"
                    accept="image/jpeg,image/png,image/webp"
                    capture="environment"
                    :uploading="submittingReturn"
                    :test-id="`return-evidence-upload-${item.id}`"
                    @update:model-value="returnEvidence = $event[0] ?? null"
                  />
                </div>
                <div class="flex gap-2">
                  <AppButton size="sm" :disabled="!returnForm.reason || !returnEvidence || submittingReturn" @click="submitReturn(item)">{{ t('orders.sendRequest') }}</AppButton>
                  <AppButton size="sm" variant="ghost" @click="returningItemId = null">{{ t('orders.cancel') }}</AppButton>
                </div>
              </div>
            </div>

            <!-- REM-07 per-item receiving: a line can arrive in parts; the history and the
                 "Catat Penerimaan" form live here (admin/super_admin — server-authoritative). -->
            <details v-if="canRecordItemReceipts" class="mt-1.5">
              <summary class="cursor-pointer text-xs font-medium text-brand-600 dark:text-brand-400">Tanda terima barang</summary>
              <OrderItemReceiptsPanel
                :order-item-id="item.id"
                :fulfilled-quantity="item.fulfilled_quantity"
                class="mt-2"
                @recorded="load()"
              />
            </details>

            <!-- Delivery proof photo, once the kurir has submitted one -->
            <a
              v-if="item.delivery_proof_url"
              :href="item.delivery_proof_url"
              target="_blank"
              rel="noopener noreferrer"
              class="mt-1.5 inline-block text-xs font-medium text-brand-600 dark:text-brand-400"
            >
              {{ t('orders.viewDeliveryProof') }}
            </a>
          </li>
        </ul>

        <div v-if="seesFinancials" class="mt-3 space-y-1.5 border-t border-stone-100 pt-3 text-sm dark:border-stone-800">
          <div class="flex justify-between text-stone-500 dark:text-stone-400">
            <span>{{ t('orders.subtotal') }}</span><span>{{ formatRupiah(order.subtotal_amount) }}</span>
          </div>
          <!-- A1-21: discount attribution — a discounted total can't reconcile without it. -->
          <div v-if="Number(order.discount_amount) > 0" class="flex justify-between text-emerald-600 dark:text-emerald-400">
            <span>{{ t('orders.discount') }}</span><span>- {{ formatRupiah(order.effective_discount_amount ?? order.discount_amount ?? '0') }}</span>
          </div>
          <div class="flex justify-between text-stone-500 dark:text-stone-400">
            <span>{{ t('orders.shippingFee') }}</span><span>{{ formatRupiah(order.shipping_fee_amount) }}</span>
          </div>
          <div class="flex justify-between text-stone-500 dark:text-stone-400">
            <span>{{ t('orders.adminFee') }}</span><span>{{ formatRupiah(order.admin_fee_amount) }}</span>
          </div>
          <div class="flex justify-between border-t border-stone-100 pt-1.5 font-display font-semibold text-stone-800 dark:border-stone-800 dark:text-stone-100">
            <span>{{ t('orders.total') }}</span><span>{{ formatRupiah(order.total_amount) }}</span>
          </div>
        </div>
      </div>

      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.shippingAddress') }}</h2>
        <p class="text-sm text-stone-600 dark:text-stone-300">{{ order.recipient_name }} · {{ order.recipient_phone }}</p>
        <p class="text-sm text-stone-500 dark:text-stone-400">{{ order.address }}</p>
        <div v-if="order.notes" class="mt-3 rounded-lg bg-amber-50 px-3 py-2 dark:bg-amber-950/30">
          <p class="text-xs font-semibold text-amber-800 dark:text-amber-300">Catatan Pesanan</p>
          <p class="mt-1 whitespace-pre-wrap text-sm text-amber-900 dark:text-amber-200">{{ order.notes }}</p>
        </div>
        <!-- A1-21: persisted postal code renders in the shipment address. -->
        <p v-if="order.postal_code" class="mt-0.5 text-xs text-stone-400">Kode Pos: {{ order.postal_code }}</p>
        <p v-if="order.konsumen" class="mt-1 text-xs text-stone-400">{{ t('orders.customer', { name: order.konsumen.name, phone: order.konsumen.phone }) }}</p>
        <p v-if="order.sales" class="mt-1 text-xs text-stone-400">Sales: {{ order.sales.name }}</p>
        <p v-if="order.korsal" class="mt-1 text-xs text-stone-400">Korsal: {{ order.korsal.name }}</p>

        <!-- Map: admin/agen/kurir only, only for "Kurir Online" (openroute) shipments. -->
        <a
          v-if="showDeliveryMap"
          :href="openStreetMapUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="mt-3 block overflow-hidden rounded-xl border border-stone-200 dark:border-stone-700"
          title="OpenStreetMap"
        >
          <div class="pointer-events-none h-48 w-full">
            <MapLibreMapView :latitude="deliveryLat" :longitude="deliveryLng" />
          </div>
          <span class="block bg-stone-50 px-3 py-1.5 text-center text-xs font-medium text-brand-600 dark:bg-stone-800 dark:text-brand-400">
            OpenStreetMap
          </span>
        </a>
      </div>

      <!-- Delivery info: courier name/phone + estimated date — only rendered once a courier is actually assigned. -->
      <div v-if="order.couriers?.length" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.deliveryInfo') }}</h2>
        <p v-if="order.delivery_date_estimate" class="text-sm text-stone-600 dark:text-stone-300">
          {{ t('orders.deliveryDateEstimate') }}: {{ formatDate(order.delivery_date_estimate) }}
        </p>
        <div v-for="(courier, i) in order.couriers" :key="i" class="mt-1 text-sm text-stone-600 dark:text-stone-300">
          {{ courier.name }}<span v-if="courier.phone"> · {{ courier.phone }}</span>
        </div>
      </div>

      <!-- REM-005: consent evidence for assisted returns. The panel renders nothing unless the viewer
           may capture consent or consent already exists; the backend enforces every rule. -->
      <ConsentPanel v-if="['super_admin', 'agen', 'admin', 'sales', 'sales-kurir-sub', 'korsal'].includes(auth.user?.role ?? '')" :order-id="order.id" />

      <!-- G17-D4: CRM-origin orders have no account to refund to — recipient + authorization evidence first. -->
      <RefundRecipientPanel
        v-if="order.buyer_origin === 'crm' && ['super_admin', 'agen', 'admin', 'keuangan', 'sales', 'sales-kurir-sub', 'korsal'].includes(auth.user?.role ?? '')"
        :order-id="order.id"
      />

      <!-- Return status: only rendered once at least one return has been requested on this order. -->
      <div v-if="order.returns?.length" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.returnStatus') }}</h2>
        <div v-for="ret in order.returns" :key="ret.id" class="mb-3 rounded-lg bg-stone-50 p-3 text-sm last:mb-0 dark:bg-stone-800/60">
          <div class="flex items-center justify-between">
            <span class="font-medium text-stone-700 dark:text-stone-200">{{ ret.reason }}</span>
            <span class="rounded-full bg-stone-200 px-2 py-0.5 text-xs font-medium text-stone-700 dark:bg-stone-700 dark:text-stone-200">{{ ret.status }}</span>
          </div>
          <p v-if="ret.total_refund_amount" class="mt-1 text-xs text-stone-500 dark:text-stone-400">
            {{ t('orders.refundAmount') }}: {{ formatRupiah(ret.total_refund_amount) }}
          </p>
          <ul class="mt-1.5 space-y-0.5 text-xs text-stone-500 dark:text-stone-400">
            <li v-for="ri in ret.items" :key="ri.order_item_id">
              {{ t('orders.quantity') }}: {{ ri.quantity_returned }} — {{ ri.status }} ({{ ri.refund_status }})
            </li>
          </ul>
        </div>
      </div>

      <!-- Admin: record the order as delivered with the actual date and courier (server runs the real lifecycle). -->
      <div v-if="canAdminMarkDelivered" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900" data-testid="admin-mark-delivered">
        <h2 class="mb-1 text-sm font-semibold text-stone-800 dark:text-stone-100">Catat pesanan terkirim</h2>
        <p class="mb-2 text-xs text-stone-500 dark:text-stone-400">Status tujuan: Terkirim. Isi tanggal pengiriman aktual (boleh tanggal lampau) dan kurir yang mengirim. Penerimaan barang, stok, pembayaran dan komisi mengikuti aturan yang berlaku.</p>
        <div class="flex flex-wrap items-end gap-2">
          <label class="text-xs font-medium text-stone-600 dark:text-stone-300">Tanggal pengiriman aktual
            <input v-model="deliveredOn" type="date" :min="order?.created_at?.slice(0, 10)" :max="jakartaToday()" data-testid="delivered-on" class="mt-1 block rounded-lg border border-stone-200 bg-white px-2 py-1 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label v-if="deliveredNeedsCourier" class="text-xs font-medium text-stone-600 dark:text-stone-300">Kurir
            <select v-model="deliveredCourierKey" data-testid="delivered-courier" class="mt-1 block rounded-lg border border-stone-200 bg-white px-2 py-1 text-sm dark:border-stone-700 dark:bg-stone-950">
              <option value="">Pilih kurir…</option>
              <option v-for="c in deliveredCourierCandidates" :key="eligibleCandidateKey(c)" :value="eligibleCandidateKey(c)">{{ c.name }}</option>
            </select>
          </label>
          <AppButton size="sm" :disabled="markingDelivered || !deliveredOn" @click="submitAdminMarkDelivered">{{ markingDelivered ? 'Menyimpan…' : 'Catat terkirim' }}</AppButton>
        </div>
        <p v-if="markDeliveredError" class="mt-2 text-xs text-red-600" role="alert">{{ markDeliveredError }}</p>
      </div>

      <!-- Shipment status: kurir picks up (diproses -> dikirim) then delivers with proof (dikirim -> terkirim). -->
      <div v-if="canManageShipment && shipmentGroups.length" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.shipmentStatus') }}</h2>
        <p v-if="shipmentError" class="mb-2 rounded-lg bg-red-50 p-2.5 text-xs text-red-700 dark:bg-red-950 dark:text-red-400">{{ shipmentError }}</p>

        <div v-for="group in shipmentGroups" :key="group.shipmentId" class="mb-2 rounded-lg bg-stone-50 p-3 last:mb-0 dark:bg-stone-800/60">
          <p class="text-xs text-stone-500 dark:text-stone-400">{{ group.productNames.join(', ') }}</p>

          <div v-if="['diterima', 'diproses'].includes(group.status)" class="mt-2 space-y-2">
            <AppButton v-if="group.status === 'diproses' && canOperateShipmentGroup(group)" size="sm" :disabled="shipmentBusy === group.shipmentId" @click="pickupShipment(group.shipmentId)">
              {{ t('orders.pickupAndDeliver') }}
            </AppButton>

            <!-- R-03: a self_sub shipment is never handed to a normal Kurir — no Assign Courier. -->
            <div v-if="isOfficeRole && ['diterima', 'diproses'].includes(order.status) && !isSelfSubGroup(group)" class="flex flex-wrap items-center gap-2">
              <p v-if="assignCourierError" class="w-full text-xs text-red-600">{{ assignCourierError }}</p>
              <p v-if="courierListError && !eligibleCouriersFor(group.shipmentId).length" class="w-full text-xs text-amber-600">{{ courierListError }}</p>
              <p v-if="group.courierName" class="w-full text-[11px] text-stone-500 dark:text-stone-400">{{ t('orders.currentCourier') }}: {{ group.courierName }}</p>
              <label class="text-[11px] font-medium text-stone-500 dark:text-stone-400">{{ t('orders.assignCourierLabel') }}</label>
              <select v-model="assignTargets[group.shipmentId]" :disabled="!eligibleCouriersFor(group.shipmentId).length" class="rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950">
                <option :value="null">{{ t('orders.chooseCourier') }}</option>
                <option v-for="c in eligibleCouriersFor(group.shipmentId)" :key="eligibleCandidateKey(c)" :value="eligibleCandidateKey(c)">{{ c.name }}</option>
              </select>
              <AppButton
                size="sm"
                variant="secondary"
                :disabled="!assignTargets[group.shipmentId] || assigningCourierId === group.shipmentId"
                @click="submitAssignCourier(group.shipmentId)"
              >
                {{ group.courierName ? t('orders.changeCourierButton') : t('orders.assignCourierButton') }}
              </AppButton>
            </div>
          </div>

          <div v-else-if="group.status === 'dikirim' && canOperateShipmentGroup(group)" class="mt-2 space-y-2">
            <label class="block text-[11px] font-medium text-stone-500 dark:text-stone-400">{{ t('orders.deliveryProofRequired') }}</label>
            <PrimeFileUpload
              :model-value="deliveryProofFiles[group.shipmentId] ? [deliveryProofFiles[group.shipmentId]!] : []"
              accept="image/jpeg,image/png,image/webp"
              capture="environment"
              :uploading="shipmentBusy === group.shipmentId"
              :progress="uploadProgress"
              :test-id="`delivery-proof-upload-${group.shipmentId}`"
              @update:model-value="deliveryProofFiles[group.shipmentId] = $event[0] ?? null"
              @cancel="cancelUpload"
            />
            <AppButton
              size="sm"
              :disabled="!deliveryProofFiles[group.shipmentId] || shipmentBusy === group.shipmentId"
              @click="deliverShipment(group.shipmentId)"
            >
              {{ t('orders.markDelivered') }}
            </AppButton>
          </div>
          <p v-else-if="group.status === 'dikirim'" class="mt-2 text-xs text-stone-400">{{ t('orders.shipmentHeldByOtherCourier') }}</p>
        </div>
      </div>

      <!-- R-03: Admin final delivery verification — append-only operational outcome, separate from payment verification. -->
      <div v-if="canVerifyDelivery && deliveredShipmentGroups.length" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.deliveryVerification') }}</h2>
        <p v-if="verificationError" class="mb-2 rounded-lg bg-red-50 p-2.5 text-xs text-red-700 dark:bg-red-950 dark:text-red-400">{{ verificationError }}</p>
        <div v-for="group in deliveredShipmentGroups" :key="group.shipmentId" class="mb-2 rounded-lg bg-stone-50 p-3 last:mb-0 dark:bg-stone-800/60">
          <p class="text-xs text-stone-500 dark:text-stone-400">{{ group.productNames.join(', ') }}</p>
          <p v-if="latestVerification(group.shipmentId)" class="mt-1 text-xs text-stone-600 dark:text-stone-300">
            {{ t('orders.verification.current', { outcome: verificationOutcomeLabel(latestVerification(group.shipmentId)?.outcome ?? '') }) }}
          </p>
          <div class="mt-2 space-y-2">
            <div class="flex flex-wrap gap-3">
              <label v-for="opt in (['received', 'not_received', 'return'] as const)" :key="opt" class="inline-flex items-center gap-1 text-xs text-stone-600 dark:text-stone-300">
                <input v-model="formFor(group.shipmentId).outcome" type="radio" :value="opt" />
                {{ verificationOutcomeLabel(opt) }}
              </label>
            </div>
            <input v-model="formFor(group.shipmentId).note" type="text" :placeholder="t('orders.verification.notePlaceholder')" class="w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950" />
            <AppButton size="sm" :disabled="verificationBusy === group.shipmentId" @click="submitVerification(group.shipmentId)">
              {{ t('orders.verification.submit') }}
            </AppButton>
          </div>
        </div>
      </div>

      <!-- Thermal receipt print — read-only, before/after pickup mode is derived server-side. Stays available after delivery for reprint. -->
      <div v-if="canManageShipment && printableShipmentGroups.length" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.printReceipt') }}</h2>
        <!-- UAT-005 LOCKED: one row per canonical Shipment (delivery-date unit), each labelled with its
             server-derived delivery date so the operator prints the RIGHT delivery. -->
        <div
          v-for="group in printableShipmentGroups"
          :key="group.shipmentId"
          class="mb-2 flex items-center justify-between gap-2 rounded-lg bg-stone-50 p-3 last:mb-0 dark:bg-stone-800/60"
        >
          <div class="min-w-0">
            <p class="text-xs font-semibold text-stone-700 dark:text-stone-200">
              {{ t('orders.shipmentDeliveryLabel', { date: group.deliveryDate ? formatDate(group.deliveryDate) : t('orders.anyDate') }) }}
            </p>
            <p class="text-xs text-stone-500 dark:text-stone-400">{{ group.productNames.join(', ') }}</p>
          </div>
          <AppButton size="sm" variant="secondary" @click="openReceipt(group.shipmentId)">{{ t('orders.printReceipt') }}</AppButton>
        </div>
      </div>

      <!-- IMP-002 dynamic invoice (NOT Print Resi) — order-level PDF, owner + same-branch financial roles. -->
      <div v-if="canDownloadInvoice" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-2 text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.invoice') }}</h2>
        <p class="mb-2 text-xs text-stone-500 dark:text-stone-400">{{ t('orders.invoiceHint') }}</p>
        <AppButton size="sm" variant="secondary" :disabled="invoiceBusy" @click="downloadInvoicePdf">
          {{ invoiceBusy ? t('orders.invoiceLoading') : t('orders.invoiceDownload') }}
        </AppButton>
      </div>

      <!-- Refund ledger: obligations → attempts → payouts. Same-agent (or super_admin) read; mutations need keuangan. -->
      <OrderRefundLedgerPanel v-if="canSeeRefundLedger" :order-id="order.id" @changed="load()" />

      <div v-if="order.cancellation_reason" class="rounded-2xl bg-stone-100 p-4 text-sm text-stone-600 dark:bg-stone-900 dark:text-stone-300">
        {{ t('orders.cancelledReason', { reason: order.cancellation_reason }) }}
      </div>

      <!-- Payment (financial projection — hidden for operational-only roles, e.g. gudang/kurir) -->
      <div v-if="seesFinancials" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold text-stone-800 dark:text-stone-100">{{ t('orders.payment') }}</h2>
          <span class="rounded-full bg-stone-100 px-2.5 py-1 text-xs font-medium text-stone-600 dark:bg-stone-800 dark:text-stone-300">
            {{ paymentStatusLabel(order.payment_status) }}
          </span>
        </div>
        <p class="mt-1 text-sm text-stone-500 dark:text-stone-400">{{ t('orders.method', { name: order.payment_method?.name ?? '-' }) }}</p>

        <!-- Ringkasan Pembayaran — canonical figures from PaymentSummaryService (payment_summary), never re-derived here. -->
        <div class="mt-3 rounded-lg bg-stone-50 p-3 text-sm dark:bg-stone-800/60">
          <p class="mb-1.5 text-xs font-semibold uppercase tracking-wide text-stone-500 dark:text-stone-400">{{ t('orders.paymentSummary') }}</p>
          <dl class="space-y-1">
            <div class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.grandTotal') }}</dt>
              <dd class="font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(order.payment_summary.grand_total) }}</dd>
            </div>
            <div v-if="order.payment_summary.requested_dp > 0" class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.dpPaid') }}</dt>
              <dd class="font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(order.payment_summary.verified_dp) }}</dd>
            </div>
            <!-- UAT-004: "DP Diajukan" — submitted-but-unverified nominal, rendered ONLY while that
                 submission is still pending verification. Informational by construction: it is never
                 added to DP Dibayar (verified_dp) or Total Dibayar (total_paid), and never subtracted
                 from Sisa Pembayaran (remaining_balance) — only canonical verification through
                 PaymentService::verifyBankTransfer may move it. -->
            <div
              v-if="(order.payment_summary.submitted_dp ?? 0) > 0 && order.payment_summary.pending_verification_status === 'pending'"
              class="flex justify-between"
            >
              <dt class="text-amber-700 dark:text-amber-400">DP Diajukan</dt>
              <dd class="text-right font-medium text-amber-700 dark:text-amber-400">
                {{ formatRupiah(order.payment_summary.submitted_dp ?? 0) }}
                <span class="block text-[11px] font-normal">Menunggu verifikasi — belum dihitung sebagai dibayar</span>
              </dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.totalPaid') }}</dt>
              <dd class="font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(order.payment_summary.total_paid) }}</dd>
            </div>
            <div v-if="order.payment_summary.regular_payments_limit" class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">Pembayaran berhasil</dt>
              <dd class="font-medium text-stone-800 dark:text-stone-100">
                {{ order.payment_summary.regular_payments_count ?? 0 }} dari maks. {{ order.payment_summary.regular_payments_limit }}
                <span v-if="(order.payment_summary.regular_payments_count ?? 0) === order.payment_summary.regular_payments_limit - 1" class="block text-[11px] font-normal text-amber-600">Pembayaran berikutnya wajib melunasi seluruh sisa.</span>
              </dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.remainingBalance') }}</dt>
              <dd class="font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(order.payment_summary.remaining_balance) }}</dd>
            </div>
            <div class="flex justify-between border-t border-stone-200 pt-1 dark:border-stone-700">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.additionalPayment') }}</dt>
              <dd class="text-right font-medium text-stone-800 dark:text-stone-100">
                <template v-if="order.payment_summary.additional_payment_status">
                  {{ formatRupiah(order.payment_summary.additional_payment_amount) }}
                  <span class="block text-[11px] font-normal text-stone-500 dark:text-stone-400">{{ additionalPaymentStatusLabel(order.payment_summary.additional_payment_status) }}</span>
                </template>
                <template v-else>{{ t('orders.none') }}</template>
              </dd>
            </div>
            <div class="flex justify-between">
              <dt class="text-stone-500 dark:text-stone-400">{{ t('orders.refund') }}</dt>
              <dd class="text-right font-medium text-stone-800 dark:text-stone-100">
                <template v-if="order.payment_summary.refund_status">
                  {{ formatRupiah(order.payment_summary.refund_amount) }}
                  <span class="block text-[11px] font-normal text-stone-500 dark:text-stone-400">{{ refundStatusLabel(order.payment_summary.refund_status) }}</span>
                </template>
                <template v-else>{{ t('orders.none') }}</template>
              </dd>
            </div>
          </dl>
        </div>

        <p v-if="paymentActionError" class="mt-2 rounded-lg bg-red-50 p-2.5 text-xs text-red-700 dark:bg-red-950 dark:text-red-400">{{ paymentActionError }}</p>

        <OrderPaymentTools v-if="auth.user" :order="order" :role="auth.user.role" @changed="load()" />

        <!-- Universal payment proof: evidence for payments already recorded as paid (no amount/status change) -->
        <div v-if="showEvidenceForm || (order.payment_evidence && order.payment_evidence.length)" class="mt-3 rounded-lg bg-stone-50 p-3 dark:bg-stone-800/60" data-testid="payment-evidence">
          <p class="mb-1 text-xs font-semibold uppercase tracking-wide text-stone-500 dark:text-stone-400">{{ t('orders.paymentEvidenceTitle') }}</p>
          <ul v-if="order.payment_evidence && order.payment_evidence.length" class="mb-2 space-y-1 text-xs text-stone-600 dark:text-stone-300">
            <li v-for="ev in order.payment_evidence" :key="ev.id">
              <ProtectedFileViewer :url="ev.url" :label="t('orders.paymentEvidenceView')" :filename-base="`bukti-pembayaran-${order.order_no}-${ev.id}`" />
              <span class="ml-1 text-stone-500 dark:text-stone-400">{{ t('orders.paymentEvidenceBy') }} {{ ev.uploaded_by.name }}<template v-if="ev.uploaded_at"> ({{ formatDate(ev.uploaded_at) }})</template></span>
            </li>
          </ul>
          <template v-if="showEvidenceForm">
            <p class="mb-2 text-xs text-stone-500 dark:text-stone-400">{{ t('orders.paymentEvidenceHint') }}</p>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('orders.paymentEvidenceLabel') }}</label>
            <PrimeFileUpload
              :model-value="evidenceFile ? [evidenceFile] : []"
              accept="image/jpeg,image/png,image/webp"
              capture="environment"
              :uploading="uploadingEvidence"
              :progress="uploadProgress"
              :error="paymentActionError"
              test-id="payment-evidence-upload"
              @update:model-value="evidenceFile = $event[0] ?? null"
              @retry="uploadEvidence"
              @cancel="cancelUpload"
            />
            <AppButton class="mt-2" size="sm" :disabled="!evidenceFile || uploadingEvidence" @click="uploadEvidence">
              {{ uploadingEvidence ? t('orders.uploading') : t('orders.paymentEvidenceSend') }}
            </AppButton>
          </template>
        </div>

        <!-- Manual transfer: bank details + proof upload (konsumen) -->
        <template v-if="order.payment_method?.type === 'manual'">
          <div v-if="order.payment_transaction?.instructions" class="mt-3 rounded-lg bg-stone-50 p-2.5 text-sm dark:bg-stone-800/60">
            {{ order.payment_transaction.instructions.bank_name }} — {{ order.payment_transaction.instructions.account_number }}
            a/n {{ order.payment_transaction.instructions.account_name }}
          </div>

          <!-- Finance verifier (Keuangan/Super Admin): the verification section is always visible, even before any proof
               exists, so it is never mistaken for "missing". Nothing is actionable until a proof is submitted. -->
          <p
            v-if="canVerifyBankTransfer && !order.payment_transaction?.bank_transfer_verification && order.payment_status !== 'paid' && order.status !== 'dibatalkan'"
            class="mt-3 rounded-lg bg-amber-50 p-2.5 text-xs text-amber-800 dark:bg-amber-950/40 dark:text-amber-300"
            data-testid="finance-awaiting-proof"
          >{{ t('orders.financeAwaitingProof') }}</p>

          <div v-if="showTransferProofForm" class="mt-3">
            <p v-if="order.payment_transaction?.bank_transfer_verification?.status === 'rejected'" class="mb-2 text-xs text-red-600" data-testid="transfer-proof-rejected">
              {{ t('orders.previousProofRejected', { reason: order.payment_transaction.bank_transfer_verification.rejection_reason ? t('orders.rejectedSuffix', { reason: order.payment_transaction.bank_transfer_verification.rejection_reason }) : '' }) }}
            </p>
            <label v-if="paidByOptions.length > 1" class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Pembayar
              <select v-model="paidBy" class="ml-2 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950">
                <option v-for="o in paidByOptions" :key="o.value" :value="o.value">{{ o.label }}</option>
              </select>
            </label>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('orders.uploadTransferProof') }}</label>
            <PrimeFileUpload
              :model-value="proofFile ? [proofFile] : []"
              accept="image/jpeg,image/png,image/webp"
              capture="environment"
              :uploading="uploadingProof"
              :progress="uploadProgress"
              :error="paymentActionError"
              test-id="transfer-proof-upload"
              @update:model-value="proofFile = $event[0] ?? null"
              @retry="uploadProof"
              @cancel="cancelUpload"
            />
            <AppButton class="mt-2" size="sm" :disabled="!proofFile || uploadingProof" @click="uploadProof">
              {{ uploadingProof ? t('orders.uploading') : t('orders.sendTransferProof') }}
            </AppButton>
          </div>

          <div v-else-if="order.payment_transaction?.bank_transfer_verification" class="mt-3 text-sm">
            <p>
              {{ t('orders.verificationStatusLabel') }}
              <strong>{{ { pending: t('orders.verificationPending'), verified: t('orders.verificationVerified'), rejected: t('orders.verificationRejected') }[order.payment_transaction.bank_transfer_verification.status] }}</strong>
            </p>
            <p v-if="order.payment_transaction.bank_transfer_verification.submitted_on_behalf && order.payment_transaction.bank_transfer_verification.submitted_by" class="text-xs text-stone-500 dark:text-stone-400">
              {{ t('orders.paidOnBehalfBy', { name: order.payment_transaction.bank_transfer_verification.submitted_by.name }) }}
            </p>
            <dl class="mt-1 space-y-0.5 text-xs text-stone-500 dark:text-stone-400">
              <div v-if="order.payment_transaction.bank_transfer_verification.channel === 'cash'">Metode: <strong>Tunai</strong><span v-if="order.payment_transaction.bank_transfer_verification.cash_received_by"> — diterima {{ order.payment_transaction.bank_transfer_verification.cash_received_by.name }}</span><span v-if="order.payment_transaction.bank_transfer_verification.receipt_reference"> (ref {{ order.payment_transaction.bank_transfer_verification.receipt_reference }})</span></div>
              <div v-if="order.payment_transaction.bank_transfer_verification.submitted_amount">Nominal diajukan: <strong>{{ formatRupiah(Number(order.payment_transaction.bank_transfer_verification.submitted_amount)) }}</strong></div>
              <div v-if="order.payment_transaction.bank_transfer_verification.verified_amount">Nominal terverifikasi: <strong>{{ formatRupiah(Number(order.payment_transaction.bank_transfer_verification.verified_amount)) }}</strong><span v-if="order.payment_transaction.bank_transfer_verification.amount_adjustment_reason"> — {{ order.payment_transaction.bank_transfer_verification.amount_adjustment_reason }}</span></div>
              <div>Pembayar: <strong>{{ paidByLabel(order.payment_transaction.bank_transfer_verification.paid_by) }}</strong></div>
              <div v-if="order.payment_transaction.bank_transfer_verification.submitted_by">Bukti di-upload oleh: <strong>{{ roleLabel(order.payment_transaction.bank_transfer_verification.submitted_by.role) }} — {{ order.payment_transaction.bank_transfer_verification.submitted_by.name }}</strong><span v-if="order.payment_transaction.bank_transfer_verification.submitted_at"> ({{ formatDate(order.payment_transaction.bank_transfer_verification.submitted_at) }})</span></div>
              <div v-if="order.payment_transaction.bank_transfer_verification.verified_by">Diverifikasi oleh: <strong>{{ roleLabel(order.payment_transaction.bank_transfer_verification.verified_by.role) }} — {{ order.payment_transaction.bank_transfer_verification.verified_by.name }}</strong><span v-if="order.payment_transaction.bank_transfer_verification.verified_at"> ({{ formatDate(order.payment_transaction.bank_transfer_verification.verified_at) }})</span></div>
            </dl>
            <ProtectedFileViewer
              v-if="order.payment_transaction.bank_transfer_verification.proof_url && order.payment_transaction.bank_transfer_verification.proof_private"
              :url="order.payment_transaction.bank_transfer_verification.proof_url!"
              :label="t('orders.viewTransferProof')"
              :filename-base="`bukti-transfer-${order.order_no}`"
            />
            <a
              v-else-if="order.payment_transaction.bank_transfer_verification.proof_url"
              :href="order.payment_transaction.bank_transfer_verification.proof_url"
              target="_blank" rel="noopener noreferrer"
              class="text-xs font-medium text-brand-600 dark:text-brand-400"
            >
              {{ t('orders.viewTransferProof') }}
            </a>
            <p v-if="order.payment_transaction.bank_transfer_verification.rejection_reason" class="text-xs text-red-600">
              {{ t('orders.rejectionReason', { reason: order.payment_transaction.bank_transfer_verification.rejection_reason }) }}
            </p>

            <!-- Staff verification action -->
            <div
              v-if="canVerifyBankTransfer && order.payment_transaction.bank_transfer_verification.status === 'pending'"
              class="mt-2 space-y-2 rounded-lg bg-stone-50 p-3 dark:bg-stone-800/60"
            >
              <p class="text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('orders.verifyTransfer') }}</p>
              <p class="text-xs text-stone-500 dark:text-stone-400">Nominal diajukan: <strong>{{ formatRupiah(Number(order.payment_transaction.bank_transfer_verification.submitted_amount ?? order.payment_transaction.amount)) }}</strong></p>
              <input v-model="verifiedAmountInput" type="number" min="1" inputmode="numeric" placeholder="Nominal diterima sebenarnya (kosongkan jika sama)" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-1.5 text-xs dark:border-stone-700 dark:bg-stone-950" data-testid="verified-amount" />
              <input v-if="verifiedAmountInput !== ''" v-model="adjustmentReason" type="text" maxlength="255" placeholder="Alasan selisih nominal" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-1.5 text-xs dark:border-stone-700 dark:bg-stone-950" data-testid="adjustment-reason" />
              <input
                v-model="rejectionReason"
                type="text"
                :placeholder="t('orders.rejectionReasonPlaceholder')"
                class="w-full rounded-lg border border-stone-200 bg-white px-3 py-1.5 text-xs dark:border-stone-700 dark:bg-stone-950"
              />
              <p v-if="ownSubmission" class="text-xs text-amber-700 dark:text-amber-400" data-testid="finance-own-submission">{{ t('orders.financeOwnSubmission') }}</p>
              <div class="flex gap-2">
                <AppButton size="sm" :disabled="verifying || ownSubmission" @click="actOnVerification(true)">{{ t('orders.approve') }}</AppButton>
                <AppButton size="sm" variant="danger" :disabled="verifying" @click="actOnVerification(false)">{{ t('orders.reject') }}</AppButton>
              </div>
            </div>
          </div>

          <!-- Keuangan/super_admin: request settlement (pelunasan) of the outstanding DP balance — never an Additional Payment. -->
          <div v-if="canOfferDpSettlement" class="mt-3 rounded-lg bg-stone-50 p-3 dark:bg-stone-800/60">
            <p class="mb-2 text-xs text-stone-500 dark:text-stone-400">{{ t('orders.dpSettlementHint', { amount: formatRupiah(order.payment_summary.remaining_balance) }) }}</p>
            <AppButton size="sm" :disabled="requestingSettlement" @click="requestSettlement">
              {{ requestingSettlement ? t('orders.uploading') : t('orders.requestSettlement') }}
            </AppButton>
          </div>
        </template>

        <!-- COD -->
        <template v-else-if="order.payment_method?.type === 'cod'">
          <!-- Keuangan-only direct paid/unpaid toggle -->
          <div v-if="canSettleCod" class="mt-3">
            <AppButton
              size="sm"
              :variant="order.payment_status === 'paid' ? 'secondary' : 'primary'"
              :disabled="codUpdating"
              @click="toggleCodPaid(order.payment_status !== 'paid')"
            >
              {{ order.payment_status === 'paid' ? t('orders.markUnpaid') : t('orders.markPaid') }}
            </AppButton>
          </div>

          <p
            v-if="isKeuangan && !order.payment_transaction?.cod_payment_proof && order.payment_status !== 'paid' && order.status !== 'dibatalkan'"
            class="mt-3 rounded-lg bg-amber-50 p-2.5 text-xs text-amber-800 dark:bg-amber-950/40 dark:text-amber-300"
            data-testid="finance-awaiting-cod-proof"
          >{{ t('orders.financeAwaitingCodProof') }}</p>

          <!-- Konsumen: upload a photo of the cash handed to the kurir, request Admin mark it paid -->
          <div v-if="showCodProofForm" class="mt-3">
            <template v-if="!order.payment_transaction?.cod_payment_proof || order.payment_transaction.cod_payment_proof.status === 'rejected'">
              <p v-if="order.payment_transaction?.cod_payment_proof?.status === 'rejected'" class="mb-2 text-xs text-red-600">
                {{ t('orders.previousProofRejected', { reason: order.payment_transaction.cod_payment_proof.rejection_reason ? t('orders.rejectedSuffix', { reason: order.payment_transaction.cod_payment_proof.rejection_reason }) : '' }) }}
              </p>
              <label v-if="paidByOptions.length > 1" class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Pembayar
              <select v-model="paidBy" class="ml-2 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950">
                <option v-for="o in paidByOptions" :key="o.value" :value="o.value">{{ o.label }}</option>
              </select>
            </label>
              <label class="mb-2 block text-xs font-medium text-stone-600 dark:text-stone-300">Nominal yang diserahkan ke kurir (kosongkan = seluruh sisa)
                <input v-model.number="codAmount" type="number" min="1" step="1" class="mt-1 w-full rounded-lg border border-stone-200 bg-white px-2 py-1 text-sm dark:border-stone-700 dark:bg-stone-950" data-testid="cod-amount" />
              </label>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('orders.uploadCodProof') }}</label>
              <PrimeFileUpload
                :model-value="codProofFile ? [codProofFile] : []"
                accept="image/jpeg,image/png,image/webp"
                capture="environment"
                :uploading="submittingCodProof"
                :progress="uploadProgress"
                :error="paymentActionError"
                test-id="cod-proof-upload"
                @update:model-value="codProofFile = $event[0] ?? null"
                @retry="uploadCodProof"
                @cancel="cancelUpload"
              />
              <AppButton class="mt-2" size="sm" :disabled="!codProofFile || submittingCodProof" @click="uploadCodProof">
                {{ submittingCodProof ? t('orders.uploading') : t('orders.sendAndRequestConfirm') }}
              </AppButton>
            </template>
            <p v-else-if="order.payment_transaction.cod_payment_proof.status === 'pending'" class="text-sm text-stone-500 dark:text-stone-400">
              {{ t('orders.waitingAdminConfirm') }}
            </p>
          </div>

          <a
            v-if="order.payment_transaction?.cod_payment_proof?.proof_url"
            :href="order.payment_transaction.cod_payment_proof.proof_url"
            target="_blank" rel="noopener noreferrer"
            class="mt-2 inline-block text-xs font-medium text-brand-600 dark:text-brand-400"
            data-testid="cod-proof-link"
          >
            {{ t('orders.viewCodProof') }}
          </a>
          <dl v-if="order.payment_transaction?.cod_payment_proof" class="mt-2 space-y-0.5 text-xs text-stone-500 dark:text-stone-400">
            <div>Pembayar: <strong>{{ paidByLabel(order.payment_transaction.cod_payment_proof.paid_by) }}</strong></div>
            <div v-if="order.payment_transaction.cod_payment_proof.submitted_by">Bukti di-upload oleh: <strong>{{ roleLabel(order.payment_transaction.cod_payment_proof.submitted_by.role) }} — {{ order.payment_transaction.cod_payment_proof.submitted_by.name }}</strong></div>
            <div v-if="order.payment_transaction.cod_payment_proof.verified_by">Diverifikasi oleh: <strong>{{ roleLabel(order.payment_transaction.cod_payment_proof.verified_by.role) }} — {{ order.payment_transaction.cod_payment_proof.verified_by.name }}</strong></div>
          </dl>

          <!-- Keuangan only: confirm or reject the konsumen's COD proof (Sales/Korsal are not approvers).
               The direct paid/unpaid toggle above stays Keuangan-only; this proof-based
               approve/reject reuses the canonical workflow (server re-checks scope). -->
          <div
            v-if="canConfirmCodProof && order.payment_transaction?.cod_payment_proof?.status === 'pending'"
            class="mt-3 space-y-2 rounded-lg bg-stone-50 p-3 dark:bg-stone-800/60"
          >
            <p class="text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('orders.confirmCodProof') }}</p>
            <a
              v-if="order.payment_transaction.cod_payment_proof.proof_url"
              :href="order.payment_transaction.cod_payment_proof.proof_url"
              target="_blank" rel="noopener noreferrer"
              class="block text-xs font-medium text-brand-600 dark:text-brand-400"
            >
              {{ t('orders.viewProofPhoto') }}
            </a>
            <input
              v-model="codRejectionReason"
              type="text"
              :placeholder="t('orders.rejectionReasonPlaceholder')"
              class="w-full rounded-lg border border-stone-200 bg-white px-3 py-1.5 text-xs dark:border-stone-700 dark:bg-stone-950"
            />
            <div class="flex gap-2">
              <AppButton size="sm" :disabled="confirmingCodProof" @click="actOnCodProof(order.payment_transaction.cod_payment_proof.id, true)">{{ t('orders.approve') }}</AppButton>
              <AppButton size="sm" variant="danger" :disabled="confirmingCodProof" @click="actOnCodProof(order.payment_transaction.cod_payment_proof.id, false)">{{ t('orders.reject') }}</AppButton>
            </div>
          </div>
        </template>
      </div>

      <div v-if="canShowCancel">
        <AppButton v-if="!showCancelForm" variant="secondary" @click="showCancelForm = true">{{ t('orders.cancelOrder') }}</AppButton>
        <div v-else class="space-y-2 rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
          <label class="block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('orders.cancelReasonLabel') }}</label>
          <p v-if="cancelError" class="text-xs text-red-600">{{ cancelError }}</p>
          <textarea v-model="cancelReason" rows="2" maxlength="255" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          <p class="text-right text-[11px] text-stone-400">{{ cancelReason.trim().length }}/255</p>
          <div class="flex gap-2">
            <AppButton variant="danger" :disabled="!cancelReason.trim() || cancelReason.trim().length > 255 || cancelling" @click="submitCancel">{{ t('orders.confirmCancel') }}</AppButton>
            <AppButton variant="ghost" @click="showCancelForm = false">{{ t('common.close') }}</AppButton>
          </div>
        </div>
      </div>
    </div>
  </ShopLayout>
</template>
