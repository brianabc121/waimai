<script setup lang="ts">
// 房源 → 会话, /merchant/homes/talks (docs/HOMES_DESIGN.md §11, FY54): the
// customers who asked about the store's homes, by who handles them, newest
// first, and one open with the home on top. The store answers in its brand's
// name; 标为未读 and 全部标为已读 are the whole store's (docs/READ_RECEIPT_DESIGN.md
// §6.3). ?t=<id> opens one, ?code=<码> keeps one home's.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../../api'
import { t } from '../../../i18n'
import { housePrice } from '../../../homes'
import { readDeal } from '../../../jobs'
import { dealLast } from '../../../market'
import { answerViewing, moreError, type ViewingDo } from '../../../homesMore'
import { useLive } from '../../../live'
import { latest } from '../../../retry'
import { session } from '../../../session'
import {
  markStoreHomeTalk, readAllStoreHomeTalks, storeHomeLicenses, storeHomeTalk, storeHomeTalks, storeHomesError, storeTalkSide,
  type HouseAgentRow, type StoreHouseTalk, type StoreHouseTalkView,
} from '../../../storeHomes'
import { leaveUnread } from '../../../im/seen'
import DealChat from '../../jobs/DealChat.vue'
import StoreFrame from './StoreFrame.vue'
import '../../im/presence.css'

const bid = session.branchId!
const route = useRoute(), router = useRouter()
const code = ref(typeof route.query.code === 'string' ? route.query.code : '')
const agent = ref(Number(route.query.agent) || 0)
const openId = ref(Number(route.query.t) || 0)
const list = ref<StoreHouseTalk[] | null>(null), open = ref<StoreHouseTalkView | null>(null)
const agents = ref<HouseAgentRow[]>([])
const error = ref(''), note = ref('')
// what a reading of the list or of the one open said: gone when both are read
// again (what was done here and failed is said above, until something else is)
const failed = reactive({ list: '', one: '' })

const listTurn = latest(), oneTurn = latest()
async function loadList() {
  const mine = listTurn.next()
  try { const r = await storeHomeTalks(bid, { code: code.value || undefined, agent: agent.value || undefined }); if (mine()) { list.value = r; failed.list = '' } }
  catch (e) { if (mine()) failed.list = storeHomesError(e) }
}
async function loadOne() {
  const mine = oneTurn.next(), id = openId.value
  if (!id) { open.value = null; failed.one = ''; return }
  if (open.value && open.value.id !== id) open.value = null
  try { const v = await storeHomeTalk(bid, id); if (mine() && id === openId.value) { open.value = v; failed.one = '' } }
  catch (e) {
    if (!mine()) return
    failed.one = storeHomesError(e)
    // shut only when the server says it is not to be read: a line cut for a
    // moment leaves it open, with what was being written (review bea0966 F26b-5)
    if (e instanceof ApiError && (e.status === 404 || e.status === 403)) open.value = null
  }
}
async function load() { await Promise.all([loadList(), loadOne()]) }
onMounted(() => {
  // the list itself is read by useLive as the page opens
  storeHomeLicenses(bid).then(l => { agents.value = l.agents }).catch(() => null)
})
useLive(() => `/merchant/branches/${bid}/events`, load, { quiet: true, aside: true, about: c => c.startsWith('house:') })
watch([code, agent], () => { void router.replace({ query: { ...route.query, code: code.value || undefined, agent: agent.value || undefined } }); void loadList() })
watch(openId, id => { void router.replace({ query: { ...route.query, t: id || undefined } }); void loadOne().then(loadList) })

const at = computed(() => storeTalkSide(bid, openId.value))
const isUnread = (x: StoreHouseTalk) => x.unread > 0 || x.marked
const anyUnread = computed(() => (list.value ?? []).some(isUnread))
async function mark(x: StoreHouseTalk) {
  try {
    if (isUnread(x)) await readDeal(storeTalkSide(bid, x.id))
    else {
      if (openId.value === x.id) { leaveUnread(); openId.value = 0 }
      await markStoreHomeTalk(bid, x.id, true)
    }
    error.value = ''
    await loadList()
  } catch (e) { error.value = storeHomesError(e) }
}
async function readAll() {
  if (!confirm(t('fy.sm.t.read_all_q'))) return
  try { const r = await readAllStoreHomeTalks(bid); note.value = t('fy.sm.t.read_n', { n: r.read }); error.value = ''; await loadList() }
  catch (e) { error.value = storeHomesError(e) }
}
let noteTimer = 0
watch(note, s => { clearTimeout(noteTimer); if (s) noteTimer = window.setTimeout(() => { note.value = '' }, 6000) })
onBeforeUnmount(() => clearTimeout(noteTimer))
// a visit's card answered as the store (docs/HOMES_DESIGN.md FY35)
let answering = false
async function viewing(id: number, what: ViewingDo, when: string, why: string, done?: () => void) {
  if (answering) return
  answering = true
  try { await answerViewing(id, what, when || undefined, why, bid); error.value = ''; done?.(); await load() } catch (e) { error.value = moreError(e) }
  answering = false
}
const ago = (iso: string) => new Date(iso).toLocaleString(undefined, { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
</script>

<template>
  <StoreFrame :title="t('fy.sm.t.title')" back="/merchant/homes">
    <div class="hm-talks" data-testid="store-home-talks">
      <section class="ox-panel flush lst">
        <div class="tools">
          <select v-if="agents.length > 1" v-model.number="agent" data-testid="store-talks-agent"><option :value="0">{{ t('fy.sm.all_agents') }}</option>
            <option v-for="a in agents" :key="a.id" :value="a.id">{{ a.name }}</option></select>
          <button v-if="code" type="button" class="btn small" @click="code = ''">{{ t('fy.sm.t.all_homes') }} ✕</button>
          <span class="grow" />
          <span v-if="note" class="muted" data-testid="store-talks-read-all-done">{{ note }}</span>
          <button v-if="anyUnread" type="button" class="btn link small" data-testid="store-talks-read-all" @click="readAll">{{ t('fy.sm.t.read_all') }}</button>
        </div>
        <div v-if="error" class="banner bad" @click="error = ''">{{ error }}</div>
        <div v-if="failed.list || failed.one" class="banner bad" data-testid="store-talks-failed">{{ failed.list || failed.one }}</div>
        <div v-if="!list && !failed.list" class="muted pad">{{ t('loading') }}</div>
        <div v-else-if="list && !list.length" class="ox-empty" data-testid="store-talks-none">{{ t('fy.sm.t.none') }}</div>
        <div v-for="x in list ?? []" :key="x.id" class="trow" :class="{ on: openId === x.id }" data-testid="store-talk" :data-id="x.id" :data-unread="x.unread || null">
          <button type="button" class="hit" @click="openId = x.id">
            <span class="cv"><img v-if="x.house.cover" v-small="52" :src="x.house.cover.url" alt="" loading="lazy" /></span>
            <span class="tx">
              <span class="l1"><b>{{ x.customer.name || '—' }}</b><i v-if="x.unread" class="num">{{ x.unread }}</i><i v-else-if="x.marked" class="num dot" data-testid="store-talk-marked"></i>
                <small class="muted">{{ ago(x.last_at) }}</small></span>
              <small>{{ x.house.title }}</small>
              <small class="muted">{{ dealLast(x.last_text) }}</small>
              <small class="muted">{{ t('fy.sm.t.agent', { n: x.agent || '—' }) }}<template v-if="!x.open"> · {{ t('fy.sm.t.closed') }}</template><template v-if="x.blocked"> · {{ t('fy.sm.t.blocked') }}</template></small>
            </span>
          </button>
          <button type="button" class="mk" :title="isUnread(x) ? t('fy.sm.t.mark_read') : t('fy.sm.t.mark_unread')" data-testid="store-talk-mark" @click="mark(x)">{{ isUnread(x) ? '✓' : '●' }}</button>
        </div>
      </section>

      <section class="ox-panel one">
        <div v-if="!open" class="ox-empty">{{ t('fy.sm.t.pick') }}</div>
        <template v-else>
          <div class="pin" data-testid="store-talk-home">
            <span class="cv"><img v-if="open.house.cover" v-small="52" :src="open.house.cover.url" alt="" /></span>
            <span class="tx"><b>{{ open.house.title }}</b><small class="muted">{{ housePrice(open.house) }} · {{ t('fy.sm.t.agent', { n: open.agent || '—' }) }}</small></span>
            <router-link v-if="!open.house.gone" :to="`/homes/${open.house.code}`" target="_blank" class="btn small">{{ t('fy.sm.t.open_home') }}</router-link>
          </div>
          <DealChat :deal="open" side="store" :at="at" :typing-key="`deal:${open.id}`" :title="open.customer.name" @changed="load" @viewing="viewing" />
        </template>
      </section>
    </div>
  </StoreFrame>
</template>

<style scoped>
.hm-talks { display: grid; grid-template-columns: minmax(0, 340px) minmax(0, 1fr); gap: 14px; align-items: start; }
@media (max-width: 860px) { .hm-talks { grid-template-columns: minmax(0, 1fr); } }
.lst { display: grid; max-height: 78vh; overflow-y: auto; padding: 0; }
.tools { display: flex; align-items: center; gap: 8px; padding: 8px 12px; border-bottom: 1px solid var(--line); font-size: 12.5px; }
.tools select { font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; background: #fff; }
.grow { flex: 1; }
.pad { padding: 12px; }
.trow { display: flex; border-bottom: 1px solid var(--line); border-inline-start: 3px solid transparent; }
.trow.on { background: var(--pink); border-inline-start-color: var(--brand); }
.hit { flex: 1; display: flex; gap: 10px; border: 0; background: none; text-align: start; padding: 12px 6px 12px 12px; cursor: pointer; font: inherit; color: var(--ink); min-width: 0; }
.mk { border: 0; background: none; color: var(--muted); cursor: pointer; padding: 0 12px; font-size: 13px; }
.cv { flex: none; width: 52px; height: 40px; border-radius: 6px; overflow: hidden; background: #efe6d8; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.tx { display: grid; gap: 2px; min-width: 0; flex: 1; }
.tx small { font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.l1 { display: flex; align-items: center; gap: 6px; }
.l1 small { margin-inline-start: auto; }
.num { font-style: normal; font-size: 11px; min-width: 16px; height: 16px; border-radius: 8px; background: #d4380d; color: #fff; display: inline-grid; place-items: center; padding: 0 4px; }
.num.dot { min-width: 9px; width: 9px; height: 9px; padding: 0; border-radius: 50%; }
.one { display: grid; gap: 12px; min-height: 300px; }
.pin { display: flex; align-items: center; gap: 10px; padding-bottom: 10px; border-bottom: 1px solid var(--line); }
</style>
