<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { GeolocateControl, Map as MapLibre, Marker, NavigationControl, setWorkerUrl } from 'maplibre-gl'
import mapWorkerUrl from 'maplibre-gl/dist/maplibre-gl-worker.mjs?worker&url'
import 'maplibre-gl/dist/maplibre-gl.css'

setWorkerUrl(mapWorkerUrl)

const props = withDefaults(defineProps<{
  latitude?: number | null
  longitude?: number | null
  centerLatitude?: number | null
  centerLongitude?: number | null
  zoom?: number
  interactive?: boolean
}>(), {
  latitude: null,
  longitude: null,
  centerLatitude: null,
  centerLongitude: null,
  zoom: 13,
  interactive: false,
})

const emit = defineEmits<{
  picked: [{ lat: number; lng: number }]
}>()

const host = ref<HTMLDivElement | null>(null)
const failed = ref(false)
const loading = ref(true)
const darkTheme = ref(false)
let map: MapLibre | null = null
let marker: Marker | null = null
let mounted = true
let themeObserver: MutationObserver | null = null

function makeMarker() {
  const element = document.createElement('div')
  element.className = 'primeclassy-map-marker'
  element.setAttribute('aria-label', 'Titik lokasi')
  return element
}

function updateMarker(lat: number, lng: number, emitPick: boolean) {
  if (!map) return
  const coordinates: [number, number] = [lng, lat]
  if (!marker) {
    marker = new Marker({ element: makeMarker(), draggable: props.interactive, anchor: 'bottom' })
      .setLngLat(coordinates)
      .addTo(map)
    if (props.interactive) {
      marker.on('dragend', () => {
        if (!marker) return
        const point = marker.getLngLat()
        emit('picked', { lat: point.lat, lng: point.lng })
      })
    }
  } else {
    marker.setLngLat(coordinates)
  }
  if (emitPick) emit('picked', { lat, lng })
}

function initMap() {
  if (!host.value || !mounted) return
  failed.value = false
  loading.value = true
  marker?.remove()
  marker = null
  map?.remove()
  const hasPoint = props.latitude != null && props.longitude != null
  const hasViewCenter = props.centerLatitude != null && props.centerLongitude != null
  const createdMap = new MapLibre({
    container: host.value,
    style: mapStyle(),
    center: hasViewCenter ? [props.centerLongitude!, props.centerLatitude!] : hasPoint ? [props.longitude!, props.latitude!] : [106.816666, -6.2],
    zoom: hasViewCenter || hasPoint ? props.zoom : 11,
    interactive: props.interactive,
    attributionControl: { compact: true },
  })
  map = createdMap
  createdMap.on('error', () => { failed.value = true })
  createdMap.on('load', () => {
    if (!mounted) return
    loading.value = false
    failed.value = false
    if (props.interactive) {
      map?.addControl(new NavigationControl({ showCompass: true }), 'top-right')
      map?.addControl(new GeolocateControl({
        positionOptions: { enableHighAccuracy: true },
        trackUserLocation: false,
        showUserLocation: true,
      }), 'top-right')
    }
    if (props.latitude != null && props.longitude != null) updateMarker(props.latitude, props.longitude, false)
    if (props.interactive) {
      createdMap.on('click', (event) => updateMarker(event.lngLat.lat, event.lngLat.lng, true))
    }
  })
}

function mapStyle() {
  return darkTheme.value
    ? 'https://tiles.openfreemap.org/styles/dark'
    : 'https://tiles.openfreemap.org/styles/liberty'
}

watch(() => [props.latitude, props.longitude, props.centerLatitude, props.centerLongitude], ([lat, lng, centerLat, centerLng]) => {
  if (!map || !map.loaded()) return
  if (lat != null && lng != null) updateMarker(lat, lng, false)
  if (centerLat != null && centerLng != null) map.easeTo({ center: [centerLng, centerLat] })
  else if (lat != null && lng != null) map.easeTo({ center: [lng, lat] })
})

onMounted(() => {
  darkTheme.value = document.documentElement.classList.contains('dark')
  themeObserver = new MutationObserver(() => {
    const nextDark = document.documentElement.classList.contains('dark')
    if (darkTheme.value === nextDark) return
    darkTheme.value = nextDark
    map?.setStyle(mapStyle())
  })
  themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
  initMap()
})
onBeforeUnmount(() => {
  mounted = false
  themeObserver?.disconnect()
  themeObserver = null
  marker?.remove()
  map?.remove()
  marker = null
  map = null
})
</script>

<template>
  <div class="relative h-full w-full overflow-hidden rounded-lg">
    <div ref="host" class="h-full min-h-48 w-full" />
    <p v-if="loading && !failed" class="pointer-events-none absolute inset-0 flex items-center justify-center bg-stone-50/75 text-xs text-stone-500 dark:bg-stone-800/75 dark:text-stone-300">Memuat peta…</p>
    <div v-if="failed" class="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-stone-50/95 px-4 text-center text-xs text-stone-600 dark:bg-stone-800/95 dark:text-stone-300" role="alert">
      <span>Peta gagal dimuat. Periksa koneksi lalu coba lagi.</span>
      <button type="button" class="rounded border px-2 py-1 font-medium" @click="initMap">Coba lagi</button>
    </div>
  </div>
</template>

<style>
.primeclassy-map-marker {
  position: relative;
  width: 25px;
  height: 25px;
  border: 2px solid #fff;
  border-radius: 50% 50% 50% 0;
  background: #ea4335;
  box-shadow: 0 2px 7px #0007;
  transform: rotate(-45deg);
}
.primeclassy-map-marker::after {
  position: absolute;
  inset: 6px;
  border-radius: 50%;
  background: #fff;
  content: '';
}
</style>
