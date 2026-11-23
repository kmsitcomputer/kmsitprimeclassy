<script setup lang="ts">
import HomeView from '@/views/HomeView.vue'
import { useLocaleStore } from '@/stores/locale'
import { useSiteStore } from '@/stores/site'
import { homepageSeo } from '@/utils/homepageSeo'
import { useSeo, siteOrigin } from '../composables/useSeo'

const locale = useLocaleStore()
const site = useSiteStore()
const origin = siteOrigin() // resolved at setup: getters below run later, outside the Nuxt instance context
useSeo(() => ({
  ...homepageSeo(site, locale.locale),
  path: '/',
  jsonLd: { '@context': 'https://schema.org', '@type': 'WebSite', name: site.siteTitle, url: origin },
}))
</script>

<template><HomeView /></template>
