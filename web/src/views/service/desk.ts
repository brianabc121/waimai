// What the back office's service pages read once: the people who serve,
// their levels, the rooms, the rules, and the store's services and goods.
import { computed, ref } from 'vue'
import { get } from '../../api'
import { locale } from '../../i18n'
import { currentRole, session } from '../../session'
import type { Item, Storefront } from '../../types'
import type { BookingSetup, ResourceKind, ServiceStaff, StaffLevel } from '../../service'

export function useDesk() {
  const staff = ref<ServiceStaff[]>([]), levels = ref<StaffLevel[]>([]), rooms = ref<ResourceKind[]>([])
  const setup = ref<BookingSetup | null>(null), store = ref<Storefront | null>(null)
  const base = computed(() => `/merchant/branches/${session.branchId}`)
  async function load() {
    const slug = currentRole()?.slug
    const [s, l, r, st, sf] = await Promise.all([
      get<{ staff: ServiceStaff[] }>(`${base.value}/service-staff`).then(r => r.staff).catch(() => []),
      get<{ levels: StaffLevel[] }>(`${base.value}/staff-levels`).then(r => r.levels).catch(() => []),
      get<{ kinds: ResourceKind[] }>(`${base.value}/rooms`).then(r => r.kinds).catch(() => []),
      get<BookingSetup>(`${base.value}/booking-setup`).catch(() => null),
      slug ? get<Storefront>(`/stores/${slug}?lang=${locale.value}`).catch(() => null) : Promise.resolve(null),
    ])
    staff.value = s; levels.value = l; rooms.value = r; setup.value = st; store.value = sf
  }
  const items = computed(() => (store.value?.categories ?? []).flatMap(c => c.items))
  // classes are booked by session on the timetable, not on a time of their own (§5.11)
  const services = computed(() => items.value.filter(i => i.kind === 'service' && i.service?.book_shape !== 'class'))
  const goods = computed(() => items.value.filter(i => (i.kind ?? 'goods') === 'goods'))
  const itemById = computed(() => new Map<number, Item>(items.value.map(i => [i.id, i])))
  const staffWord = computed(() => setup.value?.settings.staff_word || setup.value?.industry?.staff_word || '')
  return { staff, levels, rooms, setup, store, items, services, goods, itemById, staffWord, base, load }
}
export type Desk = ReturnType<typeof useDesk>
