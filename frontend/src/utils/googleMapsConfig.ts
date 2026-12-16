export function isGoogleMapsConfigReady(
  apiKey: string | undefined,
  mapId: string | undefined,
  isDevelopment: boolean,
): boolean {
  return Boolean(apiKey) && (isDevelopment || Boolean(mapId))
}

export function resolveGoogleMapsMapId(mapId: string | undefined, isDevelopment: boolean): string {
  if (mapId) return mapId
  return isDevelopment ? 'DEMO_MAP_ID' : ''
}
