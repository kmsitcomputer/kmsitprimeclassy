<script setup lang="ts">
import MapLibreMapView from '@/components/maps/MapLibreMapView.vue'

withDefaults(defineProps<{ latitude?: number | null; longitude?: number | null; centerLatitude?: number | null; centerLongitude?: number | null }>(), {
  latitude: null,
  longitude: null,
  centerLatitude: null,
  centerLongitude: null,
})

const emit = defineEmits<{ picked: [{ lat: number; lng: number; formattedAddress: string }] }>()

function onPicked(point: { lat: number; lng: number }) {
  emit('picked', { ...point, formattedAddress: '' })
}
</script>

<template>
  <div class="space-y-2">
    <MapLibreMapView
      :latitude="latitude"
      :longitude="longitude"
      :center-latitude="centerLatitude"
      :center-longitude="centerLongitude"
      :zoom="16"
      interactive
      class="h-72 w-full sm:h-80"
      @picked="onPicked"
    />
    <p class="text-xs text-stone-400">Ketuk peta atau geser pin untuk memilih koordinat. Peta memakai OpenFreeMap dan data OpenStreetMap.</p>
  </div>
</template>
