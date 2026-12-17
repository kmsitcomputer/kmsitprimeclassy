import { afterEach, describe, expect, it, vi } from 'vitest'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../client', () => ({ http: { get } }))

import { searchCheckoutAddress } from '../checkout.ts'

describe('checkout address autocomplete API', () => {
  afterEach(() => get.mockReset())

  it('requests suggestions from the server-side geocoder and returns its choices', async () => {
    const choices = [{ display_name: 'Jalan Melati 12, Jakarta', lat: '-6.2', lon: '106.8', type: 'house' }]
    get.mockResolvedValue({ data: { data: choices } })
    await expect(searchCheckoutAddress('Jalan Melati')).resolves.toEqual(choices)
    expect(get).toHaveBeenCalledWith('/checkout/address-search', { params: { q: 'Jalan Melati' } })
  })
})
