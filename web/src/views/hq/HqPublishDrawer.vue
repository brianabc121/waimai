<script setup lang="ts">
// Handing goods down (docs/CHAIN_DESIGN.md §7.2, §7.5, Q9, Q10, mockup 06):
// first what each store will get, store by store; a store's own price stays
// unless the boss overrides it here, the price is locked now, or it falls
// outside the new range. Then "立即下发" writes it at every store at once and
// keeps a record. Orders already placed keep their prices.
import { computed, onMounted, ref } from 'vue'
import { newKey, post } from '../../api'
import { money, t } from '../../i18n'
import { hqErr } from '../../hqMenu'
import { type HQChange, type HQItemsView, type HQPublished, type HQPublishLine, type HQPublishPlan } from '../../hqItems'
import { mark, markColor } from '../../hq'

const props = defineProps<{ mid: number; itemIds: number[]; view: HQItemsView | null }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()
const cur = computed(() => props.view?.currency ?? 'PHP')
const plan = ref<HQPublishPlan | null>(null)
const error = ref(''), busy = ref(false)
const over = ref<Set<string>>(new Set())
const key = (item: number, branch: number) => `${item}:${branch}`
const overrides = () => [...over.value].map(k => { const [i, b] = k.split(':').map(Number); return { item_id: i, branch_id: b } })

async function load() {
  error.value = ''
  try { plan.value = await post<HQPublishPlan>(`/hq/${props.mid}/publish/preview`, { item_ids: props.itemIds, overrides: overrides() }) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

// every store's own price in the picked goods, for "这次覆盖门店改过的价"
const owned = computed(() => (props.view?.items ?? []).filter(it => !props.itemIds.length || props.itemIds.includes(it.id))
  .flatMap(it => it.stores.filter(s => s.now && !s.now.archived && s.now.local_price != null).map(s => key(it.id, s.branch_id))))
const allOver = computed(() => owned.value.length > 0 && owned.value.every(k => over.value.has(k)))
function setAll(on: boolean) { over.value = on ? new Set(owned.value) : new Set(); void load() }
function toggle(l: HQPublishLine) {
  const s = new Set(over.value), k = key(l.item_id, l.branch_id)
  s.has(k) ? s.delete(k) : s.add(k)
  over.value = s; void load()
}
const choosable = (l: HQPublishLine) => l.local != null && (l.local_next === 'keep' || l.local_next === 'override')
const storeOver = (ls: HQPublishLine[]) => ls.filter(choosable).length > 0 && ls.filter(choosable).every(l => l.local_next === 'override')
function toggleStore(ls: HQPublishLine[]) {
  const on = !storeOver(ls), s = new Set(over.value)
  for (const l of ls.filter(choosable)) on ? s.add(key(l.item_id, l.branch_id)) : s.delete(key(l.item_id, l.branch_id))
  over.value = s; void load()
}

// the lines store by store, and the four numbers on top
const stores = computed(() => {
  const out: { id: number; name: string; lines: HQPublishLine[] }[] = []
  for (const l of plan.value?.lines ?? []) {
    let s = out.find(x => x.id === l.branch_id)
    if (!s) out.push(s = { id: l.branch_id, name: l.store, lines: [] })
    s.lines.push(l)
  }
  return out
})
const changed = computed(() => new Set((plan.value?.lines ?? []).filter(l => l.action !== 'currency').map(l => l.branch_id)).size)
const added = computed(() => (plan.value?.lines ?? []).filter(l => l.action === 'add' || l.action === 'link').length)
const real = (ls: HQPublishLine[]) => ls.filter(l => l.action !== 'currency').length

function actionText(l: HQPublishLine) {
  return l.action === 'link' ? t('ls.pb.a.link', { name: l.link_name ?? '' }) : t('ls.pb.a.' + l.action)
}
function changeText(c: HQChange) {
  const label = t('ls.pb.f.' + c.field)
  if (c.field === 'price' || c.field === 'plan_price') return null
  if (c.field === 'name' || c.field === 'code' || c.field === 'name_en') return `${label}: ${c.from || '—'} → ${c.to || '—'}`
  if (c.field === 'category') return `${label} → ${c.to}`
  return label
}
const priceChange = (l: HQPublishLine) => l.changes.find(c => c.field === 'price' || c.field === 'plan_price') ?? null

async function go() {
  busy.value = true; error.value = ''
  try {
    const r = await post<HQPublished>(`/hq/${props.mid}/publish`, { item_ids: props.itemIds, overrides: overrides() }, { 'Idempotency-Key': newKey() })
    emit('done', t('ls.pb.done', { lines: r.lines, stores: r.stores }))
  } catch (e) { error.value = hqErr(e) }
  busy.value = false
}
const nothing = computed(() => plan.value && !plan.value.lines.some(l => l.action !== 'currency'))
</script>

<template>
  <div class="ckdesk-mask" data-testid="hq-publish-drawer" @click.self="emit('close')">
    <aside class="ckdesk hq-drawer hq-pub">
      <div class="row between ckdesk-h"><span><b>{{ t('ls.pb.title') }}</b>
        <small v-if="plan" class="muted hq-pub-sub">{{ t('ls.pb.sub', { items: plan.items, stores: plan.stores }) }}</small></span>
        <button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="stack hq-form">
        <div v-if="error" class="banner bad" data-testid="hq-publish-error">{{ error }}</div>
        <template v-if="plan">
          <div v-if="nothing" class="banner ok" data-testid="hq-publish-nothing">{{ t('ls.pb.nothing') }}</div>
          <div class="hq-pk">
            <div><small>{{ t('ls.pb.k.change') }}</small><b data-testid="hq-pk-change">{{ changed }}</b><small>{{ t('ls.pb.k.change_d', { n: changed }) }}</small></div>
            <div><small>{{ t('ls.pb.k.add') }}</small><b data-testid="hq-pk-add">{{ added }}</b></div>
            <div><small><i class="dot gold"></i>{{ t('ls.pb.k.kept') }}</small><b data-testid="hq-pk-kept">{{ plan.kept }}</b><small>{{ t('ls.pb.k.kept_d') }}</small></div>
            <div><small><i class="dot red"></i>{{ t('ls.pb.k.reset') }}</small><b data-testid="hq-pk-reset">{{ plan.reset }}</b><small>{{ t('ls.pb.k.reset_d') }}</small></div>
          </div>
          <section v-for="s in stores" :key="s.id" class="hq-ps" :data-store="s.id">
            <div class="hq-ps-h"><span class="mk" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span><b>{{ s.name }}</b>
              <small class="muted grow">{{ real(s.lines) ? t('ls.pb.n_changes', { n: real(s.lines) }) : '' }}</small>
              <label v-if="s.lines.some(choosable)" class="opt small"><input type="checkbox" :checked="storeOver(s.lines)" data-testid="hq-pub-store-over" @change="toggleStore(s.lines)" />{{ t('ls.pb.override') }}</label></div>
            <div v-for="l in s.lines" :key="l.item_id" class="hq-pl" :class="{ keep: l.local_next === 'keep', reset: l.local_next === 'locked' || l.local_next === 'range', muted: l.action === 'currency' }"
              :data-item="l.item_id" :data-action="l.action">
              <span class="nm">{{ l.item }}</span>
              <span class="act">{{ actionText(l) }}</span>
              <span class="grow what">
                <template v-if="l.action !== 'currency' && l.action !== 'off'">
                  <template v-if="l.old_price != null && l.old_price !== l.price"><s>{{ money(l.old_price, cur) }}</s> → </template>
                  <b>{{ money(l.price, cur) }}</b>
                  <small v-if="l.plan_name" class="muted"> · {{ l.plan_name }}</small>
                  <small v-if="priceChange(l)?.field === 'plan_price' || (l.local_next === 'keep' && priceChange(l))" class="muted"> · {{ t('ls.pb.plan_note', { from: money(Number(priceChange(l)!.from), cur), to: money(l.plan_price, cur) }) }}</small>
                </template>
                <small v-for="c in l.changes.map(changeText).filter(Boolean)" :key="String(c)" class="chg">{{ c }}</small>
              </span>
              <span v-if="l.local_next" class="ox-tag" :class="l.local_next === 'keep' ? 'gold' : 'brand'" data-testid="hq-pub-local">
                {{ l.local_next === 'keep' ? t('ls.pb.keep') + ' ' + money(l.local!, cur) : t('ls.pb.next.' + l.local_next) }}</span>
              <label v-if="choosable(l)" class="opt small"><input type="checkbox" :checked="l.local_next === 'override'" data-testid="hq-pub-over" @change="toggle(l)" />{{ t('ls.pb.next.override') }}</label>
            </div>
          </section>
          <section v-if="!nothing" class="hq-ps hq-when">
            <label v-if="owned.length" class="opt"><input type="checkbox" :checked="allOver" data-testid="hq-pub-over-all" @change="setAll(!allOver)" /><b>{{ t('ls.pb.override_all') }}</b>
              <small class="muted">（{{ t('ls.pb.override_hint') }}）</small></label>
            <p class="small muted">{{ t('ls.pb.orders_note') }}</p>
          </section>
        </template>
        <div v-else-if="!error" class="muted">…</div>
      </div>
      <div class="hq-pub-f">
        <small class="muted grow">{{ t('ls.pb.footer') }}</small>
        <button class="btn" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy || !plan || !!nothing" data-testid="hq-publish-go" @click="go">{{ t('ls.pb.go') }}</button>
      </div>
    </aside>
  </div>
</template>

<style>
.ckdesk.hq-pub { width: min(820px, 100vw); display: flex; flex-direction: column; }
.hq-pub .hq-form { flex: 1; }
.hq-pub-sub { margin-inline-start: 10px; }
.hq-pk { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
.hq-pk > div { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 2px; min-width: 0; }
.hq-pk b { font-size: 24px; color: #2f1810; }
.hq-pk small { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.hq-pk .dot { display: inline-block; width: 7px; height: 7px; border-radius: 50%; margin-inline-end: 5px; vertical-align: middle; }
.hq-pk .dot.gold { background: #c58a1a; } .hq-pk .dot.red { background: #b42318; }
@media (max-width: 640px) { .hq-pk { grid-template-columns: 1fr 1fr; } }
.hq-ps { background: #fff; border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.hq-ps-h { display: flex; align-items: center; gap: 10px; padding: 9px 12px; background: #fbf3e6; flex-wrap: wrap; }
.hq-ps-h .mk { width: 24px; height: 24px; font-size: 11px; border-radius: 6px; }
.hq-pl { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 12px; padding: 9px 12px; border-top: 1px solid #f3ebdf; font-size: 14px; font-weight: 400; }
.hq-pl.keep { background: #fffaf0; } .hq-pl.reset { background: #fff6f4; } .hq-pl.muted { color: var(--muted); }
.hq-pl .nm { min-width: 110px; font-weight: 600; color: #2f1810; }
.hq-pl .act { color: var(--muted); min-width: 60px; }
.hq-pl .what { min-width: 0; overflow-wrap: anywhere; }
.hq-pl .what s { color: var(--muted); }
.hq-pl .chg { display: inline-block; margin-inline-start: 8px; color: #6f5a4b; }
.hq-when { padding: 12px; display: grid; gap: 6px; }
.hq-when p { margin: 0; }
.hq-pub-f { display: flex; align-items: center; gap: 10px; padding: 12px 16px; border-top: 1px solid var(--line); background: #fffdf9; position: sticky; bottom: 0; }
.hq-pub-f .grow { flex: 1; }
</style>
