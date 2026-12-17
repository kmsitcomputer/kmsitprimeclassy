import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

const maps = vi.hoisted(() => {
  type ClickEvent = { lngLat: { lat: number; lng: number } }
  const handlers = new globalThis.Map<string, (event?: ClickEvent) => void>()
  const mapInstance = {
    handlers,
    on: vi.fn((event: string, callback: (event?: ClickEvent) => void) => { handlers.set(event, callback) }),
    addControl: vi.fn(),
    setStyle: vi.fn(),
    loaded: vi.fn(() => true),
    easeTo: vi.fn(),
    remove: vi.fn(),
  }
  let dragEndHandler: (() => void) | undefined
  type MarkerInstance = {
    on: (event: string, callback: () => void) => MarkerInstance
    setLngLat: (point: [number, number]) => MarkerInstance
    addTo: (map: unknown) => MarkerInstance
    remove: () => void
    getLngLat: () => { lat: number; lng: number }
  }
  const markerInstance: MarkerInstance = {
    on: vi.fn(function markerOn(this: MarkerInstance, _event: string, callback: () => void) { dragEndHandler = callback; return this }),
    setLngLat: vi.fn(function setLngLat(this: MarkerInstance, _point: [number, number]) { return this }),
    addTo: vi.fn(function addTo(this: MarkerInstance, _map: unknown) { return this }), remove: vi.fn(),
    getLngLat: vi.fn(() => ({ lat: -6.3, lng: 106.9 })),
  }
  const Map = vi.fn(function MapMock() { return mapInstance })
  const Marker = vi.fn(function MarkerMock() { return markerInstance })
  const NavigationControl = vi.fn(function () {})
  const GeolocateControl = vi.fn(function () {})
  return { Map, Marker, NavigationControl, GeolocateControl, mapInstance, markerInstance, getDragEndHandler: () => dragEndHandler, setWorkerUrl: vi.fn() }
})

vi.mock('maplibre-gl', () => ({
  Map: maps.Map,
  Marker: maps.Marker,
  NavigationControl: maps.NavigationControl,
  GeolocateControl: maps.GeolocateControl,
  setWorkerUrl: maps.setWorkerUrl,
}))

import MapLibreMapView from '../MapLibreMapView.vue'

describe('MapLibreMapView', () => {
  it('loads the Google-like Liberty style, adds picker controls, and emits coordinates on click and marker drag', async () => {
    const wrapper = mount(MapLibreMapView, { props: { interactive: true } })
    await flushPromises()

    expect(maps.Map).toHaveBeenCalledWith(expect.objectContaining({
      style: 'https://tiles.openfreemap.org/styles/liberty',
      interactive: true,
      attributionControl: { compact: true },
    }))
    maps.mapInstance.handlers.get('load')?.()
    expect(maps.NavigationControl).toHaveBeenCalledWith({ showCompass: true })
    expect(maps.GeolocateControl).toHaveBeenCalledWith({
      positionOptions: { enableHighAccuracy: true },
      trackUserLocation: false,
      showUserLocation: true,
    })
    maps.mapInstance.handlers.get('click')?.({ lngLat: { lat: -6.2, lng: 106.8 } })
    expect(maps.Marker).toHaveBeenCalledWith(expect.objectContaining({ draggable: true, anchor: 'bottom' }))
    expect(wrapper.emitted('picked')?.[0]).toEqual([{ lat: -6.2, lng: 106.8 }])

    maps.getDragEndHandler()?.()
    expect(wrapper.emitted('picked')?.[1]).toEqual([{ lat: -6.3, lng: 106.9 }])
  })
})
