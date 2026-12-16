// Location cards (docs/CARD_MESSAGE_DESIGN.md §9): where someone was when they
// sent it. The rider and the customer send it in the conversation of an
// order; a customer sends "my location" to a store as a card.
import { ApiError } from './api'
import { extend, t } from './i18n'
import type { LatLng } from './geo'

export interface ChatLoc { lat: number; lng: number; acc?: number; name?: string; addr?: string; note?: string }
// a place to show beside it: the order's address, the rider now
export interface Mark { at: LatLng; label: string }

// beyond this a phone's own guess is too rough to trust (§9.6)
export const inexactM = 200

// myPosition asks the phone where it is, once.
export function myPosition(): Promise<{ at: LatLng; acc: number }> {
  return new Promise((done, fail) => {
    if (!navigator.geolocation) { fail(new ApiError(0, 'LOC_DENIED', t('lc.denied'))); return }
    navigator.geolocation.getCurrentPosition(
      p => done({ at: [p.coords.latitude, p.coords.longitude], acc: Math.round(p.coords.accuracy || 0) }),
      () => fail(new ApiError(0, 'LOC_DENIED', t('lc.denied'))),
      { enableHighAccuracy: true, timeout: 12000, maximumAge: 15000 })
  })
}
// watchMe follows the phone while a map is open; the answer stops it.
export function watchMe(seen: (at: LatLng, acc: number) => void, lost: () => void): () => void {
  if (!navigator.geolocation) { lost(); return () => undefined }
  const id = navigator.geolocation.watchPosition(
    p => seen([p.coords.latitude, p.coords.longitude], Math.round(p.coords.accuracy || 0)), lost,
    { enableHighAccuracy: true, timeout: 20000, maximumAge: 10000 })
  return () => navigator.geolocation.clearWatch(id)
}

// distance as people say it, rounded: "350 米", "1.2 公里"
// rounded first, then the unit: 996 m is "1.0 公里", not "1000 米" (review 5b80f72 F12-18)
export const distanceWords = (m: number) => {
  const r = Math.max(10, Math.round(m / 10) * 10)
  return r < 1000 ? t('lc.m', { n: r }) : t('lc.km', { n: (m / 1000).toFixed(1) })
}
// minutes on foot at an easy 4.5 km/h: a guess in a straight line, never a route (§9.4)
export const walkMinutes = (m: number) => Math.max(1, Math.round(m / 75))

// Directions are plain links: no key, nothing to pay (§9.5).
export const navLink = (l: ChatLoc, mode: 'walking' | 'driving') =>
  `https://www.google.com/maps/dir/?api=1&destination=${l.lat},${l.lng}&travelmode=${mode}`
export const appleLink = (l: ChatLoc, mode: 'walking' | 'driving') =>
  `https://maps.apple.com/?daddr=${l.lat},${l.lng}&dirflg=${mode === 'walking' ? 'w' : 'd'}`
export const onApple = () => /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1)

// staticMap is the picture on a card: Google's Static Maps when the platform
// has a real key, '' otherwise (the card then draws its own).
export function staticMap(key: string, l: ChatLoc, w = 240, h = 120): string {
  if (!key || key === 'stub') return ''
  return `https://maps.googleapis.com/maps/api/staticmap?center=${l.lat},${l.lng}&zoom=16&size=${w}x${h}&scale=2` +
    `&markers=color:0xd9480f%7C${l.lat},${l.lng}&key=${encodeURIComponent(key)}`
}

// the words on a card: the place's name, else whose position it is
export const locTitle = (l: ChatLoc, who: string) => l.name || who
export const locWords = (l: ChatLoc) => [l.name, l.addr].filter(Boolean).join(' ')
export const locError = (e: unknown) => e instanceof ApiError && e.code === 'LOCATION_FAR' ? t('lc.far') : ''

// told: the customer has read once where their location goes (§9.2)
export function told(): boolean { try { return localStorage.getItem('lc.told') === '1' } catch { return false } }
export function tell() { try { localStorage.setItem('lc.told', '1') } catch { /* private mode */ } }

extend({
  'lc.tool': ['位置', 'Location'], 'lc.title': ['发送位置', 'Send a location'],
  'lc.me': ['我的位置', 'My location'], 'lc.acc': ['精度 ±{n} 米', 'within {n} m'],
  'lc.pin': ['图钉的位置', 'Where the pin is'], 'lc.search': ['搜索地点', 'Search a place'],
  'lc.drag': ['拖动地图，把图钉对准要发的位置', 'Move the map to put the pin on the place'],
  'lc.note_ph': ['加一句说明（选填），例如“我在东门保安亭”', 'Add a note (optional), like "at the east gate"'],
  'lc.locating': ['正在定位…', 'Finding you…'], 'lc.looking': ['正在查找…', 'Looking…'],
  'lc.none': ['没有找到，换个写法试试，或者直接拖动地图', 'Nothing found. Try other words, or just move the map.'],
  'lc.denied': ['没有拿到定位，可以拖动地图或搜索地点', 'Your location is unavailable. Move the map or search a place.'],
  'lc.privacy': ['位置只发给这单的骑手，会话关闭 30 天后删除。', 'Your location goes only to the rider of this order, and is deleted 30 days after the conversation closes.'],
  'lc.privacy_store': ['位置只发给这家店，30 天后删除。', 'Your location goes only to this store, and is deleted after 30 days.'],
  'lc.ok': ['知道了', 'OK'],
  'lc.rider_at': ['骑手的位置', 'The rider\'s location'], 'lc.customer_at': ['顾客的位置', 'The customer\'s location'],
  'lc.at': ['{t} 的位置', 'Location at {t}'], 'lc.inexact': ['位置不太准（±{n} 米）', 'Not exact (within {n} m)'],
  'lc.gone': ['发过一个位置', 'A location was sent'],
  'lc.away': ['距你 {d} · 步行约 {n} 分钟', '{d} from you · about {n} min on foot'],
  'lc.m': ['{n} 米', '{n} m'], 'lc.km': ['{n} 公里', '{n} km'],
  'lc.turn_on': ['打开定位可以看到你离这里多远', 'Turn on location to see how far you are'],
  'lc.nav': ['导航过去', 'Directions'], 'lc.apple': ['苹果地图', 'Apple Maps'],
  'lc.back_me': ['回到我的位置', 'Back to me'], 'lc.copy': ['复制地址', 'Copy address'], 'lc.copied': ['已复制', 'Copied'],
  'lc.rider_now': ['骑手现在在这里', 'The rider is here now'],
  'lc.quick': ['发我的位置', 'Send my location'],
  'lc.far': ['这个位置离得太远，发不了', 'This place is too far away to send'],
  'rc.kind_location': ['[位置]', '[Location]'], 'cm.kind_loc': ['[位置]', '[Location]'],
})
