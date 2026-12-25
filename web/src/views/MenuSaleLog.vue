<script setup lang="ts">
// 上下架记录 (docs/BULK_OFFSALE_DESIGN.md §12, brian 2026-12-14): every time
// one of the store's goods went on or off sale, sold out or was deleted (the
// newest 5000 lines, however old), who did it and from where; the goods
// as they are now. Tick the goods changed lately and put them on or off sale
// at once: the same bulk call as the goods list, skipped ones told why.
import { computed, onMounted, ref, watch } from 'vue'
import { get, post } from '../api'
import { t, whenText } from '../i18n'
import { hqErr } from '../hqMenu'
import { latest as newest } from '../retry'
import { BULK_MAX, bulkResultText, bulkWhyText, type BulkAction, type BulkResult } from '../menuPage'

const props = defineProps<{ base: string }>()
const emit = defineEmits<{ changed: []; deleted: [] }>()

interface Row {
  id: number; at: string; change: string; via: string; by: string; by_platform: boolean
  item_id: number; code: string; name: string; category: string; image_url: string
  published: boolean; sold_out: boolean; archived: boolean; hq: boolean; hq_off: boolean; must_sell: boolean
}
interface Log { rows: Row[]; total: number; page: number; pages: number; max: number }

const q = ref('')
const change = ref<'' | 'on' | 'off' | 'sold' | 'deleted'>('')
const latest = ref(false)
const page = ref(1)
const log = ref<Log | null>(null)
const error = ref('')
const busy = ref(false)

// only the answer to the last ask is shown (a slower search before a
// filter does not come back over it), and a load that works clears the
// red line of one that failed (review 5b80f72 F04-3)
const turn = newest()
async function load() {
  const mine = turn.next()
  const p = new URLSearchParams({ page: String(page.value) })
  if (q.value.trim()) p.set('q', q.value.trim())
  if (change.value) p.set('change', change.value)
  if (latest.value) p.set('latest', '1')
  try {
    const got = await get<Log>(`${props.base}/items/sale-log?${p}`)
    if (!mine()) return
    log.value = got
    error.value = ''
  } catch (e) { if (mine()) error.value = hqErr(e) }
}
onMounted(load)
let timer = 0
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(() => { page.value = 1; void load() }, 300) })
watch([change, latest], () => { page.value = 1; void load() })
watch(page, () => void load())

// ticked goods (not lines): a good on several lines is one good; picks stay
// across pages and filters, like the goods list
const picked = ref<Set<number>>(new Set())
const pickable = computed(() => (log.value?.rows ?? []).filter(r => !r.archived))
const pageItems = computed(() => [...new Set(pickable.value.map(r => r.item_id))])
const allPicked = computed(() => pageItems.value.length > 0 && pageItems.value.every(id => picked.value.has(id)))
function toggle(id: number) { const s = new Set(picked.value); s.has(id) ? s.delete(id) : s.add(id); picked.value = s }
function togglePage() {
  const s = new Set(picked.value)
  if (allPicked.value) pageItems.value.forEach(id => s.delete(id)); else pageItems.value.forEach(id => s.add(id))
  picked.value = s
}
// the goods as last seen, for picks on other pages
const seen = new Map<number, Row>()
watch(log, l => { for (const r of l?.rows ?? []) seen.set(r.item_id, r) })
const pickedRows = computed(() => [...picked.value].map(id => seen.get(id)).filter((r): r is Row => !!r))
// what the server will skip, told before the button (§4.2)
const offPicked = computed(() => pickedRows.value.filter(r => r.hq_off).length)
const mustPicked = computed(() => pickedRows.value.filter(r => r.must_sell && r.hq && r.published && !r.hq_off))
const namesOf = (xs: Row[]) => xs.slice(0, 3).map(r => [r.code, r.name].filter(Boolean).join(' ')).join('、') + (xs.length > 3 ? t('mx.and_more', { n: xs.length }) : '')

const result = ref<BulkResult | null>(null)
async function bulk(action: BulkAction) {
  const ids = [...picked.value]
  if (!ids.length || busy.value) return
  if (ids.length > BULK_MAX) { error.value = t('mx.pick_max', { n: BULK_MAX }); return }
  error.value = ''; result.value = null; busy.value = true
  try {
    const r = await post<BulkResult>(`${props.base}/items/bulk`, { ids, action })
    result.value = r
    picked.value = new Set(r.skipped.map(x => x.id))
    page.value === 1 ? await load() : (page.value = 1)
    emit('changed')
  } catch (e) { error.value = hqErr(e) } finally { busy.value = false }
}

const changeText = (c: string) => t('mx.sl.c.' + c)
const changeTone = (c: string) => ({ on: 'ok', new_on: 'ok', in_stock: 'ok', restore: 'info', off: 'plain', new_off: 'plain', sold_out: 'warn', delete: 'bad' } as Record<string, string>)[c] ?? 'plain'
const viaText = (v: string) => v ? t('mx.sl.v.' + v) : t('mx.sl.system')
const whoText = (r: Row) => r.by_platform ? t('mx.sl.platform') : r.by || (r.via ? '—' : t('mx.sl.system'))
const nowText = (r: Row) => r.archived ? t('mx.sl.deleted') : r.sold_out ? t('sold_out') : r.published ? t('mx.st_on') : t('mx.st_draft')
const nowTone = (r: Row) => r.archived ? 'bad' : r.sold_out ? 'warn' : r.published ? 'ok' : 'plain'
</script>

<template>
  <section class="ox sl" data-testid="sale-log">
    <p class="ox-tip sl-tip" data-testid="sale-log-tip">{{ t('mx.sl.tip', { max: log?.max ?? 5000 }) }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <label class="ox-search"><input v-model="q" :placeholder="t('mx.search')" data-testid="sale-log-search" /></label>
      <select v-model="change" data-testid="sale-log-change">
        <option value="">{{ t('mx.sl.ch_all') }}</option><option value="on">{{ t('mx.sl.ch_on') }}</option><option value="off">{{ t('mx.sl.ch_off') }}</option>
        <option value="sold">{{ t('mx.sl.ch_sold') }}</option><option value="deleted">{{ t('mx.sl.ch_deleted') }}</option>
      </select>
      <label class="sl-latest"><input v-model="latest" type="checkbox" data-testid="sale-log-latest" /> {{ t('mx.sl.latest') }}</label>
      <span class="grow"></span>
      <button class="btn small" data-testid="sale-log-refresh" @click="load">{{ t('mx.sl.refresh') }}</button>
    </div>

    <div v-if="result" class="banner sl-result" :class="result.skipped.length ? 'warn' : 'ok'" data-testid="sale-log-result">
      <div><b>{{ bulkResultText(result) }}</b>
        <ul v-if="result.skipped.length" class="sl-skips">
          <li v-for="x in result.skipped.slice(0, 5)" :key="x.id" :data-why="x.why"><b>{{ [x.code, x.name].filter(Boolean).join(' ') || '#' + x.id }}</b> —— {{ bulkWhyText(x) }}</li>
          <li v-if="result.skipped.length > 5" class="muted">{{ t('mx.more_n', { n: result.skipped.length - 5 }) }}</li>
        </ul></div>
      <span class="grow"></span>
      <button class="sl-x" :aria-label="t('close')" @click="result = null">×</button>
    </div>

    <div v-if="picked.size" class="sl-bulk" data-testid="sale-log-bulk">
      <div class="sl-bulk-row">
        <b data-testid="sale-log-picked">{{ t('mx.picked', { n: picked.size }) }}</b>
        <button class="btn small primary" data-act="publish" :disabled="busy" @click="bulk('publish')">{{ t('mx.bulk_publish') }}</button>
        <button class="btn small" data-act="unpublish" :disabled="busy" @click="bulk('unpublish')">{{ t('mx.bulk_draft') }}</button>
        <span class="grow"></span>
        <button class="btn link small" data-testid="sale-log-clear" @click="picked = new Set()">{{ t('cancel') }}</button>
      </div>
      <div v-if="offPicked || mustPicked.length" class="sl-hints" data-testid="sale-log-hints">
        <div v-if="mustPicked.length" data-hint="must">⚠ {{ t('mx.hint_must', { names: namesOf(mustPicked) }) }}</div>
        <div v-if="offPicked" data-hint="hq_off">⚠ {{ t('mx.hint_hq_off', { n: offPicked }) }}</div>
      </div>
    </div>

    <div class="ox-scroll">
      <table class="data" data-testid="sale-log-table">
        <thead><tr>
          <th class="c-ck"><input type="checkbox" :checked="allPicked" :disabled="!pageItems.length" :aria-label="t('mx.sl.pick_page')" :title="t('mx.sl.pick_page')" data-testid="sale-log-page" @change="togglePage" /></th>
          <th>{{ t('mx.sl.col_at') }}</th><th>{{ t('mx.col_info') }}</th><th>{{ t('mx.sl.col_change') }}</th>
          <th>{{ t('mx.sl.col_who') }}</th><th>{{ t('mx.sl.col_via') }}</th><th>{{ t('mx.sl.col_now') }}</th></tr></thead>
        <tbody>
          <tr v-for="r in log?.rows ?? []" :key="r.id" :class="{ picked: picked.has(r.item_id) }" :data-testid="'sale-row-' + r.id" :data-item="r.item_id" :data-change="r.change" :data-via="r.via">
            <td class="c-ck" data-label=""><input type="checkbox" :checked="picked.has(r.item_id)" :disabled="r.archived" :title="r.archived ? t('mx.sl.del_hint') : ''"
              :aria-label="r.name" @change="toggle(r.item_id)" /></td>
            <td class="nowrap" :data-label="t('mx.sl.col_at')">{{ whenText(r.at) }}</td>
            <td :data-label="t('mx.col_info')"><div class="sl-item">
              <img v-small="60" v-if="r.image_url" :src="r.image_url" alt="" loading="lazy" /><span v-else class="sl-noimg"></span>
              <div><div><span v-if="r.code" class="ox-code">{{ r.code }}</span> <b class="ox-strong">{{ r.name }}</b>
                <span v-if="r.hq" class="ox-tag gold">{{ t('ls.mi.hq') }}</span></div>
                <div class="muted small">{{ r.category }}</div></div></div></td>
            <td :data-label="t('mx.sl.col_change')"><span class="ox-pill" :class="changeTone(r.change)" data-testid="sale-change">{{ changeText(r.change) }}</span></td>
            <td :data-label="t('mx.sl.col_who')" data-testid="sale-who">{{ whoText(r) }}</td>
            <td :data-label="t('mx.sl.col_via')" data-testid="sale-via">{{ viaText(r.via) }}</td>
            <td :data-label="t('mx.sl.col_now')" data-testid="sale-now">
              <span class="ox-pill" :class="nowTone(r)">{{ nowText(r) }}</span>
              <span v-if="r.hq_off" class="ox-pill bad" :title="t('ls.mi.off_hint')">🔒 {{ t('ls.mi.off') }}</span>
              <button v-if="r.archived" class="btn link small" data-testid="sale-go-deleted" @click="emit('deleted')">{{ t('mx.undelete') }} ›</button>
            </td>
          </tr>
          <tr v-if="log && !log.rows.length"><td colspan="7" class="ox-empty" data-testid="sale-log-empty">{{ t('mx.sl.empty') }}</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="log" class="ox-foot">
      <span data-testid="sale-log-total">{{ t('mx.sl.total', { n: log.total }) }}</span>
      <span class="grow"></span>
      <nav v-if="log.pages > 1" class="ox-pager" data-testid="sale-log-pager">
        <button :disabled="page === 1" aria-label="‹" @click="page--"><span class="rtl-flip">‹</span></button>
        <span>{{ page }} / {{ log.pages }}</span>
        <button :disabled="page >= log.pages" aria-label="›" @click="page++"><span class="rtl-flip">›</span></button>
      </nav>
    </div>
  </section>
</template>

<style scoped>
.sl { display: grid; gap: 10px; min-width: 0; align-content: start; }
.sl-tip { margin: 0; }
.sl-latest { display: inline-flex; align-items: center; gap: 6px; font-size: 14px; color: #5b4636; white-space: nowrap; }
.sl-latest input { width: auto; }
.sl-bulk { display: grid; gap: 6px; background: var(--pink); border: 1px solid var(--pink-line); border-radius: 10px; padding: 8px 12px;
  position: sticky; top: 0; z-index: 5; box-shadow: 0 2px 6px rgba(60, 30, 10, .08); }
.sl-bulk-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.sl-bulk b { color: var(--brand); }
.sl-hints { color: #8a5a00; font-size: 13px; display: grid; gap: 2px; }
.sl-result { display: flex; gap: 10px; align-items: flex-start; }
.sl-skips { margin: 4px 0 0; padding-inline-start: 18px; font-size: 13.5px; }
.sl-x { border: 0; background: none; font-size: 20px; line-height: 1; cursor: pointer; color: inherit; opacity: .6; }
.c-ck { width: 36px; }
.c-ck input { width: 18px; height: 18px; }
.sl-item { display: flex; gap: 10px; align-items: center; min-width: 0; }
.sl-item img, .sl-noimg { width: 52px; height: 40px; border-radius: 6px; object-fit: cover; flex: none; background: #f3ebdf; }
.grow { flex: 1; }
</style>
