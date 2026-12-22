<script setup lang="ts">
// The rider whose vehicle broke down (docs/RIDER_SWAP_DESIGN.md §4.1, §4.5,
// mockup 01): "车坏了 / 出事故" told to the store with what happened, how
// the orders are and where; then the store's plan on the phone: who comes,
// what to hand them (the bags by their ticket's last 3 digits, the change
// that goes with a bag); "修好了，我继续送" calls it off; once all is handed
// over, "车修好了" puts them back in the queue. The orders and their money
// do not change (JJ1).
import { computed, reactive, ref } from 'vue'
import { ApiError, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { stableKey } from '../../retry'
import { telHref } from '../../dial'
import { TROUBLE_FOODS, TROUBLE_KINDS, kindText, minsSince, troubleOpen, type RiderTrouble, type SwapLine } from '../../riderSwap'
import { lastFix } from './duty'

// card: the breakdown told, when there is one; button: "车坏了 / 出事故" while nothing is told (the list only)
const props = withDefaults(defineProps<{ trouble: RiderTrouble | null; onRoad: number; currency: string; timezone?: string; now: number; card?: boolean; button?: boolean }>(),
  { card: true, button: true })
const emit = defineEmits<{ changed: []; error: [msg: string] }>()

// ---- telling the store (§4.1) ----
const sheet = reactive({ open: false, kind: '' as string, food: 'ok', place: '', note: '', busy: false, error: '' })
function open() { Object.assign(sheet, { open: true, kind: '', food: 'ok', place: '', note: '', busy: false, error: '' }) }
defineExpose({ open })
// the phone's own last fix, at most 10 minutes old; the server falls back on the last one it had
const fix = computed(() => { void props.now; const p = lastFix(); return p && props.now - Date.parse(p.at) < 10 * 60000 ? p : null })
const ready = computed(() => !!sheet.kind && (sheet.kind !== 'other' || !!sheet.note.trim()) && (!!fix.value || !!sheet.place.trim()))
const reportKey = stableKey()
// no signal says so in the rider's language, not "network error" (review R11 F03-11)
const errWords = (e: unknown) => e instanceof ApiError && e.code === 'NETWORK' ? t('offline') : (e as Error).message
async function report() {
  if (!ready.value || sheet.busy) return
  const p = fix.value
  const body = { kind: sheet.kind, food: sheet.food, note: sheet.note.trim(), place_note: sheet.place.trim(),
    ...(p ? { lat: p.lat, lng: p.lng, accuracy: p.accuracy ?? null } : {}) }
  sheet.busy = true; sheet.error = ''
  try {
    await post('/rider/trouble', body, { 'Idempotency-Key': reportKey.for(body) })
    reportKey.done()
    sheet.open = false
    emit('changed')
  } catch (e) {
    const d = e instanceof ApiError ? e.details as { field?: string } | undefined : undefined
    sheet.error = e instanceof ApiError && e.code === 'NOT_ON_THE_ROAD' ? t('jj.s.err.NOT_ON_THE_ROAD')
      : d?.field === 'place_note' ? t('jj.r.no_pos') : errWords(e)
  }
  sheet.busy = false
}

// ---- the store's plan (§4.1, §4.3) ----
const tr = computed(() => props.trouble)
const swaps = computed(() => tr.value?.swaps ?? [])
const going = computed(() => swaps.value.filter(s => s.status === 'going' && s.mode === 'meet'))
// who comes, each with the bags to hand them
const coming = computed(() => {
  const m = new Map<number, { id: number; name: string; phone: string; eta: string | null; lines: SwapLine[] }>()
  for (const s of going.value) {
    const c = m.get(s.to_rider_id) ?? { id: s.to_rider_id, name: s.to_name, phone: s.to_phone ?? '', eta: s.eta_meet, lines: [] }
    c.lines.push(s); m.set(s.to_rider_id, c)
  }
  return [...m.values()]
})
const handed = computed(() => swaps.value.filter(s => s.status === 'done' && s.mode === 'meet'))
const back = computed(() => swaps.value.filter(s => s.mode === 'back'))
// made again at the store (§4.9): what to do with the portion they carry
const remade = computed(() => swaps.value.filter(s => s.mode === 'remake'))
const hm = (at: string | null | undefined) => at ? whenText(at, props.timezone).split(' ').pop() ?? '' : ''

const busy = ref(false)
const fixKey = stableKey()
// "修好了，我继续送" while bags are still theirs; "车修好了" once all is handed over: one call
async function fixed(ask: boolean) {
  if (busy.value || (ask && !confirm(t('jj.r.go_on_q')))) return
  busy.value = true
  try {
    await post('/rider/trouble/fixed', {}, { 'Idempotency-Key': fixKey.for({ id: tr.value?.id }) })
    fixKey.done()
    emit('changed')
  } catch (e) { emit('error', errWords(e)) }
  busy.value = false
}
</script>

<template>
  <!-- told and not cleared: what the store arranged -->
  <div v-if="tr && card" class="card stack jj-card" :class="{ done: !troubleOpen(tr) }" data-testid="rider-trouble" :data-status="tr.status">
    <div class="row between"><b>{{ kindText(tr.kind) }} · {{ hm(tr.reported_at) }}</b>
      <span class="tag" :class="troubleOpen(tr) ? 'bad' : 'ok'">{{ t('jj.r.off_queue') }}</span></div>
    <div v-if="tr.kind === 'accident' && troubleOpen(tr)" class="banner bad small" data-testid="rider-trouble-safe">{{ t('jj.r.safe') }}</div>
    <template v-if="troubleOpen(tr)">
      <div v-if="!coming.length" class="small" data-testid="rider-trouble-told">{{ t('jj.r.told', { time: hm(tr.reported_at) }) }}</div>
      <div v-for="c in coming" :key="c.id" class="stack jj-coming" data-testid="rider-trouble-coming" :data-rider="c.name">
        <b>{{ t('jj.r.coming', { name: c.name, time: hm(c.eta) }) }}</b>
        <a v-if="c.phone" class="btn small" :href="telHref(c.phone)">{{ t('jj.r.call', { name: c.name }) }}</a>
        <div class="small muted">{{ t('jj.r.give') }}</div>
        <div v-for="s in c.lines" :key="s.id" class="jj-bag" data-testid="rider-trouble-bag" :data-order="s.public_no">
          <b>{{ t('jj.r.bag', { no: s.public_no, b: s.bags, tail: s.tail ?? '' }) }}</b>
          <span v-if="s.float_with && s.float" class="small" data-testid="rider-trouble-float">{{ t('jj.r.float', { s: money(s.float, s.currency || currency) }) }}</span>
        </div>
      </div>
    </template>
    <div v-for="s in handed" :key="'h' + s.id" class="small jj-handed" data-testid="rider-trouble-handed">{{ s.public_no }} · {{ t('jj.r.handed', { name: s.to_name }) }}</div>
    <div v-for="s in back" :key="'b' + s.id" class="small" data-testid="rider-trouble-back">{{ s.public_no }} · {{ t('jj.r.back') }}</div>
    <div v-for="s in remade" :key="'m' + s.id" class="small" data-testid="rider-trouble-remake" :data-old="s.remake_old">{{ s.public_no }} · {{ t('jj.r.remake.' + (s.remake_old || 'bring')) }}</div>
    <div class="row">
      <a v-if="tr.store_phone" class="btn grow" :href="telHref(tr.store_phone)" data-testid="rider-trouble-call">{{ t('jj.r.call_store') }}</a>
      <button v-if="troubleOpen(tr) && onRoad" class="btn grow" :disabled="busy" data-testid="rider-trouble-go-on" @click="fixed(true)">{{ t('jj.r.go_on') }}</button>
    </div>
    <template v-if="!troubleOpen(tr)">
      <b>{{ t('jj.r.done') }}</b>
      <button class="btn primary block" :disabled="busy" data-testid="rider-trouble-fixed" @click="fixed(false)">{{ t('jj.r.fixed') }}</button>
      <div class="small muted">{{ t('jj.r.fixed_hint') }}</div>
    </template>
  </div>
  <!-- nothing told yet: the button stays on top while orders are on the road -->
  <button v-else-if="!tr && onRoad && button" class="btn block jj-btn" data-testid="rider-trouble-open" @click="open">{{ t('jj.r.btn') }}</button>

  <div v-if="sheet.open" class="sheet-mask" @click.self="sheet.open = false">
    <div class="sheet" data-testid="trouble-sheet">
      <div class="sheet-body stack">
        <h2>{{ t('jj.r.btn') }}</h2>
        <p class="muted small">{{ t('jj.r.hint') }}</p>
        <b class="small">{{ t('jj.r.what') }}</b>
        <div class="quick"><button v-for="k in TROUBLE_KINDS" :key="k" type="button" :class="{ on: sheet.kind === k }" :data-kind="k" @click="sheet.kind = k">{{ kindText(k) }}</button></div>
        <div v-if="sheet.kind === 'accident'" class="banner bad small">{{ t('jj.r.safe') }} · {{ t('jj.kind_hint.accident') }}</div>
        <b class="small">{{ t('jj.r.food') }}</b>
        <div class="quick"><button v-for="f in TROUBLE_FOODS" :key="f" type="button" :class="{ on: sheet.food === f }" :data-food="f" @click="sheet.food = f">{{ t('jj.food.' + f) }}</button></div>
        <b class="small">{{ t('jj.r.where') }}</b>
        <div class="small" :style="{ color: fix ? 'var(--ok)' : 'var(--bad)' }" data-testid="trouble-pos">{{ fix ? t('jj.r.located', { n: minsSince(fix.at, now), m: fix.accuracy ?? '?' }) : t('jj.r.no_pos') }}</div>
        <input v-model="sheet.place" class="input" maxlength="200" name="place_note" :placeholder="t('jj.r.place')" />
        <textarea v-if="sheet.kind === 'other' || sheet.note" v-model="sheet.note" rows="2" maxlength="200" name="trouble_note" :placeholder="t('jj.r.note')"></textarea>
        <div v-if="sheet.error" class="banner bad small" data-testid="trouble-error">{{ sheet.error }}</div>
        <button class="btn primary block big" :disabled="!ready || sheet.busy" data-testid="trouble-send" @click="report">{{ t('jj.r.send') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.jj-btn { color: var(--bad); border-color: #e5a29a; background: #fff6f4; font-weight: 700; }
.jj-card { border: 2px solid #e5a29a; background: #fff6f4; }
.jj-card.done { border-color: #b9dcc4; background: #f3fbf5; }
.jj-coming { padding: 8px 0 2px; border-top: 1px dashed #efc8c0; gap: 6px; }
.jj-bag { display: flex; flex-wrap: wrap; gap: 2px 10px; padding: 6px 8px; border-radius: 8px; background: #fff; border: 1px solid #f0d9d4; }
.jj-handed { color: var(--ok); }
</style>
