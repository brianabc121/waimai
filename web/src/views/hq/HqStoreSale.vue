<script setup lang="ts">
// 在门店下架 / 在门店上架 (docs/BULK_OFFSALE_DESIGN.md §6.3, mockup 07): the
// goods picked, which stores (every store, or stores and store groups), each
// store's goods as they are now, and how many store goods it changes. At once,
// no hand-down; kept in the records.
import { computed, ref } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { hqErr } from '../../hqMenu'
import { type HQItem, type HQItemsView } from '../../hqItems'

const props = defineProps<{ mid: number; view: HQItemsView; items: HQItem[]; on: boolean }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()
const all = ref(true)
const groups = ref<Set<number>>(new Set())
const stores = ref<Set<number>>(new Set())
const error = ref(''), busy = ref(false)
function flipGroup(id: number) { const s = new Set(groups.value); s.has(id) ? s.delete(id) : s.add(id); groups.value = s }
function flipStore(id: number) { const s = new Set(stores.value); s.has(id) ? s.delete(id) : s.add(id); stores.value = s }

// the stores it reaches: every store, or the ones picked and their groups'
const reach = computed(() => props.view.stores.filter(s => all.value || stores.value.has(s.id) || s.groups.some(g => groups.value.has(g))))
// each store's copies of the goods picked, as they are now
function now(storeID: number) {
  const out = { on: 0, sold: 0, store_off: 0, hq_off: 0 }
  for (const it of props.items) {
    const c = it.stores.find(s => s.branch_id === storeID)?.now
    if (!c || c.archived) continue
    if (c.hq_off) out.hq_off++
    else if (!c.published) out.store_off++
    else if (c.sold_out) out.sold++
    else out.on++
  }
  return out
}
function nowText(storeID: number) {
  const n = now(storeID)
  const parts = (['on', 'sold', 'store_off', 'hq_off'] as const).filter(k => n[k]).map(k => t('ls.so.st.' + k, { n: n[k] }))
  return parts.length ? parts.join(' · ') : t('ls.so.st.none')
}
// what it changes: off sale, the copies not off sale by HQ yet; back, the ones that are
const changes = computed(() => {
  let n = 0, s = 0
  for (const st of reach.value) {
    const x = now(st.id), k = props.on ? x.hq_off : x.on + x.sold + x.store_off
    if (k) { n += k; s++ }
  }
  return { n, s }
})

async function go() {
  if (!reach.value.length) { error.value = t('ls.so.e.stores'); return }
  busy.value = true; error.value = ''
  try {
    const r = await post<{ changed: number; stores: number }>(`/hq/${props.mid}/items/${props.on ? 'store-on' : 'store-off'}`, {
      item_ids: props.items.map(it => it.id),
      scope: all.value ? { all: true } : { groups: [...groups.value], stores: [...stores.value] },
    })
    emit('done', r.changed ? t(props.on ? 'ls.so.done_on' : 'ls.so.done_off', { n: r.changed, s: r.stores }) : t('ls.so.done_same'))
  } catch (e) { error.value = hqErr(e) }
  busy.value = false
}
const code = (it: HQItem) => [it.code, it.name].filter(Boolean).join(' ')
</script>

<template>
  <div class="sheet-mask" data-testid="hq-store-sale" @click.self="emit('close')">
    <div class="sheet center warm hq-so">
      <div class="sheet-head row"><h2 class="grow">{{ t(on ? 'ls.so.title_on' : 'ls.so.title_off', { n: items.length }) }}</h2>
        <button class="btn small" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div><b>{{ t('ls.so.goods') }}</b>
          <div class="hq-so-goods"><span v-for="it in items" :key="it.id" class="ox-tag">{{ code(it) }}</span></div></div>
        <div><b>{{ t(on ? 'ls.so.where_on' : 'ls.so.where_off') }}</b>
          <label class="opt hq-so-r"><input v-model="all" type="radio" :value="true" data-testid="hq-so-all" />{{ t('ls.so.all', { n: view.stores.length }) }}</label>
          <label class="opt hq-so-r"><input v-model="all" type="radio" :value="false" data-testid="hq-so-pick" />{{ t('ls.so.pick') }}</label>
          <div v-if="!all" class="hq-so-pickbox">
            <template v-if="view.groups.length">
              <small class="muted">{{ t('ls.so.groups') }}</small>
              <div class="hq-so-grid">
                <label v-for="g in view.groups" :key="g.id" class="opt" :data-group="g.id"><input type="checkbox" :checked="groups.has(g.id)" @change="flipGroup(g.id)" />{{ g.name }}</label>
              </div>
            </template>
            <div class="hq-so-grid">
              <label v-for="s in view.stores" :key="s.id" class="opt" :data-store="s.id">
                <input type="checkbox" :checked="stores.has(s.id) || s.groups.some(g => groups.has(g))" :disabled="s.groups.some(g => groups.has(g))" @change="flipStore(s.id)" />
                <span>{{ s.name }} <small class="muted" data-testid="hq-so-now">{{ nowText(s.id) }}</small></span></label>
            </div>
          </div>
        </div>
        <ul class="hq-so-note">
          <template v-if="!on"><li>{{ t('ls.so.off1') }}</li><li>{{ t('ls.so.off2') }}</li><li>{{ t('ls.so.off3') }}</li><li>{{ t('ls.so.off4') }}</li></template>
          <li v-else>{{ t('ls.so.on1') }}</li>
        </ul>
        <p class="small muted" data-testid="hq-so-count">{{ changes.n ? t('ls.so.count', { s: changes.s, n: changes.n }) : t('ls.so.count_none') }}</p>
      </div>
      <div class="sheet-foot row">
        <span class="grow"></span>
        <button class="btn" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy || !reach.length" data-testid="hq-so-go" @click="go">{{ t(on ? 'ls.so.go_on' : 'ls.so.go_off') }}</button>
      </div>
    </div>
  </div>
</template>

<style>
.hq-so { max-width: 700px; width: 100%; }
.hq-so .stack > div > b { display: block; margin-bottom: 6px; color: #2f1810; }
.hq-so-goods { display: flex; flex-wrap: wrap; gap: 6px; }
.hq-so-r { display: flex; align-items: center; gap: 8px; padding: 4px 0; }
.hq-so-pickbox { display: grid; gap: 6px; padding: 4px 0 0 26px; }
.hq-so-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px 16px; }
.hq-so-grid .opt { display: flex; align-items: flex-start; gap: 8px; }
.hq-so-grid .opt small { margin-inline-start: 4px; }
@media (max-width: 560px) { .hq-so-grid { grid-template-columns: 1fr; } }
.hq-so-note { margin: 0; padding: 10px 14px 10px 28px; background: #eef3fd; color: #2556a8; border-radius: 10px; font-size: 13.5px; display: grid; gap: 3px; }
.hq-so .sheet-foot { gap: 10px; }
</style>
