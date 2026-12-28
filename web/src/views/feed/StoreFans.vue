<script setup lang="ts">
// "粉丝" on the page of the store's posts (docs/FOLLOW_DESIGN.md §14, mockup
// 08): four numbers, the last 30 days by day and by where the button was,
// and the list of who follows, newest first. A line opens the customer's
// card as the store sees it; there is no phone number and nothing to
// download. Read, the dot on the tab goes.
import { computed, onMounted, ref, watch } from 'vue'
import { intlTag, t } from '../../i18n'
import { addPage } from '../../im/pageMerge'
import { appealStore, avatarOf, communityError } from '../../posts'
import { latest } from '../../retry'
import { storeFans, storeFansSeen, type StoreFan, type StoreFans } from '../../storeFans'
import type { CustomerCardData } from '../../customerCard'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import CustomerCard from '../chat/CustomerCard.vue'
import CustomerMoments from '../chat/CustomerMoments.vue'
import { avaColour } from '../chat/deskAva'
import FollowGiftCard from './FollowGiftCard.vue'
import TrendLines from './TrendLines.vue'

const props = defineProps<{ bid: number; brand: number }>()
const emit = defineEmits<{ seen: [] }>()

const data = ref<StoreFans | null>(null), rows = ref<StoreFan[]>([]), more = ref(false)
const q = ref(''), error = ref(''), busy = ref(false)
const reads = latest()
// a page goes on from how many the server gave, not from how many are shown:
// one who followed meanwhile moves the rest down, and a line come twice is
// shown once (review bea0966 F30a-13)
let given = 0
const keyOf = (r: StoreFan) => r.customer_id + '|' + r.at
async function load(add = false) {
  const mine = reads.next()
  busy.value = true; error.value = ''
  try {
    const r = await storeFans(props.bid, props.brand, q.value.trim(), add ? given : 0)
    if (!mine()) return
    given = (add ? given : 0) + r.rows.length
    rows.value = add ? addPage(rows.value, r.rows, keyOf) : r.rows
    more.value = r.more
    // the numbers of the days come with the first page only, whatever name is looked for
    if (!add) data.value = r
  } catch (e) { if (mine()) error.value = communityError(e) } finally { if (mine()) busy.value = false }
}
async function open() {
  const brand = props.brand
  await load()
  // what was new stays marked on this reading; the dot goes: of the brand read
  if (brand === props.brand && data.value?.new_fans) { void storeFansSeen(props.bid, brand).catch(() => null); emit('seen') }
}
onMounted(open)
watch(() => props.brand, () => { q.value = ''; data.value = null; rows.value = []; void open() })
let wait = 0
watch(q, () => { window.clearTimeout(wait); wait = window.setTimeout(() => void load(), 300) })

const n = (v: number) => v.toLocaleString(intlTag())
const trend = computed(() => (data.value?.days ?? []).map(d => ({ day: d.day, a: d.new, b: d.gone })))
const quiet = computed(() => !!data.value && data.value.new === 0 && data.value.gone === 0)
const srcAll = computed(() => (data.value?.sources ?? []).reduce((s, x) => s + x.n, 0))
const share = (v: number) => srcAll.value ? Math.round(v * 100 / srcAll.value) : 0
function when(at: string) {
  const d = new Date(at), now = new Date()
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const hm = d.toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
  const back = Math.round((day(now) - day(d)) / 86400000)
  if (back === 0) return t('fo.sm.today', { t: hm })
  if (back === 1) return t('fo.sm.yesterday', { t: hm })
  return d.toLocaleDateString(intlTag(), d.getFullYear() === now.getFullYear() ? { month: 'long', day: 'numeric' } : { year: 'numeric', month: 'long', day: 'numeric' })
}

// followers the platform found made up (GS82): the store reads why and may appeal
const day = (iso?: string) => iso ? new Date(iso).toLocaleDateString(intlTag(), { year: 'numeric', month: 'long', day: 'numeric' }) : ''
const appealing = ref(false), appealText = ref('')
async function appeal() {
  const f = data.value?.fake
  if (!f || !appealText.value.trim() || busy.value) return
  busy.value = true; error.value = ''
  try {
    await appealStore(props.bid, f.action_id, appealText.value.trim())
    appealing.value = false; appealText.value = ''
    await load()
  } catch (e) { error.value = communityError(e) } finally { busy.value = false }
}

// a follower's card by the line, as from a chat or an order
const cc = ref<{ cid: number; name: string; x: number; y: number } | null>(null), cm = ref<{ cid: number; ours: boolean; card: CustomerCardData } | null>(null)
function cardOf(r: StoreFan, e: Event) {
  const box = (e.currentTarget as HTMLElement).getBoundingClientRect()
  cc.value = { cid: r.customer_id, name: r.face.name, x: box.left, y: box.top }
}
</script>

<template>
  <div class="sf" data-testid="store-fans">
    <div v-if="error" class="banner bad" data-testid="sf-error">{{ error }}</div>
    <template v-if="data">
      <div v-if="data.fake" class="sf-fake" data-testid="sf-fake" :data-action="data.fake.action_id" :data-appeal="data.fake.appeal || undefined">
        <b>{{ t('fo.sm.fake', { n: n(data.fake.n) }) }}</b>
        <p>{{ t('fo.sm.fake_' + data.fake.why, { fresh: n(data.fake.fresh), hollow: n(data.fake.hollow) }) }} {{ t('fo.sm.fake_days', { day: day(data.fake.at), days: data.fake.days }) }}</p>
        <p v-if="data.fake.appeal === 'open'" data-testid="sf-fake-open">{{ t('fo.sm.fake_appeal_open') }}</p>
        <p v-else-if="data.fake.appeal === 'upheld'" data-testid="sf-fake-upheld">{{ t('fo.sm.fake_appeal_upheld') }}</p>
        <template v-else-if="data.fake.appeal_until">
          <form v-if="appealing" class="sf-fake-form" @submit.prevent="appeal">
            <textarea v-model="appealText" rows="3" maxlength="500" :placeholder="t('fo.sm.fake_appeal_ph')" :aria-label="t('fo.sm.fake_appeal_ph')" data-testid="sf-fake-text"></textarea>
            <button class="btn primary small" :disabled="busy || !appealText.trim()" data-testid="sf-fake-send">{{ t('fo.sm.fake_appeal_send') }}</button>
          </form>
          <p v-else class="sf-fake-row"><span>{{ t('fo.sm.fake_appeal_by', { day: day(data.fake.appeal_until) }) }}</span>
            <button type="button" class="btn small" data-testid="sf-fake-appeal" @click="appealing = true">{{ t('fo.sm.fake_appeal') }}</button></p>
        </template>
      </div>
      <p class="sf-head" data-testid="sf-head">{{ data.chain ? t('fo.sm.head_chain', { n: n(data.followers), m: n(data.here) }) : t('fo.sm.head') }}</p>
      <div class="ox-stats" data-testid="sf-stats">
        <div class="ox-stat"><span class="l">{{ data.chain ? t('fo.sm.n_all_chain') : t('fo.sm.n_all') }}</span><span class="v" data-testid="sf-followers">{{ n(data.followers) }}</span>
          <small v-if="data.chain" class="s" data-testid="sf-here">{{ t('fo.sm.n_here', { n: n(data.here) }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('fo.sm.n_new') }}</span><span class="v" data-testid="sf-new">{{ n(data.new) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('fo.sm.n_gone') }}</span><span class="v" data-testid="sf-gone">{{ n(data.gone) }}</span></div>
        <div class="ox-stat"><span class="l">{{ t('fo.sm.n_views') }}</span><span class="v" data-testid="sf-views">{{ n(data.follow_views) }}</span>
          <small class="s">{{ t('fo.sm.n_views_unit') }}</small></div>
      </div>

      <FollowGiftCard :bid="bid" :brand="brand" />

      <div class="sf-two">
        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('fo.sm.trend') }} <span class="n">{{ t('fo.sm.trend_sub') }}</span></h2></div>
          <p v-if="quiet" class="ox-empty" data-testid="sf-trend-none">{{ t('fo.sm.trend_none') }}</p>
          <TrendLines v-else :days="trend" :a-label="t('fo.sm.s_new')" :b-label="t('fo.sm.s_gone')" :day-label="t('fo.sm.day')"
            :table-label="t('fo.sm.trend_table')" :chart-label="t('fo.sm.trend_chart')" :title="t('fo.sm.trend')" />
        </section>
        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('fo.sm.src') }} <span class="n">{{ t('fo.sm.src_sub', { n: n(srcAll) }) }}</span></h2></div>
          <p v-if="!data.sources.length" class="ox-empty" data-testid="sf-src-none">{{ t('fo.sm.src_none') }}</p>
          <template v-else>
            <div v-for="s in data.sources" :key="s.k" class="sf-src" :title="`${t('fo.sm.src.' + s.k)} · ${n(s.n)}`" tabindex="0" data-testid="sf-src" :data-k="s.k" :data-n="s.n">
              <span class="k">{{ t('fo.sm.src.' + s.k) }}</span>
              <span class="bar"><i :style="{ width: Math.max(2, share(s.n)) + '%' }"></i></span>
              <span class="v">{{ share(s.n) }}%</span>
            </div>
            <p class="sf-hint">{{ t('fo.sm.src_hint') }}</p>
          </template>
        </section>
      </div>

      <section class="ox-panel">
        <div class="ox-panel-h">
          <h2>{{ t('fo.sm.list') }} <span class="n">{{ t('fo.sm.list_sub', { n: n(data.here) }) }}</span></h2>
          <span class="grow"></span>
          <label class="ox-search"><input v-model="q" type="search" maxlength="40" :placeholder="t('fo.sm.search')" :aria-label="t('fo.sm.search')" data-testid="sf-q" /></label>
        </div>
        <p v-if="!rows.length && !busy" class="ox-empty" data-testid="sf-empty">{{ q.trim() ? t('fo.sm.none_found') : t('fo.sm.empty') }}</p>
        <div v-else class="sf-list" role="table">
          <div class="sf-row hd" role="row"><span role="columnheader">{{ t('fo.sm.c_fan') }}</span><span role="columnheader">{{ t('fo.sm.c_at') }}</span><span role="columnheader">{{ t('fo.sm.c_src') }}</span><span></span></div>
          <div v-for="r in rows" :key="keyOf(r)" class="sf-row" role="row" data-testid="sf-row" :data-cid="r.customer_id" :data-source="r.source">
            <span class="who" role="cell">
              <span class="av" :style="avatarOf(r.face) ? {} : { background: avaColour(r.customer_id) }"><img v-if="avatarOf(r.face)" :src="avatarOf(r.face)" alt="" loading="lazy" /><template v-else>{{ [...r.face.name][0] ?? '' }}</template></span>
              <b class="nm">{{ r.face.name }}</b><LevelBadge :lv="r.face.lv" /><OpsBadge :tag="r.face.ops" page /><i v-if="r.new" class="new" data-testid="sf-row-new">{{ t('fo.sm.new') }}</i>
            </span>
            <span class="at" role="cell">{{ when(r.at) }}<small class="src-in"> · {{ t('fo.sm.src.' + r.source) }}</small></span>
            <span class="src" role="cell">{{ t('fo.sm.src.' + r.source) }}</span>
            <span class="op" role="cell"><button type="button" class="link" data-testid="sf-card" @click="cardOf(r, $event)">{{ t('fo.sm.card') }}</button></span>
          </div>
        </div>
        <div v-if="more" class="sf-more"><button type="button" class="btn block" :disabled="busy" data-testid="sf-more" @click="load(true)">{{ t('fo.sm.more') }}</button></div>
        <p class="sf-priv" data-testid="sf-privacy">🔒 {{ t('fo.sm.privacy') }}</p>
      </section>
    </template>
    <CustomerCard v-if="cc" :bid="bid" :cid="cc.cid" from="fan" :name="cc.name" :at="cc" @close="cc = null"
      @moments="(o, c) => { cm = { cid: cc!.cid, ours: o, card: c }; cc = null }" />
    <CustomerMoments v-if="cm" :bid="bid" :cid="cm.cid" from="fan" :ref-id="0" :card="cm.card" :ours="cm.ours" @close="cm = null" />
  </div>
</template>

<style scoped>
.sf { display: grid; gap: 12px; min-width: 0; }
.sf-head { margin: 0; color: #6f5a4b; font-size: 14px; }
.sf-fake { display: grid; gap: 6px; border: 1px solid #f0c4be; background: #fff5f3; border-radius: 12px; padding: 12px 14px; font-size: 14px; color: #3b1f14; }
.sf-fake p { margin: 0; color: #6f5a4b; }
.sf-fake-row { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; justify-content: space-between; }
.sf-fake-form { display: grid; gap: 8px; justify-items: start; }
.sf-fake-form textarea { font: inherit; width: 100%; box-sizing: border-box; padding: 8px 10px; border: 1px solid var(--line); border-radius: 8px; background: #fff; }
.sf-two { display: grid; grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); gap: 12px; }
.sf-src { display: grid; grid-template-columns: minmax(64px, 96px) minmax(0, 1fr) 44px; align-items: center; gap: 10px; padding: 6px 0; font-size: 14px; color: #3b1f14; border-radius: 6px; }
.sf-src:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px; }
.sf-src .bar { height: 10px; display: block; }
.sf-src .bar i { display: block; height: 100%; background: var(--brand); border-radius: 0 4px 4px 0; }
[dir=rtl] .sf-src .bar i { border-radius: 4px 0 0 4px; }
.sf-src:hover .bar i { filter: brightness(1.15); }
.sf-src .v { text-align: end; color: #5b4636; font-variant-numeric: tabular-nums; }
.sf-hint { margin: 10px 0 0; color: var(--muted); font-size: 12.5px; }
.sf-list { display: grid; min-width: 0; }
.sf-row { display: grid; grid-template-columns: minmax(0, 2.2fr) minmax(0, 1.2fr) minmax(0, 1.2fr) 96px; align-items: center; gap: 12px; padding: 10px 6px; border-bottom: 1px solid var(--line); font-size: 14px; }
.sf-row.hd { color: #7b6657; font-size: 13px; background: #f7eede; border-radius: 8px; border-bottom: 0; padding: 8px 6px; }
.sf-row .who { display: flex; align-items: center; gap: 8px; min-width: 0; }
.sf-row .av { flex: none; width: 34px; height: 34px; border-radius: 50%; display: grid; place-items: center; color: #fff; font-weight: 700; overflow: hidden; }
.sf-row .av img { width: 100%; height: 100%; object-fit: cover; }
.sf-row .nm { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #2f1810; }
.sf-row .new { flex: none; font-style: normal; font-size: 11.5px; font-weight: 700; color: var(--brand); background: var(--pink, #fbe9e5); border-radius: 5px; padding: 0 6px; }
.sf-row .at, .sf-row .src { color: #5b4636; min-width: 0; overflow-wrap: anywhere; }
.sf-row .op { text-align: end; }
.sf-row .link { border: 0; background: none; font: inherit; color: var(--brand); font-weight: 600; cursor: pointer; padding: 4px 0; white-space: nowrap; }
.sf-row .src-in { display: none; }
.sf-more { padding: 12px 0 0; }
.sf-priv { margin: 12px 0 0; color: var(--muted); font-size: 12.5px; }
@media (max-width: 900px) {
  .sf-two { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 575px) {
  .sf-row { grid-template-columns: minmax(0, 1fr) auto; row-gap: 2px; }
  .sf-row.hd { display: none; }
  .sf-row .who { grid-column: 1; }
  .sf-row .op { grid-column: 2; grid-row: 1 / span 2; }
  .sf-row .at { grid-column: 1; font-size: 12.5px; color: var(--muted); padding-inline-start: 42px; }
  .sf-row .src { display: none; }
  .sf-row .src-in { display: inline; font-size: inherit; }
}
</style>
