// Delivery area colours (docs/MAP_ZONES_DESIGN.md §11). Each area has one,
// set on the delivery map page; the map, the order list, dispatch, the rider's
// screen and the order desk all show the area in it (ZoneTag.vue).

// The colours the map page offers, in the order a new area is given them.
// Keep in step with app.ZonePalette (internal/app/menu.go).
export const ZONE_COLORS = ['#2a78d6', '#18794e', '#7c3aed', '#c2255c', '#e0a100', '#0b7285',
  '#e8590c', '#e03131', '#66a80f', '#364fc7', '#8d5a3b', '#495057']

// An area deleted since the order was placed keeps its name but no colour.
export const NO_ZONE_COLOR = '#8a7f76'

const HEX = /^#[0-9a-f]{6}$/i

/** the area's colour, grey when it has none */
export function zoneColor(c?: string | null): string {
  return c && HEX.test(c) ? c.toLowerCase() : NO_ZONE_COLOR
}

/** the first palette colour none of `used` has; round again when all are taken */
export function freeZoneColor(used: (string | null | undefined)[]): string {
  const taken = new Set(used.filter(Boolean).map(c => c!.toLowerCase()))
  return ZONE_COLORS.find(c => !taken.has(c)) ?? ZONE_COLORS[used.length % ZONE_COLORS.length]
}
