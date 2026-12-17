<script setup lang="ts">
import { onMounted, ref } from 'vue'
import DashboardLayout from '@/layouts/DashboardLayout.vue'
import { ApiError } from '@/api/client'
import { getCheckoutSettings, saveCheckoutSettings, type CheckoutSettings } from '@/api/checkoutSettings'

const settings = ref<CheckoutSettings | null>(null)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const success = ref('')
const options: Array<{ key: keyof CheckoutSettings; label: string }> = [
  { key: 'checkout_self_order_sales', label: 'Pemesanan konsumen Sales' },
  { key: 'checkout_self_order_korsal', label: 'Pemesanan konsumen Korsal' },
  { key: 'checkout_self_order_sks', label: 'Pemesanan konsumen SKS' },
  { key: 'checkout_self_order_kks', label: 'Pemesanan konsumen KKS' },
]

async function load() {
  loading.value = true
  try { settings.value = await getCheckoutSettings() }
  catch (e) { error.value = e instanceof ApiError ? e.message : 'Gagal memuat pengaturan.' }
  finally { loading.value = false }
}

async function save() {
  if (!settings.value) return
  saving.value = true; error.value = ''; success.value = ''
  try { settings.value = await saveCheckoutSettings(settings.value); success.value = 'Pengaturan berhasil disimpan dan langsung berlaku.' }
  catch (e) { error.value = e instanceof ApiError ? e.message : 'Gagal menyimpan pengaturan.' }
  finally { saving.value = false }
}

onMounted(load)
</script>

<template>
  <DashboardLayout>
    <h1 class="mb-1 font-display text-2xl font-semibold text-stone-800 dark:text-stone-100">Pemesanan Mandiri Konsumen</h1>
    <p class="mb-5 text-sm text-stone-500 dark:text-stone-400">Kontrol hanya berlaku untuk checkout mandiri. Sales, Korsal, SKS, dan KKS tetap dapat membuat pesanan bagi konsumennya.</p>
    <p v-if="error" class="mb-3 rounded-lg bg-red-50 p-3 text-sm text-red-700">{{ error }}</p>
    <p v-if="success" class="mb-3 rounded-lg bg-emerald-50 p-3 text-sm text-emerald-700">{{ success }}</p>
    <form v-if="settings && !loading" class="max-w-2xl space-y-4 rounded-2xl border border-stone-200 bg-white p-5 dark:border-stone-800 dark:bg-stone-900" @submit.prevent="save">
      <label v-for="option in options" :key="option.key" class="flex items-center justify-between gap-4 border-b border-stone-100 pb-3 text-sm text-stone-700 last:border-0 dark:border-stone-800 dark:text-stone-200">
        {{ option.label }}
        <input v-model="settings[option.key]" type="checkbox" class="h-4 w-4 accent-brand-600" />
      </label>
      <div class="flex justify-end"><button type="submit" :disabled="saving" class="rounded-lg bg-brand-600 px-5 py-2.5 text-sm font-medium text-white disabled:opacity-50">{{ saving ? 'Menyimpan…' : 'Simpan Perubahan' }}</button></div>
    </form>
    <p v-else-if="loading" class="text-sm text-stone-500">Memuat pengaturan…</p>
  </DashboardLayout>
</template>
