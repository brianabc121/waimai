// The store's real page in a frame (the editor and a template's page in the
// market): the sizes it is shown at and where a preview link opens.
import type { Channel, ThemePreview } from '../../types'

export type Device = 'phone' | 'tablet' | 'desktop'
export const SIZES: Record<Device, [number, number]> = { phone: [390, 780], tablet: [1024, 720], desktop: [1280, 800] }
// the sizes a channel's page is seen at: the tablet's page on a tablet or a
// computer, the table's QR menu on a phone or a tablet
export const devicesFor = (channel: Channel): Device[] =>
  channel === 'ipad' ? ['tablet', 'desktop'] : channel === 'qr' ? ['phone', 'tablet'] : ['phone', 'tablet', 'desktop']
export const firstDevice = (channel: Channel): Device => channel === 'ipad' ? 'tablet' : 'phone'
// previewPath is the page a preview link opens: the store's page, or the
// table's (a pretend table: nothing is ordered)
export function previewPath(p: ThemePreview): string {
  const q = `preview=${encodeURIComponent(p.token)}`
  return p.channel === 'delivery' ? `/mall/s/${p.slug}?${q}` : `/t/preview/${p.slug}?${q}&channel=${p.channel}`
}
