import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

const maps = vi.hoisted(() => {
  const mapInstance: any = {
    handlers: new globalThis.Map<string, (event?: any) => void>(),
    on: vi.fn(function (this: any, event: string, callback: (event?: any) => void) { this.handlers.set(event, callback); return this }),
    addControl: vi.fn(),
    setStyle: vi.fn(),
    loaded: vi.fn(() => true),
    easeTo: vi.fn(),
    remove: vi.fn(),
  }
  const markerInstance: any = {
    on: vi.fn(), setLngLat: vi.fn(function (this: any, point: [number, number]) { this.point = point; return this }),
    addTo: vi.fn(function (this: any) { return this }), remove: vi.fn(),
    getLngLat: vi.fn(() => ({ lat: -6.3, lng: 106.9 })),
  }
  const Map = vi.fn(function () { return mapInstance })
  const Marker = vi.fn(function () { return markerInstance })
  return { Map, Marker, mapInstance, markerInstance, setWorkerUrl: vi.fn() }
})

vi.mock('maplibre-gl', () => ({
  Map: maps.Map,
  Marker: maps.Marker,
  NavigationControl: vi.fn(function () {}),
  setWorkerUrl: maps.setWorkerUrl,
}))

import MapLibreMapView from '../MapLibreMapView.vue'

describe('MapLibreMapView', () => {
  it('loads the NKA OpenFreeMap style and emits coordinates on map click and marker drag', async () => {
    const wrapper = mount(MapLibreMapView, { props: { interactive: true } })
    await flushPromises()

    expect(maps.Map).toHaveBeenCalledWith(expect.objectContaining({
      style: 'https://tiles.openfreemap.org/styles/bright',
      interactive: true,
      attributionControl: { compact: true },
    }))
    maps.mapInstance.handlers.get('load')?.()
    maps.mapInstance.handlers.get('click')?.({ lngLat: { lat: -6.2, lng: 106.8 } })
    expect(maps.Marker).toHaveBeenCalledWith(expect.objectContaining({ draggable: true, anchor: 'bottom' }))
    expect(wrapper.emitted('picked')?.[0]).toEqual([{ lat: -6.2, lng: 106.8 }])

    maps.markerInstance.on.mock.calls[0][1]()
    expect(wrapper.emitted('picked')?.[1]).toEqual([{ lat: -6.3, lng: 106.9 }])
  })
})
