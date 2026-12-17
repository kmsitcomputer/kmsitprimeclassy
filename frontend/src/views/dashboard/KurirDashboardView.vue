<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import DashboardLayout from '@/layouts/DashboardLayout.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import PrimeFileUpload from '@/components/ui/PrimeFileUpload.vue'
import { useAuthStore } from '@/stores/auth'
import { updateShipmentItemStatus } from '@/api/shipments'
import { handBackRefusal, refuseDelivery } from '@/api/koordinatorLogistics'
import {
  listCourierOrders,
  listCourierReturns,
  pickupReturnItem,
  confirmReturnItem,
  courierDeliveredReport,
  courierReturnPickupsToday,
  type CourierOrder,
  type CourierReturn,
} from '@/api/courier'
import { ApiError } from '@/api/client'
import { formatApiError } from '@/utils/apiError'
import { formatDate, formatRupiah, skuLabel } from '@/utils/format'

const tab = ref<'orders' | 'returns' | 'selesai'>('orders')
const auth = useAuthStore()

/* Sales-Kurir referral visibility (PBR-001) — same code/link/copy UX as ProfileView. */
const isKoordinator = computed(() => auth.user?.role === 'koordinator-kurir')
const isExecutorOnly = computed(() => isSalesKurir.value || isKoordinator.value)
const isCourierRole = computed(() => auth.user?.role === 'kurir')
const isSalesKurir = computed(() => auth.user?.role === 'sales-kurir-sub')
const referralLink = computed(() => (auth.user?.referral_code ? `${window.location.origin}/?ref=${auth.user.referral_code}` : ''))
const referralCopied = ref(false)
const referralLinkCopied = ref(false)
async function copyReferralCode() {
  if (!auth.user?.referral_code) return
  await navigator.clipboard.writeText(auth.user.referral_code)
  referralCopied.value = true
  setTimeout(() => (referralCopied.value = false), 2000)
}
async function copyReferralLink() {
  if (!referralLink.value) return
  await navigator.clipboard.writeText(referralLink.value)
  referralLinkCopied.value = true
  setTimeout(() => (referralLinkCopied.value = false), 2000)
}

const loading = ref(false)
const orders = ref<CourierOrder[]>([])
const recipientNameSearch = ref('')
const returns = ref<CourierReturn[]>([])
const delivered = ref<CourierOrder[]>([])
const ordersPage = ref(1)
const ordersLastPage = ref(1)
const returnsPage = ref(1)
const returnsLastPage = ref(1)
const deliveredPage = ref(1)
const deliveredLastPage = ref(1)
const deliveredFrom = ref('')
const deliveredTo = ref('')
const busyItemId = ref<number | null>(null)
const busyReturnItemId = ref<number | null>(null)
const pickupNoteDraft = ref<Record<number, string>>({})
const pickingUpItemId = ref<number | null>(null)
// Delivery proof (Universal Upload Standard): the item whose proof panel is open, its chosen photo,
// real upload progress and a cancel handle. Selecting a photo is NOT delivery — only the explicit
// submit below calls the unchanged status endpoint, and Admin verification stays separate.
const proofItemId = ref<number | null>(null)
const proofFile = ref<File | null>(null)
const proofProgress = ref<number | null>(null)
const proofError = ref<string | null>(null)
let proofAbort: AbortController | null = null
const errorMessage = ref('')

// GAP-A KPI: return pickups scheduled for TODAY (WIB) the kurir must act on.
// Endpoint is kurir-only — never called for executor-only roles.
const pickupCountToday = ref<number | null>(null)

async function loadOrders(page = ordersPage.value) {
  loading.value = true
  errorMessage.value = ''
  try {
    // Keep coordinators on dispatched work and retain recipient search.
    const search = recipientNameSearch.value.trim()
    const status = isKoordinator.value ? 'dikirim' : undefined
    const { orders: rows, meta } = await listCourierOrders(page, status, search || undefined)
    orders.value = rows
    ordersPage.value = meta.current_page
    ordersLastPage.value = meta.last_page
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal memuat daftar order.'
  } finally {
    loading.value = false
  }
}

async function loadReturns(page = returnsPage.value) {
  loading.value = true
  errorMessage.value = ''
  try {
    const { returns: rows, meta } = await listCourierReturns(page)
    returns.value = rows
    returnsPage.value = meta.current_page
    returnsLastPage.value = meta.last_page
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal memuat daftar retur.'
  } finally {
    loading.value = false
  }
}

async function loadDelivered(page = deliveredPage.value) {
  loading.value = true
  errorMessage.value = ''
  try {
    // R-03 / UAT-R03-01: a Sales-Kurir-Sub has no access to the normal-Kurir delivered report;
    // their completed self_sub history comes from the role-scoped /kurir/orders?status=terkirim.
    const { orders: rows, meta } = isExecutorOnly.value
      ? await listCourierOrders(page, 'terkirim')
      : await courierDeliveredReport(page, deliveredFrom.value || undefined, deliveredTo.value || undefined)
    delivered.value = rows
    deliveredPage.value = meta.current_page
    deliveredLastPage.value = meta.last_page
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal memuat daftar order selesai.'
  } finally {
    loading.value = false
  }
}

function switchTab(next: 'orders' | 'returns' | 'selesai') {
  // Sales-Kurir-Sub has no normal-Kurir return workflow — never call /kurir/returns for them.
  if (next === 'returns' && isExecutorOnly.value) return
  tab.value = next
  if (next === 'orders') loadOrders(1)
  else if (next === 'returns') loadReturns(1)
  else loadDelivered(1)
}

/**
 * LOCKED courier work-unit model (Human UAT): every action targets exactly ONE canonical
 * OrderItem. `updateShipmentItemStatus` transitions only that item — its shipment siblings keep
 * their own state. Busy state and proof inputs are keyed by item id for the same reason.
 */
async function pickup(item: { id: number; shipment_id: number | null }) {
  if (item.shipment_id === null) return
  busyItemId.value = item.id
  try {
    await updateShipmentItemStatus(item.shipment_id, item.id, 'dikirim')
    await loadOrders()
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal mengambil order ini.'
  } finally {
    busyItemId.value = null
  }
}

function openProofPanel(itemId: number | null) {
  if (itemId === null) return
  proofItemId.value = itemId
  proofFile.value = null
  proofProgress.value = null
  proofError.value = null
}

function cancelProofUpload() {
  proofAbort?.abort()
}

function closeProofPanel() {
  proofAbort?.abort()
  proofItemId.value = null
  proofFile.value = null
}

// REM-003: customer refuses the goods at the door → record it, then hand the goods back to the Koordinator.
const refuseItemId = ref<number | null>(null)
const refuseReason = ref('')
const refuseQty = ref<number | null>(null) // partial refusal: refused units (blank = the whole item)
const refuseError = ref<string | null>(null)

async function submitRefusal(item: { id: number; shipment_id: number | null; quantity: number }) {
  const reason = refuseReason.value.trim()
  if (item.shipment_id === null || !reason) return
  busyItemId.value = item.id
  refuseError.value = null
  try {
    await refuseDelivery(item.shipment_id, item.id, reason, refuseQty.value && refuseQty.value < item.quantity ? refuseQty.value : undefined)
    refuseItemId.value = null
    refuseReason.value = ''
    refuseQty.value = null
    await loadOrders()
  } catch (e) {
    refuseError.value = e instanceof ApiError ? formatApiError(e) : 'Gagal mencatat penolakan.'
  } finally {
    busyItemId.value = null
  }
}

async function handBack(refusalId: number, itemId: number) {
  busyItemId.value = itemId
  refuseError.value = null
  try {
    await handBackRefusal(refusalId)
    await loadOrders()
  } catch (e) {
    refuseError.value = e instanceof ApiError ? formatApiError(e) : 'Gagal mengonfirmasi serah terima balik.'
  } finally {
    busyItemId.value = null
  }
}

async function markDelivered(item: { id: number; shipment_id: number | null }) {
  const file = proofFile.value
  if (item.shipment_id === null || !file) return
  busyItemId.value = item.id
  proofError.value = null
  proofProgress.value = null
  proofAbort = new AbortController()
  try {
    await updateShipmentItemStatus(item.shipment_id, item.id, 'terkirim', file, {
      signal: proofAbort.signal,
      onProgress: (p) => { proofProgress.value = p },
    })
    proofItemId.value = null
    proofFile.value = null
    await loadOrders()
  } catch (e) {
    if ((e as { code?: string } | null)?.code === 'ERR_CANCELED') proofError.value = 'Upload dibatalkan.'
    else proofError.value = e instanceof ApiError ? formatApiError(e) : 'Gagal menandai order terkirim. Pastikan foto bukti terlampir.'
  } finally {
    busyItemId.value = null
  }
}

function openPickupNote(itemId: number) {
  pickingUpItemId.value = itemId
  pickupNoteDraft.value[itemId] = ''
}

async function pickupReturn(itemId: number) {
  busyReturnItemId.value = itemId
  try {
    await pickupReturnItem(itemId, pickupNoteDraft.value[itemId]?.trim() || undefined)
    pickingUpItemId.value = null
    await loadReturns()
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal mengambil barang retur ini.'
  } finally {
    busyReturnItemId.value = null
  }
}

async function confirmReturn(itemId: number, received: boolean) {
  busyReturnItemId.value = itemId
  try {
    await confirmReturnItem(itemId, received)
    await loadReturns()
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal mengonfirmasi barang retur ini.'
  } finally {
    busyReturnItemId.value = null
  }
}

onMounted(() => {
  loadOrders(1)
  // GAP-A KPI — only the normal-Kurir role has the return-pickup workflow.
  if (auth.user?.role === 'kurir') {
    courierReturnPickupsToday()
      .then((d) => (pickupCountToday.value = d.count))
      .catch(() => {
        // KPI is non-essential; a failed read never blocks the rest of the dashboard.
      })
  }
})
</script>

<template>
  <DashboardLayout>
    <h1 class="mb-1 font-display text-2xl font-semibold text-stone-800 dark:text-stone-100">Pengiriman Saya</h1>
    <p class="mb-5 text-sm text-stone-500 dark:text-stone-400">
      Ambil order untuk dikirim, tandai terkirim dengan foto bukti, dan kelola pengambilan retur.
    </p>

    <!-- UAT-007: Koordinator Kurir holds both responsibilities — Dispatch (coordinate/assign) and
         Pengiriman Saya (execute own assigned shipments). This view reuses the existing courier
         dashboard queue (no duplicate dashboard); the hint below keeps the Dispatch entry
         discoverable when the own-delivery queue is still empty. -->
    <div
      v-if="isKoordinator"
      class="mb-5 rounded-2xl border border-brand-200 bg-brand-50 p-4 text-sm dark:border-brand-900 dark:bg-brand-950/40"
    >
      <p class="font-medium text-stone-700 dark:text-stone-200">
        Anda masuk sebagai Koordinator Kurir — kelola antrean cabang di
        <RouterLink :to="{ name: 'dispatch' }" class="font-semibold text-brand-700 hover:underline dark:text-brand-300">Dispatch</RouterLink>
        (termasuk <em>Ambil Pengiriman</em> untuk mengantar sendiri), lalu kerjakan pengiriman Anda di sini.
      </p>
    </div>

    <div
      v-if="isSalesKurir && auth.user?.referral_code"
      class="mb-5 rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900"
    >
      <p class="text-xs uppercase text-stone-400 dark:text-stone-500">Kode Referral Saya</p>
      <div class="mt-1 flex flex-wrap items-center gap-2">
        <code class="rounded-lg bg-stone-100 px-3 py-2 text-sm font-semibold tracking-wide text-stone-800 dark:bg-stone-800 dark:text-stone-100">{{ auth.user.referral_code }}</code>
        <button type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" @click="copyReferralCode">
          {{ referralCopied ? 'Tersalin!' : 'Salin' }}
        </button>
      </div>
      <p class="mb-1 mt-3 text-xs text-stone-400">Link Referral</p>
      <div class="flex flex-wrap items-center gap-2">
        <code class="max-w-full truncate rounded-lg bg-stone-100 px-3 py-2 text-xs text-stone-700 dark:bg-stone-800 dark:text-stone-200">{{ referralLink }}</code>
        <button type="button" class="shrink-0 text-xs font-medium text-brand-600 dark:text-brand-400" @click="copyReferralLink">
          {{ referralLinkCopied ? 'Link referral berhasil disalin.' : 'Salin Link' }}
        </button>
      </div>
    </div>

    <!-- GAP-A KPI: pickup retur yang dijadwalkan hari ini (WIB) — giliran Kurir ini. -->
    <div v-if="isCourierRole && pickupCountToday !== null" class="mb-4 flex items-center gap-3 rounded-2xl border border-stone-200 bg-white p-4 shadow-sm dark:border-stone-800 dark:bg-stone-900">
      <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-brand-100 font-display text-lg font-semibold text-brand-700 dark:bg-brand-950 dark:text-brand-300">
        {{ pickupCountToday }}
      </div>
      <div>
        <p class="text-sm font-medium text-stone-800 dark:text-stone-100">Pickup Retur Hari Ini</p>
        <p class="text-xs text-stone-500 dark:text-stone-400">
          {{ pickupCountToday > 0 ? 'Ada penjemputan retur yang dijadwalkan hari ini — cek tab Retur.' : 'Tidak ada penjemputan retur yang dijadwalkan hari ini.' }}
        </p>
      </div>
    </div>

    <div class="mb-5 flex gap-2 border-b border-stone-200 dark:border-stone-800">
      <button
        type="button"
        class="border-b-2 px-3 py-2 text-sm font-medium"
        :class="tab === 'orders' ? 'border-brand-600 text-brand-700 dark:border-brand-400 dark:text-brand-300' : 'border-transparent text-stone-500 dark:text-stone-400'"
        @click="switchTab('orders')"
      >
        Order
      </button>
      <button
        v-if="!isExecutorOnly"
        type="button"
        class="border-b-2 px-3 py-2 text-sm font-medium"
        :class="tab === 'returns' ? 'border-brand-600 text-brand-700 dark:border-brand-400 dark:text-brand-300' : 'border-transparent text-stone-500 dark:text-stone-400'"
        @click="switchTab('returns')"
      >
        Retur
      </button>
      <button
        type="button"
        class="border-b-2 px-3 py-2 text-sm font-medium"
        :class="tab === 'selesai' ? 'border-brand-600 text-brand-700 dark:border-brand-400 dark:text-brand-300' : 'border-transparent text-stone-500 dark:text-stone-400'"
        @click="switchTab('selesai')"
      >
        Selesai
      </button>
    </div>

    <form v-if="tab === 'orders'" class="mb-4 flex flex-wrap items-end gap-2" @submit.prevent="loadOrders(1)">
      <label class="flex min-w-56 flex-1 flex-col gap-1 text-xs text-stone-500 dark:text-stone-400">
        Cari nama penerima
        <input v-model="recipientNameSearch" data-testid="courier-recipient-search" type="search" maxlength="100"
          placeholder="Masukkan nama penerima" class="rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
      </label>
      <button type="submit" class="rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm font-medium text-stone-700 hover:bg-stone-50 dark:border-stone-700 dark:bg-stone-900 dark:text-stone-200 dark:hover:bg-stone-800">
        Cari
      </button>
    </form>

    <p v-if="errorMessage" class="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700 dark:bg-red-950 dark:text-red-300">
      {{ errorMessage }}
    </p>

    <p v-if="loading" class="text-sm text-stone-500 dark:text-stone-400">Memuat...</p>

    <template v-else-if="tab === 'orders'">
      <p v-if="orders.length === 0" class="text-sm text-stone-500 dark:text-stone-400">
        {{ recipientNameSearch.trim() ? 'Tidak ada pengiriman dengan nama penerima tersebut.' : 'Tidak ada order saat ini.' }}
        <template v-if="isKoordinator">
          Pengiriman yang Anda ambil di
          <RouterLink :to="{ name: 'dispatch' }" class="font-medium text-brand-700 hover:underline dark:text-brand-300">Dispatch</RouterLink>
          akan muncul di sini.
        </template>
      </p>
      <div v-else class="space-y-3">
        <div
          v-for="order in orders"
          :key="order.id"
          class="rounded-2xl border border-stone-200 bg-white p-4 shadow-sm dark:border-stone-800 dark:bg-stone-900"
        >
          <div class="mb-2 flex items-start justify-between gap-2">
            <div>
              <RouterLink :to="{ name: 'order-detail', params: { id: order.id } }" class="font-semibold text-stone-800 hover:underline dark:text-stone-100">
                {{ order.order_no }}
              </RouterLink>
              <p class="text-xs text-stone-400 dark:text-stone-500">{{ order.status }}</p>
            </div>
          </div>
          <!-- R-04: unassigned pre-claim queue rows withhold recipient contact/address until claimed. -->
          <div v-if="order.detail_available === false" class="mb-3 text-sm text-stone-500 dark:text-stone-400">
            {{ order.regency }}<span v-if="order.province">, {{ order.province }}</span> — detail penerima tersedia setelah order diambil.
          </div>
          <div v-else class="mb-3 text-sm text-stone-600 dark:text-stone-300">
            <p class="font-medium">{{ order.recipient_name }} · {{ order.recipient_phone }}</p>
            <p class="text-stone-500 dark:text-stone-400">
              {{ order.address }}, {{ order.village }}, {{ order.district }}, {{ order.regency }}, {{ order.province }}
            </p>
            <p v-if="order.notes" class="mt-2 whitespace-pre-wrap rounded-lg bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:bg-amber-950/30 dark:text-amber-200">Catatan Pesanan: {{ order.notes }}</p>
          </div>
          <ul class="mb-3 space-y-1 text-sm text-stone-600 dark:text-stone-300">
            <li v-for="item in order.items" :key="item.id" class="flex flex-wrap items-center justify-between gap-2">
              <span>
                {{ item.product_name }}<span v-if="item.variation_label"> — {{ item.variation_label }}</span> × {{ item.quantity }}
                <span class="block text-xs text-stone-400 dark:text-stone-500">{{ skuLabel(item.sku) }}</span>
                <span v-if="item.requested_delivery_date" class="block text-xs text-stone-400 dark:text-stone-500">
                  Kirim: {{ formatDate(item.requested_delivery_date) }}
                </span>
              </span>
              <span class="flex shrink-0 items-center gap-2">
                <span class="text-xs text-stone-400 dark:text-stone-500">{{ item.status }}</span>
                <button
                  v-if="item.shipment_id && item.status === 'diproses'"
                  type="button"
                  class="rounded-lg bg-brand-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-brand-700 disabled:opacity-50"
                  :disabled="busyItemId === item.id"
                  @click="pickup(item)"
                >
                  Ambil
                </button>
                <template v-else-if="item.shipment_id && item.status === 'dikirim' && item.open_refusal">
                  <span class="text-xs text-amber-700">
                    {{ item.open_refusal.status === 'with_courier' ? 'Ditolak pelanggan' : 'Menunggu konfirmasi Koordinator' }}
                  </span>
                  <button
                    v-if="item.open_refusal.status === 'with_courier'"
                    type="button"
                    class="rounded-lg bg-amber-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-700 disabled:opacity-50"
                    :disabled="busyItemId === item.id"
                    @click="handBack(item.open_refusal.id, item.id)"
                  >
                    Serahkan ke Koordinator
                  </button>
                </template>
                <template v-else-if="item.shipment_id && item.status === 'dikirim'">
                  <button
                    v-if="item.delivery_mode !== 'self_sub'"
                    type="button"
                    class="rounded-lg border border-amber-600 px-3 py-1.5 text-xs font-medium text-amber-700 hover:bg-amber-50 disabled:opacity-50"
                    :disabled="busyItemId === item.id"
                    @click="refuseItemId = item.id; refuseError = null"
                  >
                    Ditolak
                  </button>
                  <button
                    type="button"
                    class="flex items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700 disabled:opacity-50"
                    :disabled="busyItemId === item.id"
                    @click="openProofPanel(item.id)"
                  >
                    <AppIcon name="upload" :size="14" /> Terkirim
                  </button>
                </template>
              </span>
              <div v-if="refuseItemId === item.id" class="mt-2 w-full basis-full rounded-xl border border-amber-300 bg-amber-50 p-3 text-xs dark:bg-stone-900">
                <label class="block font-medium">Alasan penolakan pelanggan
                  <input v-model="refuseReason" type="text" maxlength="255" class="mt-1 w-full rounded-lg border border-stone-200 px-2 py-1 dark:border-stone-700 dark:bg-stone-950" />
                </label>
                <label v-if="item.quantity > 1" class="mt-2 block font-medium">Jumlah yang ditolak (kosongkan = semua {{ item.quantity }})
                  <input v-model.number="refuseQty" type="number" min="1" :max="item.quantity" class="mt-1 w-24 rounded-lg border border-stone-200 px-2 py-1 dark:border-stone-700 dark:bg-stone-950" />
                </label>
                <p v-if="refuseError" role="alert" class="mt-1 text-red-600">{{ refuseError }}</p>
                <div class="mt-2 flex gap-2">
                  <button type="button" class="rounded-lg bg-amber-600 px-3 py-1.5 font-medium text-white disabled:opacity-50" :disabled="!refuseReason.trim() || busyItemId === item.id" @click="submitRefusal(item)">Catat Penolakan</button>
                  <button type="button" class="rounded-lg px-3 py-1.5 font-medium text-stone-600" :disabled="busyItemId === item.id" @click="refuseItemId = null">Batal</button>
                </div>
              </div>
              <div v-if="proofItemId === item.id" class="mt-2 w-full basis-full rounded-xl border border-stone-200 bg-stone-50 p-3 dark:border-stone-700 dark:bg-stone-900">
                <PrimeFileUpload
                  :model-value="proofFile ? [proofFile] : []"
                  label="Foto bukti pengiriman"
                  required
                  accept="image/jpeg,image/png,image/webp"
                  capture="environment"
                  :uploading="busyItemId === item.id"
                  :progress="proofProgress"
                  :error="proofError"
                  :test-id="`kurir-delivery-proof-${item.id}`"
                  @update:model-value="proofFile = $event[0] ?? null"
                  @retry="markDelivered(item)"
                  @cancel="cancelProofUpload"
                />
                <div class="mt-2 flex gap-2">
                  <button type="button" class="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700 disabled:opacity-50" :disabled="!proofFile || busyItemId === item.id" @click="markDelivered(item)">Kirim bukti &amp; tandai terkirim</button>
                  <button type="button" class="rounded-lg px-3 py-1.5 text-xs font-medium text-stone-600 hover:bg-stone-100 dark:text-stone-300" :disabled="busyItemId === item.id" @click="closeProofPanel">Tutup</button>
                </div>
              </div>
            </li>
          </ul>
        </div>
      </div>

      <div v-if="ordersLastPage > 1" class="mt-6 flex items-center justify-center gap-2 text-sm">
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="ordersPage <= 1"
          @click="loadOrders(ordersPage - 1)"
        >
          Sebelumnya
        </button>
        <span class="text-stone-500">{{ ordersPage }} / {{ ordersLastPage }}</span>
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="ordersPage >= ordersLastPage"
          @click="loadOrders(ordersPage + 1)"
        >
          Berikutnya
        </button>
      </div>
    </template>

    <template v-else-if="tab === 'returns'">
      <p v-if="returns.length === 0" class="text-sm text-stone-500 dark:text-stone-400">Tidak ada retur saat ini.</p>
      <div v-else class="space-y-3">
        <div
          v-for="ret in returns"
          :key="ret.id"
          class="rounded-2xl border border-stone-200 bg-white p-4 shadow-sm dark:border-stone-800 dark:bg-stone-900"
        >
          <div class="mb-2">
            <RouterLink :to="{ name: 'order-detail', params: { id: ret.order_id } }" class="font-semibold text-stone-800 hover:underline dark:text-stone-100">
              {{ ret.order_no }}
            </RouterLink>
            <p class="text-xs text-stone-400 dark:text-stone-500">Alasan: {{ ret.reason }}</p>
          </div>
          <ul class="space-y-2 text-sm text-stone-600 dark:text-stone-300">
            <li v-for="item in ret.items" :key="item.id" class="space-y-1.5">
              <div class="flex items-center justify-between gap-2">
                <span>
                  {{ item.product_name }}<span v-if="item.variation_label"> — {{ item.variation_label }}</span> × {{ item.quantity_returned }}
                  <span class="block text-xs text-stone-400 dark:text-stone-500">{{ skuLabel(item.sku) }}</span>
                  <span v-if="item.pickup_scheduled_for" class="block text-xs font-medium text-brand-700 dark:text-brand-300">
                    Jadwal pickup: {{ formatDate(item.pickup_scheduled_for) }}
                  </span>
                </span>
                <span class="flex shrink-0 items-center gap-2">
                  <button
                    v-if="!item.picked_up_by_me && pickingUpItemId !== item.id"
                    type="button"
                    class="rounded-lg bg-brand-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-brand-700 disabled:opacity-50"
                    :disabled="busyReturnItemId === item.id"
                    @click="openPickupNote(item.id)"
                  >
                    Ambil Barang
                  </button>
                  <template v-else-if="item.picked_up_by_me">
                    <button
                      type="button"
                      class="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700 disabled:opacity-50"
                      :disabled="busyReturnItemId === item.id"
                      @click="confirmReturn(item.id, true)"
                    >
                      Refund
                    </button>
                    <button
                      type="button"
                      class="rounded-lg bg-stone-200 px-3 py-1.5 text-xs font-medium text-stone-700 hover:bg-stone-300 disabled:opacity-50 dark:bg-stone-700 dark:text-stone-200"
                      :disabled="busyReturnItemId === item.id"
                      @click="confirmReturn(item.id, false)"
                    >
                      Terkirim
                    </button>
                  </template>
                </span>
              </div>

              <!-- Pickup note: attached once, before the item is claimed. -->
              <div v-if="pickingUpItemId === item.id" class="flex items-center gap-2">
                <input
                  v-model="pickupNoteDraft[item.id]"
                  type="text"
                  placeholder="Catatan kondisi barang (opsional)"
                  class="flex-1 rounded-lg border border-stone-200 bg-white px-2 py-1 text-xs dark:border-stone-700 dark:bg-stone-950"
                />
                <button
                  type="button"
                  class="rounded-lg bg-brand-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-brand-700 disabled:opacity-50"
                  :disabled="busyReturnItemId === item.id"
                  @click="pickupReturn(item.id)"
                >
                  Konfirmasi Ambil
                </button>
                <button type="button" class="text-xs text-stone-400" @click="pickingUpItemId = null">Batal</button>
              </div>
              <p v-else-if="item.condition_note" class="text-xs text-stone-400">Catatan: {{ item.condition_note }}</p>
            </li>
          </ul>
        </div>
      </div>

      <div v-if="returnsLastPage > 1" class="mt-6 flex items-center justify-center gap-2 text-sm">
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="returnsPage <= 1"
          @click="loadReturns(returnsPage - 1)"
        >
          Sebelumnya
        </button>
        <span class="text-stone-500">{{ returnsPage }} / {{ returnsLastPage }}</span>
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="returnsPage >= returnsLastPage"
          @click="loadReturns(returnsPage + 1)"
        >
          Berikutnya
        </button>
      </div>
    </template>

    <template v-else>
      <div v-if="!isExecutorOnly" class="mb-5 flex flex-wrap items-end gap-3 rounded-xl border border-stone-200 bg-white p-3 dark:border-stone-800 dark:bg-stone-900">
        <label class="text-sm text-stone-600 dark:text-stone-300">
          Dari
          <input v-model="deliveredFrom" type="date" class="mt-1 block rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
        </label>
        <label class="text-sm text-stone-600 dark:text-stone-300">
          Sampai
          <input v-model="deliveredTo" type="date" class="mt-1 block rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
        </label>
        <button
          type="button"
          class="rounded-lg bg-stone-800 px-3 py-2 text-xs font-medium text-white hover:bg-stone-900 dark:bg-stone-100 dark:text-stone-900"
          @click="loadDelivered(1)"
        >
          Terapkan
        </button>
      </div>

      <p v-if="delivered.length === 0" class="text-sm text-stone-500 dark:text-stone-400">Belum ada order selesai.</p>
      <div v-else class="space-y-3">
        <div
          v-for="order in delivered"
          :key="order.id"
          class="rounded-2xl border border-stone-200 bg-white p-4 shadow-sm dark:border-stone-800 dark:bg-stone-900"
        >
          <div class="flex items-start justify-between gap-2">
            <div>
              <RouterLink :to="{ name: 'order-detail', params: { id: order.id } }" class="font-semibold text-stone-800 hover:underline dark:text-stone-100">
                {{ order.order_no }}
              </RouterLink>
              <p class="text-xs text-stone-500 dark:text-stone-400">{{ order.recipient_name }}</p>
            </div>
            <span v-if="order.fee_amount != null" class="shrink-0 font-display text-sm font-semibold text-emerald-700 dark:text-emerald-400">
              {{ formatRupiah(order.fee_amount) }}
            </span>
          </div>
        </div>
      </div>

      <div v-if="deliveredLastPage > 1" class="mt-6 flex items-center justify-center gap-2 text-sm">
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="deliveredPage <= 1"
          @click="loadDelivered(deliveredPage - 1)"
        >
          Sebelumnya
        </button>
        <span class="text-stone-500">{{ deliveredPage }} / {{ deliveredLastPage }}</span>
        <button
          type="button"
          class="rounded-lg border border-stone-200 px-3 py-1.5 disabled:opacity-40 dark:border-stone-700"
          :disabled="deliveredPage >= deliveredLastPage"
          @click="loadDelivered(deliveredPage + 1)"
        >
          Berikutnya
        </button>
      </div>
    </template>
  </DashboardLayout>
</template>
