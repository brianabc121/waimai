<script setup lang="ts">
// The head office's stores and store groups (docs/CHAIN_DESIGN.md §6.1,
// §6.2, mockup 03): a store a row; the groups below, which decide which
// stores an area manager runs. A store can be in several groups.
import { computed, onMounted, ref } from 'vue'
import { del, get, newKey, post, put } from '../../api'
import { intlTag, t } from '../../i18n'
import { money } from '../../moneyFmt'
import { currentHQ, enterStore, hqCan, session } from '../../session'
import { hqError, mark, markColor, type HQCloseBlock, type HQGroup, type HQStore, type HQStores } from '../../hq'
import HqOpenDrawer from './HqOpenDrawer.vue'

const hq = computed(() => currentHQ()!)
const data = ref<HQStores | null>(null)
const error = ref('')
const q = ref('')
const pick = ref(0)
// a fresh load that works takes an old error away (review 5b80f72 F06-15)
async function load() {
  try { data.value = await get<HQStores>(`/hq/${hq.value.merchant_id}/stores`); error.value = '' } catch (e) { error.value = hqError(e) }
}
onMounted(load)

const mayEdit = computed(() => hqCan('hq.stores'))
const mayOpen = computed(() => hqCan('hq.open'))
// the platform's rules (Q3): it may stop the merchant opening stores, or cap them
const merchant = computed(() => data.value?.merchant)
const canOpen = computed(() => !!merchant.value?.self_open && (merchant.value.max_stores == null || merchant.value.stores < merchant.value.max_stores))
const opening = ref(false)
const day = (s: string) => new Date(s).toLocaleDateString(intlTag())

// closing a store (§6.4): what is still open comes first
const closing = ref<{ store: HQStore; block: HQCloseBlock | null } | null>(null)
const closeErr = ref('')
async function askClose(s: HQStore) {
  closeErr.value = ''; moved.value = ''; moveTo.value = 0
  closing.value = { store: s, block: null }
  try { closing.value.block = await get<HQCloseBlock>(`/hq/${hq.value.merchant_id}/stores/${s.id}/close`) } catch (e) { closeErr.value = hqError(e) }
}
const blocked = (b: HQCloseBlock) => b.orders > 0 || b.credit !== 0 || b.staff || b.supplier !== 0 || !!b.supplier_over ||
  !!b.transfers || !!b.loss_open || !!b.stock_items
// the stock left goes to another store in one go (G2): transfers it takes in
const moveTo = ref(0)
const moved = ref('')
async function moveOut() {
  const c = closing.value
  const to = c?.block?.targets?.find(x => x.id === moveTo.value)
  if (!c || !to || !confirm(t('ls.x.move_confirm', { from: c.store.name, to: to.name }))) return
  busy.value = true; closeErr.value = ''; moved.value = ''
  try {
    const r = await post<{ transfers: { no: string }[] }>(`/hq/${hq.value.merchant_id}/stores/${c.store.id}/stock-out`, { to_branch: to.id },
      { 'Idempotency-Key': newKey() })
    moved.value = t('ls.x.moved', { nos: r.transfers.map(d => d.no).join('、'), store: to.name })
    c.block = await get<HQCloseBlock>(`/hq/${hq.value.merchant_id}/stores/${c.store.id}/close`)
  } catch (e) { closeErr.value = hqError(e) }
  busy.value = false
}
async function closeStore() {
  const c = closing.value
  if (!c?.block || blocked(c.block)) return
  busy.value = true; closeErr.value = ''
  try { await post(`/hq/${hq.value.merchant_id}/stores/${c.store.id}/close`, {}); closing.value = null; await load() } catch (e) { closeErr.value = hqError(e) }
  busy.value = false
}
const groupOf = (id: number) => data.value?.groups.find(g => g.id === id)
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (data.value?.stores ?? []).filter(x => (!pick.value || x.groups.includes(pick.value)) &&
    (!s || [x.name, x.city, x.province, x.slug].some(v => v.toLowerCase().includes(s))))
})
const inGroup = (g: HQGroup) => (data.value?.stores ?? []).filter(s => g.branches.includes(s.id))
const myRole = (bid: number) => session.user?.roles.find(r => r.branch_id === bid && r.role !== 'staff') ?? null
function open(s: HQStore) { const r = myRole(s.id); if (r) enterStore(r) }
const leaderText = (s: HQStore) => s.leaders.length ? s.leaders.slice(0, 2).map(l => `${l.name} · ${l.via === 'area' ? t('ls.role.area') : t('role.' + l.role)}`).join('、') : t('ls.s.no_leader')

// a group's drawer
const editing = ref<{ id: number; name: string; kind: 'area' | 'type'; branches: number[] } | null>(null)
const busy = ref(false)
const formErr = ref('')
function edit(g?: HQGroup) {
  formErr.value = ''
  editing.value = g ? { id: g.id, name: g.name, kind: g.kind, branches: [...g.branches] } : { id: 0, name: '', kind: 'area', branches: [] }
}
async function save() {
  const g = editing.value
  if (!g) return
  busy.value = true; formErr.value = ''
  try {
    const body = { name: g.name, kind: g.kind, branches: g.branches }
    if (g.id) await put(`/hq/${hq.value.merchant_id}/groups/${g.id}`, body)
    else await post(`/hq/${hq.value.merchant_id}/groups`, body)
    editing.value = null
    await load()
  } catch (e) { formErr.value = hqError(e) }
  busy.value = false
}
async function remove() {
  const g = editing.value
  if (!g?.id || !window.confirm(t('ls.g.del_q', { name: g.name }))) return
  busy.value = true; formErr.value = ''
  try { await del(`/hq/${hq.value.merchant_id}/groups/${g.id}`); editing.value = null; await load() } catch (e) { formErr.value = hqError(e) }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-stores">
    <div class="ox-head">
      <div><h1>{{ t('ls.s.title') }}</h1><p class="ox-sub">{{ t('ls.s.sub', { n: data?.stores.length ?? 0 }) }}</p></div>
      <div class="ox-acts">
        <button data-help="hq-group-new" v-if="mayEdit" class="btn" data-testid="hq-group-new" @click="edit()">{{ t('ls.g.new') }}</button>
        <button data-help="hq-open-store" v-if="mayOpen" class="btn primary" data-testid="hq-open-store" :disabled="!data || !canOpen" :title="data && !canOpen ? t(merchant?.self_open ? 'ls.e.MAX_STORES' : 'ls.e.SELF_OPEN_OFF') : ''" @click="opening = true">+ {{ t('ls.o.open') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <div class="ox-chips">
        <button :class="{ on: !pick }" @click="pick = 0">{{ t('ls.s.all') }}<span class="n">{{ data?.stores.length ?? 0 }}</span></button>
        <button v-for="g in data?.groups ?? []" :key="g.id" :class="{ on: pick === g.id }" :data-group="g.id" @click="pick = g.id">{{ g.name }}<span class="n">{{ inGroup(g).length }}</span></button>
      </div>
      <span class="grow"></span>
      <div class="ox-search"><input v-model="q" type="search" :placeholder="t('ls.s.search')" :aria-label="t('ls.s.search')" /></div>
    </div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data" data-testid="hq-store-list">
          <thead><tr><th>{{ t('ls.c.store') }}</th><th>{{ t('ls.s.c.groups') }}</th><th>{{ t('ls.s.c.brands') }}</th><th>{{ t('ls.s.c.leader') }}</th>
            <th>{{ t('ls.c.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-if="data && !shown.length"><td colspan="6" class="ox-empty">{{ t('ls.s.empty') }}</td></tr>
            <tr v-for="s in shown" :key="s.id" :data-store="s.id">
              <td><div class="hq-store"><span class="mk" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span>
                <span><b>{{ s.name }}</b><small class="muted">{{ [s.city, s.country].filter(Boolean).join(' · ') || s.slug }}</small></span></div></td>
              <td><span v-for="g in s.groups" :key="g" class="ox-tag">{{ groupOf(g)?.name }}</span></td>
              <td><span v-for="b in s.brands" :key="b.id" class="ox-tag brand">{{ b.name }}</span></td>
              <td class="small">{{ leaderText(s) }}</td>
              <td><span class="st" :class="s.status">{{ s.status === 'paused' ? t('ls.st.paused0') : t('ls.st.' + s.status) }}</span></td>
              <td class="right nowrap"><button data-help="hq-store-close" v-if="mayOpen && (data?.stores.length ?? 0) > 1" class="btn link small bad" data-testid="hq-store-close" @click="askClose(s)">{{ t('ls.x.close') }}</button>
                <button data-help="hq-store-enter" v-if="myRole(s.id)" class="btn small" data-testid="hq-store-enter" @click="open(s)">{{ t('ls.s.enter') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div class="hq-panels">
    <section class="ox-panel" data-testid="hq-groups">
      <div class="ox-panel-h"><h2>{{ t('ls.g.title') }}</h2><span class="small muted">{{ t('ls.g.hint') }}</span></div>
      <p v-if="data && !data.groups.length" class="muted small">{{ t('ls.g.empty') }}</p>
      <div v-for="g in data?.groups ?? []" :key="g.id" class="hq-grow" :data-group="g.id">
        <b>{{ g.name }}</b><span class="ox-tag">{{ t('ls.g.kind.' + g.kind) }}</span>
        <span class="grow small">{{ inGroup(g).map(s => s.name).join('、') || '—' }}</span>
        <span v-if="g.areas.length" class="small muted">{{ t('ls.g.areas', { names: g.areas.join('、') }) }}</span>
        <button v-if="mayEdit" class="btn small" data-testid="hq-group-edit" @click="edit(g)">{{ t('edit') }}</button>
      </div>
    </section>
    <section class="ox-panel" data-testid="hq-closed">
      <div class="ox-panel-h"><h2>{{ t('ls.x.panel') }}</h2></div>
      <p class="small muted">{{ t('ls.x.panel_d') }}</p>
      <p v-if="data && !data.closed?.length" class="small muted">{{ t('ls.x.none') }}</p>
      <div v-for="c in data?.closed ?? []" :key="c.id" class="hq-krow" :data-closed="c.id">
        <span><b>{{ c.name }}</b> <small class="muted">{{ c.city }}</small></span><span class="small muted">{{ t('ls.x.closed_at', { date: day(c.closed_at) }) }}</span>
      </div>
    </section>
    <section class="ox-panel" data-testid="hq-rules">
      <div class="ox-panel-h"><h2>{{ t('ls.ru.title') }}</h2></div>
      <p class="small muted">{{ t('ls.ru.d') }}</p>
      <div class="hq-krow"><span>{{ t('ls.ru.self') }}</span><b :class="merchant?.self_open ? 'good' : 'bad'" data-testid="hq-rule-self">{{ merchant?.self_open ? t('ls.ru.on') : t('ls.ru.off') }}</b></div>
      <div class="hq-krow"><span>{{ t('ls.ru.max') }}</span><b>{{ merchant?.max_stores == null ? t('ls.ru.nolimit') : t('ls.o.limit', { n: merchant.max_stores, m: merchant.stores }) }}</b></div>
      <div class="hq-krow"><span>{{ t('ls.ru.newstore') }}</span><span class="small">{{ t('ls.ru.newstore_d') }}</span></div>
      <div class="hq-krow"><span>{{ t('ls.ru.watch') }}</span><span class="small">{{ t('ls.ru.watch_d') }}</span></div>
    </section>
    </div>

    <HqOpenDrawer v-if="opening && data" :mid="hq.merchant_id" :data="data" @close="opening = false" @opened="load" />

    <div v-if="closing" class="ckdesk-mask" data-testid="hq-close" @click.self="closing = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ t('ls.x.title', { name: closing.store.name }) }}</b><button class="btn link" :aria-label="t('close')" @click="closing = null">×</button></div>
        <div class="stack hq-form">
          <p class="small">{{ t('ls.x.d') }}</p>
          <template v-if="closing.block">
            <div v-if="!blocked(closing.block)" class="banner ok" data-testid="hq-close-ok">{{ t('ls.x.ok') }}</div>
            <div v-else class="banner warn" data-testid="hq-close-blocked">
              <b>{{ t('ls.x.first') }}</b>
              <ul class="hq-blk">
                <li v-if="closing.block.orders">{{ t('ls.x.orders', { n: closing.block.orders }) }}</li>
                <li v-if="closing.block.credit">{{ t('ls.x.credit', { amt: money(closing.block.credit, closing.block.currency) }) }}</li>
                <li v-if="closing.block.staff">{{ t('ls.x.staff') }}</li>
                <li v-if="closing.block.supplier">{{ t('ls.x.supplier', { amt: money(closing.block.supplier, closing.block.currency) }) }}</li>
                <li v-if="closing.block.supplier_over">{{ t('ls.x.supplier_over', { amt: money(closing.block.supplier_over, closing.block.currency) }) }}</li>
                <li v-if="closing.block.transfers" data-testid="hq-close-transfers">{{ t('ls.x.transfers', { n: closing.block.transfers }) }}</li>
                <li v-if="closing.block.loss_open">{{ t('ls.x.loss_open', { n: closing.block.loss_open }) }}</li>
                <li v-if="closing.block.stock_items" data-testid="hq-close-stock">{{ t('ls.x.stock', { n: closing.block.stock_items,
                  amt: money(closing.block.stock_amount ?? 0, closing.block.currency) }) }}</li>
              </ul>
              <div v-if="closing.block.movable" class="row hq-move">
                <template v-if="closing.block.targets?.length">
                  <label class="field"><span>{{ t('ls.x.move_to') }}</span>
                    <select v-model="moveTo" data-testid="hq-close-to">
                      <option :value="0" disabled>{{ t('ls.x.move_pick') }}</option>
                      <option v-for="x in closing.block.targets" :key="x.id" :value="x.id">{{ x.name }}</option></select></label>
                  <button class="btn" :disabled="busy || !moveTo" data-testid="hq-close-move" @click="moveOut">{{ t('ls.x.move') }}</button>
                </template>
                <small v-else class="muted">{{ t('ls.x.move_none') }}</small>
              </div>
              <small v-if="(closing.block.stock_items ?? 0) > (closing.block.movable ?? 0)" class="muted">{{ t('ls.x.move_rest') }}</small>
            </div>
            <div v-if="moved" class="banner ok small" data-testid="hq-close-moved">{{ moved }}</div>
          </template>
          <div v-if="closeErr" class="banner bad">{{ closeErr }}</div>
          <div class="row between">
            <button class="btn" @click="closing = null">{{ t('cancel') }}</button>
            <button class="btn primary bad" :disabled="busy || !closing.block || blocked(closing.block)" data-testid="hq-close-confirm" @click="closeStore">{{ t('ls.x.confirm') }}</button>
          </div>
        </div>
      </aside>
    </div>

    <div v-if="editing" class="ckdesk-mask" data-testid="hq-group-form" @click.self="editing = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ editing.id ? t('ls.g.edit') : t('ls.g.new') }}</b><button class="btn link" :aria-label="t('close')" @click="editing = null">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <label class="stack">{{ t('ls.g.name') }}<input v-model="editing.name" maxlength="40" required data-testid="hq-group-name" /></label>
          <div class="stack">{{ t('ls.g.kind') }}
            <div class="row" style="gap:14px">
              <label v-for="k in (['area', 'type'] as const)" :key="k" class="opt"><input v-model="editing.kind" type="radio" :value="k" />{{ t('ls.g.kind.' + k) }}</label>
            </div>
          </div>
          <div class="stack">{{ t('ls.g.stores') }}
            <label v-for="s in data?.stores ?? []" :key="s.id" class="opt"><input v-model="editing.branches" type="checkbox" :value="s.id" :data-store="s.id" />{{ s.name }}</label>
          </div>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between">
            <button v-if="editing.id" type="button" class="btn link bad" :disabled="busy" @click="remove">{{ t('ls.g.del') }}</button><span v-else></span>
            <button class="btn primary" :disabled="busy" data-testid="hq-group-save">{{ t('save') }}</button>
          </div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.hq-move { gap: 8px; align-items: flex-end; flex-wrap: wrap; margin-top: 8px; }
.hq-grow { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; padding: 10px 0; border-top: 1px solid #f0e6d8; }
.ox-tag.brand { background: #fff; border: 1px solid #e5d6c2; }
.hq-panels { display: grid; grid-template-columns: 1.3fr 1fr 1fr; gap: 14px; align-items: start; }
.hq-panels > .ox-panel { margin: 0; }
@media (max-width: 1100px) { .hq-panels { grid-template-columns: 1fr; } }
.hq-blk { margin: 6px 0 0; padding-left: 18px; }
td.nowrap { white-space: nowrap; }
.btn.link.bad { color: #b42318; }
</style>
