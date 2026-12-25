<script setup lang="ts">
// The manuals a person may read (docs/TRAINING_DESIGN.md §8.1, §8.4): the
// workbench's "学习" tab and the back office's "我的学习". The musts come
// first, the nearest due on top; then, on the workbench, those waiting for
// this person's check (a trainer's, §6.7); then the important updates to read
// again (§6.8); then all. Each shows how far the person got; opening one goes
// to the reader. On the workbench the list and the musts are kept on the
// phone for when there is no signal (§8.5). Above it: 手册 | 练习, practice
// being the question bank's (docs/TRAINING_EXAM_DESIGN.md §6.1).
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { locale, t } from '../../i18n'
import { session } from '../../session'
import { errText, fileUrl, type TShelf, type TShelfItem } from '../../training'
import SignoffList from './SignoffList.vue'
import PracticeHome from './PracticeHome.vue'
import ExamsHome from './ExamsHome.vue'
import './examStrings'
import './itemStrings'
import './dueStrings'
import './checkStrings'
import { dropKept, gone, keepAhead, keepShelf, keptShelf, offline, sendOps } from './offline'

const props = defineProps<{ mode: 'work' | 'office' }>()
const emit = defineEmits<{ count: [n: number] }>()
const router = useRouter()
const shelf = ref<TShelf | null>(null)
const error = ref(''), kept = ref(false)
const q = ref(''), cat = ref<number | 'goods' | null>(null)
// 手册 | 练习 | 考试, kept while the page is open (coming back from a
// question); a reminder of an exam opens 考试
type Seg = 'manuals' | 'practice' | 'exam'
const route = useRoute()
const kept_ = sessionStorage.getItem('trn-seg')
const asked = route.query.seg
const seg = ref<Seg>(asked === 'exam' || asked === 'practice' ? asked : kept_ === 'practice' || kept_ === 'exam' ? kept_ : 'manuals')
watch(seg, v => sessionStorage.setItem('trn-seg', v))
// a reminder pressed while this page is open (review d70f746 X1-1)
watch(() => route.query.seg, s => { if (s === 'exam' || s === 'practice') seg.value = s })
// the exams to take: a number on 考试, and with the musts on "学习"
const examsLeft = ref(0)

async function load() {
  const work = props.mode === 'work'
  if (work) await sendOps()
  try {
    shelf.value = await get<TShelf>(`/work/training?lang=${encodeURIComponent(locale.value)}`)
    error.value = ''; kept.value = false
    if (work) { keepShelf(shelf.value); void keepAhead(shelf.value, locale.value) }
  } catch (e) {
    const k = work && offline(e) ? keptShelf() : null
    if (!k) {
      if (gone(e)) void dropKept()
      error.value = errText(e)
      return
    }
    shelf.value = k; kept.value = true; error.value = ''
  }
  examsLeft.value = shelf.value.exams_left ?? 0
  emit('count', (shelf.value.must_left ?? 0) + examsLeft.value)
}
function examCount(n: number) {
  examsLeft.value = n
  emit('count', (shelf.value?.must_left ?? 0) + n)
}
onMounted(load)
watch(locale, load)
const signoffs = ref<InstanceType<typeof SignoffList> | null>(null)
defineExpose({ load: () => { void load(); void signoffs.value?.load() } })

const name = (m: TShelfItem) => m.title_tr || m.title
const catName = (c: TShelf['categories'][number]) => c.name_tr || c.name
type State = 'new' | 'at' | 'done' | 'updated' | 'wait' | 'not_yet'
function state(m: TShelfItem): State {
  const p = m.progress
  if (!p) return 'new'
  if (p.again?.length) return 'updated'
  if (p.done) return m.signoff && !p.signoff ? 'wait' : 'done'
  if (p.signoff === 'not_yet') return 'not_yet'
  return 'at'
}
function stateText(m: TShelfItem) {
  const s = state(m)
  if (s === 'at') return t('trn.p.at', { n: m.progress?.seen?.length ?? 0, m: m.steps })
  if (s === 'done' && m.progress?.signoff === 'ok') return t('trn.p.done') + ' · ' + t('trn.so.checked')
  return t({ new: 'trn.p.new', done: 'trn.p.done', updated: 'trn.up.state', wait: 'trn.so.wait', not_yet: 'trn.so.not_yet_state' }[s])
}
// important updates to read again, not counting the musts above (§6.8)
const updates = computed(() => (shelf.value?.manuals ?? []).filter(m => state(m) === 'updated' && !m.must))
const list = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (shelf.value?.manuals ?? []).filter(m => (cat.value === null || (cat.value === 'goods' ? onGoods(m) : m.category_id === cat.value))
    && (!s || name(m).toLowerCase().includes(s) || m.title.toLowerCase().includes(s) || (m.goods ?? []).some(g => g.toLowerCase().includes(s))))
})
// a manual on goods: hung on one, or made from a goods template (§7.6)
const onGoods = (m: TShelfItem) => !!m.goods?.length || (!!m.template && m.template !== 'none')
const goodsN = computed(() => (shelf.value?.manuals ?? []).filter(onGoods).length)
const cats = computed(() => (shelf.value?.categories ?? []).filter(c => shelf.value!.manuals.some(m => m.category_id === c.id)))
// the musts not learned yet, the nearest due first (§8.1)
const musts = computed(() => (shelf.value?.manuals ?? []).filter(m => m.must && !['done', 'wait'].includes(state(m)))
  .sort((a, b) => (a.must!.due_on ?? '9999').localeCompare(b.must!.due_on ?? '9999')))
const md = (d: string) => d.slice(5).replace('-', '/')
// due tomorrow or sooner: red
const soon = (m: TShelfItem) => !!m.must?.due_on && (m.must.overdue || (Date.parse(m.must.due_on) - Date.now()) < 36 * 3600e3)
function open(m: TShelfItem) { router.push(props.mode === 'work' ? `/work/training/${m.id}` : `/merchant/training/read/${m.id}`) }
</script>

<template>
  <div class="trl" :class="mode" data-testid="my-learning">
    <div class="trl-seg" role="tablist">
      <button type="button" :class="{ on: seg === 'manuals' }" data-testid="seg-manuals" @click="seg = 'manuals'">{{ t('exm.seg.manuals') }}</button>
      <button type="button" :class="{ on: seg === 'practice' }" data-testid="seg-practice" @click="seg = 'practice'">{{ t('exm.seg.practice') }}</button>
      <button type="button" :class="{ on: seg === 'exam' }" data-testid="seg-exam" @click="seg = 'exam'">{{ t('exm.seg.exam') }}<em v-if="examsLeft" class="exh-n">{{ examsLeft }}</em></button>
    </div>
    <PracticeHome v-if="seg === 'practice'" :place="mode" />
    <ExamsHome v-else-if="seg === 'exam'" :place="mode" @count="examCount" />
    <div v-else-if="error" class="banner bad">{{ error }}</div>
    <template v-else-if="shelf">
      <div v-if="kept" class="banner info small" data-testid="learning-kept">{{ t('trn.my.offline') }}</div>
      <template v-if="musts.length">
        <h3 class="trl-h">{{ t('trn.my.must') }}</h3>
        <button v-for="m in musts" :key="'m' + m.id" class="trl-item must" :class="{ soon: soon(m) }" :data-id="m.id" data-testid="learning-must" @click="open(m)">
          <span class="trl-cover">
            <img v-if="m.cover" :src="fileUrl(m.cover, m.video)" alt="" draggable="false" loading="lazy" />
            <i v-if="m.video" class="play">▶</i></span>
          <span class="trl-main">
            <b>{{ name(m) }}</b>
            <span class="trl-due" :class="{ late: m.must!.overdue, soon: soon(m) }">{{ !m.must!.due_on ? t('trn.my.must')
              : m.must!.overdue ? t('trn.my.overdue', { day: md(m.must!.due_on) }) : t('trn.my.due', { day: md(m.must!.due_on) }) }}</span>
            <span class="trl-state" :class="state(m)">{{ stateText(m) }}</span>
          </span>
          <span class="rtl-flip muted">›</span>
        </button>
      </template>
      <SignoffList v-if="mode === 'work' && session.branchId && !kept" ref="signoffs" mode="work" :bid="session.branchId" />
      <template v-if="updates.length">
        <h3 class="trl-h">{{ t('trn.up.list') }}</h3>
        <button v-for="m in updates" :key="'u' + m.id" class="trl-item" :data-id="m.id" data-testid="learning-update" data-state="updated" @click="open(m)">
          <span class="trl-cover">
            <img v-if="m.cover" :src="fileUrl(m.cover, m.video)" alt="" draggable="false" loading="lazy" />
            <i v-if="m.video" class="play">▶</i></span>
          <span class="trl-main">
            <b>{{ name(m) }}</b>
            <span v-if="m.progress?.again_note" class="small trl-note">{{ m.progress.again_note }}</span>
            <span class="trl-state updated">{{ t('trn.up.reread', { n: m.progress?.again?.length ?? 0 }) }}</span>
          </span>
          <span class="rtl-flip muted">›</span>
        </button>
      </template>
      <h3 v-if="musts.length || updates.length" class="trl-h">{{ t('trn.my.all') }}</h3>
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
            <span class="trl-state" :class="state(m)">{{ stateText(m) }}</span>
          </span>
          <span class="rtl-flip muted">›</span>
        </button>
      </template>
    </template>
  </div>
</template>

<style>
.trl { display: grid; gap: 10px; }
.trl-seg { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 4px; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 4px; }
.trl-seg button { border: 0; background: none; border-radius: 9px; padding: 9px 4px; font: inherit; font-size: 15px; color: var(--muted); cursor: pointer; }
.trl-seg button.on { background: var(--brand); color: #fff; font-weight: 700; }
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
.trl-state.new { color: var(--brand); } .trl-state.done { color: #2f7a2a; } .trl-state.updated, .trl-state.wait { color: #a15c07; }
.trl-state.not_yet { color: var(--bad); }
.trl-note { color: #6b4a12; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.trl.office { max-width: 760px; }
.trl-h { margin: 6px 2px 0; font-size: 14px; color: var(--muted); }
.trl-item.must { border-inline-start: 4px solid #d9a441; }
.trl-item.must.soon { border-inline-start-color: var(--bad); }
.trl-due { font-size: 12.5px; font-weight: 700; color: #8a5a00; }
.trl-due.soon, .trl-due.late { color: var(--bad); }
</style>
