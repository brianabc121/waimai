<script setup lang="ts">
// 报损 (docs/INVENTORY_DESIGN.md §11, mockup 07): stock items as written, or
// a product's portions taken apart by its recipe; a reason, photos (a must
// for some reasons), a note. What it takes and costs is asked of the server
// as it is written; over the store's line it waits for a manager. The same
// form for the back office and the workbench (no amounts there). The key of
// one form goes with every try, so a slow network never writes it twice.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, newKey, post } from '../../api'
import { money, t } from '../../i18n'
import { shrink } from '../../photo'
import type { WastePrefill } from '../../stockExpiry'
import { sendFile } from '../../directUpload'
import { qtyNum, qtyText, reasonName, stockError, toMilli, type StockItem, type Waste, type WastePreview, type WasteProduct, type WasteReason } from '../../stock'

// prefill: lines to write off as they are, a batch each (临期和过期, §13)
const props = defineProps<{ base: string; cur: string; items: StockItem[]; work?: boolean; prefill?: WastePrefill | null }>()
const emit = defineEmits<{ close: []; done: [Waste] }>()

// a line of one batch takes from it (the date shown), not the first to expire
interface Line { stock_item_id: number; unit_id: number; qty: string; batch_id?: number; expires_on?: string }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '' })
const mode = ref<'stock' | 'item'>('stock')
const f = reactive({ lines: props.prefill?.lines.length ? props.prefill.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: 0, qty: qtyNum(l.qty),
  batch_id: l.batch_id, expires_on: l.expires_on })) : [blank()] as Line[], item_id: 0, choices: [] as number[], portions: '1', reason_id: 0, note: '' })
const reasons = ref<WasteReason[]>([])
const products = ref<WasteProduct[]>([])
const photos = ref<{ id: number; url: string }[]>([])
const preview = ref<WastePreview | null>(null)
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const key = newKey()

onMounted(async () => {
  try {
    const [r, p] = await Promise.all([get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons`),
      get<{ products: WasteProduct[] }>(`${props.base}/stock/waste-products`)])
    reasons.value = r.reasons; products.value = p.products
    const want = props.prefill?.reason
    if (want) f.reason_id = r.reasons.find(x => x.code === want)?.id ?? 0
  } catch (e) { error.value = stockError(e) }
})
const itemOf = (id: number) => props.items.find(x => x.id === id)
const product = computed(() => products.value.find(p => p.id === f.item_id))
// the product's choices by group; a size is one of its group
const groups = computed(() => {
  const out: { name: string; spec: boolean; template: number; choices: WasteProduct['choices'] }[] = []
  for (const c of product.value?.choices ?? []) {
    let g = out.find(x => x.template === c.template_id)
    if (!g) { g = { name: c.group, spec: c.spec, template: c.template_id, choices: [] }; out.push(g) }
    g.choices.push(c)
  }
  return out
})
function pickProduct() {
  // the first size of each group of sizes, chosen
  f.choices = groups.value.filter(g => g.spec).map(g => g.choices[0].id)
}
function toggle(g: { spec: boolean; choices: { id: number }[] }, id: number) {
  if (g.spec) { f.choices = [...f.choices.filter(c => !g.choices.some(x => x.id === c)), id]; return }
  f.choices = f.choices.includes(id) ? f.choices.filter(c => c !== id) : [...f.choices, id]
}
function pickItem(l: Line) { l.unit_id = 0; l.batch_id = undefined; l.expires_on = undefined }

const reason = computed(() => reasons.value.find(r => r.id === f.reason_id))
const mustPhoto = computed(() => reasons.value.filter(r => r.photo).map(reasonName).join('、'))
const body = computed(() => mode.value === 'item'
  ? { item_id: f.item_id, choice_ids: f.choices, portions: Number(f.portions) || 0 }
  : { lines: f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
    .map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), batch_id: l.batch_id ?? null })) })
const ready = computed(() => mode.value === 'item' ? !!f.item_id && Number(f.portions) > 0 : (body.value.lines?.length ?? 0) > 0)

// what it takes, asked again a moment after each change
let timer = 0
watch([body, mode], () => {
  clearTimeout(timer)
  preview.value = null
  if (!ready.value) return
  timer = window.setTimeout(async () => {
    try { preview.value = await post<WastePreview>(`${props.base}/stock/wastes/preview`, body.value); error.value = '' } catch (e) { error.value = stockError(e) }
  }, 300)
}, { deep: true })
const takes = computed(() => (preview.value?.lines ?? []).map(l => `${l.name} ${qtyText(l.qty, l.unit)}`).join(' · '))

async function addPhoto(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file) return
  shooting.value = true
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${props.base}/stock/waste-photos`, 'stock_photo', small)
    photos.value.push({ id: r.id, url: URL.createObjectURL(small) })
  } catch (e) { error.value = stockError(e) } finally { shooting.value = false }
}

async function save() {
  if (!ready.value) { error.value = mode.value === 'item' ? t('kc.ws.pick_item') : t('kc.ws.need_line'); return }
  if (!f.reason_id) { error.value = t('kc.ws.need_reason'); return }
  if (reason.value?.photo && !photos.value.length) { error.value = t('kc.err.PHOTO_REQUIRED'); return }
  error.value = ''; busy.value = true
  try {
    const w = await post<Waste>(`${props.base}/stock/wastes`, { ...body.value, reason_id: f.reason_id, note: f.note,
      photo_ids: photos.value.map(p => p.id) }, { 'Idempotency-Key': key })
    emit('done', w)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wform" data-testid="waste-form" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ t('kc.ws.new') }}</h2></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="waste-error">{{ error }}</div>
        <div class="seg light mode" role="tablist">
          <button type="button" :class="{ on: mode === 'stock' }" data-mode="stock" @click="mode = 'stock'">{{ t('kc.ws.mode.stock') }}</button>
          <button type="button" :class="{ on: mode === 'item' }" data-mode="item" @click="mode = 'item'">{{ t('kc.ws.mode.item') }}</button>
        </div>

        <template v-if="mode === 'stock'">
          <div v-for="(l, i) in f.lines" :key="i" class="wline" data-testid="waste-line">
            <select v-model="l.stock_item_id" class="it" data-testid="waste-item" @change="pickItem(l)">
              <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
              <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <input v-model="l.qty" type="number" min="0" step="any" inputmode="decimal" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="waste-qty" />
            <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="waste-unit">
              <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
              <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
            <button v-if="f.lines.length > 1" type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
            <small v-if="l.expires_on" class="muted batch" data-testid="waste-batch">{{ t('kc.ex.expires') }} {{ l.expires_on }}</small>
          </div>
          <button v-if="f.lines.length < 20" type="button" class="btn small add" data-testid="waste-add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
          <p v-if="preview && takes && preview.lines.length !== body.lines?.length" class="small muted">{{ t('kc.ws.takes', { list: takes }) }}</p>
        </template>

        <div v-else class="pbox" :class="{ chosen: !!f.item_id }">
          <div class="row prow">
            <select v-model="f.item_id" class="grow" data-testid="waste-product" @change="pickProduct">
              <option :value="0" disabled>{{ t('kc.ws.pick_item') }}</option>
              <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option></select>
            <label class="portions"><input v-model="f.portions" type="number" min="1" max="999" inputmode="numeric" :aria-label="t('kc.ws.portions')" data-testid="waste-portions" />
              <span class="muted small">{{ t('kc.ws.portions') }}</span></label>
          </div>
          <p v-if="!products.length" class="small muted">{{ t('kc.ws.no_products') }}</p>
          <div v-for="g in groups" :key="g.template" class="grp">
            <span class="small muted">{{ g.name }}</span>
            <span class="chips">
              <button v-for="c in g.choices" :key="c.id" type="button" class="chip" :class="{ on: f.choices.includes(c.id) }" :data-choice="c.name"
                @click="toggle(g, c.id)">{{ c.name }}</button></span>
          </div>
          <p v-if="preview && takes" class="small muted" data-testid="waste-takes">{{ t('kc.ws.takes', { list: takes }) }}</p>
        </div>

        <div class="field"><span>{{ t('kc.ws.reason') }}</span>
          <div class="chips">
            <button v-for="r in reasons" :key="r.id" type="button" class="chip" :class="{ on: f.reason_id === r.id }" :data-reason="r.code || r.name"
              @click="f.reason_id = r.id">{{ reasonName(r) }}<span v-if="r.photo" aria-hidden="true"> 📷</span></button>
          </div></div>

        <div class="field"><span>{{ t('kc.ws.photo') }} <small class="muted">{{ reason?.photo ? t('kc.ws.photo_must') : mustPhoto ? t('kc.ws.photo_may', { names: mustPhoto }) : '' }}</small></span>
          <div class="photos">
            <img v-for="p in photos" :key="p.id" :src="p.url" alt="" class="ph" data-testid="waste-photo" />
            <label v-if="photos.length < 3" class="ph add" :class="{ busy: shooting }" :aria-label="t('kc.ws.photo_add')">
              <input type="file" accept="image/*" capture="environment" data-testid="waste-photo-input" @change="addPhoto" />📷</label>
          </div></div>

        <label class="field"><span>{{ t('kc.ws.note') }}</span>
          <textarea v-model="f.note" rows="2" maxlength="200" :placeholder="t('kc.ws.note_ph')" data-testid="waste-note"></textarea></label>

        <div v-if="preview" class="cost" :class="{ wait: preview.wait }" data-testid="waste-cost">
          <div v-if="preview.total != null" class="row between"><b>{{ t('kc.ws.cost') }}</b><b data-testid="waste-total">{{ money(preview.total, cur) }}</b></div>
          <p v-if="preview.wait" class="small">{{ t('kc.ws.wait') }}</p>
          <p v-else-if="preview.limit != null" class="small muted">{{ preview.limit ? t('kc.ws.limit', { amount: money(preview.limit, cur) }) : t('kc.ws.limit_off') }}</p>
          <p v-else-if="work" class="small muted">{{ t('kc.ws.no_cost') }}</p>
        </div>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow2" :disabled="busy || shooting" data-testid="waste-post">{{ t('kc.ws.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.wform { max-width: 560px; }
.stack { display: grid; gap: 12px; }
.mode { justify-self: start; }
.wline { display: grid; grid-template-columns: minmax(0, 1fr) 90px 80px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.batch { grid-column: 1 / -1; margin-top: -2px; }
.pbox { border: 1px solid var(--line); border-radius: 10px; padding: 10px; display: grid; gap: 8px; }
.pbox.chosen { border-color: var(--brand); }
.prow { gap: 8px; align-items: center; }
.portions { display: inline-flex; align-items: center; gap: 4px; }
.portions input { width: 64px; }
.grp { display: grid; gap: 4px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; cursor: pointer; }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fdf0ec; }
.photos { display: flex; gap: 8px; flex-wrap: wrap; }
.ph { width: 72px; height: 72px; border-radius: 10px; object-fit: cover; border: 1px solid var(--line); }
.ph.add { display: grid; place-items: center; border-style: dashed; cursor: pointer; color: var(--muted); font-size: 20px; }
.ph.add input { display: none; }
.ph.add.busy { opacity: .5; }
.cost { background: #fdf8f1; border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; }
.cost.wait { background: #fff4e0; }
.cost p { margin: 0; }
.grow2 { flex: 2; }
@media (max-width: 640px) {
  .wline { grid-template-columns: 1fr 1fr auto; }
  .wline .it { grid-column: 1 / -1; }
}
</style>
