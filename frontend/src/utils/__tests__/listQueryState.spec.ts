import { beforeEach, describe, expect, it } from 'vitest'
import { buildListQuery, clearListScroll, listScrollKey, readListState, saveListScroll, takeListScroll } from '../listQueryState'

const defaults = { status: '', search: '', paid: '' }

beforeEach(() => sessionStorage.clear())

describe('list query state', () => {
  it('hydrates filters and page from the URL and keeps defaults for absent keys', () => {
    const { state, page } = readListState({ status: 'diproses', search: ['abc', 'x'], page: '3', junk: '1' }, defaults)
    expect(state).toEqual({ status: 'diproses', search: 'abc', paid: '' })
    expect(page).toBe(3)
  })

  it('falls back to page 1 for missing, zero, negative or garbage pages', () => {
    for (const bad of [undefined, '0', '-2', 'abc']) {
      expect(readListState(bad === undefined ? {} : { page: bad }, defaults).page).toBe(1)
    }
  })

  it('serialises only non-default values and omits page 1', () => {
    expect(buildListQuery({ status: '', search: '', paid: '' }, defaults, 1)).toEqual({})
    expect(buildListQuery({ status: 'terkirim', search: '', paid: 'paid' }, defaults, 4)).toEqual({ status: 'terkirim', paid: 'paid', page: '4' })
  })

  it('round-trips through the URL', () => {
    const state = { status: 'dikirim', search: 'Budi Santoso', paid: 'unpaid' }
    const query = buildListQuery(state, defaults, 2) as Record<string, string>
    expect(readListState(query, defaults)).toEqual({ state, page: 2 })
  })

  it('keeps scroll per user and route, consumes it once, and clears on logout', () => {
    const mine = listScrollKey(7, '/orders?page=2')
    saveListScroll(mine, 480.4)
    expect(takeListScroll(listScrollKey(8, '/orders?page=2'))).toBeNull()
    expect(takeListScroll(mine)).toBe(480)
    expect(takeListScroll(mine)).toBeNull()
    saveListScroll(mine, 10)
    clearListScroll()
    expect(takeListScroll(mine)).toBeNull()
  })
})
