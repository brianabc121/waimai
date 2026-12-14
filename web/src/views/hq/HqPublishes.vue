<script setup lang="ts">
// The hand-downs (docs/CHAIN_DESIGN.md §7.5, mockup 06 right): who handed
// down what, when, to how many stores; "明细" lists each store's line with
// the price before and after. A hand-down set for a time waits on top and
// can be called off; one that happened can go back to the version before
// ("退回上一版", the same preview drawer).
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { type HQPublishRecord } from '../../hqItems'
import HqPublishDrawer from './HqPublishDrawer.vue'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.items') && !session.user?.is_platform_admin)
const list = ref<HQPublishRecord[] | null>(null)
const cur = ref('PHP')
const error = ref(''), notice = ref('')
const open = ref<HQPublishRecord | null>(null)
async function load() {
  error.value = ''
  try {
    list.value = (await get<{ publishes: HQPublishRecord[] }>(`${base.value}/publishes`)).publishes
    cur.value = (await get<{ currency: string }>(`${base.value}/items`).catch(() => ({ currency: 'PHP' }))).currency
  } catch (e) { error.value = hqErr(e) }
}
onMounted(load)
async function detail(r: HQPublishRecord) {
  if (open.value?.id === r.id) { open.value = null; return }
  try { open.value = await get<HQPublishRecord>(`${base.value}/publishes/${r.id}`) } catch (e) { error.value = hqErr(e) }
}
const price = (x: Record<string, unknown> | null) => x && typeof x.price === 'number' ? money(x.price, cur.value) : '—'
const actionText = (a: string) => a === 'link' ? t('ls.pr.link') : t('ls.pb.a.' + a)
const pill: Record<string, string> = { scheduled: 'warn', done: 'ok', cancelled: 'plain', failed: 'bad' }
const when = (r: HQPublishRecord) => whenText(r.status === 'scheduled' ? r.run_at! : r.done_at ?? r.created_at)
const names = (r: HQPublishRecord) => r.names.length > 6 ? r.names.slice(0, 6).join('、') + '…' : r.names.join('、')
const skipped = (r: HQPublishRecord) => r.skipped.map(x => `${x.name}（${t('ls.pr.why.' + x.why)}）`).join('、')
// 在门店下架 / 上架 (docs/BULK_OFFSALE_DESIGN.md §6.3) are kept here too: at once, no prices
const isSale = (r: HQPublishRecord) => r.kind === 'store_off' || r.kind === 'store_on'
const saleText = (x: Record<string, unknown> | null) => x && typeof x.published === 'boolean' ? t(x.published ? 'ls.pr.sale.on' : 'ls.pr.sale.off') : '—'
const how = (r: HQPublishRecord) => isSale(r) ? t('ls.pr.kind.' + r.kind) : r.for_store ? t('ls.pr.new_store', { store: r.for_store }) : r.status === 'scheduled' ? t('ls.pb.go_at')
  : r.run_at ? t('ls.pr.at', { at: whenText(r.run_at) }) : t('ls.pr.now')

async function cancel(r: HQPublishRecord) {
  if (!window.confirm(t('ls.pr.cancel_q', { at: whenText(r.run_at!) }))) return
  try { await post(`${base.value}/publishes/${r.id}/cancel`, {}); notice.value = t('ls.pr.cancelled'); open.value = null; await load() } catch (e) { error.value = hqErr(e) }
}
const backing = ref(0)
function wentBack(msg: string) { backing.value = 0; open.value = null; notice.value = msg; void load() }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-publishes">
    <div class="ox-head"><div><h1>{{ t('ls.nav.publishes') }}</h1><p class="ox-sub">{{ t('ls.pr.sub') }}</p></div></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-publishes-notice">{{ notice }}</div>
    <section class="ox-panel">
      <p v-if="list && !list.length" class="muted">{{ t('ls.pr.empty') }}</p>
      <div v-for="r in list ?? []" :key="r.id" class="hq-rec" :class="r.status" :data-publish="r.id" :data-status="r.status">
        <div class="row wrap" style="gap:6px 12px">
          <b class="grow">{{ when(r) }} <small class="muted">{{ r.by }} · {{ how(r) }}</small>
            <span v-if="isSale(r)" class="ox-tag" :class="r.kind === 'store_off' ? 'brand' : 'gold'" data-testid="hq-rec-kind">{{ t('ls.pr.kind.' + r.kind) }}</span>
            <span v-if="r.rollback_of" class="ox-tag brand" data-testid="hq-rec-back-of">{{ t('ls.pr.back_of', { id: r.rollback_of }) }}</span></b>
          <span class="ox-pill" :class="pill[r.status]" data-testid="hq-rec-status">{{ t('ls.pr.st.' + r.status) }}</span>
        </div>
        <div class="small muted">{{ t(isSale(r) ? 'ls.pr.row_sale' : 'ls.pr.row', { items: r.items, stores: r.stores, lines: r.lines }) }}<template v-if="r.names.length"> · {{ t('ls.pr.goods', { names: names(r) }) }}</template></div>
        <div v-if="r.status === 'done' && r.skipped?.length" class="small hq-rec-note" data-testid="hq-rec-skipped">{{ t('ls.pr.skipped', { names: skipped(r) }) }}</div>
        <div v-if="r.status === 'failed' && r.note" class="small hq-rec-note bad" data-testid="hq-rec-failed">{{ r.note }}</div>
        <div v-if="r.status === 'scheduled' && r.note" class="small hq-rec-note bad" data-testid="hq-rec-retry">{{ t('ls.pr.retry', { at: whenText(r.run_at!), note: r.note }) }}</div>
        <div class="row wrap" style="gap:6px">
          <button v-if="r.status !== 'cancelled'" class="btn small" data-testid="hq-publish-detail" @click="detail(r)">{{ t('ls.pr.detail') }}</button>
          <button v-if="may && r.status === 'scheduled'" class="btn small" data-testid="hq-publish-cancel" @click="cancel(r)">{{ t('ls.pr.cancel') }}</button>
          <button v-if="may && r.can_go_back" class="btn small" data-testid="hq-publish-back" @click="backing = r.id">{{ t('ls.pr.back') }}</button>
        </div>
        <div v-if="open?.id === r.id" class="ox-scroll">
          <p v-if="open.plan && open.skipped?.length" class="small hq-rec-note" data-testid="hq-publish-skip">{{ t('ls.pr.skip_ahead', { names: skipped(open) }) }}</p>
          <p v-if="open.plan" class="small muted" data-testid="hq-publish-will">{{ t('ls.pr.will', { items: open.plan.items, stores: open.plan.stores, lines: open.plan.lines.filter(l => l.action !== 'currency').length }) }}</p>
          <table class="data" data-testid="hq-publish-lines">
            <thead><tr><th>{{ t('ls.pr.c.store') }}</th><th>{{ t('ls.pr.c.item') }}</th><th>{{ t('ls.pr.c.action') }}</th><th class="right">{{ t(isSale(open) ? 'ls.pr.c.sale' : 'ls.pr.c.price') }}</th></tr></thead>
            <tbody v-if="open.plan"><tr v-for="(l, i) in open.plan.lines.filter(l => l.action !== 'currency')" :key="i" :data-action="l.action">
              <td>{{ l.store }}</td><td>{{ l.item }}</td><td>{{ actionText(l.action) }}</td>
              <td class="right nowrap"><template v-if="l.old_price != null">{{ money(l.old_price, cur) }} → </template><b>{{ l.action === 'off' ? '—' : money(l.price, cur) }}</b></td>
            </tr></tbody>
            <tbody v-else><tr v-for="(l, i) in open.detail ?? []" :key="i" :data-action="l.action">
              <td>{{ l.store }}</td><td>{{ l.item }}</td><td>{{ actionText(l.action) }}</td>
              <td v-if="isSale(open)" class="right nowrap">{{ saleText(l.before) }} → <b>{{ saleText(l.after) }}</b></td>
              <td v-else class="right nowrap"><template v-if="l.before">{{ price(l.before) }} → </template><b>{{ l.action === 'off' ? '—' : price(l.after) }}</b></td>
            </tr></tbody>
          </table>
        </div>
      </div>
    </section>
    <HqPublishDrawer v-if="backing" :mid="hq.merchant_id" :item-ids="[]" :view="null" :back="backing" :cur="cur" @close="backing = 0" @done="wentBack" />
  </div>
  </div>
</template>

<style>
.hq-rec { display: grid; gap: 6px; padding: 12px 0; border-top: 1px solid #f0e6d8; }
.hq-rec:first-of-type { border-top: 0; padding-top: 0; }
.hq-rec > .row > .btn { justify-self: start; }
.hq-rec.scheduled { background: #fffaf0; margin: 0 -12px; padding-inline: 12px; }
.hq-rec.cancelled { color: var(--muted); }
.hq-rec .ox-tag { margin-inline-start: 8px; font-weight: 400; }
.hq-rec-note { color: #a15c07; }
.hq-rec-note.bad { color: #b42318; }
</style>
