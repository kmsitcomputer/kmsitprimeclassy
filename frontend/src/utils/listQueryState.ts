import type { LocationQuery, LocationQueryRaw } from 'vue-router'

/**
 * List state that must survive "open a detail, then go back" / refresh: the filters and page live in the URL
 * query (so Back, Forward, refresh and shared links restore them) and the scroll offset in sessionStorage keyed
 * by user + route (so another account on the same tab never reads it). Nothing here is persisted beyond the tab.
 */

const SCROLL_PREFIX = 'pc:list-scroll:'

function first(value: LocationQuery[string] | undefined): string | undefined {
  const v = Array.isArray(value) ? value[0] : value
  return typeof v === 'string' ? v : undefined
}

/** Hydrate filters + page from the URL. Unknown keys are ignored; absent keys keep their default. */
export function readListState<T extends Record<string, string>>(query: LocationQuery, defaults: T): { state: T; page: number } {
  const state: Record<string, string> = { ...defaults }
  for (const key of Object.keys(defaults)) {
    const value = first(query[key])
    if (value !== undefined) state[key] = value
  }
  const page = Math.max(1, Number.parseInt(first(query.page) ?? '1', 10) || 1)
  return { state: state as T, page }
}

/** Serialise only what differs from the defaults, so a pristine list keeps a clean URL. */
export function buildListQuery<T extends Record<string, string>>(state: T, defaults: T, page: number): LocationQueryRaw {
  const query: Record<string, string> = {}
  for (const key of Object.keys(defaults)) {
    const value = state[key] ?? ''
    if (value !== '' && value !== defaults[key]) query[key] = value
  }
  if (page > 1) query.page = String(page)
  return query
}

export function listScrollKey(userId: number | string | null | undefined, fullPath: string): string {
  return `${SCROLL_PREFIX}${userId ?? 'anon'}:${fullPath}`
}

export function saveListScroll(key: string, y: number): void {
  try { sessionStorage.setItem(key, String(Math.max(0, Math.round(y)))) } catch { /* optional convenience */ }
}

/** Read the saved offset once (it is consumed) so a later fresh visit starts at the top. */
export function takeListScroll(key: string): number | null {
  try {
    const raw = sessionStorage.getItem(key)
    if (raw === null) return null
    sessionStorage.removeItem(key)
    const y = Number.parseInt(raw, 10)
    return Number.isFinite(y) ? y : null
  } catch { return null }
}

/** Drop every saved list offset (called on logout). */
export function clearListScroll(): void {
  try {
    for (let i = sessionStorage.length - 1; i >= 0; i--) {
      const key = sessionStorage.key(i)
      if (key?.startsWith(SCROLL_PREFIX)) sessionStorage.removeItem(key)
    }
  } catch { /* optional convenience */ }
}
