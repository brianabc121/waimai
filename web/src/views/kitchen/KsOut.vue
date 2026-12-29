<script setup lang="ts">
// Packing and serving on the kitchen screen (K03, K04; docs/HANDOFF_CHECK_DESIGN.md):
// every line ticked and the bags counted before 确认打包, the bag's ticket
// typed before it goes to a rider, a table's goods carried out. The second
// batch of docs/KITCHEN_SCREEN_DESIGN.md makes this the 出餐屏 (§10).
import { computed, reactive } from 'vue'
import { both, t, whenText } from '../../i18n'
import { seqText } from '../../seq'
import { runTag } from '../../runTag'
import { addons } from '../../addon'
import { backHint, backTag, madeBefore } from '../../kitchenBack'
import { orderNoteText } from '../../notes'
import { savedRows } from '../../itemRows'
import { kitchenWords } from '../../itemWords'
import { post } from '../../api'
import { useHandoffCheck } from '../../handoffStaff'
import HandoffCheckSheet from '../HandoffCheckSheet.vue'
import ItemRows from '../ItemRows.vue'
import type { Order, OrderItem } from '../../types'
import { liveLines } from '../../kitchenScreen'

const props = defineProps<{ orders: Order[]; tab: 'pack' | 'serve'; run: (fn: () => Promise<unknown>) => Promise<void>; never: boolean }>()

const dine = (o: Order) => o.service_type === 'dine_in'
const live = liveLines
const packing = computed(() => props.orders.filter(o => o.acceptance_status === 'accepted' && !dine(o) && o.packing_status !== 'none'))
const toServe = (o: Order) => live(o).filter(i => i.prep_status === 'ready')
const serving = computed(() => props.orders.filter(o => o.acceptance_status === 'accepted' && dine(o) && toServe(o).length > 0))
const missing = (o: Order) => live(o).filter(i => i.prep_status !== 'ready')
const addedTo = (o: Order) => !dine(o) && addons(o).length > 0
const kRows = (it: OrderItem) => savedRows(it, kitchenWords())

// the packer's ticks and bags, tied to the manifest version: any change to the order clears them
const checks = reactive<Record<number, { manifest: number; ticked: Set<number>; bags: number }>>({})
function check(o: Order) {
  const c = checks[o.id]
  if (!c || c.manifest !== o.manifest_version) checks[o.id] = { manifest: o.manifest_version, ticked: new Set(), bags: 1 }
  return checks[o.id]
}
function tick(o: Order, it: OrderItem) {
  const c = check(o)
  if (c.ticked.has(it.id)) c.ticked.delete(it.id); else c.ticked.add(it.id)
}
const allTicked = (o: Order) => live(o).every(i => check(o).ticked.has(i.id))
const pack = (o: Order) => props.run(() => post(`/kitchen/orders/${o.id}/pack?via=board`, { bags: check(o).bags, manifest_version: o.manifest_version }))
const serve = (it: OrderItem) => props.run(() => post(`/merchant/bill-items/${it.id}/serve`))
// a delivery to its rider: the bag's ticket first (docs/HANDOFF_CHECK_DESIGN.md §6.1)
const hc = useHandoffCheck()
const handoff = (o: Order) => props.run(() => hc.withCheck({ title: t('hc.sh.hand_t', { name: o.delivery?.rider_name ?? '' }), go: t('handoff_rider') },
  d => post(`/merchant/orders/${o.id}/handoff`, d[o.id] ? { check_digits: d[o.id] } : {})))
// ticks of orders that left the screen are forgotten
defineExpose({ forget(ids: Set<number>) { for (const id of Object.keys(checks)) if (!ids.has(Number(id))) delete checks[Number(id)] } })
</script>

<template>
  <div class="ks-out ox warm">
    <template v-if="tab === 'serve'">
      <div v-if="serving.length === 0 && !never" class="card muted ox-empty">{{ t('kitchen_empty') }}</div>
      <div class="cols">
        <div v-for="o in serving" :key="o.id" class="card stack">
          <div class="row between"><h2><span v-if="o.day_seq" data-testid="k-seq">{{ seqText(o) }} · </span>{{ t('table') }} {{ o.table_name }}</h2><span class="small muted">{{ o.public_no }}</span></div>
          <div v-for="it in toServe(o)" :key="it.id" class="kline ready" :data-name="it.name">
            <div class="grow">
              <div class="kname"><span v-if="it.rush_at" class="tag bad krush">{{ t('dd.k.rush') }}</span>{{ it.qty }} × {{ both(it.name, it.name_en) }}<span v-if="it.base_name" class="small muted" style="font-weight:400">（{{ it.base_name }}）</span></div>
              <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
              <ItemRows :rows="kRows(it)" size="lg" data-testid="line-notes" />
            </div>
            <button class="btn small ok" data-act="serve" @click="serve(it)">{{ t('serve') }}</button>
          </div>
        </div>
      </div>
    </template>
    <template v-else>
      <div v-if="packing.length === 0 && !never" class="card muted ox-empty">{{ t('kitchen_empty') }}</div>
      <div class="cols">
        <div v-for="o in packing" :key="o.id" class="card stack" :class="{ kback: !!o.sent_back }" :data-k-order="o.public_no">
          <div class="row between">
            <h2><b v-if="o.day_seq" class="kseq" data-testid="k-seq">{{ seqText(o) }}</b><span :class="{ ksub: o.day_seq }">{{ o.public_no }}</span> <span class="tag brand">{{ t(o.service_type) }}</span> <span v-if="runTag(o)" class="tag warn" data-testid="k-run">{{ runTag(o) }}</span>
              <span v-if="o.sent_back" class="tag kbacktag" data-testid="k-back">↩ {{ backTag(o) }}</span>
              <span v-if="o.swap?.mode === 'remake'" class="tag bad" style="margin-inline-start:4px" data-testid="k-remake">{{ t('jj.k.remake') }}</span>
              <span v-if="o.scheduled_for" class="tag info" style="margin-inline-start:4px">{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</span></h2>
            <span class="tag" :class="{ ok: o.packing_status === 'packed', warn: o.packing_status === 'ready_to_pack' }">{{ t('p.' + o.packing_status) }}</span>
          </div>
          <div v-if="o.sent_back" class="kbackhint" data-testid="k-back-hint">{{ backHint(o) }}</div>
          <div v-if="orderNoteText(o) || o.note_change" class="banner warn small" data-testid="kds-order-note">{{ t('order_note') }}: {{ orderNoteText(o) || t('oe.k.note_none') }}<template v-if="o.note_change"> <span class="tag bad" data-testid="kds-note-changed">{{ t('oe.k.note_changed') }}</span><span v-if="o.note_change.from" class="kwas"> {{ t('oe.k.note_was') }}: <s>{{ o.note_change.from }}</s></span></template></div>
          <div v-if="addedTo(o) && o.bags && o.packing_status !== 'packed'" class="banner warn small" data-testid="k-repack">{{ t('ao.p.repack') }} · {{ t('bags') }} {{ o.bags }}</div>
          <template v-if="o.packing_status === 'waiting_items'">
            <div v-for="it in live(o)" :key="it.id" class="row between" :class="{ muted: it.prep_status === 'ready' }">
              <span>{{ it.qty }} × {{ both(it.name, it.name_en) }}</span>
              <span class="tag" :class="it.prep_status === 'ready' ? 'ok' : 'bad'">{{ it.prep_status === 'ready' ? t('i.ready') : madeBefore(o, it) ? t('kb.made') : t('missing') }}</span>
            </div>
            <div class="banner warn small">{{ t('missing') }}: {{ missing(o).map(i => i.name).join('、') }}</div>
          </template>
          <template v-else-if="o.packing_status === 'ready_to_pack'">
            <label v-for="it in live(o)" :key="it.id" class="check top">
              <input type="checkbox" :checked="check(o).ticked.has(it.id)" @change="tick(o, it)" />
              <div><b>{{ it.qty }} × {{ both(it.name, it.name_en) }}</b> <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
                <ItemRows :rows="kRows(it)" size="lg" data-testid="line-notes" /></div>
            </label>
            <div class="row between"><span>{{ t('bags') }}</span>
              <span class="stepper"><button @click="check(o).bags = Math.max(1, check(o).bags - 1)">−</button><b>{{ check(o).bags }}</b><button class="fill" @click="check(o).bags++">+</button></span></div>
            <button class="btn primary block" :disabled="!allTicked(o)" data-act="pack" @click="pack(o)">{{ allTicked(o) ? t('confirm_pack') : t('check_all') }}</button>
          </template>
          <template v-else>
            <div class="row between"><span class="muted">{{ t('bags') }}</span><b>{{ o.bags }}</b></div>
            <template v-if="o.service_type === 'pickup'">
              <div class="row between"><span class="muted">{{ t('sq.seq') }}</span><b style="font-size:22px" data-testid="k-pickup-seq">{{ seqText(o) || '—' }}</b></div>
              <button class="btn primary block" data-act="handoff" @click="handoff(o)">{{ t('handoff_customer') }}</button>
            </template>
            <template v-else>
              <div class="row between"><span class="muted">{{ t('rider') }}</span><b>{{ o.delivery?.rider_name ?? '—' }}</b></div>
              <button class="btn primary block" :disabled="!o.delivery" data-testid="k-handoff" @click="handoff(o)">{{ t('handoff_rider') }}</button>
            </template>
          </template>
        </div>
      </div>
    </template>
    <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />
  </div>
</template>

<style scoped>
.ks-out { height: 100%; overflow-y: auto; padding: 12px; background: transparent; }
.ks-out .cols > .card { background: #fff; }
.ks-out .cols > .card h2 { font-size: 18px; color: #2f1810; }
.kseq { font-size: 1.45em; margin-inline-end: 8px; }
.ksub { font-size: .8em; font-weight: 600; opacity: .85; }
.kline { display: flex; align-items: center; gap: 8px; padding: 8px 10px; border-radius: 8px; background: #f7f1e7; border-inline-start: 5px solid var(--line); }
.kline.ready { border-inline-start-color: var(--ok); background: var(--ok-soft); }
.kname { font-size: 17px; font-weight: 700; }
.krush { margin-inline-end: 4px; vertical-align: middle; }
.check.top { align-items: flex-start; }
.ks-out .cols > .card.kback { border: 3px solid #6d28d9; }
.tag.kbacktag { background: #6d28d9; border-color: #6d28d9; color: #fff; font-weight: 700; }
.kbackhint { padding: 9px 12px; border-radius: 8px; background: #f1eafd; color: #4c1d95; font-size: 14.5px; font-weight: 650; line-height: 1.45; }
</style>
