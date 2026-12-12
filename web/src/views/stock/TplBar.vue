<script setup lang="ts">
// 用模板 (docs/INVENTORY_FORM_DESIGN.md §13.5, mockup 14): the store's
// templates of this kind of document, the last used first (four, the rest
// under 全部), 照上次 and 一样一样来. A template picked is filled as the
// books are now and handed to the form; nothing is kept here.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { t } from '../../i18n'
import { stockError } from '../../stock'
import { type StockTemplate, type TemplateFill, type TplKind } from '../../stockTemplates'
import '../../stockTemplates'

// last: what 照上次 asks for (the supplier, its name, the other store) as a query;
// start: a template to fill at once (a checklist item's, §13.6)
const props = defineProps<{ base: string; kind: TplKind; last?: () => Record<string, string | number | null | undefined>; start?: number | null }>()
const emit = defineEmits<{ use: [TemplateFill, StockTemplate | null]; skip: [] }>()
const list = ref<StockTemplate[]>([])
const all = ref(false)
const busy = ref(false)
const note = ref('')
onMounted(async () => {
  try { list.value = (await get<{ templates: StockTemplate[] }>(`${props.base}/stock/templates?kind=${props.kind}`)).templates } catch { /* none shown */ }
  const first = props.start ? list.value.find(x => x.id === props.start) : null
  if (first) await use(first)
})
const shown = computed(() => all.value ? list.value : list.value.slice(0, 4))
async function use(x: StockTemplate) {
  if (busy.value) return
  busy.value = true; note.value = ''
  try { emit('use', await get<TemplateFill>(`${props.base}/stock/templates/${x.id}/fill`), x) } catch (e) { note.value = stockError(e) } finally { busy.value = false }
}
async function useLast() {
  if (busy.value) return
  busy.value = true; note.value = ''
  const q = new URLSearchParams({ kind: props.kind })
  for (const [k, v] of Object.entries(props.last?.() ?? {})) if (v != null && v !== '' && v !== 0) q.set(k, String(v))
  try { emit('use', await get<TemplateFill>(`${props.base}/stock/last?${q}`), null) } catch (e) {
    note.value = (e as { code?: string })?.code === 'NOT_FOUND' ? t('kc.tp.last_none') : stockError(e)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="tplbar" data-testid="tpl-bar" :data-kind="kind">
    <b class="lbl">{{ t('kc.tp.use') }}</b>
    <button v-for="x in shown" :key="x.id" type="button" class="btn small tpl" :disabled="busy" data-testid="tpl-use" :data-name="x.name"
      @click="use(x)"><span v-if="x.hq" class="hqm" data-testid="tpl-use-hq">{{ t('kc.tp.hq.pill') }}</span>{{ x.name }} <small class="muted">{{ t('kc.tp.lines', { n: x.lines.filter(l => !l.off).length }) }}</small></button>
    <button v-if="list.length > 4 && !all" type="button" class="btn small" data-testid="tpl-all" @click="all = true">{{ t('kc.tp.all', { n: list.length }) }}</button>
    <small v-if="!list.length" class="muted" data-testid="tpl-none">{{ t('kc.tp.none') }}</small>
    <span class="sep" />
    <button type="button" class="btn small" :disabled="busy" data-testid="tpl-last" @click="useLast">{{ t('kc.tp.last') }}</button>
    <button type="button" class="btn small ghost" data-testid="tpl-skip" @click="emit('skip')">{{ t('kc.tp.skip') }}</button>
    <small v-if="note" class="muted" data-testid="tpl-note">{{ note }}</small>
  </div>
</template>

<style scoped>
.hqm { margin-inline-end: 4px; padding: 0 5px; border-radius: 4px; font-size: 11px; background: #1f2937; color: #f5d27a; }
.tplbar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 8px 10px; border: 1px dashed var(--line); border-radius: 10px; background: #fbfaf5; }
.lbl { font-size: 13px; margin-right: 4px; }
.tpl { font-weight: 600; }
.tpl small { font-weight: 400; }
.sep { flex: 1 1 8px; }
.ghost { background: transparent; }
@media print { .tplbar { display: none; } }
</style>
