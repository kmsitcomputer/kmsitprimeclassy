<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import DashboardLayout from '@/layouts/DashboardLayout.vue'
import AppButton from '@/components/ui/AppButton.vue'
import PasswordInput from '@/components/ui/PasswordInput.vue'
import {
  getAgentShippingProviders,
  toggleAgentShippingProvider,
  saveAgentShippingProviderConfig,
  getKurirTokoTariff,
  saveKurirTokoTariff,
  searchRajaOngkirDestinations,
  testRajaOngkirConnection,
  testOpenRouteConnection,
  getAgentShippingCouriers,
  saveAgentShippingCouriers,
  type RajaOngkirDestination,
  type AgentShippingProviderRow,
  type AgentCourierRow,
} from '@/api/agentSettings'
import { ApiError } from '@/api/client'

/**
 * Agen-only: enable/disable RajaOngkir & OpenRoute for this agen's own
 * branch, plus the agen's own credentials (and, for OpenRoute, per-km rate
 * settings) — never another agen's branch, and never shared with them. A
 * provider super_admin has disabled globally stays disabled here regardless
 * of this toggle.
 */

const providers = ref<AgentShippingProviderRow[]>([])
const loading = ref(true)
const loadError = ref<string | null>(null)
const togglingId = ref<number | null>(null)
const errors = ref<Record<string, string[]>>({})
const generalError = ref<string | null>(null)
const submitting = ref(false)

const rajaOngkirForm = reactive({ api_key: '', origin_destination_id: '', origin_label: '', origin_search: 'Kota Bandung' })
const destinationResults = ref<RajaOngkirDestination[]>([])
const searchingDestination = ref(false)
const connectionStatus = ref<'idle' | 'connected' | 'failed'>('idle')
const openRouteForm = reactive({ api_key: '', profile: 'driving-car', test_latitude: '', test_longitude: '' })
/** Kurir Toko tariff: its own record, independent of ORS/KMSIT status and credentials. */
const tariffForm = reactive({ price_per_km: '', minimum_distance_km: '', minimum_charge: '' })
const tariffSaving = ref(false)
const tariffNotice = ref<{ kind: 'ok' | 'err'; text: string } | null>(null)
const kmsitForm = reactive({ base_url: '', profile: 'car', token: '', test_latitude: '', test_longitude: '' })
const kmsitConnection = ref<{ distance_km: number; duration_seconds: number } | null>(null)
const kmsitStatus = ref<'idle' | 'connected' | 'failed'>('idle')
const kmsitReason = ref('')

/** Safe server-provided reason codes only (never a URL, token or response body). */
const KMSIT_REASONS: Record<string, string> = {
  not_found: 'server menjawab 404 — alamat/path gateway tidak ditemukan (alamat server harus berupa origin gateway)',
  invalid_credential: 'API key ditolak server (401) — periksa API key',
  forbidden: 'API key tidak memiliki izin routes:read (403)',
  missing_credential: 'API key belum diisi',
  invalid_profile: 'profil harus car atau motorcycle',
  endpoint_blocked: 'alamat ditolak kebijakan keamanan (harus https dan publik)',
  connection_error: 'server tidak dapat dihubungi',
  route_not_found: 'server tidak menemukan rute / titik tidak dapat disnap ke jalan',
  validation_error: 'titik tidak valid atau di luar cakupan layanan (Bandung Raya)',
  rate_limited: 'kuota/batas permintaan server tercapai (429)',
  upstream_unavailable: 'mesin routing server sedang tidak tersedia',
  invalid_response: 'jawaban server bukan rute gateway yang valid',
  provider_error: 'server menjawab dengan galat',
}
const openRouteConnection = ref<{ distance_km: number; duration_seconds: number } | null>(null)
const openRouteConnectionStatus = ref<'idle' | 'connected' | 'failed'>('idle')

/* ---------- RajaOngkir courier checkboxes: provider-supported list ∩ this agen's own enabled set ---------- */
const courierList = ref<AgentCourierRow[]>([])
const loadingCouriers = ref(false)
const courierSaving = ref(false)
const courierSuccess = ref(false)
const courierError = ref<string | null>(null)

async function loadCouriers(providerId: number) {
  loadingCouriers.value = true
  try {
    courierList.value = await getAgentShippingCouriers(providerId)
  } catch {
    courierList.value = []
  } finally {
    loadingCouriers.value = false
  }
}

function selectAllCouriers() {
  courierList.value = courierList.value.map((c) => ({ ...c, enabled: true }))
}
function selectNoCouriers() {
  courierList.value = courierList.value.map((c) => ({ ...c, enabled: false }))
}

async function saveCouriers() {
  const provider = rajaOngkir()
  if (!provider) return
  courierSaving.value = true
  courierSuccess.value = false
  courierError.value = null
  try {
    const enabledCodes = courierList.value.filter((c) => c.enabled).map((c) => c.code)
    await saveAgentShippingCouriers(provider.id, enabledCodes)
    courierSuccess.value = true
    setTimeout(() => (courierSuccess.value = false), 3000)
  } catch (e) {
    courierError.value = e instanceof ApiError ? e.message : 'Pengaturan kurir gagal disimpan.'
  } finally {
    courierSaving.value = false
  }
}

async function load() {
  loading.value = true
  loadError.value = null
  try {
    providers.value = await getAgentShippingProviders()
    const savedRajaOngkir = providers.value.find((provider) => provider.code === 'rajaongkir')
    if (savedRajaOngkir?.configured) {
      rajaOngkirForm.origin_destination_id = savedRajaOngkir.origin_destination_id || ''
      rajaOngkirForm.origin_label = savedRajaOngkir.origin || ''
    }
    if (savedRajaOngkir) {
      await loadCouriers(savedRajaOngkir.id)
    }
    const savedKmsit = providers.value.find((provider) => provider.code === 'kmsit')
    if (savedKmsit) {
      kmsitForm.base_url = savedKmsit.base_url || ''
      kmsitForm.profile = savedKmsit.profile === 'motorcycle' ? 'motorcycle' : 'car' // legacy 'driving' = car
      kmsitForm.token = '' // never pre-filled: the stored token is not readable
    }
    const savedOpenRoute = providers.value.find((provider) => provider.code === 'openroute')
    if (savedOpenRoute) {
      openRouteForm.profile = savedOpenRoute.profile || 'driving-car'
    }
    const tariff = await getKurirTokoTariff().catch(() => null)
    if (tariff) {
      tariffForm.price_per_km = String(tariff.price_per_km)
      tariffForm.minimum_distance_km = String(tariff.minimum_distance_km)
      tariffForm.minimum_charge = String(tariff.minimum_charge)
    }
  } catch (e) {
    loadError.value = e instanceof ApiError ? e.message : 'Gagal memuat penyedia ekspedisi.'
  } finally {
    loading.value = false
  }
}
onMounted(load)

async function toggle(provider: AgentShippingProviderRow) {
  togglingId.value = provider.id
  try {
    await toggleAgentShippingProvider(provider.id)
    await load()
  } finally {
    togglingId.value = null
  }
}

async function saveRajaOngkir() {
  const rajaOngkir = providers.value.find((p) => p.code === 'rajaongkir')
  if (!rajaOngkir) return
  submitting.value = true
  errors.value = {}
  generalError.value = null
  try {
    const enabledCodes = courierList.value.filter((c) => c.enabled).map((c) => c.code)
    await saveAgentShippingProviderConfig(rajaOngkir.id, {
      config: {
        api_key: rajaOngkirForm.api_key,
        api_version: 'komerce_v2',
        origin_destination_id: rajaOngkirForm.origin_destination_id,
        origin_label: rajaOngkirForm.origin_label,
        origin_search: rajaOngkirForm.origin_search,
        couriers: enabledCodes,
      },
    })
    await load()
  } catch (e) {
    if (e instanceof ApiError) {
      generalError.value = e.message
      errors.value = e.errors ?? {}
    }
  } finally {
    submitting.value = false
  }
}

async function searchOrigins() {
  const provider = rajaOngkir()
  if (!provider || rajaOngkirForm.origin_search.trim().length < 3) return
  searchingDestination.value = true
  try { destinationResults.value = await searchRajaOngkirDestinations(provider.id, rajaOngkirForm.origin_search, rajaOngkirForm.api_key) }
  catch { destinationResults.value = []; generalError.value = 'Pencarian origin RajaOngkir gagal.' }
  finally { searchingDestination.value = false }
}
function selectOrigin(origin: RajaOngkirDestination) {
  rajaOngkirForm.origin_destination_id = origin.id
  rajaOngkirForm.origin_label = origin.label
  destinationResults.value = []
}
async function testConnection() {
  const provider = rajaOngkir()
  if (!provider) return
  connectionStatus.value = 'idle'
  try { await testRajaOngkirConnection(provider.id); connectionStatus.value = 'connected' }
  catch { connectionStatus.value = 'failed' }
}

async function saveOpenRoute() {
  const openRoute = providers.value.find((p) => p.code === 'openroute')
  if (!openRoute) return
  submitting.value = true
  errors.value = {}
  generalError.value = null
  try {
    await saveAgentShippingProviderConfig(openRoute.id, {
      config: { api_key: openRouteForm.api_key, profile: openRouteForm.profile },
    })
    await load()
  } catch (e) {
    if (e instanceof ApiError) {
      generalError.value = e.message
      errors.value = e.errors ?? {}
    }
  } finally {
    submitting.value = false
  }
}

async function testOpenRoute() {
  const provider = openRoute()
  if (!provider) return
  openRouteConnectionStatus.value = 'idle'
  openRouteConnection.value = null
  try {
    openRouteConnection.value = await testOpenRouteConnection(provider.id, Number(openRouteForm.test_latitude), Number(openRouteForm.test_longitude))
    openRouteConnectionStatus.value = 'connected'
  } catch {
    openRouteConnectionStatus.value = 'failed'
  }
}

async function saveTariff() {
  tariffSaving.value = true
  tariffNotice.value = null
  try {
    await saveKurirTokoTariff({
      price_per_km: Number(tariffForm.price_per_km),
      minimum_distance_km: Number(tariffForm.minimum_distance_km),
      minimum_charge: tariffForm.minimum_charge ? Number(tariffForm.minimum_charge) : 0,
    })
    tariffNotice.value = { kind: 'ok', text: 'Tarif Kurir Toko disimpan.' }
  } catch (e) {
    tariffNotice.value = { kind: 'err', text: e instanceof ApiError ? e.message : 'Tarif gagal disimpan.' }
  } finally {
    tariffSaving.value = false
  }
}

async function saveKmsit() {
  const provider = kmsit()
  if (!provider) return
  submitting.value = true
  errors.value = {}
  generalError.value = null
  try {
    await saveAgentShippingProviderConfig(provider.id, {
      config: { base_url: kmsitForm.base_url.trim(), profile: kmsitForm.profile, ...(kmsitForm.token ? { token: kmsitForm.token } : {}) },
    })
    await load()
  } catch (e) {
    if (e instanceof ApiError) {
      generalError.value = e.message
      errors.value = e.errors ?? {}
    }
  } finally {
    submitting.value = false
  }
}

async function testKmsit() {
  const provider = kmsit()
  if (!provider) return
  kmsitStatus.value = 'idle'
  kmsitReason.value = ''
  kmsitConnection.value = null
  try {
    kmsitConnection.value = await testOpenRouteConnection(provider.id, Number(kmsitForm.test_latitude), Number(kmsitForm.test_longitude))
    kmsitStatus.value = 'connected'
  } catch (e) {
    kmsitStatus.value = 'failed'
    const code = e instanceof ApiError ? e.errors?.reason?.[0] : undefined
    kmsitReason.value = code ? (KMSIT_REASONS[code] ?? '') : ''
  }
}

const kmsit = () => providers.value.find((p) => p.code === 'kmsit')
const rajaOngkir = () => providers.value.find((p) => p.code === 'rajaongkir')
const openRoute = () => providers.value.find((p) => p.code === 'openroute')
</script>

<template>
  <DashboardLayout>
    <h1 class="mb-1 font-display text-xl font-semibold text-stone-800 dark:text-stone-100">Ekspedisi Saya</h1>
    <p class="mb-5 text-sm text-stone-500 dark:text-stone-400">
      Aktifkan/nonaktifkan RajaOngkir dan OpenRoute serta atur kredensial dan tarif Anda sendiri — terpisah dari agen
      lain, dan tidak memengaruhi status aktif global.
    </p>

    <div v-if="loading" class="space-y-3">
      <div v-for="i in 2" :key="i" class="h-32 animate-pulse rounded-2xl bg-stone-100 dark:bg-stone-800" />
    </div>
    <p v-else-if="loadError" class="rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700 dark:bg-red-950 dark:text-red-300">{{ loadError }}</p>

    <div v-else class="space-y-4">
      <!-- RajaOngkir -->
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">RajaOngkir</h2>
            <p class="text-xs text-stone-400">RajaOngkir/Komerce V2 · tarif ekspedisi berdasarkan destination ID resmi.</p>
            <p v-if="rajaOngkir() && !rajaOngkir()!.globally_active" class="mt-1 text-xs font-medium text-amber-600 dark:text-amber-400">
              Dinonaktifkan secara global oleh Super Admin — toggle di sini tidak akan mengaktifkannya.
            </p>
          </div>
          <div class="flex items-center gap-2">
            <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="rajaOngkir()?.is_active ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-400' : 'bg-stone-100 text-stone-500 dark:bg-stone-800'">
              {{ rajaOngkir()?.is_active ? 'Aktif' : 'Nonaktif' }}
            </span>
            <AppButton size="sm" variant="secondary" :disabled="togglingId === rajaOngkir()?.id" @click="toggle(rajaOngkir()!)">{{ rajaOngkir()?.is_active ? 'Nonaktifkan' : 'Aktifkan' }}</AppButton>
          </div>
        </div>

        <form class="mt-3 space-y-2.5" @submit.prevent="saveRajaOngkir">
          <p v-if="generalError" class="rounded-lg bg-red-50 p-2 text-xs text-red-700 dark:bg-red-950 dark:text-red-400">{{ generalError }}</p>
          <div>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">API Key</label>
            <PasswordInput v-model="rajaOngkirForm.api_key" autocomplete="off" />
            <p v-if="rajaOngkir()?.configured" class="mt-0.5 text-[11px] text-stone-400" data-test="raja-api-key-hint">API key tersimpan. Kosongkan untuk mempertahankan, isi untuk mengganti.</p>
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Cari origin resmi</label>
            <div class="flex gap-2"><input v-model="rajaOngkirForm.origin_search" type="text" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" /><AppButton size="sm" variant="secondary" type="button" :disabled="searchingDestination" @click="searchOrigins">Cari</AppButton></div>
            <button v-for="origin in destinationResults" :key="origin.id" type="button" class="mt-1 block w-full rounded border p-2 text-left text-xs" @click="selectOrigin(origin)">{{ origin.label }}</button>
            <p v-if="rajaOngkirForm.origin_label" class="mt-1 text-xs text-emerald-600">Origin terpilih: {{ rajaOngkirForm.origin_label }} (ID {{ rajaOngkirForm.origin_destination_id }})</p>
          </div>
          <div class="flex gap-2"><AppButton size="sm" type="submit" :disabled="submitting">{{ submitting ? 'Menyimpan...' : 'Simpan' }}</AppButton><AppButton size="sm" variant="secondary" type="button" @click="testConnection">Test Connection</AppButton></div>
          <p v-if="connectionStatus === 'connected'" class="text-xs text-emerald-600">Connected ✓</p><p v-if="connectionStatus === 'failed'" class="text-xs text-red-600">Failed — periksa API key dan origin.</p>
        </form>
        <p v-if="rajaOngkir()?.configured" class="mt-2 text-xs text-emerald-600">Sudah dikonfigurasi ✓</p>

        <!-- Kurir Aktif: provider-supported courier checkboxes ∩ this agen's own enabled set -->
        <div class="mt-4 border-t border-stone-100 pt-4 dark:border-stone-800">
          <div class="mb-2 flex items-center justify-between">
            <h3 class="text-sm font-semibold text-stone-800 dark:text-stone-100">Kurir Aktif</h3>
            <div class="flex gap-2 text-xs">
              <button type="button" class="font-medium text-brand-600 dark:text-brand-400" @click="selectAllCouriers">Aktifkan Semua</button>
              <span class="text-stone-300">|</span>
              <button type="button" class="font-medium text-stone-500 dark:text-stone-400" @click="selectNoCouriers">Nonaktifkan Semua</button>
            </div>
          </div>
          <p class="mb-2 text-xs text-stone-400">Hanya kurir yang dicentang di sini yang akan muncul saat konsumen checkout menggunakan Ekspedisi.</p>

          <div v-if="loadingCouriers" class="grid grid-cols-2 gap-2 sm:grid-cols-3">
            <div v-for="i in 6" :key="i" class="h-9 animate-pulse rounded-lg bg-stone-100 dark:bg-stone-800" />
          </div>
          <p v-else-if="!courierList.length" class="text-xs text-stone-400">Belum ada daftar kurir yang didukung.</p>
          <div v-else class="grid grid-cols-2 gap-x-3 gap-y-2 sm:grid-cols-3">
            <label
              v-for="courier in courierList"
              :key="courier.code"
              class="flex cursor-pointer items-center gap-2 rounded-lg border border-stone-200 px-2.5 py-2 text-sm dark:border-stone-700"
              :class="courier.enabled ? 'bg-brand-50 dark:bg-brand-950/30' : ''"
            >
              <input type="checkbox" v-model="courier.enabled" class="h-4 w-4 accent-brand-600" />
              <span class="text-stone-700 dark:text-stone-200">{{ courier.name }}</span>
            </label>
          </div>

          <p v-if="courierSuccess" class="mt-2 rounded-lg bg-emerald-50 px-3 py-2 text-xs text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300">
            Pengaturan kurir berhasil disimpan.
          </p>
          <p v-if="courierError" class="mt-2 rounded-lg bg-red-50 px-3 py-2 text-xs text-red-700 dark:bg-red-950 dark:text-red-300">
            Pengaturan kurir gagal disimpan.
          </p>

          <AppButton size="sm" class="mt-3" :disabled="courierSaving || loadingCouriers" @click="saveCouriers">
            {{ courierSaving ? 'Menyimpan...' : 'Simpan Pengaturan' }}
          </AppButton>
        </div>
      </div>

      <!-- Kurir Toko tariff: its own setting, independent of OpenRoute and KMSIT (they only supply the route distance) -->
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900" data-test="tariff-card">
        <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">Pengaturan Tarif Kurir Toko</h2>
        <p class="text-xs text-stone-400">Berlaku untuk pengiriman Kurir Toko, siapa pun penyedia jaraknya (OpenRoute atau KMSIT), dan tetap dapat diubah walau penyedia dinonaktifkan.</p>
        <form class="mt-3 space-y-2.5" @submit.prevent="saveTariff">
          <div class="grid grid-cols-3 gap-2.5">
            <div>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Tarif per KM setelah Jarak Minimum (Rp)</label>
              <input v-model="tariffForm.price_per_km" data-test="tariff-price" type="number" min="0" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Jarak Minimum (KM)</label>
              <input v-model="tariffForm.minimum_distance_km" data-test="tariff-min-distance" type="number" min="0" step="any" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
              <p class="mt-0.5 text-[11px] text-stone-400">Ongkir dihitung dari jarak tempuh setelah dikurangi Jarak Minimum: (Jarak Tempuh − Jarak Minimum) × Tarif per KM.</p>
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Biaya Minimum (opsional)</label>
              <input v-model="tariffForm.minimum_charge" data-test="tariff-min-charge" type="number" min="0" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            </div>
          </div>
          <AppButton size="sm" type="submit" data-test="tariff-save" :disabled="tariffSaving || tariffForm.price_per_km === '' || tariffForm.minimum_distance_km === ''">{{ tariffSaving ? 'Menyimpan...' : 'Simpan Tarif' }}</AppButton>
          <p v-if="tariffNotice" :role="tariffNotice.kind === 'err' ? 'alert' : 'status'" class="text-xs" :class="tariffNotice.kind === 'ok' ? 'text-emerald-600' : 'text-red-600'" data-test="tariff-notice">{{ tariffNotice.text }}</p>
        </form>
      </div>

      <!-- OpenRoute -->
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">OpenRoute</h2>
            <p class="text-xs text-stone-400">Hanya menghitung jarak tempuh (dan picker peta di checkout). Tarif diatur di bagian Tarif Kurir Toko.</p>
            <p v-if="openRoute() && !openRoute()!.globally_active" class="mt-1 text-xs font-medium text-amber-600 dark:text-amber-400">
              Dinonaktifkan secara global oleh Super Admin — toggle di sini tidak akan mengaktifkannya.
            </p>
          </div>
          <div class="flex items-center gap-2">
            <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="openRoute()?.is_active ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-400' : 'bg-stone-100 text-stone-500 dark:bg-stone-800'">
              {{ openRoute()?.is_active ? 'Aktif' : 'Nonaktif' }}
            </span>
            <AppButton size="sm" variant="secondary" :disabled="togglingId === openRoute()?.id" @click="toggle(openRoute()!)">{{ openRoute()?.is_active ? 'Nonaktifkan' : 'Aktifkan' }}</AppButton>
          </div>
        </div>

        <form class="mt-3 space-y-2.5" @submit.prevent="saveOpenRoute">
          <div>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">API Key</label>
            <PasswordInput v-model="openRouteForm.api_key" autocomplete="off" />
            <p v-if="openRoute()?.configured" class="mt-0.5 text-[11px] text-stone-400" data-test="ors-api-key-hint">API key tersimpan. Kosongkan untuk mempertahankan, isi untuk mengganti.</p>
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Routing profile</label>
            <select v-model="openRouteForm.profile" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950">
              <option value="driving-car">Driving car</option>
              <option value="driving-hgv">Driving HGV</option>
              <option value="cycling-regular">Cycling regular</option>
              <option value="cycling-electric">Cycling electric</option>
            </select>
          </div>
          <p v-if="openRoute()?.origin_coordinates" class="text-xs text-stone-500">
            Origin Agent: {{ openRoute()!.origin_coordinates!.latitude }}, {{ openRoute()!.origin_coordinates!.longitude }}
          </p>
          <div class="grid grid-cols-2 gap-2.5">
            <input v-model="openRouteForm.test_latitude" type="number" step="any" min="-90" max="90" placeholder="Latitude tujuan uji" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            <input v-model="openRouteForm.test_longitude" type="number" step="any" min="-180" max="180" placeholder="Longitude tujuan uji" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </div>
          <div class="flex gap-2">
            <AppButton size="sm" type="submit" :disabled="submitting">{{ submitting ? 'Menyimpan...' : 'Simpan' }}</AppButton>
            <AppButton size="sm" variant="secondary" type="button" :disabled="!openRouteForm.test_latitude || !openRouteForm.test_longitude" @click="testOpenRoute">Test Connection</AppButton>
          </div>
          <p v-if="openRouteConnectionStatus === 'connected' && openRouteConnection" class="text-xs text-emerald-600">Connected ✓ · {{ openRouteConnection.distance_km }} km · estimasi {{ Math.ceil(openRouteConnection.duration_seconds / 60) }} menit</p>
          <p v-if="openRouteConnectionStatus === 'failed'" class="text-xs text-red-600">Failed — periksa API key, profile, dan koordinat tujuan.</p>
        </form>
        <p v-if="openRoute()?.configured" class="mt-2 text-xs text-emerald-600">Sudah dikonfigurasi ✓</p>
      </div>
      <!-- KMSIT Routing Server (OSRM): transparent fallback for Kurir Toko routing; not a separate checkout method -->
      <div v-if="kmsit()" class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900" data-test="kmsit-card">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">KMSIT Routing Server</h2>
            <p class="text-xs text-stone-400">Cadangan perhitungan jarak untuk Kurir Toko bila OpenRoute nonaktif atau gagal. Tarif tetap memakai pengaturan Kurir Toko di atas.</p>
            <p v-if="!kmsit()!.globally_active" class="mt-1 text-xs font-medium text-amber-600 dark:text-amber-400" data-test="kmsit-global-off">
              Dinonaktifkan secara global oleh Super Admin — toggle di sini tidak akan mengaktifkannya.
            </p>
          </div>
          <div class="flex items-center gap-2">
            <span class="rounded-full px-2.5 py-1 text-xs font-medium" :class="kmsit()?.is_active ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-400' : 'bg-stone-100 text-stone-500 dark:bg-stone-800'">
              {{ kmsit()?.is_active ? 'Aktif' : 'Nonaktif' }}
            </span>
            <AppButton size="sm" variant="secondary" :disabled="togglingId === kmsit()?.id" @click="toggle(kmsit()!)">{{ kmsit()?.is_active ? 'Nonaktifkan' : 'Aktifkan' }}</AppButton>
          </div>
        </div>
        <form class="mt-3 space-y-2.5" @submit.prevent="saveKmsit">
          <div>
            <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Alamat gateway (https://…, tanpa /api/v1)</label>
            <input v-model="kmsitForm.base_url" data-test="kmsit-url" type="url" autocomplete="off" placeholder="https://routing.contoh.id" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            <p v-if="errors['config.base_url']" class="mt-0.5 text-xs text-red-600">{{ errors['config.base_url'][0] }}</p>
          </div>
          <div class="grid grid-cols-2 gap-2.5">
            <div>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">Profil rute</label>
              <select v-model="kmsitForm.profile" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950">
                <option value="car">Mobil (car)</option>
                <option value="motorcycle">Motor (motorcycle)</option>
              </select>
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">API key (X-API-Key)</label>
              <PasswordInput v-model="kmsitForm.token" autocomplete="off" />
              <p class="mt-0.5 text-[11px] text-stone-400" data-test="kmsit-token-hint">{{ kmsit()?.has_token ? 'API key tersimpan. Kosongkan untuk mempertahankan, isi untuk mengganti.' : 'Wajib diisi saat pertama kali menyimpan.' }}</p>
            </div>
          </div>
          <div class="grid grid-cols-2 gap-2.5">
            <input v-model="kmsitForm.test_latitude" type="number" step="any" min="-90" max="90" placeholder="Latitude tujuan uji" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            <input v-model="kmsitForm.test_longitude" type="number" step="any" min="-180" max="180" placeholder="Longitude tujuan uji" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </div>
          <div class="flex gap-2">
            <AppButton size="sm" type="submit" :disabled="submitting || !kmsitForm.base_url">{{ submitting ? 'Menyimpan...' : 'Simpan' }}</AppButton>
            <AppButton size="sm" variant="secondary" type="button" :disabled="!kmsit()?.configured || !kmsitForm.test_latitude || !kmsitForm.test_longitude" @click="testKmsit">Test Connection</AppButton>
          </div>
          <p v-if="kmsitStatus === 'connected' && kmsitConnection" class="text-xs text-emerald-600" data-test="kmsit-ok">Connected ✓ · {{ kmsitConnection.distance_km }} km · estimasi {{ Math.ceil(kmsitConnection.duration_seconds / 60) }} menit</p>
          <p v-if="kmsitStatus === 'failed'" class="text-xs text-red-600" data-test="kmsit-fail">Gagal — {{ kmsitReason || 'periksa alamat server (harus https dan publik), profil, dan koordinat tujuan.' }}</p>
        </form>
        <p v-if="kmsit()?.configured" class="mt-2 text-xs text-emerald-600">Sudah dikonfigurasi ✓</p>
      </div>
      <p v-if="providers.length === 0" class="text-sm text-stone-400">Tidak ada penyedia ekspedisi yang tersedia.</p>
    </div>
  </DashboardLayout>
</template>
