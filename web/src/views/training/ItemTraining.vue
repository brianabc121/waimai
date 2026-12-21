<script setup lang="ts">
// The "培训手册" part of a good's form (docs/TRAINING_DESIGN.md §7.1, 效果图
// 06): the manuals on it, a new recipe card begun from it, or a manual of the
// library linked to it. At most three; the editor opens in a new tab so the
// form stays.
import { computed, onMounted, ref } from 'vue'
import { get, post, put } from '../../api'
import { t, whenText } from '../../i18n'
import { errText, trainingBase, type TListItem } from '../../training'
import './itemStrings'

const props = defineProps<{ bid: number; itemId: number }>()
interface Linked { id: number; title: string; template: string; status: string; steps: number; readers: number; done: number; updated_at: string }
interface ItemTraining { manuals: Linked[]; max: number; template: 'recipe' | 'goods' | 'service'; sizes: string[]; choices?: TListItem[] }
const x = ref<ItemTraining | null>(null)
const error = ref(''), busy = ref(false), picking = ref(false), made = ref(0)
const url = `${trainingBase(props.bid)}/items/${props.itemId}`
async function load() {
  try { x.value = await get<ItemTraining>(`${url}?choices=1`); error.value = '' } catch (e) { error.value = errText(e) }
}
onMounted(load)
const full = computed(() => !!x.value && x.value.manuals.length >= x.value.max)
const editUrl = (id: number) => `/merchant/training/edit/${id}`

async function run(fn: () => Promise<unknown>) {
  busy.value = true; error.value = ''
  try { await fn(); await load() } catch (e) { error.value = errText(e) } finally { busy.value = false }
}
const create = () => run(async () => { made.value = (await post<{ id: number }>(`${url}/new`, { template: '' })).id })
const setLinks = (ids: number[]) => run(() => put(url, { manuals: ids }))
const unlink = (id: number) => setLinks(x.value!.manuals.map(m => m.id).filter(i => i !== id))
function link(e: Event) {
  const id = Number((e.target as HTMLSelectElement).value)
  picking.value = false
  if (id) void setLinks([...x.value!.manuals.map(m => m.id), id])
}
</script>

<template>
  <section class="notes itr" data-testid="item-training">
    <div class="row between itr-heading">
      <h3>{{ t('trn.it.title') }}</h3>
      <span v-if="x" class="muted small itr-count"><bdi>{{ x.manuals.length }} / {{ x.max }}</bdi></span>
    </div>
    <p class="muted small itr-hint">{{ t('trn.it.hint') }}</p>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-if="x">
      <div v-for="m in x.manuals" :key="m.id" class="itr-row" :class="{ fresh: m.id === made }" :data-manual="m.title">
        <div class="grow"><b>📖 {{ m.title }}</b>
          <small>{{ t('trn.tpl.' + (m.template || 'none')) }} · {{ t('trn.n_steps', { n: m.steps }) }} · {{ t('trn.st.' + m.status) }}
            <template v-if="m.status === 'published'"> · {{ t('trn.it.done_n', { n: m.done }) }}</template> · {{ whenText(m.updated_at) }}</small></div>
        <a class="btn small" :href="editUrl(m.id)" target="_blank" rel="noopener" data-act="edit-manual">{{ t('edit') }}</a>
        <button type="button" class="btn small link" :disabled="busy" data-act="unlink" @click="unlink(m.id)">{{ t('trn.it.unlink') }}</button>
      </div>
      <div class="row wrap itr-actions">
        <template v-if="!full">
          <button type="button" class="btn small" :disabled="busy" data-act="new-card" @click="create">＋ {{ t('trn.it.new.' + x.template) }}</button>
          <select v-if="picking" class="grow" data-testid="item-training-pick" @change="link">
            <option value="" selected disabled>{{ t('trn.it.pick') }}</option>
            <option v-for="c in x.choices ?? []" :key="c.id" :value="c.id">{{ c.title }} · {{ t('trn.st.' + c.status) }}</option>
          </select>
          <button v-else-if="x.choices?.length" type="button" class="btn small" :disabled="busy" data-act="link" @click="picking = true">{{ t('trn.it.link') }}</button>
          <span v-else class="small muted">{{ t('trn.it.none_to_link') }}</span>
        </template>
        <span v-else class="small muted">{{ t('trn.it.full') }}</span>
      </div>
    </template>
  </section>
</template>

<style>
.itr-hint { margin-bottom: 8px; }
.itr-actions { margin-top: 6px; }
.itr-row { display: flex; align-items: center; gap: 8px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; margin-bottom: 6px; }
.itr-row.fresh { border-color: var(--brand); background: var(--brand-soft); }
.itr-row .grow { min-width: 0; }
.itr-row small { display: block; color: var(--muted); font-size: 12.5px; margin-top: 2px; }
</style>
