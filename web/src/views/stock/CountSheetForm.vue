<script setup lang="ts">
// 盘点表 (docs/INVENTORY_DESIGN.md §10): what to count (everything, or the
// items of some places or categories, and some picked), who counts it,
// blind or not, taken as soon as it is handed in or not. The ABC classes
// help pick what to count every day.
import { computed, reactive, ref } from 'vue'
import { post, put } from '../../api'
import { t } from '../../i18n'
import { stockError, type CountPerson, type CountSheet, type StockABCRow, type StockOverview } from '../../stock'

const props = defineProps<{ base: string; sheet: CountSheet | null; overview: StockOverview; people: CountPerson[]; abc: StockABCRow[] }>()
const emit = defineEmits<{ close: []; saved: [CountSheet] }>()

const s = props.sheet
const f = reactive({
  name: s?.name ?? '', full: s?.full ?? false, item_ids: [...(s?.item_ids ?? [])], place_ids: [...(s?.place_ids ?? [])],
  category_ids: [...(s?.category_ids ?? [])], user_ids: [...(s?.user_ids ?? [])], blind: s?.blind ?? true, auto_post: s?.auto_post ?? false,
})
const error = ref('')
const busy = ref(false)
const q = ref('')
// what may be counted: stock items not made as sold
const countable = computed(() => props.overview.items.filter(x => x.level?.status !== 'made'))
const classOf = (id: number) => props.abc.find(x => x.stock_item_id === id)?.class
const aItems = computed(() => countable.value.filter(x => classOf(x.id) === 'A'))
const shown = computed(() => {
  const w = q.value.trim().toLowerCase()
  return countable.value.filter(x => !w || x.name.toLowerCase().includes(w))
    .sort((a, b) => (classOf(a.id) ?? 'C').localeCompare(classOf(b.id) ?? 'C') || a.name.localeCompare(b.name))
})
function pickA() { f.item_ids = [...new Set([...f.item_ids, ...aItems.value.map(x => x.id)])] }

async function save() {
  error.value = ''
  if (!f.name.trim()) { error.value = t('kc.ct.f.name'); return }
  if (!f.full && !f.item_ids.length && !f.place_ids.length && !f.category_ids.length) { error.value = t('kc.ct.f.need'); return }
  busy.value = true
  try {
    const v = s ? await put<CountSheet>(`${props.base}/stock/count-sheets/${s.id}`, f) : await post<CountSheet>(`${props.base}/stock/count-sheets`, f)
    emit('saved', v)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center sform" data-testid="count-sheet-form">
      <div class="sheet-head"><h2>{{ s ? t('kc.ct.edit_sheet') : t('kc.ct.new_sheet') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="count-sheet-error">{{ error }}</div>
        <label class="field"><span>{{ t('kc.ct.f.name') }}</span>
          <input v-model="f.name" maxlength="40" :placeholder="t('kc.ct.f.name_ph')" data-testid="count-sheet-name" /></label>
        <fieldset class="box">
          <legend>{{ t('kc.ct.f.what') }}</legend>
          <label class="check"><input v-model="f.full" type="checkbox" data-testid="count-sheet-full" />{{ t('kc.ct.f.full') }}</label>
          <template v-if="!f.full">
            <div v-if="overview.places.length" class="sub"><span class="small muted">{{ t('kc.ct.f.places') }}</span>
              <div class="chips"><label v-for="p in overview.places" :key="p.id" class="chip"><input v-model="f.place_ids" type="checkbox" :value="p.id" />{{ p.name }}</label></div></div>
            <div v-if="overview.categories.length" class="sub"><span class="small muted">{{ t('kc.ct.f.cats') }}</span>
              <div class="chips"><label v-for="c in overview.categories" :key="c.id" class="chip"><input v-model="f.category_ids" type="checkbox" :value="c.id" />{{ c.name }}</label></div></div>
            <div class="sub">
              <div class="row between"><span class="small muted">{{ t('kc.ct.f.items') }}</span>
                <button v-if="aItems.length" type="button" class="btn small" data-testid="count-sheet-abc" @click="pickA">{{ t('kc.ct.f.abc', { n: aItems.length }) }}</button></div>
              <small v-if="abc.length" class="muted">{{ t('kc.ct.f.abc_hint') }}</small>
              <input v-model="q" type="search" :placeholder="t('kc.search')" />
              <div class="picks">
                <label v-for="x in shown" :key="x.id" class="check" :data-stock="x.name"><input v-model="f.item_ids" type="checkbox" :value="x.id" />
                  {{ x.name }} <span v-if="classOf(x.id)" class="abc" :class="classOf(x.id)">{{ t('kc.ct.abc', { c: classOf(x.id)! }) }}</span></label>
              </div>
            </div>
          </template>
        </fieldset>
        <fieldset class="box">
          <legend>{{ t('kc.ct.f.who') }}</legend>
          <small class="muted">{{ t('kc.ct.f.who_hint') }}</small>
          <div class="chips"><label v-for="p in people" :key="p.id" class="chip" :data-person="p.name"><input v-model="f.user_ids" type="checkbox" :value="p.id" />{{ p.name }}</label></div>
        </fieldset>
        <label class="check"><input v-model="f.blind" type="checkbox" data-testid="count-sheet-blind" />{{ t('kc.ct.blind') }}</label>
        <small class="muted">{{ t('kc.ct.f.blind_hint') }}</small>
        <label class="check"><input v-model="f.auto_post" type="checkbox" data-testid="count-sheet-auto" />{{ t('kc.ct.auto') }}</label>
        <small class="muted">{{ t('kc.ct.f.auto_hint') }}</small>
      </div>
      <div class="sheet-foot row end">
        <button class="btn" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="count-sheet-save" @click="save">{{ t('save') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.sform { max-width: 620px; }
.sform h2 { margin: 0; font-size: 18px; }
.box { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px 12px; display: grid; gap: 8px; margin: 0; }
.box legend { font-weight: 600; padding: 0 4px; }
.sub { display: grid; gap: 6px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--line); border-radius: 999px; padding: 2px 10px; font-size: 13.5px; }
.picks { max-height: 220px; overflow: auto; display: grid; gap: 4px; }
.abc { font-size: 11.5px; padding: 0 6px; border-radius: 4px; background: #eee; }
.abc.A { background: #fdecea; color: #b3261e; }
.abc.B { background: #fff4e0; color: #9a5b00; }
.end { justify-content: flex-end; gap: 8px; }
</style>
