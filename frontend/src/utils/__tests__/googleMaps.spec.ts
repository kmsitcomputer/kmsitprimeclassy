import { describe, expect, it } from 'vitest'
import { isGoogleMapsConfigReady, resolveGoogleMapsMapId } from '../googleMapsConfig'

describe('Google Maps build configuration', () => {
  it('allows the demo Map ID only for development builds', () => {
    expect(isGoogleMapsConfigReady('test-key', undefined, true)).toBe(true)
    expect(resolveGoogleMapsMapId(undefined, true)).toBe('DEMO_MAP_ID')
  })

  it('keeps production Maps disabled until a real Map ID is configured', () => {
    expect(isGoogleMapsConfigReady('test-key', undefined, false)).toBe(false)
    expect(resolveGoogleMapsMapId(undefined, false)).toBe('')
  })

  it('uses the configured Map ID in production', () => {
    expect(isGoogleMapsConfigReady('test-key', 'configured-map-id', false)).toBe(true)
    expect(resolveGoogleMapsMapId('configured-map-id', false)).toBe('configured-map-id')
  })
})
