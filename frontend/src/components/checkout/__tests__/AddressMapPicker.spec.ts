import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AddressMapPicker from '@/components/checkout/AddressMapPicker.vue'

vi.mock('@/components/maps/MapLibreMapView.vue', () => ({
  default: {
    name: 'MapLibreMapView',
    props: { latitude: Number, longitude: Number, zoom: Number, interactive: Boolean },
    emits: ['picked'],
    template: '<button data-testid="map" @click="$emit(\'picked\', { lat: -6.2, lng: 106.8 })">map</button>',
  },
}))

describe('AddressMapPicker', () => {
  it('shows the existing coordinate, enables map picking, and emits picked coordinates', async () => {
    const wrapper = mount(AddressMapPicker, { props: { latitude: -6.3, longitude: 106.9 } })
    const map = wrapper.getComponent({ name: 'MapLibreMapView' })

    expect(map.props()).toMatchObject({ latitude: -6.3, longitude: 106.9, zoom: 16, interactive: true })
    await wrapper.get('[data-testid="map"]').trigger('click')
    expect(wrapper.emitted('picked')?.[0]).toEqual([{ lat: -6.2, lng: 106.8, formattedAddress: '' }])
  })
})
