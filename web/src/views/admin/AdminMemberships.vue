<script setup lang="ts">
// "商家会员" (docs/STICKER_DESIGN.md §9.6): every store and its membership.
// Opening and renewing (several stores of one merchant at once, following on
// from the current end), ending one early with a reason, its records, and
// the words the stores' page shows. Paid offline: the payment note is text
// and goes nowhere else (Q3, Q23).
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { get, post, put } from '../../api'
import { t } from '../../i18n'
import type { MembershipState } from '../../stickers'
import Pager from './Pager.vue'
import { fmtDate, fmtDateTime } from './util'
import './stickerAdminStrings'

interface Row { branch_id: number; branch_name: string; merchant_id: number; merchant_name: string; state: MembershipState; gifs_30: number; asked_at?: string }
interface Rec { id: number; kind: string; starts_at: string; ends_at: string; pay_note: string; note: string; by: string; created_at: string; stopped_at?: string; stop_reason?: string; stopped_by?: string }
interface List { numbers: { active: number; trial: number; soon: number; ended: number; gifs_30: number; asked: number }; items: Row[]; total: number; settings: { price_note: string; wechat: string } }

const route = useRoute()
const f = reactive({ q: '', status: typeof route.query.status === 'string' ? route.query.status : 'all', merchant: Number(route.query.merchant) || 0, page: 1 })
const list = ref<List | null>(null), error = ref(''), busy = ref(false), done = ref('')
async function load() {
  error.value = ''
  const q = new URLSearchParams({ q: f.q, status: f.status, page: String(f.page) })
  if (f.merchant) q.set('merchant', String(f.merchant))
  try { list.value = await get<List>('/admin/memberships?' + q) } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
let timer = 0
watch(() => f.q, () => { clearTimeout(timer); timer = window.setTimeout(() => { f.page = 1; void load() }, 300) })
watch(() => [f.status, f.merchant], () => { f.page = 1; void load() })

// ---- open or renew ----
const opening = ref<Row | null>(null), siblings = ref<Row[]>([])
const o = reactive({ ids: [] as number[], kind: 'paid', months: 12 as number | '', until: '', pay: '', note: '' })
async function open(r: Row) {
  opening.value = r; stopping.value = null; records.value = null; done.value = ''
  Object.assign(o, { ids: [r.branch_id], kind: 'paid', months: 12, until: '', pay: '', note: '' })
  const all = await get<List>(`/admin/memberships?merchant=${r.merchant_id}`).catch(() => null)
  siblings.value = (all?.items ?? []).filter(x => x.branch_id !== r.branch_id)
}
const pickSibling = (id: number) => { o.ids = o.ids.includes(id) ? o.ids.filter(x => x !== id) : [...o.ids, id] }
async function confirmOpen() {
  busy.value = true; error.value = ''
  try {
    const r = await post<{ items: { branch_id: number; starts_at: string; ends_at: string }[] }>('/admin/memberships/open', {
      branch_ids: o.ids, kind: o.kind, months: o.until ? 0 : Number(o.months) || 0, until: o.until, pay_note: o.pay, note: o.note })
    const name = (id: number) => id === opening.value?.branch_id ? opening.value.branch_name : siblings.value.find(x => x.branch_id === id)?.branch_name ?? '#' + id
    done.value = t('ad.mbs.o_done', { list: r.items.map(x => `${name(x.branch_id)} ${fmtDate(x.starts_at)}–${fmtDate(x.ends_at)}`).join('；') })
    opening.value = null
    await load()
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- end early ----
const stopping = ref<Row | null>(null), reason = ref('')
async function confirmStop() {
  if (!stopping.value || !reason.value.trim()) return
  busy.value = true; error.value = ''
  try { await post(`/admin/memberships/${stopping.value.branch_id}/stop`, { reason: reason.value.trim() }); stopping.value = null; reason.value = ''; await load() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- records ----
const records = ref<{ row: Row; items: Rec[] } | null>(null)
async function showRecords(r: Row) {
  opening.value = null; stopping.value = null
  try { records.value = { row: r, items: (await get<{ items: Rec[] }>(`/admin/memberships/${r.branch_id}/records`)).items } } catch (e) { error.value = (e as Error).message }
}

// ---- the words on the stores' page ----
const words = reactive({ price_note: '', wechat: '', saved: false })
watch(list, l => { if (l && !words.saved) Object.assign(words, { price_note: l.settings.price_note, wechat: l.settings.wechat }) }, { once: true })
async function saveWords() {
  busy.value = true; error.value = ''
  try { await put('/admin/membership-settings', { price_note: words.price_note, wechat: words.wechat }); words.saved = true } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const tone = (s: MembershipState) => s.soon ? 'warn' : s.active ? 'ok' : s.status === 'ended' ? 'bad' : ''
const nums = computed(() => list.value?.numbers)
</script>

<template>
  <div class="page stack" data-testid="admin-memberships">
    <p class="muted small" style="margin:0">{{ t('ad.mbs.intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="mbs-error">{{ error }}</div>
    <div v-if="done" class="banner ok" data-testid="mbs-done">{{ done }}</div>
    <div v-if="nums" class="stk-nums">
      <button v-for="k in (['active', 'trial', 'soon', 'ended', 'asked'] as const)" :key="k" type="button" class="card mbs-num" :class="{ on: f.status === k }" @click="f.status = f.status === k ? 'all' : k">
        <small>{{ t('ad.mbs.n_' + k) }}</small><b :data-testid="'mbs-n-' + k">{{ nums[k] }}</b></button>
      <div class="card mbs-num"><small>{{ t('ad.mbs.n_gifs') }}</small><b>{{ nums.gifs_30 }}</b></div>
    </div>
    <div class="card stack">
      <div class="row wrap" style="gap:8px">
        <input v-model="f.q" class="grow" :placeholder="t('ad.mbs.search')" data-testid="mbs-q" />
        <select v-model="f.status" style="width:auto"><option v-for="s in ['all', 'active', 'trial', 'soon', 'ended', 'none', 'asked']" :key="s" :value="s">{{ t('ad.mbs.f.' + s) }}</option></select>
        <button v-if="f.merchant" class="btn small" @click="f.merchant = 0">× #{{ f.merchant }}</button>
      </div>
      <div class="scroll-x">
        <table class="data">
          <thead><tr><th>{{ t('ad.mbs.c_store') }}</th><th>{{ t('ad.mbs.c_state') }}</th><th>{{ t('ad.mbs.c_ends') }}</th><th class="num">{{ t('ad.mbs.c_gifs') }}</th><th class="right">{{ t('ad.mbs.c_ops') }}</th></tr></thead>
          <tbody>
            <tr v-for="r in list?.items ?? []" :key="r.branch_id" data-testid="mbs-row" :data-branch="r.branch_id" :data-status="r.state.status">
              <td><b>{{ r.branch_name }}</b><div class="small muted"><a href="#" @click.prevent="f.merchant = r.merchant_id">{{ r.merchant_name }}</a></div>
                <div v-if="r.asked_at" class="small warn">{{ t('ad.mbs.asked_at', { day: fmtDate(r.asked_at) }) }}</div></td>
              <td><span class="tag" :class="tone(r.state)">{{ t('mbr.s.' + r.state.status) }}</span>
                <div v-if="r.state.active" class="small muted">{{ t('ad.mbs.days_left', { n: r.state.days_left ?? 0 }) }}</div></td>
              <td>{{ r.state.ends_at ? fmtDate(r.state.ends_at) : '—' }}</td>
              <td class="num">{{ r.gifs_30 }}</td>
              <td class="right" style="white-space:nowrap">
                <button class="btn small primary" data-testid="mbs-open" @click="open(r)">{{ t(r.state.active ? 'ad.mbs.renew' : 'ad.mbs.open') }}</button>
                <button v-if="r.state.active" class="btn small" data-testid="mbs-stop" @click="stopping = r; opening = null; records = null; reason = ''">{{ t('ad.mbs.stop') }}</button>
                <button class="btn small" @click="showRecords(r)">{{ t('ad.mbs.records') }}</button></td>
            </tr>
            <tr v-if="list && !list.items.length"><td colspan="5" class="muted" style="text-align:center" data-testid="mbs-empty">{{ t('ad.mbs.empty') }}</td></tr>
          </tbody>
        </table>
      </div>
      <Pager v-if="list && list.total > 50" :total="list.total" :page="f.page" :size="50" @go="p => { f.page = p; void load() }" />
    </div>

    <div v-if="opening" class="sheet-mask side" @click.self="!busy && (opening = null)">
      <form class="sheet side" role="dialog" data-testid="mbs-open-form" @submit.prevent="confirmOpen">
        <div class="sheet-head row"><b class="grow">{{ t('ad.mbs.o_title', { store: opening.branch_name }) }}</b><button type="button" class="btn small" @click="opening = null">{{ t('close') }}</button></div>
        <div class="sheet-body stack mbs-form">
          <div v-if="siblings.length"><b class="small">{{ t('ad.mbs.o_also') }}</b>
            <label v-for="x in siblings" :key="x.branch_id" class="row" style="gap:6px"><input type="checkbox" :checked="o.ids.includes(x.branch_id)" @change="pickSibling(x.branch_id)" /> {{ x.branch_name }}
              <span class="small muted">{{ t('mbr.s.' + x.state.status) }}<template v-if="x.state.ends_at"> · {{ fmtDate(x.state.ends_at) }}</template></span></label></div>
          <label>{{ t('ad.mbs.o_kind') }}<select v-model="o.kind" data-testid="mbs-kind"><option value="paid">{{ t('mbr.k.paid') }}</option><option value="trial">{{ t('mbr.k.trial') }}</option><option value="gift">{{ t('mbr.k.gift') }}</option></select></label>
          <label>{{ t('ad.mbs.o_months') }}<select v-model.number="o.months" :disabled="!!o.until" data-testid="mbs-months"><option v-for="n in [1, 2, 3, 6, 12]" :key="n" :value="n">{{ t('ad.mbs.o_month_n', { n }) }}</option></select></label>
          <label>{{ t('ad.mbs.o_until') }}<input v-model="o.until" type="date" /></label>
          <p class="small muted" style="margin:0">{{ t('ad.mbs.o_from') }}</p>
          <label>{{ t('ad.mbs.o_pay') }}<input v-model="o.pay" maxlength="200" data-testid="mbs-pay" /></label>
          <label>{{ t('ad.mbs.o_note') }}<input v-model="o.note" maxlength="200" /></label>
        </div>
        <div class="sheet-foot"><button class="btn primary" :disabled="busy" data-testid="mbs-open-go">{{ t('ad.mbs.o_go') }}</button></div>
      </form>
    </div>
    <div v-if="stopping" class="sheet-mask side" @click.self="!busy && (stopping = null)">
      <form class="sheet side" role="dialog" data-testid="mbs-stop-form" @submit.prevent="confirmStop">
        <div class="sheet-head row"><b class="grow">{{ t('ad.mbs.s_title', { store: stopping.branch_name }) }}</b><button type="button" class="btn small" @click="stopping = null">{{ t('close') }}</button></div>
        <div class="sheet-body stack mbs-form"><label>{{ t('ad.mbs.s_reason') }}<textarea v-model="reason" rows="3" maxlength="300" required data-testid="mbs-stop-reason"></textarea></label></div>
        <div class="sheet-foot"><button class="btn bad" :disabled="busy || !reason.trim()" data-testid="mbs-stop-go">{{ t('ad.mbs.s_go') }}</button></div>
      </form>
    </div>
    <div v-if="records" class="sheet-mask side" @click.self="records = null">
      <div class="sheet side" role="dialog" data-testid="mbs-records">
        <div class="sheet-head row"><b class="grow">{{ t('ad.mbs.r_title', { store: records.row.branch_name }) }}</b><button class="btn small" @click="records = null">{{ t('close') }}</button></div>
        <div class="sheet-body stack">
          <div v-if="!records.items.length" class="small muted">{{ t('mbr.no_records') }}</div>
          <div v-for="r in records.items" :key="r.id" class="mbs-rec">
            <div class="row between"><b><span class="tag">{{ t('mbr.k.' + r.kind) }}</span> {{ fmtDate(r.starts_at) }} – {{ fmtDate(r.ends_at) }}</b><span class="small muted">{{ fmtDateTime(r.created_at) }}</span></div>
            <div class="small muted">{{ t('ad.mbs.r_by', { who: r.by || '—' }) }}<template v-if="r.pay_note"> · {{ t('ad.mbs.r_pay', { p: r.pay_note }) }}</template></div>
            <div v-if="r.note" class="small">{{ r.note }}</div>
            <div v-if="r.stopped_at" class="small bad">{{ t('mbr.stopped', { day: fmtDate(r.stopped_at), r: r.stop_reason ?? '' }) }}<template v-if="r.stopped_by"> · {{ r.stopped_by }}</template></div>
          </div>
        </div>
      </div>
    </div>

    <!-- not before the words are read: saved then, both were emptied -->
    <form v-if="list" class="card stack mbs-form" data-testid="mbs-settings" @submit.prevent="saveWords">
      <h2 style="margin:0">{{ t('ad.mbs.settings') }}</h2>
      <label>{{ t('ad.mbs.price_note') }}<textarea v-model="words.price_note" rows="3" maxlength="500" data-testid="mbs-price-note"></textarea></label>
      <label>{{ t('ad.mbs.wechat') }}<input v-model="words.wechat" maxlength="60" /></label>
      <div class="row" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="mbs-settings-save">{{ t('ad.mbs.save') }}</button>
        <span v-if="words.saved" class="small" style="color:var(--ok)">✓ {{ t('ad.mbs.saved') }}</span></div>
    </form>
  </div>
</template>

<style>
.stk-nums { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.mbs-num { display: grid; gap: 4px; padding: 12px 14px; text-align: start; font: inherit; cursor: pointer; border: 1px solid var(--line); }
.mbs-num.on { border-color: var(--brand); }
.mbs-num small { color: var(--muted); } .mbs-num b { font-size: 22px; }
.mbs-form label { display: grid; gap: 4px; }
.mbs-rec { border-top: 1px solid var(--line); padding-top: 8px; display: grid; gap: 2px; }
</style>
