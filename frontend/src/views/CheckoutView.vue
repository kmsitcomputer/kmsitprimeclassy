<script setup lang="ts">
import { ref, reactive, computed, onMounted, watch, nextTick } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import ShopLayout from '@/layouts/ShopLayout.vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useCartStore } from '@/stores/cart'
import { useAuthStore } from '@/stores/auth'
import { createOrder, submitBankTransferProof, getOrder } from '@/api/orders'
import { getCheckoutSteps, quoteCheckout, getCourierOptions, locateByGps, searchCheckoutAddress, type AddressSearchResult } from '@/api/checkout'
import { listUsers } from '@/api/users'
import { listAddresses, createAddress } from '@/api/addresses'
import { listProvinces, listRegencies, listDistricts, listVillages } from '@/api/regions'
import { ApiError } from '@/api/client'
import { formatRupiah } from '@/utils/format'
import { secureUuid } from '@/utils/uuid'
import { createLatestRequestGuard } from '@/utils/latestRequest'
import PrimeFileUpload from '@/components/ui/PrimeFileUpload.vue'
import AddressMapPicker from '@/components/checkout/AddressMapPicker.vue'
import MapLibreMapView from '@/components/maps/MapLibreMapView.vue'
import type {
  CheckoutStepsResponse,
  CheckoutQuote,
  CourierOption,
  CourierSelection,
  Order,
  PaymentMethod,
  RegionOption,
  AuthUser,
  KonsumenAddress,
} from '@/api/types'

/**
 * Dynamic "installer style" checkout wizard. The step list itself (which
 * steps exist, and which are active for this request) comes entirely from
 * GET /checkout/steps — this component never hard-codes "skip shipping" or
 * "skip account" logic; it just renders whatever the backend says is active,
 * in order (see App\Support\CheckoutSteps / CheckoutStepResolver).
 */

const { t } = useI18n()

const STEP_LABELS = computed<Record<string, string>>(() => ({
  account: t('checkout.steps.account'),
  address: t('checkout.steps.address'),
  referral: t('checkout.steps.referral'),
  products: t('checkout.steps.products'),
  shipping: t('checkout.steps.shipping'),
  delivery_date: t('checkout.steps.delivery_date'),
  payment: t('checkout.steps.payment'),
  review: t('checkout.steps.review'),
  confirmation: t('checkout.steps.confirmation'),
}))

const cart = useCartStore()
const auth = useAuthStore()
const router = useRouter()

const stepsConfig = ref<CheckoutStepsResponse | null>(null)
const loadingSteps = ref(true)
const currentIndex = ref(0)

const activeSteps = computed(() => stepsConfig.value?.steps.filter((s) => s.active) ?? [])
const currentStep = computed(() => activeSteps.value[currentIndex.value]?.key ?? null)

async function loadSteps(shippingMethod?: string | null) {
  loadingSteps.value = true
  stepsConfig.value = await getCheckoutSteps(shippingMethod)
  loadingSteps.value = false
}

onMounted(() => {
  if (cart.isEmpty) {
    router.replace({ name: 'cart' })
    return
  }
  loadSteps()
})

// Once the guest logs in/registers (redirected back here) and the "account"
// step is no longer active, jump straight past it instead of leaving them
// stuck on a step that just disappeared from the list.
watch(
  () => auth.isLoggedIn,
  async (loggedIn) => {
    if (loggedIn) {
      await loadSteps()
      currentIndex.value = 0
    }
  },
)

function goNext() {
  if (currentIndex.value < activeSteps.value.length - 1) currentIndex.value++
}
function goBack() {
  if (currentIndex.value > 0) currentIndex.value--
}

/* ---------- Address step ---------- */
const destination = reactive({
  address_id: null as number | null,
  recipient_name: '',
  recipient_phone: '',
  address_line: '',
  village_id: null as string | null,
  latitude: null as number | null,
  longitude: null as number | null,
  // IMP-002 structured address (region ids + postal) — prefilled by GPS or saved address.
  postal_code: null as string | null,
  province_id: null as string | null,
  regency_id: null as string | null,
  district_id: null as string | null,
})
const locating = ref(false)
const locationError = ref<string | null>(null)
const addressSuggestions = ref<AddressSearchResult[]>([])
const addressQuery = ref('')
const searchingAddress = ref(false)
const mapCenterLatitude = ref<number | null>(null)
const mapCenterLongitude = ref<number | null>(null)
let addressSearchTimer: ReturnType<typeof setTimeout> | undefined
let addressSearchSeq = 0
let autoAddressLine = ''

function onAddressInput() {
  if (addressSearchTimer) clearTimeout(addressSearchTimer)
  const seq = ++addressSearchSeq
  destination.latitude = null
  destination.longitude = null
  const regionContext = [
    villages.value.find(item => item.id === destination.village_id)?.name,
    districts.value.find(item => item.id === selectedDistrict.value)?.name,
    regencies.value.find(item => item.id === selectedRegency.value)?.name,
    provinces.value.find(item => item.id === selectedProvince.value)?.name,
    'Indonesia',
  ].filter(Boolean).join(', ')
  const query = [addressQuery.value.trim(), regionContext].filter(Boolean).join(', ')
  addressSuggestions.value = []
  if (query.length < 3) { searchingAddress.value = false; return }
  searchingAddress.value = true
  addressSearchTimer = setTimeout(async () => {
    try {
      const results = await searchCheckoutAddress(query, mapCenterLatitude.value !== null && mapCenterLongitude.value !== null
        ? { lat: mapCenterLatitude.value, lon: mapCenterLongitude.value } : null)
      if (seq === addressSearchSeq) addressSuggestions.value = results
    } catch {
      if (seq === addressSearchSeq) addressSuggestions.value = []
    } finally {
      if (seq === addressSearchSeq) searchingAddress.value = false
    }
  }, 1100)
}

async function selectAddressSuggestion(result: AddressSearchResult) {
  ++addressSearchSeq
  if (addressSearchTimer) clearTimeout(addressSearchTimer)
  searchingAddress.value = false
  addressSuggestions.value = []
  addressQuery.value = result.display_name
  mapCenterLatitude.value = null
  mapCenterLongitude.value = null
  if (!destination.address_line.trim() || destination.address_line === autoAddressLine) destination.address_line = result.display_name
  autoAddressLine = result.display_name
  const lat = Number(result.lat), lng = Number(result.lon)
  if (!Number.isFinite(lat) || !Number.isFinite(lng)) return
  await onMapPicked({ lat, lng })
}
/* Saved address book (konsumen only — see KonsumenAddressController's role:konsumen gate) — a
 * convenience on top of the manual fields above, never a separate code path: picking one just
 * fills the same `destination` fields (plus address_id, which the backend re-resolves from,
 * ignoring the rest — see StoreOrderRequest/QuoteCheckoutRequest). */
const savedAddresses = ref<KonsumenAddress[]>([])
const selectedSavedAddressId = ref<number | 'new'>('new')
const saveThisAddress = ref(false)

async function loadSavedAddresses() {
  if (auth.user?.role !== 'konsumen') return
  savedAddresses.value = await listAddresses()
  if (savedAddresses.value.length) {
    selectSavedAddress(savedAddresses.value.find((a) => a.is_default)?.id ?? savedAddresses.value[0]!.id)
  }
}
onMounted(loadSavedAddresses)

function selectSavedAddress(id: number | 'new') {
  selectedSavedAddressId.value = id
  if (id === 'new') {
    destination.address_id = null
    return
  }
  const addr = savedAddresses.value.find((a) => a.id === id)
  if (!addr) return
  destination.address_id = addr.id
  destination.recipient_name = addr.recipient_name
  destination.recipient_phone = addr.phone
  destination.address_line = addr.address_line
  destination.village_id = addr.village?.id ?? null
  destination.latitude = Number(addr.latitude)
  destination.longitude = Number(addr.longitude)
}

function useMyLocation() {
  if (!navigator.geolocation) {
    locationError.value = t('checkout.address.geolocationUnsupported')
    return
  }
  locating.value = true
  locationError.value = null
  navigator.geolocation.getCurrentPosition(
    async (pos) => {
      // Reactive assignment — AddressMapPicker's :latitude/:longitude props
      // pick this up and pan/place its marker automatically, no separate
      // wiring needed between the two ways of setting the same coordinate.
      destination.latitude = pos.coords.latitude
      destination.longitude = pos.coords.longitude
      // IMP-002: reverse-geocode + match against the canonical regional
      // master. A confident match prefills the region ids/names (editable);
      // otherwise the manual selectors stay fully usable.
      try {
        const located = await locateByGps(pos.coords.latitude, pos.coords.longitude)
        if (located.matched && located.result) {
          const region = located.result
          if (region.province_id && region.regency_id && region.district_id) {
            // Load the whole canonical chain (village may be absent: district-level match, user picks the kelurahan) before updating visible cascading selectors.
            const [gpsRegencies, gpsDistricts, gpsVillages] = await Promise.all([
              listRegencies(region.province_id), listDistricts(region.regency_id), listVillages(region.district_id),
            ])
            applyingGpsRegion.value = true
            try {
              regencies.value = gpsRegencies
              districts.value = gpsDistricts
              villages.value = gpsVillages
              selectedProvince.value = destination.province_id = region.province_id
              selectedRegency.value = destination.regency_id = region.regency_id
              selectedDistrict.value = destination.district_id = region.district_id
              destination.village_id = region.village_id ?? null
              destination.postal_code = region.postal_code ?? destination.postal_code
              applyGeocodedStreet(region.address_line)
              await nextTick()
            } finally {
              applyingGpsRegion.value = false
            }
            if (!region.village_id) locationError.value = t('checkout.address.geolocationNoVillage')
          }
        } else {
          await clearGeocodedRegion()
          locationError.value = t('checkout.address.geolocationNoRegion')
        }
      } catch {
        await clearGeocodedRegion()
        // geocode unavailable — coordinates are still set; keep manual selectors.
      } finally {
        locating.value = false
      }
    },
    (err) => {
      // permission denied / position unavailable / timeout all land here —
      // whichever it is, the map picker below is always the fallback now,
      // so every message points there rather than just "try again".
      locationError.value =
        err.code === err.PERMISSION_DENIED
          ? t('checkout.address.geolocationDenied')
          : t('checkout.address.geolocationFailed')
      locating.value = false
    },
    { enableHighAccuracy: true, timeout: 10000, maximumAge: 0 },
  )
}

/** Apply a matched canonical region chain from reverse geocoding (GPS or map pick). */
async function applyLocatedRegion(region: {
  province_id?: string | null
  regency_id?: string | null
  district_id?: string | null
  village_id?: string | null
  postal_code?: string | null
  address_line?: string | null
}): Promise<void> {
  if (!region.province_id || !region.regency_id || !region.district_id) return
  const [rg, dst, vil] = await Promise.all([
    listRegencies(region.province_id),
    listDistricts(region.regency_id),
    listVillages(region.district_id),
  ])
  applyingGpsRegion.value = true
  try {
    regencies.value = rg
    districts.value = dst
    villages.value = vil
    selectedProvince.value = destination.province_id = region.province_id
    selectedRegency.value = destination.regency_id = region.regency_id
    selectedDistrict.value = destination.district_id = region.district_id
    destination.village_id = region.village_id ?? null
    destination.postal_code = region.postal_code ?? destination.postal_code
    applyGeocodedStreet(region.address_line)
    await nextTick()
  } finally {
    applyingGpsRegion.value = false
  }
  if (!region.village_id) locationError.value = t('checkout.address.geolocationNoVillage')
}

function applyGeocodedStreet(street?: string | null) {
  if (!street) return
  if (!destination.address_line.trim() || destination.address_line === autoAddressLine) {
    destination.address_line = street
  }
  autoAddressLine = street
}

async function clearGeocodedRegion() {
  applyingGpsRegion.value = true
  try {
    selectedProvince.value = destination.province_id = null
    selectedRegency.value = destination.regency_id = null
    selectedDistrict.value = destination.district_id = null
    destination.village_id = null
    destination.postal_code = null
    regencies.value = []
    districts.value = []
    villages.value = []
    await nextTick()
  } finally {
    applyingGpsRegion.value = false
  }
}

// Only the newest map pick may apply its reverse-geocoded address; a slower
// response for an older click is discarded (never overwrites newer coords).
let geocodeSeq = 0

async function onMapPicked(picked: { lat: number; lng: number }) {
  destination.latitude = picked.lat
  destination.longitude = picked.lng
  const seq = ++geocodeSeq
  try {
    const located = await locateByGps(picked.lat, picked.lng)
    if (seq !== geocodeSeq) return
    if (located.matched && located.result) {
      await applyLocatedRegion(located.result)
    } else {
      // Coordinates stay authoritative; the manual cascading selectors remain
      // fully usable (no fabricated administrative data).
      await clearGeocodedRegion()
      locationError.value = t('checkout.address.geolocationNoRegion')
    }
  } catch {
    await clearGeocodedRegion()
    // geocode unavailable — coordinates preserved, manual entry stays open.
  }
}

// Available independently of shipping provider configuration. Coordinates are always collected regardless of method
// (RajaOngkir's own destination mapping is separate, but the order snapshot
// still records lat/lng); "Gunakan Lokasi Sekarang" alone was too easy to
// mis-tap or have browser geolocation deny/fail, so a manual map picker is
// offered as a second way to set the same two fields either way.
/* Cascading Provinsi -> Kota/Kabupaten -> Kecamatan -> Kelurahan selects. */
const provinces = ref<RegionOption[]>([])
const regencies = ref<RegionOption[]>([])
const districts = ref<RegionOption[]>([])
const villages = ref<RegionOption[]>([])
const applyingGpsRegion = ref(false)
const selectedProvince = ref<string | null>(null)
const selectedRegency = ref<string | null>(null)
const selectedDistrict = ref<string | null>(null)
listProvinces().then((list) => (provinces.value = list))
let regionMapSearchTimer: ReturnType<typeof setTimeout> | undefined
let regionMapSearchSeq = 0

watch([selectedProvince, selectedRegency, selectedDistrict, () => destination.village_id], () => {
  if (regionMapSearchTimer) clearTimeout(regionMapSearchTimer)
  const seq = ++regionMapSearchSeq
  if (applyingGpsRegion.value || destination.latitude !== null || selectedSavedAddressId.value !== 'new') return
  const context = [
    villages.value.find(item => item.id === destination.village_id)?.name,
    districts.value.find(item => item.id === selectedDistrict.value)?.name,
    regencies.value.find(item => item.id === selectedRegency.value)?.name,
    provinces.value.find(item => item.id === selectedProvince.value)?.name,
    'Indonesia',
  ].filter(Boolean).join(', ')
  if (context.length < 3) return
  regionMapSearchTimer = setTimeout(async () => {
    try {
      const results = await searchCheckoutAddress(context)
      if (seq === regionMapSearchSeq && destination.latitude === null && results[0]) {
        mapCenterLatitude.value = Number(results[0].lat)
        mapCenterLongitude.value = Number(results[0].lon)
      }
    } catch { /* Keep the manual region selections and default map view usable. */ }
  }, 600)
})

watch(selectedProvince, async (id) => {
  if (applyingGpsRegion.value) return
  destination.province_id = id
  destination.regency_id = null
  destination.district_id = null
  regencies.value = []
  districts.value = []
  villages.value = []
  selectedRegency.value = null
  selectedDistrict.value = null
  destination.village_id = null
  if (id) regencies.value = await listRegencies(id)
})

watch(selectedRegency, async (id) => {
  if (applyingGpsRegion.value) return
  destination.regency_id = id
  destination.district_id = null
  districts.value = []
  villages.value = []
  selectedDistrict.value = null
  destination.village_id = null
  if (id) districts.value = await listDistricts(id)
})

watch(selectedDistrict, async (id) => {
  if (applyingGpsRegion.value) return
  destination.district_id = id
  villages.value = []
  destination.village_id = null
  if (id) villages.value = await listVillages(id)
})

const addressComplete = computed(
  () =>
    destination.address_id !== null ||
    (!!destination.recipient_name &&
      !!destination.recipient_phone &&
      !!destination.address_line &&
      !!destination.village_id &&
      hasValidCoordinates()),
)

/**
 * A destination is only submit-able with finite, in-range coordinates. A saved
 * address whose stored lat/lng parses to NaN (or an impossible value) must NOT
 * reach the server: the customer is asked to re-pick on the map instead of
 * silently sending a corrupt destination.
 */
function hasValidCoordinates(): boolean {
  const lat = Number(destination.latitude)
  const lng = Number(destination.longitude)
  return Number.isFinite(lat) && Number.isFinite(lng) && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180
}

/* ---------- Shipping method: "Ekspedisi" (RajaOngkir) vs "Kurir Online" (OpenRoute) ---------- */
const shippingMethods = computed(() => stepsConfig.value?.shipping_methods ?? [])
const selectedShippingMethod = ref<string | null>(null)

// Only one method available -> nothing to choose, pre-select it automatically.
watch(shippingMethods, (methods) => {
  if (methods.length === 1) selectedShippingMethod.value = methods[0]!.code
  else if (methods.length === 0) selectedShippingMethod.value = null
})

/** Where "Pickup" actually is — the order's own agent's store (the map is visual-only; it never supplies shipping-cost calculations). */
const pickupLocation = computed(() => stepsConfig.value?.pickup_location ?? null)

/* ---------- Referral step: "order on behalf of a konsumen" picker (agen/korsal/sales only) ---------- */
const konsumenSearch = ref('')
const konsumenResults = ref<AuthUser[]>([])
const searchingKonsumen = ref(false)
const selectedKonsumen = ref<AuthUser | null>(null)

let konsumenSearchTimeout: ReturnType<typeof setTimeout> | undefined
watch(konsumenSearch, (search) => {
  clearTimeout(konsumenSearchTimeout)
  if (!search.trim()) {
    konsumenResults.value = []
    return
  }
  konsumenSearchTimeout = setTimeout(async () => {
    searchingKonsumen.value = true
    try {
      const result = await listUsers(1, { role: 'konsumen', search: search.trim() })
      konsumenResults.value = result.users
    } finally {
      searchingKonsumen.value = false
    }
  }, 300)
})

function pickKonsumen(k: AuthUser) {
  selectedKonsumen.value = k
  buyingForSelf.value = false
  konsumenSearch.value = ''
  konsumenResults.value = []
}

const needsKonsumenSelection = computed(() => !!stepsConfig.value?.on_behalf_of_konsumen)
// agen/korsal/sales may also buy for themselves — their account role never
// changes (Blueprint: "Account Role != Transaction Actor"). Picking this
// clears any previously-selected konsumen so no konsumen_id is sent, which
// the backend resolves as a self-purchase (see resolveKonsumen on the API side).
const buyingForSelf = ref(false)
watch(buyingForSelf, (self) => {
  if (self) selectedKonsumen.value = null
})
const konsumenSelected = computed(() => !needsKonsumenSelection.value || buyingForSelf.value || !!selectedKonsumen.value)

/* ---------- Delivery date step ---------- */
const deliveryDate = ref<string>('')
const orderNote = ref('')
const minDeliveryDate = new Date().toISOString().slice(0, 10)

/* ---------- Payment step ---------- */
const selectedPaymentCode = ref<string | null>(null)
const paymentMethods = computed<PaymentMethod[]>(() => stepsConfig.value?.payment_methods ?? [])
const selectedPaymentMethod = computed(() => paymentMethods.value.find((m) => m.code === selectedPaymentCode.value) ?? null)
const isDpSelected = computed(() => selectedPaymentCode.value === 'down_payment')
/** COD + Transfer Bank only; `down_payment` is exposed as a Transfer Bank sub-option, never a top-level method. */
const topLevelPaymentMethods = computed(() => paymentMethods.value.filter((m) => m.code !== 'down_payment'))
const dpMethodOffered = computed(() => paymentMethods.value.some((m) => m.code === 'down_payment'))
const topLevelPaymentCode = computed(() => (isDpSelected.value ? 'bank_transfer' : selectedPaymentCode.value))
function chooseTopLevelPayment(code: string) {
  selectedPaymentCode.value = code
  dpAmount.value = ''
}
function chooseTransferScheme(dp: boolean) {
  selectedPaymentCode.value = dp ? 'down_payment' : 'bank_transfer'
  if (!dp) dpAmount.value = ''
}
/** DP nominal paid now — the server re-validates it against the recomputed total (0 < dp < total). */
const dpAmount = ref<string>('')

/**
 * Shipping method decides which payment methods are even compatible (e.g.
 * Ekspedisi -> Manual Transfer only, see AvailablePaymentMethodService on
 * the backend — this refetch is UX only, the backend re-validates
 * authoritatively at order creation regardless). Re-pulls `payment_methods`
 * for the newly chosen shipping method, and clears a payment selection
 * (DP nominal included) that's no longer valid under it instead of
 * silently submitting a stale one.
 */
watch(selectedShippingMethod, async (method, previous) => {
  if (method === previous) return
  await loadSteps(method)
  if (selectedPaymentCode.value && !paymentMethods.value.some((m) => m.code === selectedPaymentCode.value)) {
    selectedPaymentCode.value = null
    dpAmount.value = ''
  }
})

/* ---------- Quote (server-computed totals — never invented on the frontend) ---------- */
const quote = ref<CheckoutQuote | null>(null)
const quoting = ref(false)
const quoteError = ref<string | null>(null)

// Monotonic token: only the NEWEST quote response may be written. A slow,
// stale response (destination changed meanwhile) is discarded instead of
// overwriting a fresher quote — and any destination change invalidates the
// current quote so checkout can never submit an outdated price.
const quoteGuard = createLatestRequestGuard()
watch(
  () => [destination.latitude, destination.longitude, destination.village_id],
  () => {
    quoteGuard.invalidate()
    quote.value = null
    // The in-flight request (if any) is now stale and will skip its own finally-reset: clear the flag here
    // so the review step can never stay stuck on "calculating" with Place Order disabled.
    quoting.value = false
  },
)

const orderLines = computed(() =>
  cart.lines.map((l) => ({ product_id: l.productId, product_variation_id: l.variationId, quantity: l.quantity })),
)

async function loadQuote() {
  const seq = quoteGuard.begin()
  quoting.value = true
  quoteError.value = null
  try {
    const fresh = await quoteCheckout(
      orderLines.value, destination, selectedShippingMethod.value, selectedKonsumen.value?.id, selectedCourierOption.value, voucherCode.value.trim() || null,
    )
    if (quoteGuard.isCurrent(seq)) quote.value = fresh
  } catch (e) {
    if (quoteGuard.isCurrent(seq)) {
      quoteError.value = e instanceof ApiError ? e.message : t('checkout.review.quoteError')
      quote.value = null
    }
  } finally {
    if (quoteGuard.isCurrent(seq)) quoting.value = false
  }
}

/* ---------- Courier picker under "Ekspedisi" (RajaOngkir aggregates several couriers, each with several service tiers) ---------- */
const courierOptions = ref<CourierOption[]>([])
const loadingCourierOptions = ref(false)
const courierOptionsError = ref<string | null>(null)
const selectedCourierOption = ref<CourierSelection | null>(null)

function courierOptionKey(o: CourierOption) {
  return `${o.courier}:${o.service}`
}

function isCourierOptionSelected(o: CourierOption) {
  return selectedCourierOption.value?.courier === o.courier && selectedCourierOption.value?.service === o.service
}

async function loadCourierOptions() {
  if (!addressComplete.value) return
  loadingCourierOptions.value = true
  courierOptionsError.value = null
  selectedCourierOption.value = null
  try {
    courierOptions.value = await getCourierOptions(orderLines.value, destination, selectedKonsumen.value?.id)
    // Pre-select the cheapest — same default RajaOngkirProvider applies
    // server-side when nothing is explicitly picked, just made visible here.
    if (courierOptions.value.length) {
      const cheapest = courierOptions.value[0]!
      selectedCourierOption.value = { courier: cheapest.courier, service: cheapest.service }
    }
  } catch {
    // Non-fatal: leaving no explicit pick still lets the order go through —
    // RajaOngkirProvider falls back to its own cheapest-across-couriers
    // default when selectedCourierOption is absent.
    courierOptions.value = []
    courierOptionsError.value = t('checkout.shipping.courierOptionsError')
  } finally {
    loadingCourierOptions.value = false
  }
}

watch(selectedShippingMethod, (method) => {
  if (method === 'rajaongkir') loadCourierOptions()
  else {
    courierOptions.value = []
    selectedCourierOption.value = null
  }
})

// Covers the "only one provider active" auto-select (fires before the
// address step is necessarily complete, so loadCourierOptions no-ops then) —
// retry once the konsumen actually reaches the shipping step.
watch(currentStep, (step) => {
  if (step === 'shipping' && selectedShippingMethod.value === 'rajaongkir' && !courierOptions.value.length) {
    loadCourierOptions()
  }
})

// Refresh the quote right before Review renders it, so it always reflects
// the latest address/cart state rather than a stale snapshot.
watch(currentStep, (step) => {
  if (step === 'review') loadQuote()
})

/* ---------- Order creation ---------- */
const idempotencyKey = secureUuid()
const submitting = ref(false)
// REM-09: a Sales-Kurir-Sub picks ONE stock source for the whole order (own Sub, or the parent Agent).
const isSalesKurirSub = computed(() => ['sales-kurir-sub', 'korsal-kurir-sub'].includes(auth.user?.role ?? ''))
const stockSource = computed<'agent' | 'sub'>({
  get: () => isSalesKurirSub.value && auth.user ? cart.stockSourceFor(auth.user.id) : 'agent',
  set: (source) => { if (isSalesKurirSub.value && auth.user) cart.setStockSource(auth.user.id, source) },
})
const submitError = ref<string | null>(null)
const createdOrder = ref<Order | null>(null)

// IMP-002 voucher code — server re-validates eligibility/value.
const voucherCode = ref<string>('')

// A1-19: clearing the voucher is the recovery path from a rejected code — it
// must stay reachable while a quote error is showing. Removes the code and
// re-quotes so the customer can finish checkout without resetting the page.
function clearVoucher() {
  if (quoting.value) return
  voucherCode.value = ''
  void loadQuote()
}

async function placeOrder() {
  if (!selectedPaymentCode.value) return
  submitError.value = null

  // DP: the nominal is mandatory and must be positive — the server re-validates
  // it against the freshly computed total (0 < dp < total).
  if (isDpSelected.value && !(Number(dpAmount.value) > 0)) {
    submitError.value = t('checkout.payment.dpInvalid')
    return
  }

  submitting.value = true
  try {
    const order = await createOrder({
      items: orderLines.value,
      destination,
      notes: orderNote.value.trim() || null,
      paymentMethodCode: selectedPaymentCode.value,
      deliveryDate: deliveryDate.value || null,
      shippingMethod: selectedShippingMethod.value,
      courier: selectedCourierOption.value,
      konsumenId: selectedKonsumen.value?.id,
      stockSource: isSalesKurirSub.value ? stockSource.value : null,
      dpAmount: isDpSelected.value ? Number(dpAmount.value) : null,
      voucherCode: voucherCode.value.trim() || null,
      idempotencyKey,
    })
    createdOrder.value = order
    cart.clear()

    // Best-effort — never blocks confirmation if it fails, the order itself already succeeded.
    if (saveThisAddress.value && selectedSavedAddressId.value === 'new' && destination.village_id && destination.latitude !== null && destination.longitude !== null) {
      try {
        await createAddress({
          recipient_name: destination.recipient_name,
          phone: destination.recipient_phone,
          address_line: destination.address_line,
          village_id: destination.village_id,
          latitude: destination.latitude,
          longitude: destination.longitude,
          is_default: savedAddresses.value.length === 0,
        })
      } catch {
        // Non-critical — the order already succeeded either way.
      }
    }

    goNext() // -> confirmation
  } catch (e) {
    submitError.value = e instanceof ApiError ? e.message : t('checkout.review.submitError')
  } finally {
    submitting.value = false
  }
}

/* ---------- Confirmation: bank-transfer proof upload ---------- */
const proofFile = ref<File | null>(null)
const uploadingProof = ref(false)
const proofUploaded = ref(false)
const proofError = ref<string | null>(null)

const proofProgress = ref<number | null>(null)
let proofAbort: AbortController | null = null
function cancelProofUpload() {
  proofAbort?.abort()
}

async function uploadProof() {
  if (!createdOrder.value || !proofFile.value) return
  uploadingProof.value = true
  proofError.value = null
  try {
    proofAbort = new AbortController()
    proofProgress.value = null
    await submitBankTransferProof(createdOrder.value.id, proofFile.value, 'konsumen', {
      signal: proofAbort.signal,
      onProgress: (p) => { proofProgress.value = p },
    })
    proofUploaded.value = true
    createdOrder.value = await getOrder(createdOrder.value.id)
  } catch (e) {
    proofError.value = (e as { code?: string } | null)?.code === 'ERR_CANCELED' ? 'Upload dibatalkan.' : e instanceof ApiError ? e.message : t('checkout.confirmation.proofUploadError')
  } finally {
    uploadingProof.value = false
  }
}

async function refreshOrderStatus() {
  if (!createdOrder.value) return
  createdOrder.value = await getOrder(createdOrder.value.id)
}
</script>

<template>
  <ShopLayout>
    <h1 class="mb-4 font-display text-xl font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.title') }}</h1>

    <div v-if="loadingSteps" class="py-16 text-center text-sm text-stone-400">{{ t('checkout.loadingSteps') }}</div>

    <div v-else-if="stepsConfig?.self_order_enabled === false" class="rounded-2xl border border-stone-200 bg-white p-6 text-sm text-stone-600 dark:border-stone-800 dark:bg-stone-900 dark:text-stone-300">
      Pemesanan mandiri untuk jaringan ini sedang dinonaktifkan. Katalog dan riwayat transaksi tetap tersedia.
    </div>

    <div v-else class="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_320px]">
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <!-- Stepper -->
        <ol class="mb-5 flex gap-1 overflow-x-auto pb-1">
          <li
            v-for="(step, i) in activeSteps"
            :key="step.key"
            class="flex shrink-0 items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium"
            :class="
              i === currentIndex
                ? 'bg-brand-600 text-white dark:bg-brand-500'
                : i < currentIndex
                  ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-400'
                  : 'bg-stone-100 text-stone-400 dark:bg-stone-800'
            "
          >
            <AppIcon v-if="i < currentIndex" name="check" :size="12" />
            <span>{{ i + 1 }}. {{ STEP_LABELS[step.key] ?? step.key }}</span>
          </li>
        </ol>

        <!-- Step: Account (guest only) -->
        <div v-if="currentStep === 'account'" class="space-y-4 text-center">
          <AppIcon name="lock" :size="32" class="mx-auto text-stone-300 dark:text-stone-600" />
          <p class="text-sm text-stone-600 dark:text-stone-300">{{ t('checkout.account.prompt') }}</p>
          <div class="flex justify-center gap-3">
            <RouterLink :to="{ name: 'login', query: { redirect: '/checkout' } }">
              <AppButton variant="secondary">{{ t('checkout.account.login') }}</AppButton>
            </RouterLink>
            <RouterLink :to="{ name: 'register', query: { redirect: '/checkout' } }">
              <AppButton>{{ t('checkout.account.register') }}</AppButton>
            </RouterLink>
          </div>
        </div>

        <!-- Step: Address -->
        <div v-else-if="currentStep === 'address'" class="space-y-4">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.address.title') }}</h2>

          <!-- Staff customer attribution lives inside this existing step; there is no Info Agen step. -->
          <div v-if="needsKonsumenSelection" class="space-y-3 rounded-xl border border-stone-200 p-3 dark:border-stone-700">
            <div class="flex gap-2">
              <button type="button" class="flex-1 rounded-lg border p-2 text-sm" :class="buyingForSelf ? 'border-brand-500 bg-brand-50' : 'border-stone-200'" @click="buyingForSelf = true">{{ t('checkout.referral.forMyself') }}</button>
              <button type="button" class="flex-1 rounded-lg border p-2 text-sm" :class="!buyingForSelf ? 'border-brand-500 bg-brand-50' : 'border-stone-200'" @click="buyingForSelf = false">{{ t('checkout.referral.forCustomer') }}</button>
            </div>
            <template v-if="!buyingForSelf">
              <div v-if="selectedKonsumen" class="flex items-center justify-between rounded-lg bg-brand-50 p-2 text-sm">
                <span>{{ selectedKonsumen.name }} · {{ selectedKonsumen.phone }}</span>
                <button type="button" class="text-xs text-brand-600" @click="selectedKonsumen = null">{{ t('checkout.referral.change') }}</button>
              </div>
              <template v-else>
                <input v-model="konsumenSearch" type="search" :placeholder="t('checkout.referral.searchPlaceholder')" class="w-full rounded-lg border px-3 py-2 text-sm dark:bg-stone-950" />
                <p v-if="searchingKonsumen" class="text-xs text-stone-400">{{ t('checkout.referral.searching') }}</p>
                <ul v-else class="divide-y rounded-lg border">
                  <li v-for="k in konsumenResults" :key="k.id"><button type="button" class="flex w-full justify-between p-2 text-sm" @click="pickKonsumen(k)"><span>{{ k.name }}</span><span>{{ k.phone }}</span></button></li>
                </ul>
              </template>
            </template>
          </div>

          <!-- Saved address picker (konsumen only) -->
          <div v-if="savedAddresses.length" class="space-y-2">
            <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.savedAddressLabel') }}</label>
            <div class="space-y-2">
              <button
                v-for="addr in savedAddresses"
                :key="addr.id"
                type="button"
                class="block w-full rounded-lg border px-3 py-2 text-left text-sm"
                :class="selectedSavedAddressId === addr.id ? 'border-brand-500 bg-brand-50 dark:bg-brand-950/30' : 'border-stone-200 dark:border-stone-700'"
                @click="selectSavedAddress(addr.id)"
              >
                <span class="font-medium text-stone-800 dark:text-stone-100">{{ addr.label }} — {{ addr.recipient_name }}</span>
                <span class="block text-xs text-stone-500 dark:text-stone-400">{{ addr.address_line }}</span>
              </button>
              <button
                type="button"
                class="block w-full rounded-lg border px-3 py-2 text-left text-sm"
                :class="selectedSavedAddressId === 'new' ? 'border-brand-500 bg-brand-50 dark:bg-brand-950/30' : 'border-stone-200 dark:border-stone-700'"
                @click="selectSavedAddress('new')"
              >
                {{ t('checkout.address.useNewAddress') }}
              </button>
            </div>
          </div>

          <template v-if="selectedSavedAddressId === 'new'">
            <!-- "Gunakan Lokasi Saya" sits at the very top of the address form, right above Nama Penerima. -->
            <div>
              <button
                type="button"
                class="flex w-full items-center justify-center gap-2 rounded-lg border border-stone-200 px-3 py-2 text-sm font-medium text-stone-700 sm:w-auto dark:border-stone-700 dark:text-stone-200"
                :disabled="locating"
                data-testid="use-my-location"
                @click="useMyLocation"
              >
                <AppIcon name="map-pin" :size="16" />
                {{ locating ? t('checkout.address.detectingLocation') : t('checkout.address.useMyLocation') }}
              </button>
              <p v-if="locationError" class="mt-1.5 text-xs text-red-600">{{ locationError }}</p>
            </div>
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.recipientName') }}</label>
              <input v-model="destination.recipient_name" type="text" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            </div>
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.phone') }}</label>
              <input v-model="destination.recipient_phone" type="tel" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
            </div>
            <div>
              <label for="checkout-address-search" class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">Cari alamat atau nama jalan</label>
              <div class="relative">
                <input id="checkout-address-search" v-model="addressQuery" type="search" autocomplete="street-address" role="combobox" aria-autocomplete="list" aria-controls="checkout-address-suggestions" :aria-expanded="addressSuggestions.length > 0" @input="onAddressInput" @keydown.esc="addressSuggestions = []" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" placeholder="Contoh: Jalan Sudirman" />
                <p v-if="searchingAddress" class="mt-1 text-xs text-stone-400">Mencari alamat…</p>
                <ul v-if="addressSuggestions.length" id="checkout-address-suggestions" role="listbox" class="absolute z-20 mt-1 max-h-56 w-full overflow-auto rounded-xl border border-stone-200 bg-white shadow-lg dark:border-stone-700 dark:bg-stone-900">
                  <li v-for="(result, index) in addressSuggestions" :key="`${result.lat}:${result.lon}:${index}`" role="option" :aria-selected="false">
                    <button type="button" class="w-full px-3 py-2 text-left text-sm hover:bg-stone-50 dark:hover:bg-stone-800" @click="selectAddressSuggestion(result)">{{ result.display_name }}</button>
                  </li>
                </ul>
              </div>
              <p class="mt-1 text-xs text-stone-400">Saran Photon/OpenStreetMap mengikuti wilayah yang dipilih. Pilih hasil untuk mengarahkan pin; alamat lengkap tetap dapat diedit di bawah.</p>
            </div>
            <!-- OpenFreeMap/MapLibre picker — a second way to set lat/lng alongside GPS. -->
            <p class="text-xs text-stone-500">
              GPS: <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer" class="underline">© OpenStreetMap contributors</a>
            </p>
            <AddressMapPicker
              :latitude="destination.latitude"
              :longitude="destination.longitude"
              :center-latitude="mapCenterLatitude"
              :center-longitude="mapCenterLongitude"
              @picked="onMapPicked"
            />
          </template>
          <div v-if="selectedSavedAddressId === 'new'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.province') }}</label>
              <select v-model="selectedProvince" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950">
                <option :value="null" disabled>{{ t('checkout.address.provincePlaceholder') }}</option>
                <option v-for="p in provinces" :key="p.id" :value="p.id">{{ p.name }}</option>
              </select>
            </div>
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.regency') }}</label>
              <select v-model="selectedRegency" :disabled="!selectedProvince" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm disabled:opacity-50 dark:border-stone-700 dark:bg-stone-950">
                <option :value="null" disabled>{{ t('checkout.address.regencyPlaceholder') }}</option>
                <option v-for="r in regencies" :key="r.id" :value="r.id">{{ r.name }}</option>
              </select>
            </div>
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.district') }}</label>
              <select v-model="selectedDistrict" :disabled="!selectedRegency" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm disabled:opacity-50 dark:border-stone-700 dark:bg-stone-950">
                <option :value="null" disabled>{{ t('checkout.address.districtPlaceholder') }}</option>
                <option v-for="d in districts" :key="d.id" :value="d.id">{{ d.name }}</option>
              </select>
            </div>
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.village') }}</label>
              <select v-model="destination.village_id" :disabled="!selectedDistrict" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm disabled:opacity-50 dark:border-stone-700 dark:bg-stone-950">
                <option :value="null" disabled>{{ t('checkout.address.villagePlaceholder') }}</option>
                <option v-for="v in villages" :key="v.id" :value="v.id">{{ v.name }}</option>
              </select>
            </div>
          </div>
          <template v-if="selectedSavedAddressId === 'new'">
            <div>
              <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.address.fullAddress') }}</label>
              <textarea v-model="destination.address_line" rows="3" autocomplete="street-address" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" placeholder="Nomor rumah, RT/RW, blok, patokan" />
            </div>

            <div v-if="destination.latitude !== null" class="grid grid-cols-2 gap-3">
              <div>
                <label class="mb-1 block text-xs font-medium text-stone-500 dark:text-stone-400">{{ t('checkout.address.latitude') }}</label>
                <input :value="destination.latitude" type="text" readonly class="w-full rounded-lg border border-stone-200 bg-stone-50 px-3 py-2 text-sm text-stone-500 dark:border-stone-700 dark:bg-stone-800 dark:text-stone-400" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-stone-500 dark:text-stone-400">{{ t('checkout.address.longitude') }}</label>
                <input :value="destination.longitude" type="text" readonly class="w-full rounded-lg border border-stone-200 bg-stone-50 px-3 py-2 text-sm text-stone-500 dark:border-stone-700 dark:bg-stone-800 dark:text-stone-400" />
              </div>
              <p class="col-span-2 text-xs text-emerald-600">{{ t('checkout.address.coordinatesDetected') }}</p>
            </div>

            <label v-if="auth.user?.role === 'konsumen'" class="flex items-center gap-2 text-sm text-stone-600 dark:text-stone-300">
              <input v-model="saveThisAddress" type="checkbox" />
              {{ t('checkout.address.saveForNextTime') }}
            </label>
          </template>
          <div>
            <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">Catatan Pesanan <span class="font-normal text-stone-400">(opsional)</span></label>
            <textarea v-model="orderNote" rows="2" maxlength="2000" placeholder="Instruksi khusus pesanan atau pengiriman" class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </div>
        </div>

        <!-- Legacy renderer retained for backward-compatible stale step payloads; current backend never activates it. -->
        <div v-else-if="currentStep === 'referral'" class="space-y-3">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.referral.title') }}</h2>

          <template v-if="needsKonsumenSelection">
            <div class="flex gap-2">
              <button
                type="button"
                class="flex-1 rounded-xl border p-3 text-sm font-medium"
                :class="buyingForSelf ? 'border-brand-500 bg-brand-50 text-brand-700 dark:bg-brand-950/40' : 'border-stone-200 text-stone-600 dark:border-stone-700 dark:text-stone-300'"
                @click="buyingForSelf = true"
              >
                {{ t('checkout.referral.forMyself') }}
              </button>
              <button
                type="button"
                class="flex-1 rounded-xl border p-3 text-sm font-medium"
                :class="!buyingForSelf ? 'border-brand-500 bg-brand-50 text-brand-700 dark:bg-brand-950/40' : 'border-stone-200 text-stone-600 dark:border-stone-700 dark:text-stone-300'"
                @click="buyingForSelf = false"
              >
                {{ t('checkout.referral.forCustomer') }}
              </button>
            </div>

            <template v-if="!buyingForSelf">
              <p class="text-sm text-stone-600 dark:text-stone-300">{{ t('checkout.referral.pickKonsumenPrompt') }}</p>

              <div v-if="selectedKonsumen" class="flex items-center justify-between rounded-xl border border-brand-300 bg-brand-50 p-3 text-sm dark:bg-brand-950/40">
                <span class="font-medium text-stone-800 dark:text-stone-100">{{ selectedKonsumen.name }} &middot; {{ selectedKonsumen.phone }}</span>
                <button type="button" class="text-xs font-medium text-brand-600 dark:text-brand-400" @click="selectedKonsumen = null">
                  {{ t('checkout.referral.change') }}
                </button>
              </div>
              <template v-else>
                <input
                  v-model="konsumenSearch"
                  type="text"
                  :placeholder="t('checkout.referral.searchPlaceholder')"
                  class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950"
                />
                <p v-if="searchingKonsumen" class="text-xs text-stone-400">{{ t('checkout.referral.searching') }}</p>
                <ul v-else-if="konsumenResults.length" class="divide-y divide-stone-100 overflow-hidden rounded-xl border border-stone-200 dark:divide-stone-800 dark:border-stone-700">
                  <li v-for="k in konsumenResults" :key="k.id">
                    <button
                      type="button"
                      class="flex w-full items-center justify-between px-3 py-2 text-left text-sm hover:bg-stone-50 dark:hover:bg-stone-800"
                      @click="pickKonsumen(k)"
                    >
                      <span class="text-stone-800 dark:text-stone-100">{{ k.name }}</span>
                      <span class="text-xs text-stone-400">{{ k.phone }}</span>
                    </button>
                  </li>
                </ul>
                <p v-else-if="konsumenSearch.trim()" class="text-xs text-stone-400">{{ t('checkout.referral.noResults') }}</p>
              </template>
            </template>
          </template>
          <p v-else class="text-sm text-stone-600 dark:text-stone-300">
            {{ t('checkout.referral.body') }}
          </p>
        </div>

        <!-- Step: Products (cart review) -->
        <div v-else-if="currentStep === 'products'" class="space-y-3">
          <div class="flex items-center justify-between">
            <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.products.title') }}</h2>
            <RouterLink :to="{ name: 'cart' }" class="text-xs font-medium text-brand-600 dark:text-brand-400">{{ t('checkout.products.editCart') }}</RouterLink>
          </div>
          <ul class="space-y-2">
            <li v-for="line in cart.lines" :key="line.key" class="flex justify-between gap-2 rounded-lg border border-stone-100 p-2.5 text-sm dark:border-stone-800">
              <span class="line-clamp-2 text-stone-700 dark:text-stone-200">{{ line.name }} <span v-if="line.variationLabel">({{ line.variationLabel }})</span> &times;{{ line.quantity }}</span>
              <span class="shrink-0 font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(line.unitPrice * line.quantity) }}</span>
            </li>
          </ul>
        </div>

        <!-- Step: Shipping -->
        <div v-else-if="currentStep === 'shipping'" class="space-y-3">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.shipping.title') }}</h2>

          <template v-if="shippingMethods.length > 1">
            <p class="text-sm text-stone-600 dark:text-stone-300">{{ t('checkout.shipping.choosePrompt') }}</p>
            <label
              v-for="method in shippingMethods"
              :key="method.code"
              class="flex cursor-pointer items-center gap-3 rounded-xl border p-3 text-sm"
              :class="selectedShippingMethod === method.code ? 'border-brand-500 bg-brand-50 dark:bg-brand-950/40' : 'border-stone-200 dark:border-stone-700'"
            >
              <input v-model="selectedShippingMethod" type="radio" :value="method.code" class="accent-brand-600" />
              <span class="font-medium text-stone-800 dark:text-stone-100">{{ method.label }}</span>
              <span class="text-xs text-stone-400">
                {{
                  method.code === 'rajaongkir'
                    ? t('checkout.shipping.rajaongkirHint')
                    : method.code === 'openroute'
                      ? t('checkout.shipping.openrouteHint')
                      : t('checkout.shipping.pickupHint')
                }}
              </span>
            </label>
          </template>
          <p v-else-if="shippingMethods.length === 1" class="text-sm text-stone-600 dark:text-stone-300">
            {{ t('checkout.shipping.methodLabel') }} <strong>{{ shippingMethods[0]?.label }}</strong>
          </p>

          <!-- "Ekspedisi" aggregates several couriers (JNE, TIKI, ...), each with several service tiers/prices — pick which one. -->
          <div v-if="selectedShippingMethod === 'rajaongkir'" class="space-y-2 border-t border-stone-100 pt-3 dark:border-stone-800">
            <p class="text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.shipping.chooseCourierPrompt') }}</p>

            <div v-if="loadingCourierOptions" class="space-y-2">
              <div v-for="i in 3" :key="i" class="h-14 animate-pulse rounded-xl bg-stone-100 dark:bg-stone-800" />
            </div>
            <p v-else-if="courierOptionsError" class="text-xs text-amber-600 dark:text-amber-400">{{ courierOptionsError }}</p>
            <p v-else-if="!courierOptions.length" class="text-xs text-stone-400">{{ t('checkout.shipping.noCourierOptions') }}</p>
            <template v-else>
              <label
                v-for="option in courierOptions"
                :key="courierOptionKey(option)"
                class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border p-3 text-sm"
                :class="isCourierOptionSelected(option) ? 'border-brand-500 bg-brand-50 dark:bg-brand-950/40' : 'border-stone-200 dark:border-stone-700'"
              >
                <span class="flex items-center gap-3">
                  <input
                    type="radio"
                    class="accent-brand-600"
                    :checked="isCourierOptionSelected(option)"
                    @change="selectedCourierOption = { courier: option.courier, service: option.service }"
                  />
                  <span class="font-medium uppercase text-stone-800 dark:text-stone-100">
                    {{ option.courier }} {{ option.service }}
                    <span v-if="option.etd" class="ml-1 text-xs font-normal normal-case text-stone-400">
                      ({{ t('checkout.shipping.etdDays', { days: option.etd }) }})
                    </span>
                  </span>
                </span>
                <span class="shrink-0 font-medium text-stone-800 dark:text-stone-100">{{ formatRupiah(option.cost) }}</span>
              </label>
            </template>
          </div>

          <!-- Pickup: visual location only, never used for a shipping-cost calculation (Pickup is always Rp0). -->
          <div v-if="selectedShippingMethod === 'pickup' && pickupLocation" class="space-y-2 border-t border-stone-100 pt-3 dark:border-stone-800">
            <p class="text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.shipping.pickupAt') }}</p>
            <p class="text-sm text-stone-800 dark:text-stone-100">{{ pickupLocation.store_name ?? t('checkout.shipping.pickupDefaultName') }}</p>
            <p v-if="pickupLocation.address" class="text-sm text-stone-600 dark:text-stone-300">{{ pickupLocation.address }}</p>
            <p v-if="pickupLocation.phone" class="text-xs text-stone-400">{{ pickupLocation.phone }}</p>
            <div v-if="pickupLocation.latitude != null && pickupLocation.longitude != null" class="h-48 w-full overflow-hidden rounded-xl border border-stone-200 dark:border-stone-700">
              <MapLibreMapView :latitude="pickupLocation.latitude" :longitude="pickupLocation.longitude" class="h-48" />
            </div>
            <a
              v-if="pickupLocation.latitude != null && pickupLocation.longitude != null"
              :href="`https://www.openstreetmap.org/?mlat=${pickupLocation.latitude}&mlon=${pickupLocation.longitude}#map=17/${pickupLocation.latitude}/${pickupLocation.longitude}`"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-block text-xs font-medium text-brand-600 dark:text-brand-400"
            >
              {{ t('checkout.shipping.pickupOpenMaps') }}
            </a>
          </div>

          <p class="text-xs text-stone-400">
            {{ t('checkout.shipping.note') }}
          </p>
        </div>

        <!-- Step: Delivery date -->
        <div v-else-if="currentStep === 'delivery_date'" class="space-y-3">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.deliveryDate.title') }}</h2>
          <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.deliveryDate.label') }}</label>
          <input v-model="deliveryDate" type="date" :min="minDeliveryDate" class="rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
        </div>

        <!-- Step: Payment -->
        <div v-else-if="currentStep === 'payment'" class="space-y-3">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.payment.title') }}</h2>
          <p v-if="selectedShippingMethod === 'rajaongkir' && paymentMethods.length" class="rounded-lg bg-stone-50 p-2.5 text-xs text-stone-500 dark:bg-stone-800/60 dark:text-stone-400">
            {{ t('checkout.payment.expeditionRestriction') }}
          </p>
          <!-- Top level: COD / Transfer Bank. DP is not a method of its own — it is a sub-option of Transfer Bank. -->
          <label
            v-for="method in topLevelPaymentMethods"
            :key="method.code"
            class="flex cursor-pointer items-center gap-3 rounded-xl border p-3 text-sm"
            :class="topLevelPaymentCode === method.code ? 'border-brand-500 bg-brand-50 dark:bg-brand-950/40' : 'border-stone-200 dark:border-stone-700'"
          >
            <input :checked="topLevelPaymentCode === method.code" type="radio" name="payment-method" :value="method.code" class="accent-brand-600" @change="chooseTopLevelPayment(method.code)" />
            <span class="font-medium text-stone-800 dark:text-stone-100">{{ method.name }}</span>
            <span class="text-xs text-stone-400">
              {{ method.type === 'cod' ? t('checkout.payment.codHint') : method.type === 'manual' ? t('checkout.payment.manualHint') : t('checkout.payment.gatewayHint') }}
            </span>
          </label>

          <div v-if="topLevelPaymentCode === 'bank_transfer' && dpMethodOffered" class="ml-6 space-y-2" data-testid="transfer-scheme">
            <label class="flex cursor-pointer items-center gap-2 text-sm text-stone-700 dark:text-stone-200">
              <input :checked="!isDpSelected" type="radio" name="transfer-scheme" class="accent-brand-600" @change="chooseTransferScheme(false)" />
              {{ t('checkout.payment.payFull') }}
            </label>
            <label class="flex cursor-pointer items-center gap-2 text-sm text-stone-700 dark:text-stone-200">
              <input :checked="isDpSelected" type="radio" name="transfer-scheme" class="accent-brand-600" @change="chooseTransferScheme(true)" />
              {{ t('checkout.payment.payDp') }}
            </label>
          </div>

          <div v-if="isDpSelected" class="rounded-xl border border-brand-200 bg-brand-50/60 p-3 dark:border-brand-800 dark:bg-brand-950/30">
            <label class="mb-1 block text-sm font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.payment.dpLabel') }}</label>
            <input
              v-model="dpAmount"
              type="number"
              min="1"
              inputmode="numeric"
              class="w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950"
            />
            <p class="mt-1 text-xs text-stone-500 dark:text-stone-400">{{ t('checkout.payment.dpInputHint') }}</p>
          </div>

          <p v-if="!paymentMethods.length" class="text-sm text-stone-400">
            {{ selectedShippingMethod === 'rajaongkir' ? t('checkout.payment.emptyExpedition') : t('checkout.payment.empty') }}
          </p>
        </div>

        <!-- Step: Review -->
        <div v-else-if="currentStep === 'review'" class="space-y-4">
          <h2 class="font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.review.title') }}</h2>

          <!-- IMP-002 voucher: code only — the server re-validates value/eligibility.
               A1-19: the editor + clear stay available even when the quote FAILS
               (invalid/expired/exhausted voucher), so the customer can correct or
               remove the code and recover checkout WITHOUT resetting page state. -->
          <div class="flex gap-2">
            <input
              v-model="voucherCode"
              :placeholder="t('checkout.review.voucherPlaceholder')"
              class="flex-1 rounded border border-stone-300 px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-900"
              @change="loadQuote"
            />
            <AppButton variant="secondary" size="sm" :disabled="quoting" @click="loadQuote">{{ t('checkout.review.voucherApply') }}</AppButton>
            <AppButton v-if="voucherCode.trim()" variant="secondary" size="sm" :disabled="quoting" @click="clearVoucher">{{ t('checkout.review.voucherClear') }}</AppButton>
          </div>

          <div v-if="quoting" class="text-sm text-stone-400">{{ t('checkout.review.calculating') }}</div>
          <p v-else-if="quoteError" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950 dark:text-red-400">{{ quoteError }}</p>
          <template v-else-if="quote">
            <p v-if="quote.voucher_id" class="text-xs text-emerald-600">
              {{ t('checkout.review.voucherApplied', { code: voucherCode.toUpperCase() }) }}
            </p>
            <ul v-if="quote.warnings.length" class="space-y-1 rounded-lg bg-amber-50 p-3 text-xs text-amber-700 dark:bg-amber-950 dark:text-amber-400">
              <li v-for="(w, i) in quote.warnings" :key="i">{{ w.message }}</li>
            </ul>
            <dl class="space-y-1.5 text-sm">
              <div class="flex justify-between text-stone-600 dark:text-stone-300"><dt>{{ t('checkout.review.subtotal') }}</dt><dd>{{ formatRupiah(quote.subtotal_amount) }}</dd></div>
              <div v-if="Number(quote.discount_amount) > 0" class="flex justify-between text-emerald-600">
                <dt>{{ t('checkout.review.voucherLabel') }}</dt><dd>- {{ formatRupiah(Number(quote.discount_amount)) }}</dd>
              </div>
              <div class="flex justify-between text-stone-600 dark:text-stone-300">
                <dt>{{ t('checkout.review.shipping') }}</dt><dd>{{ quote.shipping_enabled ? formatRupiah(quote.shipping_fee_amount) : t('checkout.review.free') }}</dd>
              </div>
              <div v-if="quote.shipping_enabled && quote.distance_km != null" class="flex justify-between text-xs text-stone-500 dark:text-stone-400" data-test="quote-distance">
                <dt>{{ t('checkout.review.distance') }}</dt><dd>{{ Number(quote.distance_km).toLocaleString('id-ID', { maximumFractionDigits: 2 }) }} km</dd>
              </div>
              <div class="flex justify-between text-stone-600 dark:text-stone-300"><dt>{{ t('checkout.review.adminFee') }}</dt><dd>{{ formatRupiah(quote.admin_fee_amount) }}</dd></div>
              <div class="flex justify-between border-t border-stone-100 pt-1.5 font-semibold text-stone-800 dark:border-stone-800 dark:text-stone-100">
                <dt>{{ t('checkout.review.total') }}</dt><dd>{{ formatRupiah(quote.total_amount) }}</dd>
              </div>
            </dl>

            <div v-if="isDpSelected && Number(dpAmount) > 0" class="rounded-lg bg-brand-50 p-3 text-xs text-brand-700 dark:bg-brand-950/40 dark:text-brand-300">
              <p>{{ t('checkout.payment.dpNow', { amount: formatRupiah(Number(dpAmount)) }) }}</p>
              <p>{{ t('checkout.payment.dpRemaining', { amount: formatRupiah(Math.max(quote.total_amount - Number(dpAmount), 0)) }) }}</p>
            </div>
          </template>

          <div class="space-y-1 rounded-lg bg-stone-50 p-3 text-xs text-stone-500 dark:bg-stone-800/60 dark:text-stone-400">
            <p>{{ t('checkout.review.shippingTo', { name: destination.recipient_name, address: destination.address_line }) }}</p>
            <p v-if="deliveryDate">{{ t('checkout.review.preferredDate', { date: deliveryDate }) }}</p>
            <p v-if="shippingMethods.length">{{ t('checkout.review.shippingMethod', { method: shippingMethods.find((m) => m.code === selectedShippingMethod)?.label }) }}</p>
            <p v-if="selectedCourierOption">
              {{ t('checkout.review.courier', { courier: `${selectedCourierOption.courier} ${selectedCourierOption.service}`.toUpperCase() }) }}
            </p>
            <p>{{ t('checkout.review.paymentMethod', { method: selectedPaymentMethod?.name }) }}</p>
          </div>

          <fieldset v-if="isSalesKurirSub" class="rounded-lg border border-stone-200 p-3 text-sm dark:border-stone-700" data-testid="stock-source">
            <legend class="px-1 text-xs font-medium text-stone-500 dark:text-stone-400">Sumber stok (satu sumber per pesanan)</legend>
            <label class="mr-4 inline-flex items-center gap-1.5"><input v-model="stockSource" type="radio" value="agent" /> Stok Agen induk</label>
            <label class="inline-flex items-center gap-1.5"><input v-model="stockSource" type="radio" value="sub" /> Stok Sub saya</label>
            <p v-if="stockSource === 'sub'" class="mt-1 text-xs text-stone-500 dark:text-stone-400">Stok Sub hanya untuk pembelian sendiri atau konsumen referral Anda; lokasi ditentukan server.</p>
          </fieldset>

          <p v-if="submitError" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950 dark:text-red-400">{{ submitError }}</p>

          <AppButton size="lg" block :disabled="submitting || quoting" @click="placeOrder">
            {{ submitting ? t('checkout.review.submitting') : t('checkout.review.submit') }}
          </AppButton>
        </div>

        <!-- Step: Confirmation -->
        <div v-else-if="currentStep === 'confirmation' && createdOrder" class="space-y-4 text-center">
          <AppIcon name="check" :size="36" class="mx-auto rounded-full bg-emerald-100 p-2 text-emerald-600 dark:bg-emerald-950" />
          <div>
            <p class="font-display text-lg font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.confirmation.success') }}</p>
            <p class="text-sm text-stone-500 dark:text-stone-400">{{ t('checkout.confirmation.orderNo', { no: createdOrder.order_no }) }}</p>
          </div>

          <!-- COD -->
          <p v-if="createdOrder.payment_method?.type === 'cod'" class="rounded-lg bg-stone-50 p-3 text-left text-sm text-stone-600 dark:bg-stone-800/60 dark:text-stone-300">
            {{ t('checkout.confirmation.codInstructions', { amount: formatRupiah(createdOrder.total_amount) }) }}
          </p>

          <!-- Manual bank transfer -->
          <div v-else-if="createdOrder.payment_method?.type === 'manual'" class="space-y-3 rounded-lg bg-stone-50 p-3 text-left text-sm dark:bg-stone-800/60">
            <p class="font-medium text-stone-700 dark:text-stone-200">{{ t('checkout.confirmation.transferTo') }}</p>
            <p class="text-stone-600 dark:text-stone-300">
              {{ createdOrder.payment_transaction?.instructions?.bank_name }} —
              {{ createdOrder.payment_transaction?.instructions?.account_number }} a/n
              {{ createdOrder.payment_transaction?.instructions?.account_name }}
            </p>
            <p class="font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.confirmation.total', { amount: formatRupiah(createdOrder.total_amount) }) }}</p>

            <div v-if="!createdOrder.payment_transaction?.bank_transfer_verification">
              <label class="mb-1 block text-xs font-medium text-stone-600 dark:text-stone-300">{{ t('checkout.confirmation.uploadProof') }}</label>
              <PrimeFileUpload
                :model-value="proofFile ? [proofFile] : []"
                accept="image/jpeg,image/png,image/webp"
                capture="environment"
                :uploading="uploadingProof"
                :progress="proofProgress"
                :error="proofError"
                test-id="checkout-transfer-proof-upload"
                @update:model-value="proofFile = $event[0] ?? null"
                @retry="uploadProof"
                @cancel="cancelProofUpload"
              />
              <AppButton class="mt-2" size="sm" :disabled="!proofFile || uploadingProof" @click="uploadProof">
                {{ uploadingProof ? t('checkout.confirmation.uploading') : t('checkout.confirmation.sendProof') }}
              </AppButton>
            </div>
            <div v-else class="flex items-center justify-between rounded-lg bg-white p-2 text-xs dark:bg-stone-900">
              <span>
                {{ t('checkout.confirmation.verificationStatus') }}
                <strong>{{ { pending: t('checkout.verificationStatus.pending'), verified: t('checkout.verificationStatus.verified'), rejected: t('checkout.verificationStatus.rejected') }[createdOrder.payment_transaction!.bank_transfer_verification!.status] }}</strong>
              </span>
              <button type="button" class="font-medium text-brand-600 dark:text-brand-400" @click="refreshOrderStatus">{{ t('checkout.confirmation.checkStatus') }}</button>
            </div>
          </div>


          <AppButton variant="secondary" block @click="router.push({ name: 'order-detail', params: { id: createdOrder.id } })">
            {{ t('checkout.confirmation.viewOrderDetail') }}
          </AppButton>
        </div>

        <!-- Navigation -->
        <div v-if="currentStep && currentStep !== 'confirmation'" class="mt-6 flex justify-between border-t border-stone-100 pt-4 dark:border-stone-800">
          <AppButton v-if="currentIndex > 0" variant="ghost" @click="goBack">
            <AppIcon name="chevron-left" :size="16" /> {{ t('checkout.nav.back') }}
          </AppButton>
          <span v-else />
          <AppButton
            v-if="currentStep !== 'review' && currentStep !== 'account'"
            :disabled="
              (currentStep === 'address' && (!addressComplete || !konsumenSelected)) ||
              (currentStep === 'referral' && !konsumenSelected) ||
              (currentStep === 'shipping' && shippingMethods.length > 1 && !selectedShippingMethod) ||
              (currentStep === 'shipping' &&
                selectedShippingMethod === 'rajaongkir' &&
                !loadingCourierOptions &&
                courierOptions.length > 0 &&
                !selectedCourierOption) ||
              (currentStep === 'payment' && !selectedPaymentCode)
            "
            @click="goNext"
          >
            {{ t('checkout.nav.next') }} <AppIcon name="chevron-right" :size="16" />
          </AppButton>
        </div>
      </div>

      <aside class="h-fit rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 font-display text-base font-semibold text-stone-800 dark:text-stone-100">{{ t('checkout.summary.title') }}</h2>
        <ul class="mb-3 space-y-2 text-sm">
          <li v-for="line in cart.lines" :key="line.key" class="flex justify-between gap-2 text-stone-600 dark:text-stone-300">
            <span class="line-clamp-2">{{ line.name }} &times;{{ line.quantity }}</span>
            <span class="shrink-0">{{ formatRupiah(line.unitPrice * line.quantity) }}</span>
          </li>
        </ul>
        <div class="flex justify-between border-t border-stone-100 pt-3 text-sm font-semibold text-stone-800 dark:border-stone-800 dark:text-stone-100">
          <span>{{ t('checkout.summary.subtotal') }}</span>
          <span>{{ formatRupiah(cart.subtotal) }}</span>
        </div>
        <p class="mt-1 text-xs text-stone-400">{{ t('checkout.summary.note') }}</p>
      </aside>
    </div>
  </ShopLayout>
</template>
