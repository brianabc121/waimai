<script setup lang="ts">
// "Send to…" (docs/CARD_MESSAGE_DESIGN.md §7.1, §7.2): a card picked on a
// product, an offer, a coupon or a top-up goes to customers the member of
// staff ticks (20 at most), or — for the owner and managers — to customers
// picked by conditions. Each customer gets a message of their own.
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { t } from '../../i18n'
import { can } from '../../session'
import { brandsHere, multiBrand } from '../../brands'
import { cardKey, lookCards, NOTE_MAX, type CardRef, type CardView } from '../../cards'
import { cardRecipients, defaultRules, PICK_MAX, quietText, sendCards, silentDays, skipOrder, type CardFilters, type CardRecipient, type CardSendOut } from '../../cardSends'
import { newKey } from '../../api'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('./CardMessage.vue'), 'card')

const props = defineProps<{ bid: number; refs: CardRef[] }>()
const emit = defineEmits<{ close: [] }>()

const canTarget = computed(() => can('card.send'))
const promoKind = computed(() => ['item', 'promo', 'coupon', 'tier'].includes(props.refs[0]?.k ?? ''))
const tab = ref<'recent' | 'search' | 'target'>('recent')
const note = ref('')
const views = ref<Record<string, CardView>>({})
const error = ref('')

onMounted(async () => {
  try {
    const out = await lookCards({ kind: 'store', bid: props.bid }, props.refs, [])
    views.value = Object.fromEntries(out.cards.map(v => [cardKey(v), v]))
  } catch (e) { error.value = (e as Error).message }
  void loadList()
})

// ---- picking customers ----
const q = ref('')
const list = ref<CardRecipient[]>([])
const loading = ref(false)
const picked = ref<number[]>([])
let asked = 0
async function loadList() {
  const n = ++asked
  loading.value = true
  try {
    const out = await cardRecipients(props.bid, tab.value === 'search' ? q.value.trim() : '', promoKind.value)
    if (n !== asked) return
    list.value = out.recipients
  } catch (e) { error.value = (e as Error).message } finally { if (n === asked) loading.value = false }
}
let typing = 0
watch(q, () => { clearTimeout(typing); typing = window.setTimeout(() => { if (tab.value === 'search' && q.value.trim()) void loadList() }, 300) })
watch(tab, v => { result.value = null; if (v === 'recent') void loadList(); else if (v === 'search') { list.value = []; if (q.value.trim()) void loadList() } else void dryRun() })
const skipped = (r: CardRecipient) => r.would !== '' && r.would !== 'promo'
function toggle(r: CardRecipient) {
  if (skipped(r)) return
  const i = picked.value.indexOf(r.customer_id)
  if (i >= 0) picked.value.splice(i, 1)
  else if (picked.value.length < PICK_MAX) picked.value.push(r.customer_id)
}
const why = (r: CardRecipient) => r.would === 'promo' ? (r.said_at ? t('sd.silent', { n: silentDays(r.said_at) }) : t('sd.silent_new')) : skipped(r) ? t('sd.why_' + r.would) : ''

// ---- sending to them ----
const busy = ref(false)
const result = ref<CardSendOut | null>(null)
const showWho = ref(false)
// a key is for one request: sent again unchanged after an error it is the
// same sending; with other customers, words or conditions it is another,
// not the first one's answer again (review 5b80f72 F10a-10)
function keyFor() {
  let what = '', key = ''
  return {
    of(body: object) { const w = JSON.stringify(body); if (w !== what || !key) { what = w; key = newKey() } return key },
    done() { what = ''; key = '' },
  }
}
const pickKey = keyFor()
async function sendPick() {
  if (!picked.value.length || busy.value) return
  busy.value = true; error.value = ''
  try {
    const body = { mode: 'pick' as const, cards: props.refs, note: note.value.trim(), customers: [...picked.value] }
    result.value = await sendCards(props.bid, body, pickKey.of(body))
    picked.value = []; pickKey.done(); showWho.value = false
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const sentN = computed(() => result.value?.results?.filter(r => r.status === 'sent').length ?? 0)
const leftOut = computed(() => result.value?.results?.filter(r => r.status !== 'sent') ?? [])

// ---- by conditions (§7.2) ----
const brands = computed(() => brandsHere().filter(b => b.active))
const f = ref<CardFilters & { brand: number }>({ order_days: 0, chat_days: 0, min_orders: 0, stored: false, expiring: false, brand: 0 })
const plan = ref<CardSendOut | null>(null)
const open = ref('')
let planAsk = 0, planTimer = 0
function filters(): CardFilters {
  const { brand: _, ...rest } = f.value
  return { ...rest, min_orders: Math.max(0, Math.floor(Number(rest.min_orders) || 0)) }
}
async function dryRun() {
  if (!canTarget.value) return
  const n = ++planAsk
  try {
    const out = await sendCards(props.bid, { mode: 'target', cards: props.refs, filters: filters(), brand: f.value.brand, dry_run: true })
    if (n === planAsk) plan.value = out
  } catch (e) { if (n === planAsk) error.value = (e as Error).message }
}
watch(f, () => { clearTimeout(planTimer); planTimer = window.setTimeout(dryRun, 300) }, { deep: true })
const reasons = computed(() => skipOrder.filter(k => plan.value?.skipped?.[k]))
const skippedN = computed(() => Object.values(plan.value?.skipped ?? {}).reduce((a, b) => a + b, 0))
const targetKey = keyFor()
const made = ref<CardSendOut | null>(null)
async function sendTarget() {
  const p = plan.value
  if (!p || !p.send || p.pause || busy.value) return
  if (!confirm(t('sd.confirm', { n: p.send }))) return
  busy.value = true; error.value = ''
  try {
    const body = { mode: 'target' as const, cards: props.refs, note: note.value.trim(), filters: filters(), brand: f.value.brand }
    made.value = await sendCards(props.bid, body, targetKey.of(body))
    targetKey.done()
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const day = (s?: string) => s ? new Date(s).toLocaleString() : ''
const ago = (s?: string) => s ? new Date(s).toLocaleDateString() : ''
</script>

<template>
  <div class="sheet-mask" data-testid="send-to" @click.self="emit('close')">
    <div class="sheet picker st-sheet">
      <div class="sheet-head row between"><h2>{{ t('sd.title') }}</h2>
        <button type="button" class="btn small" :aria-label="t('sd.close')" data-testid="send-to-x" @click="emit('close')">×</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="send-to-error">{{ error }}</div>
        <section class="st-card">
          <div class="muted small">{{ t('sd.preview') }}</div>
          <CardMessage :refs="refs" :views="views" viewer="store" :mine="false" small />
          <input v-model="note" :maxlength="NOTE_MAX" :placeholder="t('sd.note_ph')" data-testid="send-to-note" />
        </section>

        <div class="ox-tabs st-tabs" role="tablist">
          <button type="button" role="tab" :class="{ on: tab === 'recent' }" data-testid="send-to-recent" @click="tab = 'recent'">{{ t('sd.tab_recent') }}</button>
          <button type="button" role="tab" :class="{ on: tab === 'search' }" data-testid="send-to-search" @click="tab = 'search'">{{ t('sd.tab_search') }}</button>
          <button v-if="canTarget" type="button" role="tab" :class="{ on: tab === 'target' }" data-testid="send-to-target" @click="tab = 'target'">{{ t('sd.tab_target') }}</button>
        </div>

        <!-- picking: recent chats or a search -->
        <template v-if="tab !== 'target'">
          <input v-if="tab === 'search'" v-model="q" type="search" :placeholder="t('sd.search_ph')" data-testid="send-to-q" />
          <div v-if="result" class="banner ok st-result" data-testid="send-to-result">
            {{ leftOut.length ? t('sd.done_skip', { n: sentN, m: leftOut.length }) : t('sd.done', { n: sentN }) }}
            <button v-if="leftOut.length" type="button" class="lnk" data-testid="send-to-see-who" @click="showWho = !showWho">{{ t('sd.see_who') }}</button>
            <ul v-if="showWho" class="st-who">
              <li v-for="r in leftOut" :key="r.customer_id">{{ r.name || '#' + r.customer_id }} · {{ t('sd.why_' + (r.reason || 'send')) }}</li>
            </ul>
          </div>
          <p v-if="!loading && !list.length && (tab === 'recent' || q.trim())" class="muted">{{ t('sd.none') }}</p>
          <ul class="st-list" data-testid="send-to-list">
            <li v-for="r in list" :key="r.customer_id">
              <label class="st-row" :class="{ off: skipped(r) }" :data-would="r.would" data-testid="send-to-row">
                <input type="checkbox" :checked="picked.includes(r.customer_id)" :disabled="skipped(r) || (!picked.includes(r.customer_id) && picked.length >= PICK_MAX)"
                  @change="toggle(r)" />
                <span class="grow">
                  <b>{{ r.name || '—' }}</b> <span class="muted small" v-if="r.phone_tail">*{{ r.phone_tail }}</span>
                  <span v-if="r.in_window" class="st-ok">● {{ t('sd.in_window') }}</span>
                  <small v-if="why(r)" class="st-why" :class="{ promo: r.would === 'promo' }">{{ why(r) }}</small>
                </span>
                <span class="muted small" v-if="r.last_at">{{ ago(r.last_at) }}</span>
              </label>
            </li>
          </ul>
        </template>

        <!-- by conditions (§7.2) -->
        <template v-else>
          <p class="muted small" style="margin:0">{{ t('sd.t_intro', { days: (plan?.rules ?? defaultRules).reach_days }) }}</p>
          <div v-if="plan?.pause" class="banner bad" data-testid="send-to-paused">
            {{ t('sd.paused', { day: day(plan.pause.until) }) }} · {{ t(plan.pause.by === 'brake' ? 'sd.paused_brake' : 'sd.paused_platform') }}</div>
          <div class="st-filters">
            <label class="field"><span>{{ t('sd.f_order') }}</span>
              <select v-model.number="f.order_days" data-testid="send-to-f-order"><option :value="0">{{ t('sd.f_any') }}</option>
                <option v-for="d in [7, 30, 90]" :key="d" :value="d">{{ t('sd.f_days', { n: d }) }}</option></select></label>
            <label class="field"><span>{{ t('sd.f_chat') }}</span>
              <select v-model.number="f.chat_days" data-testid="send-to-f-chat"><option :value="0">{{ t('sd.f_any') }}</option>
                <option v-for="d in [7, 30, 90]" :key="d" :value="d">{{ t('sd.f_days', { n: d }) }}</option></select></label>
            <label class="field"><span>{{ t('sd.f_min') }}</span><input v-model.number="f.min_orders" type="number" min="0" max="1000" data-testid="send-to-f-min" /></label>
            <label v-if="multiBrand()" class="field"><span>{{ t('sd.f_brand') }}</span>
              <select v-model.number="f.brand" data-testid="send-to-f-brand"><option :value="0">{{ t('sd.f_all_brands') }}</option>
                <option v-for="b in brands" :key="b.id" :value="b.id">{{ b.name }}</option></select></label>
            <label class="row st-check"><input v-model="f.stored" type="checkbox" data-testid="send-to-f-stored" />{{ t('sd.f_stored') }}</label>
            <label class="row st-check"><input v-model="f.expiring" type="checkbox" data-testid="send-to-f-expiring" />{{ t('sd.f_expiring') }}</label>
          </div>
          <div v-if="plan" class="st-plan" data-testid="send-to-plan">
            <b data-testid="send-to-count">{{ t('sd.count', { n: plan.matched, m: plan.send, k: skippedN }) }}</b>
            <ul class="st-reasons">
              <li v-for="k in reasons" :key="k">
                <button type="button" class="lnk" :data-testid="'send-to-skip-' + k" @click="open = open === k ? '' : k">{{ t('sd.why_' + k) }} · {{ plan.skipped[k] }}</button>
                <ul v-if="open === k" class="st-who"><li v-for="(w, i) in plan.who?.[k] ?? []" :key="i">{{ w.name || '—' }} <span class="muted" v-if="w.phone_tail">*{{ w.phone_tail }}</span></li></ul>
              </li>
            </ul>
            <div v-if="plan.quota" class="muted small" data-testid="send-to-quota">{{ t('sd.quota', plan.quota) }}</div>
            <div class="muted small">{{ t('sd.quiet', quietText(plan?.rules)) }}</div>
          </div>
          <section class="st-card">
            <div class="muted small">{{ t('sd.preview_line') }}</div>
            <CardMessage :refs="refs" :views="views" viewer="customer" :mine="false" :info="{ promo: true }" />
          </section>
          <div v-if="made" class="banner ok" data-testid="send-to-made">{{ t('sd.target_made') }}
            <RouterLink to="/merchant/card-sends" class="lnk">{{ t('sd.nav') }} ›</RouterLink></div>
        </template>
      </div>
      <div class="sheet-foot row between">
        <template v-if="tab !== 'target'">
          <span class="muted small">{{ t('sd.each_hint') }} · {{ t('sd.max', { n: PICK_MAX }) }}</span>
          <button type="button" class="btn primary" :disabled="!picked.length || busy" data-testid="send-to-send" @click="sendPick">
            {{ busy ? t('sd.sending') : t('sd.send_each', { n: picked.length }) }}</button>
        </template>
        <template v-else>
          <span class="muted small">{{ t('sd.each_hint') }}</span>
          <button type="button" class="btn primary" :disabled="!plan?.send || !!plan?.pause || busy || !!made" data-testid="send-to-target-send" @click="sendTarget">
            {{ busy ? t('sd.sending') : t('sd.target_send', { n: plan?.send ?? 0 }) }}</button>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.st-sheet { max-width: 640px; }
.st-card { display: grid; gap: 6px; padding: 10px; border: 1px solid var(--line); border-radius: 10px; background: #fffaf2; }
.st-card input { width: 100%; box-sizing: border-box; }
.st-tabs { display: flex; gap: 6px; }
.st-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; }
.st-row { display: flex; align-items: flex-start; gap: 10px; padding: 8px 6px; border-bottom: 1px solid var(--line); cursor: pointer; }
.st-row.off { opacity: .6; cursor: default; }
.st-row .grow { min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.st-ok { color: #1f8a4c; font-size: 12px; }
.st-why { color: #8a6f5c; }
.st-why.promo { color: #a06a12; }
.st-result .lnk, .st-reasons .lnk { margin-inline-start: 6px; }
.st-who { margin: 6px 0 0; padding-inline-start: 18px; font-size: 13px; }
.st-filters { display: grid; grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); gap: 10px; }
.st-check { gap: 6px; align-items: center; grid-column: 1 / -1; }
.st-plan { display: grid; gap: 6px; padding: 10px; border-radius: 10px; background: #f6f8fb; }
.st-reasons { list-style: none; margin: 0; padding: 0; display: grid; gap: 2px; font-size: 13px; }
.lnk { background: none; border: 0; padding: 0; color: var(--brand, #a02c20); cursor: pointer; font: inherit; }
</style>
