import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

const maps = vi.hoisted(() => {
  const map = {
    panTo: vi.fn(),
    setCenter: vi.fn(),
    addListener: vi.fn(),
  }
  const marker = {
    position: null as { lat: number; lng: number } | null,
    addListener: vi.fn(),
  }
  const mapConstructor = vi.fn(function () { return map })
  const markerConstructor = vi.fn(function () { return marker })
  const loadGoogleMaps = vi.fn(async () => ({
    maps: {
      Map: mapConstructor,
      marker: { AdvancedMarkerElement: markerConstructor },
    },
  }))

  return { map, marker, mapConstructor, markerConstructor, loadGoogleMaps }
})

vi.mock('@/utils/googleMaps', () => ({
  getGoogleMapsMapId: () => 'configured-production-map-id',
  loadGoogleMaps: maps.loadGoogleMaps,
  onGoogleMapsAuthFailure: () => () => undefined,
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}))

import GoogleMapView from '../GoogleMapView.vue'

describe('GoogleMapView', () => {
  it('uses the configured Maps Map ID and places the order location marker', async () => {
    mount(GoogleMapView, {
      props: { latitude: -6.2, longitude: 106.8 },
    })
    await flushPromises()

    expect(maps.loadGoogleMaps).toHaveBeenCalledOnce()
    expect(maps.mapConstructor).toHaveBeenCalledWith(
      expect.any(HTMLElement),
      expect.objectContaining({
        center: { lat: -6.2, lng: 106.8 },
        mapId: 'configured-production-map-id',
      }),
    )
    expect(maps.markerConstructor).toHaveBeenCalledWith(expect.objectContaining({
      position: { lat: -6.2, lng: 106.8 },
    }))
  })
})
