<script setup lang="ts">
import { onMounted, ref } from 'vue'
import DashboardLayout from '@/layouts/DashboardLayout.vue'
import ImageUploader from '@/components/ui/ImageUploader.vue'
import { getAdminSettings, updateSettings, type TransactionImportNamespaceAction, type WebsiteSettings } from '@/api/settings'
import { ApiError } from '@/api/client'
import { formatApiError } from '@/utils/apiError'

const loading = ref(false)
const saving = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const form = ref<WebsiteSettings | null>(null)
const namespaceName = ref('')
const namespaceIdentity = ref('')
const namespaceScopeKind = ref<'agent' | 'account'>('agent')
const namespaceScopeID = ref('')
const namespaceOwnerID = ref('')
const transactionRefUnique = ref(false)
const invoiceReferencesUnique = ref(false)
const invoiceFallbackAllowed = ref(false)
const googleNamespaceID = ref('')
const googleSpreadsheetID = ref('')
const googleSheetIDs = ref('')
const googleSheetTitles = ref('')

function normalizeMediaIds(settings: WebsiteSettings): WebsiteSettings {
  const mediaId = (value: unknown): number | null => {
    if (value === null || value === undefined || value === '') return null
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }

  return {
    ...settings,
    site_logo_media_id: mediaId(settings.site_logo_media_id),
    site_favicon_media_id: mediaId(settings.site_favicon_media_id),
  }
}

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    form.value = normalizeMediaIds(await getAdminSettings())
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal memuat pengaturan website.'
  } finally {
    loading.value = false
  }
}

async function save() {
  if (!form.value) return
  saving.value = true
  errorMessage.value = ''
  successMessage.value = ''
  try {
    // An empty contact-email field must be sent as null, not "" — the
    // backend's `email` format rule rejects an empty string even though the
    // field is nullable (only an actual null bypasses format validation).
    const payload = { ...form.value, site_contact_email: form.value.site_contact_email || null }
    delete payload.transaction_import_namespaces
    form.value = normalizeMediaIds(await updateSettings(payload))
    successMessage.value = 'Pengaturan berhasil disimpan.'
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Gagal menyimpan pengaturan.'
  } finally {
    saving.value = false
  }
}

async function saveNamespace(action: TransactionImportNamespaceAction) {
  saving.value = true
  errorMessage.value = ''
  successMessage.value = ''
  try {
    await updateSettings({ transaction_import_namespace: action })
    form.value = normalizeMediaIds(await getAdminSettings())
    successMessage.value = action.action === 'create' ? 'Namespace import dibuat.' : 'Konfigurasi namespace diperbarui.'
    return true
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? formatApiError(e) : 'Konfigurasi namespace tidak dapat disimpan.'
    return false
  } finally {
    saving.value = false
  }
}

async function createNamespace() {
  if (!namespaceName.value.trim() || !namespaceIdentity.value.trim() || !namespaceScopeID.value || (namespaceScopeKind.value === 'agent' && !namespaceOwnerID.value) || (!transactionRefUnique.value && !(invoiceReferencesUnique.value && invoiceFallbackAllowed.value))) return
  const scopeID = Number(namespaceScopeID.value)
  const ownerUserID = namespaceScopeKind.value === 'account' ? scopeID : Number(namespaceOwnerID.value)
  if (!Number.isSafeInteger(scopeID) || scopeID <= 0 || !Number.isSafeInteger(ownerUserID) || ownerUserID <= 0) return
  const saved = await saveNamespace({
    action: 'create', namespace_id: crypto.randomUUID(), display_name: namespaceName.value.trim(),
    business_source_identity: namespaceIdentity.value.trim(), scope_kind: namespaceScopeKind.value,
    scope_id: scopeID, owner_user_id: ownerUserID, allowed_source_media: ['xlsx'],
    reference_policy: { transaction_ref_unique: transactionRefUnique.value, invoice_references_unique: invoiceReferencesUnique.value, invoice_fallback_allowed: invoiceFallbackAllowed.value },
  })
  if (!saved) return
  namespaceName.value = ''; namespaceIdentity.value = ''; namespaceScopeID.value = ''; namespaceOwnerID.value = ''
  transactionRefUnique.value = false; invoiceReferencesUnique.value = false; invoiceFallbackAllowed.value = false
}

async function disableNamespace(namespace: NonNullable<WebsiteSettings['transaction_import_namespaces']>[number]) {
  await saveNamespace({ action: 'update', namespace_id: namespace.namespace_id, expected_version: namespace.config_version, status: 'disabled' })
}

async function saveGoogleGrant() {
  const namespace = form.value?.transaction_import_namespaces?.find(item => item.namespace_id === googleNamespaceID.value)
  const ids = googleSheetIDs.value.split(',').map(value => Number(value.trim()))
  const titles = googleSheetTitles.value.split('|').map(value => value.trim())
  if (!namespace || !googleSpreadsheetID.value.trim() || ids.length !== 4 || ids.some(value => !Number.isSafeInteger(value) || value < 0) || titles.length !== 4 || titles.some(value => !value)) return
  const grant = { google_source_id: crypto.randomUUID(), spreadsheet_id: googleSpreadsheetID.value.trim(), sheet_ids: ids, sheet_titles: titles, roles: ['guidance', 'order_header', 'order_lines', 'payment_events'] }
  const saved = await saveNamespace({ action: 'update', namespace_id: namespace.namespace_id, expected_version: namespace.config_version, allowed_source_media: [...new Set([...namespace.allowed_source_media, 'google_sheets'])], google_source_grants: [...(namespace.google_source_grants ?? []), grant] })
  if (!saved) return
  googleSpreadsheetID.value = ''; googleSheetIDs.value = ''; googleSheetTitles.value = ''
}

onMounted(load)
</script>

<template>
  <DashboardLayout>
    <h1 class="mb-1 font-display text-2xl font-semibold text-stone-800 dark:text-stone-100">Pengaturan Website</h1>
    <p class="mb-5 text-sm text-stone-500 dark:text-stone-400">Identitas toko, kontak, dan SEO yang tampil di halaman publik.</p>

    <p v-if="errorMessage" class="mb-4 rounded-lg bg-red-50 px-3 py-2 text-sm text-red-700 dark:bg-red-950 dark:text-red-300">
      {{ errorMessage }}
    </p>
    <p v-if="successMessage" class="mb-4 rounded-lg bg-emerald-50 px-3 py-2 text-sm text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300">
      {{ successMessage }}
    </p>
    <p v-if="loading" class="text-sm text-stone-500 dark:text-stone-400">Memuat...</p>

    <form v-else-if="form" class="max-w-2xl space-y-5" @submit.prevent="save">
      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 text-sm font-semibold text-stone-700 dark:text-stone-200">Logo & Favicon</h2>
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <ImageUploader
            v-model:media-id="form.site_logo_media_id"
            v-model:url="form.logo_url"
            collection="site_logo"
            label="Logo"
          />
          <ImageUploader
            v-model:media-id="form.site_favicon_media_id"
            v-model:url="form.favicon_url"
            collection="site_favicon"
            label="Favicon"
            accept="image/png"
            :max-size-mb="0.5"
          />
        </div>
      </div>

      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 text-sm font-semibold text-stone-700 dark:text-stone-200">Identitas Toko</h2>
        <div class="space-y-3">
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Nama Situs
            <input v-model="form.site_title" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Slogan
            <input v-model="form.site_slogan" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Tentang Kami
            <textarea v-model="form.site_about" rows="4" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
        </div>
      </div>

      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 text-sm font-semibold text-stone-700 dark:text-stone-200">Kontak</h2>
        <div class="space-y-3">
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Email
            <input v-model="form.site_contact_email" type="email" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Telepon
            <input v-model="form.site_contact_phone" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Alamat
            <input v-model="form.site_address" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
        </div>
      </div>

      <div class="rounded-2xl border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
        <h2 class="mb-3 text-sm font-semibold text-stone-700 dark:text-stone-200">SEO</h2>
        <div class="space-y-3">
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Judul SEO
            <input v-model="form.site_seo_title" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Deskripsi SEO
            <textarea v-model="form.site_seo_description" rows="3" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
          <label class="block text-sm text-stone-600 dark:text-stone-300">
            Kata Kunci SEO
            <input v-model="form.site_seo_keywords" type="text" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 text-sm dark:border-stone-700 dark:bg-stone-950" />
          </label>
        </div>
      </div>

      <div class="flex justify-end">
        <button type="submit" class="rounded-lg bg-brand-600 px-5 py-2.5 text-sm font-medium text-white hover:bg-brand-700 disabled:opacity-50" :disabled="saving">
          Simpan Perubahan
        </button>
      </div>
    </form>

    <section v-if="form" class="mt-8 rounded-2xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900"><h2 class="font-display text-lg font-semibold text-stone-800 dark:text-stone-100">Business Source Namespace</h2><p class="mt-1 text-sm text-stone-500">Buat dan kelola namespace melalui layanan tervalidasi, versi konfigurasi, serta audit. Identitas bisnis dan scope tidak dapat diubah setelah dibuat.</p><form class="mt-4 grid gap-3 sm:grid-cols-2" @submit.prevent="createNamespace"><label class="text-sm">Nama tampilan<input v-model="namespaceName" maxlength="255" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label><label class="text-sm">Identitas bisnis sumber<input v-model="namespaceIdentity" maxlength="255" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label><label class="text-sm">Jenis scope<select v-model="namespaceScopeKind" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950"><option value="agent">Agent</option><option value="account">Akun konsumen</option></select></label><label class="text-sm">ID scope<input v-model="namespaceScopeID" inputmode="numeric" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label><label v-if="namespaceScopeKind==='agent'" class="text-sm">ID owner pengguna<input v-model="namespaceOwnerID" inputmode="numeric" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label><fieldset class="space-y-2 rounded-lg border border-stone-200 p-3 text-sm dark:border-stone-700"><legend class="px-1 font-medium">Kebijakan referensi sumber</legend><label class="flex gap-2"><input v-model="transactionRefUnique" type="checkbox" /> Referensi transaksi unik dalam namespace</label><label class="flex gap-2"><input v-model="invoiceReferencesUnique" type="checkbox" /> Referensi invoice unik</label><label class="flex gap-2"><input v-model="invoiceFallbackAllowed" type="checkbox" /> Izinkan invoice sebagai fallback identitas (hanya jika unik)</label></fieldset><div class="flex items-end"><button class="rounded-lg bg-brand-600 px-4 py-2 text-sm font-medium text-white disabled:opacity-50" :disabled="saving">Buat namespace XLSX</button></div></form><div v-if="form.transaction_import_namespaces?.length" class="mt-5 overflow-x-auto"><table class="min-w-full text-left text-sm"><caption class="sr-only">Namespace sumber aktif</caption><thead class="text-xs uppercase text-stone-500"><tr><th class="px-3 py-2">Nama</th><th class="px-3 py-2">Identitas sumber</th><th class="px-3 py-2">Scope</th><th class="px-3 py-2">Versi</th><th class="px-3 py-2">Media</th><th class="px-3 py-2">Aksi</th></tr></thead><tbody><tr v-for="namespace in form.transaction_import_namespaces" :key="namespace.namespace_id" class="border-t border-stone-100 dark:border-stone-800"><td class="px-3 py-2">{{ namespace.display_name }}</td><td class="px-3 py-2">{{ namespace.business_source_identity }}</td><td class="px-3 py-2">{{ namespace.scope_kind }} · {{ namespace.scope_id }}</td><td class="px-3 py-2">{{ namespace.config_version }}</td><td class="px-3 py-2">{{ namespace.allowed_source_media.join(', ') }}</td><td class="px-3 py-2"><button class="text-xs font-semibold text-red-700 underline disabled:opacity-50 dark:text-red-300" :disabled="saving" @click="disableNamespace(namespace)">Nonaktifkan</button></td></tr></tbody></table></div><p v-else class="mt-4 text-sm text-stone-500">Belum ada namespace aktif.</p></section>
    <form v-if="form?.transaction_import_namespaces?.length" class="mt-4 grid max-w-4xl gap-3 rounded-2xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900 sm:grid-cols-2" @submit.prevent="saveGoogleGrant">
      <div class="sm:col-span-2"><h2 class="font-semibold text-stone-800 dark:text-stone-100">Google Sheets read-only grant</h2><p class="mt-1 text-xs text-stone-500">Pilih Spreadsheet dan empat sheet sesuai urutan peran. Grant tidak mengaktifkan capture live; gate aktivasi tetap berlaku.</p></div>
      <label class="text-sm">Namespace<select v-model="googleNamespaceID" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950"><option value="">Pilih namespace</option><option v-for="namespace in form.transaction_import_namespaces" :key="namespace.namespace_id" :value="namespace.namespace_id">{{ namespace.display_name }}</option></select></label>
      <label class="text-sm">Spreadsheet ID<input v-model="googleSpreadsheetID" required class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label>
      <label class="text-sm">Empat Sheet ID<input v-model="googleSheetIDs" required placeholder="0, 123, 456, 789" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label>
      <label class="text-sm">Empat judul sheet<input v-model="googleSheetTitles" required placeholder="Panduan | Pesanan | Detail Pesanan | Pembayaran" class="mt-1 block w-full rounded-lg border border-stone-200 bg-white px-3 py-2 dark:border-stone-700 dark:bg-stone-950" /></label>
      <div class="flex items-end"><button class="rounded-lg border border-stone-300 px-4 py-2 text-sm font-medium disabled:opacity-50 dark:border-stone-700" :disabled="saving">Simpan grant</button></div>
    </form>
  </DashboardLayout>
</template>
