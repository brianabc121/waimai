<script setup lang="ts">
// "预约服务" on a store page (docs/ORDER_KIND_DESIGN.md §7.1, docs/BOOKING_DESIGN.md
// §7.1): the store's people, its services by category with their length and
// price, and a bar "已选 2 项 · 约 2 小时 · 预计 ₱1,480 → 选时间" that leads
// to the booking page. Services never go into the goods cart. Classes are
// booked as a seat of a session (§5.11): their timetable comes first.
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../../api'
import { money, t } from '../../i18n'
import { bookPath } from '../../site'
import type { Item, Storefront } from '../../types'
import { lineName, presetOptions, serviceMinutes, type StoreBooking } from '../../service'
import StoreClasses from './StoreClasses.vue'
import './svcStrings'
import './svcStrings2'

const props = defineProps<{ store: Storefront; slug: string; canBook: boolean }>()
const router = useRouter()
const cur = computed(() => props.store.branch.currency)
const book = ref<StoreBooking | null>(null)
onMounted(async () => { book.value = await get<StoreBooking>(`/stores/${props.slug}/booking`).catch(() => null) })

const cats = computed(() => props.store.categories.map(c => ({ ...c, items: c.items.filter(i => i.kind === 'service' && i.service?.online_bookable && !i.sold_out
  && i.service.book_shape !== 'class') })).filter(c => c.items.length))
const classes = computed(() => props.store.categories.some(c => c.items.some(i => i.kind === 'service' && i.service?.book_shape === 'class')))
const picked = ref<number[]>([])
const byId = computed(() => new Map(cats.value.flatMap(c => c.items).map(i => [i.id, i])))
function toggle(it: Item) { picked.value = picked.value.includes(it.id) ? picked.value.filter(x => x !== it.id) : [...picked.value, it.id] }
const mins = (it: Item) => serviceMinutes(it, presetOptions(it))
// a price that may grow: set at the store, or higher for a senior person
const from = (it: Item) => !!it.service?.price_from || !!it.service?.level_prices.some(l => l.price > it.price)
const priceText = (it: Item) => money(it.price, cur.value) + (from(it) ? ' ' + t('bk.c.from') : '')
const chosen = computed(() => picked.value.map(id => byId.value.get(id)).filter((x): x is Item => !!x))
const totalMin = computed(() => chosen.value.reduce((n, it) => n + mins(it), 0))
const totalPrice = computed(() => chosen.value.reduce((n, it) => n + it.price, 0))
const lengthText = (m: number) => m >= 60 ? t('bk.c.hours', { h: Math.floor(m / 60), m: m % 60 }) : t('bk.minutes', { n: m })
function go(staff = 0) {
  if (!picked.value.length && !staff) return
  void router.push({ path: bookPath(props.slug), query: { s: picked.value.join(',') || undefined, staff: staff || undefined } })
}
</script>

<template>
  <div class="ss" data-testid="store-services">
    <div v-if="book?.licensed.length" class="lic" data-testid="store-licensed">✓ {{ t('bk.lc.registered') }} · {{ book.licensed.join('、') }}</div>
    <section v-if="book?.staff.length" class="people">
      <h3>{{ book.staff_word || t('bk.staff_word') }}</h3>
      <div class="strip">
        <button v-for="p in book.staff" :key="p.id" class="person" :data-testid="'svc-person-' + p.name" @click="go(p.id)">
          <img v-if="p.photo" v-small="56" :src="p.photo" alt="" /><span v-else class="ph">{{ p.name.slice(0, 1) }}</span>
          <b>{{ p.name }}</b><small v-if="p.level_name">{{ p.level_name }}</small>
          <small v-if="p.stars" class="stars" data-testid="svc-person-stars">★ {{ p.stars.toFixed(1) }}</small><small v-if="p.certified" class="cert">{{ t('bk.lc.certified') }}</small></button>
      </div>
    </section>
    <StoreClasses v-if="classes" :slug="slug" :currency="cur" :can-book="canBook" />
    <section v-for="c in cats" :key="c.id" class="cat">
      <h3>{{ c.name_tr || c.name }}</h3>
      <button v-for="it in c.items" :key="it.id" class="svc" :class="{ on: picked.includes(it.id) }" :data-testid="'svc-item-' + it.name" @click="toggle(it)">
        <img v-if="it.image_url" v-small="52" :src="it.image_url" alt="" loading="lazy" />
        <span class="grow"><b>{{ lineName(it) }}</b>
          <small>{{ lengthText(mins(it)) }}<template v-if="it.description"> · {{ it.description_tr || it.description }}</template></small></span>
        <span class="pr">{{ priceText(it) }}</span>
        <i class="tick" aria-hidden="true">{{ picked.includes(it.id) ? '✓' : '+' }}</i>
      </button>
    </section>
    <p v-if="!cats.length && !classes" class="muted empty">{{ t('bk.c.no_services') }}</p>
    <div v-if="cats.length" class="bookbar" data-testid="book-bar">
      <div class="grow"><b>{{ picked.length ? t('bk.c.picked', { n: picked.length }) : t('bk.c.pick') }}</b>
        <small v-if="picked.length">{{ t('bk.c.about', { len: lengthText(totalMin) }) }} · {{ t('bk.estimate') }} {{ money(totalPrice, cur) }}</small></div>
      <button class="btn primary" :disabled="!picked.length || !canBook" data-testid="book-go" @click="go()">{{ t('bk.c.pick_time') }}</button>
    </div>
  </div>
</template>

<style scoped>
.lic { font-size: 12.5px; color: #1f7a3f; background: #eef8f1; border-radius: 10px; padding: 6px 10px; margin-bottom: 8px; }
.stars { color: #b8862b !important; font-weight: 600; }
.cert { color: #1f7a3f !important; }
.ss { padding: 4px 14px calc(90px + var(--tabs, 0px)); }
.ss h3 { font-size: 15px; margin: 16px 0 8px; }
.strip { display: flex; gap: 10px; overflow-x: auto; padding-bottom: 4px; }
.person { flex: none; width: 78px; display: grid; justify-items: center; gap: 2px; border: 0; background: none; cursor: pointer; font: inherit; color: var(--ink); }
.person img, .person .ph { width: 56px; height: 56px; border-radius: 50%; object-fit: cover; background: #f4e7d3; display: grid; place-items: center; font-weight: 700; color: var(--brand); }
.person b { font-size: 13px; }
.person small { font-size: 11px; color: var(--gold, #b8862b); }
.svc { width: 100%; display: flex; align-items: center; gap: 10px; text-align: start; border: 1px solid var(--line); background: var(--paper, #fff); border-radius: 12px; padding: 10px 12px; margin-bottom: 8px; font: inherit; color: var(--ink); cursor: pointer; }
.svc.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); }
.svc img { width: 52px; height: 52px; border-radius: 10px; object-fit: cover; flex: none; }
.svc .grow { display: grid; gap: 2px; min-width: 0; }
.svc small { font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.svc .pr { font-weight: 700; color: var(--brand); white-space: nowrap; }
.svc .tick { width: 26px; height: 26px; border-radius: 50%; border: 1.5px solid var(--brand); color: var(--brand); display: grid; place-items: center; font-style: normal; flex: none; }
.svc.on .tick { background: var(--brand); color: #fff; }
.empty { text-align: center; padding: 36px 0; }
.bookbar { position: fixed; inset-inline: 0; bottom: var(--tabs, 0px); z-index: 20; display: flex; align-items: center; gap: 12px; padding: 10px 16px; background: var(--paper, #fff); border-top: 1px solid var(--line); }
.bookbar .grow { display: grid; min-width: 0; }
.bookbar small { color: var(--muted); font-size: 12px; }
@media (min-width: 1024px) { .bookbar { position: sticky; bottom: 0; border: 1px solid var(--line); border-radius: 12px; margin-top: 12px; } .ss { padding-bottom: 16px; } }
</style>
