<script setup lang="ts">
// The manuals a person may read (docs/TRAINING_DESIGN.md §8.1, §8.4): the
// workbench's "学习" tab and the back office's "我的学习". Each shows how far
// the person got; opening one goes to the reader.
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { get } from '../../api'
import { locale, t } from '../../i18n'
import { errText, fileUrl, type TShelf, type TShelfItem } from '../../training'
import './itemStrings'

const props = defineProps<{ mode: 'work' | 'office' }>()
const emit = defineEmits<{ count: [n: number] }>()
const router = useRouter()
const shelf = ref<TShelf | null>(null)
const error = ref('')
const q = ref(''), cat = ref<number | 'goods' | null>(null)

async function load() {
  try {
    shelf.value = await get<TShelf>(`/work/training?lang=${encodeURIComponent(locale.value)}`)
    error.value = ''
    emit('count', shelf.value.manuals.filter(m => state(m) !== 'done').length)
  } catch (e) { error.value = errText(e) }
}
onMounted(load)
watch(locale, load)
defineExpose({ load })

const name = (m: TShelfItem) => m.title_tr || m.title
const catName = (c: TShelf['categories'][number]) => c.name_tr || c.name
function state(m: TShelfItem): 'new' | 'at' | 'done' | 'updated' {
  const p = m.progress
  if (!p) return 'new'
  if (p.done) return p.version === m.version ? 'done' : 'updated'
  return 'at'
}
const list = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (shelf.value?.manuals ?? []).filter(m => (cat.value === null || (cat.value === 'goods' ? onGoods(m) : m.category_id === cat.value))
    && (!s || name(m).toLowerCase().includes(s) || m.title.toLowerCase().includes(s) || (m.goods ?? []).some(g => g.toLowerCase().includes(s))))
})
// a manual on goods: hung on one, or made from a goods template (§7.6)
const onGoods = (m: TShelfItem) => !!m.goods?.length || (!!m.template && m.template !== 'none')
const goodsN = computed(() => (shelf.value?.manuals ?? []).filter(onGoods).length)
const cats = computed(() => (shelf.value?.categories ?? []).filter(c => shelf.value!.manuals.some(m => m.category_id === c.id)))
function open(m: TShelfItem) { router.push(props.mode === 'work' ? `/work/training/${m.id}` : `/merchant/training/read/${m.id}`) }
</script>

<template>
  <div class="trl" :class="mode" data-testid="my-learning">
    <div v-if="error" class="banner bad">{{ error }}</div>
    <template v-else-if="shelf">
      <div v-if="!shelf.manuals.length" class="trl-empty muted" data-testid="learning-empty">{{ t('trn.my.empty') }}</div>
      <template v-else>
        <input v-if="shelf.manuals.length > 6" v-model="q" class="trl-q" type="search" :placeholder="t('trn.my.search')" data-testid="learning-search" />
        <div v-if="cats.length > 1 || goodsN" class="trl-cats">
          <button :class="{ on: cat === null }" @click="cat = null">{{ t('trn.all') }}</button>
          <button v-if="goodsN" :class="{ on: cat === 'goods' }" data-testid="learning-goods" @click="cat = 'goods'">📖 {{ t('trn.my.goods') }}</button>
          <button v-for="c in cats" :key="c.id" :class="{ on: cat === c.id }" @click="cat = c.id">{{ catName(c) }}</button>
        </div>
        <button v-for="m in list" :key="m.id" class="trl-item" :data-id="m.id" :data-state="state(m)" @click="open(m)">
          <span class="trl-cover">
            <img v-if="m.cover" :src="fileUrl(m.cover, m.video)" alt="" draggable="false" loading="lazy" />
            <i v-if="m.video" class="play">▶</i></span>
          <span class="trl-main">
            <b>{{ name(m) }}</b>
            <span class="small muted">{{ t('trn.n_steps', { n: m.steps }) }}<template v-for="k in m.kinds" :key="k"> · {{ t('trn.kind.' + k) }}</template></span>
            <span v-if="m.goods?.length" class="small muted trl-goods">📖 {{ m.goods.join('、') }}</span>
            <span class="trl-state" :class="state(m)">{{ state(m) === 'at' ? t('trn.p.at', { n: m.progress?.seen?.length ?? 0, m: m.steps })
              : t(state(m) === 'new' ? 'trn.p.new' : state(m) === 'done' ? 'trn.p.done' : 'trn.p.updated') }}</span>
          </span>
          <span class="rtl-flip muted">›</span>
        </button>
      </template>
    </template>
  </div>
</template>

<style>
.trl { display: grid; gap: 10px; }
.trl-empty { text-align: center; padding: 36px 12px; }
.trl-q { width: 100%; }
.trl-cats { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.trl-cats button { flex: none; padding: 6px 12px; border-radius: 999px; background: #fff; border: 1px solid var(--line); font: inherit; font-size: 13px; color: var(--muted); cursor: pointer; }
.trl-cats button.on { background: var(--brand); border-color: var(--brand); color: #fff; font-weight: 700; }
.trl-item { display: flex; align-items: center; gap: 12px; width: 100%; text-align: start; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px; font: inherit; cursor: pointer; }
.trl-cover { position: relative; width: 84px; height: 64px; border-radius: 8px; background: #f1ebe3; overflow: hidden; flex: none; }
.trl-cover img { width: 100%; height: 100%; object-fit: cover; }
.trl-cover .play { position: absolute; inset: 0; display: grid; place-items: center; color: #fff; font-style: normal; text-shadow: 0 1px 4px rgba(0,0,0,.5); }
.trl-main { flex: 1; min-width: 0; display: grid; gap: 3px; }
.trl-main b, .trl-goods { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trl-state { font-size: 12.5px; font-weight: 600; color: var(--muted); }
.trl-state.new { color: var(--brand); } .trl-state.done { color: #2f7a2a; } .trl-state.updated { color: #a15c07; }
.trl.office { max-width: 760px; }
</style>
