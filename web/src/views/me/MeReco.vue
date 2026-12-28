<script setup lang="ts">
// "我的 → 隐私设置 → 推荐设置" (docs/PLAZA_RECO_DESIGN.md §10.4, RC69, 效果图
// 04): whether "推荐" goes by what the reader likes, the interests kept of
// them (to take out, to add to, the kinds they asked to see less of, the
// writers they do not want to be shown), whether their orders count, more of
// their city or of everywhere, and clearing it all. The icon beside the tab
// "推荐" opens this page too.
import { computed, onMounted, ref } from 'vue'
import { pick, t } from '../../i18n'
import { plazaError } from '../../plaza'
import { recoClear, recoDrop, recoMine, recoPick, recoUnmute, recoUnquiet, saveRecoMine, type RecoMine, type RecoMix } from '../../recoMine'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import './recoStrings'

const m = ref<RecoMine | null>(null)
const error = ref(''), toast = ref(''), busy = ref(false)
let timer = 0
function told(s: string) {
  toast.value = s
  clearTimeout(timer); timer = window.setTimeout(() => { toast.value = '' }, 1600)
}
// each change answers the page as it is after it
async function run(what: () => Promise<RecoMine>, say = t('rcs.saved')): Promise<boolean> {
  if (busy.value) return false
  busy.value = true; error.value = ''
  try { m.value = await what(); told(say); return true } catch (e) { error.value = plazaError(e); return false } finally { busy.value = false }
}
onMounted(async () => {
  document.title = t('rcs.title')
  try { m.value = await recoMine() } catch (e) { error.value = plazaError(e) }
})

async function setOn(e: Event) {
  const box = e.target as HTMLInputElement
  if (!box.checked && !confirm(t('rcs.off_confirm'))) { box.checked = true; return }
  if (!(await run(() => saveRecoMine({ on: box.checked })))) box.checked = !!m.value?.on
}
async function setOrders(e: Event) {
  const box = e.target as HTMLInputElement
  if (!(await run(() => saveRecoMine({ orders: box.checked })))) box.checked = !!m.value?.orders
}
const mixes: RecoMix[] = ['local', 'even', 'wide']
const setMix = (k: RecoMix) => { if (m.value && m.value.mix !== k) void run(() => saveRecoMine({ mix: k })) }
async function clear() {
  if (!confirm(t('rcs.clear_confirm'))) return
  await run(recoClear, t('rcs.cleared'))
}

// "+ 添加": every tag there is that is not theirs yet
const adding = ref(false), chosen = ref<number[]>([])
// so many are taken at a time (recoPicksMax in internal/app/reco_mine.go)
const MOST = 12
const full = computed(() => chosen.value.length >= MOST)
const rest = computed(() => {
  const v = m.value
  if (!v) return []
  const have = new Set([...v.tags, ...v.muted].map(x => x.id))
  return v.all.filter(x => !have.has(x.id))
})
function openAdd() { chosen.value = []; error.value = ''; adding.value = true }
const toggle = (id: number) => { chosen.value = chosen.value.includes(id) ? chosen.value.filter(x => x !== id) : full.value ? chosen.value : [...chosen.value, id] }
async function add() {
  if (await run(() => recoPick(chosen.value))) adding.value = false
}
const faceName = (f: { kind: string; name: string; name_en?: string }) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
</script>

<template>
  <MePage :title="t('rcs.title')" layout="narrow" back="/me/privacy">
    <MeIntro :title="t('rcs.intro')" :sub="t('rcs.intro_sub')" icon="M4 8h9M17 8h3M4 16h3M11 16h9M15 6a2 2 0 1 0 0 4 2 2 0 0 0 0-4zM9 14a2 2 0 1 0 0 4 2 2 0 0 0 0-4z" />
    <div v-if="error && !adding" class="banner bad" data-testid="reco-error">{{ error }}</div>
    <template v-if="m">
      <p class="how" data-testid="reco-how">{{ t('rcs.how') }}</p>

      <h2 class="sec">{{ t('rcs.h_taste') }}</h2>
      <div class="card me-rows" data-testid="reco-taste">
        <label class="sw"><span>{{ t('rcs.on') }}<small>{{ t('rcs.on_sub') }}</small></span><input :checked="m.on" type="checkbox" role="switch" data-testid="reco-on" data-help="rs-on" @change="setOn" /></label>
        <div v-if="m.on" class="mine" data-testid="reco-mine">
          <div class="mh"><b>{{ t('rcs.mine') }}</b><small>{{ t('rcs.mine_sub') }}</small></div>
          <p v-if="!m.tags.length" class="none" data-testid="reco-none">{{ t('rcs.none') }}</p>
          <ul v-else class="tags">
            <li v-for="x in m.tags" :key="x.id" data-testid="reco-tag" :data-id="x.id">
              <span class="tn"><b>{{ x.name }}</b><i v-if="x.new" data-testid="reco-tag-new">{{ t('rcs.new') }}</i>
                <span v-if="x.words?.length" class="ws">
                  <button v-for="w in x.words" :key="w.id" type="button" :title="t('rcs.drop', { name: w.word })" :aria-label="t('rcs.drop', { name: w.word })" data-testid="reco-word" :data-id="w.id" :disabled="busy" @click="run(() => recoDrop('kw', w.id))">{{ w.word }}<em aria-hidden="true">×</em></button>
                </span></span>
              <button type="button" class="x" :title="t('rcs.drop', { name: x.name })" :aria-label="t('rcs.drop', { name: x.name })" data-testid="reco-tag-drop" :disabled="busy" @click="run(() => recoDrop('tag', x.id))">×</button>
            </li>
          </ul>
          <div class="more">
            <button type="button" class="addb" data-testid="reco-add" :disabled="busy" @click="openAdd">{{ t('rcs.add') }}</button>
          </div>
        </div>
        <div v-if="m.muted.length" class="less" data-testid="reco-muted">
          <span class="lh">{{ t('rcs.less') }}</span>
          <span v-for="x in m.muted" :key="x.id" class="chip" :data-id="x.id">{{ t('rcs.less_days', { name: x.name, n: x.days ?? 0 }) }}
            <button type="button" data-testid="reco-unmute" :disabled="busy" @click="run(() => recoUnmute(x.id))">{{ t('rcs.back') }}</button></span>
        </div>
        <div v-if="m.quiet.length" class="less col" data-testid="reco-quiet">
          <span class="lh">{{ t('rcs.quiet') }}</span>
          <span v-for="x in m.quiet" :key="x.id" class="chip" :data-id="x.id">{{ faceName(x.face) }}
            <button type="button" data-testid="reco-unquiet" :disabled="busy" @click="run(() => recoUnquiet(x.id))">{{ t('rcs.back') }}</button></span>
        </div>
        <label class="sw"><span>{{ t('rcs.orders') }}<small>{{ t('rcs.orders_sub') }}</small></span><input :checked="m.orders" type="checkbox" role="switch" data-testid="reco-orders" @change="setOrders" /></label>
      </div>

      <h2 class="sec">{{ t('rcs.h_mix') }}</h2>
      <div class="card mix" data-testid="reco-mix" :data-mix="m.mix">
        <b>{{ t('rcs.mix') }}</b>
        <small>{{ t('rcs.mix_s.' + m.mix) }}</small>
        <div class="seg" role="radiogroup">
          <button v-for="k in mixes" :key="k" type="button" role="radio" :aria-checked="m.mix === k" :class="{ on: m.mix === k }" :data-mix="k" :disabled="busy" @click="setMix(k)">{{ t('rcs.mix.' + k) }}</button>
        </div>
      </div>

      <h2 class="sec">{{ t('rcs.h_log') }}</h2>
      <div class="card me-rows">
        <button type="button" class="clear" data-testid="reco-clear" :disabled="busy" @click="clear"><span><b>{{ t('rcs.clear') }}</b><small>{{ t('rcs.clear_sub') }}</small></span><span class="v">›</span></button>
      </div>
    </template>

    <div v-if="adding" class="sheet-mask" @click.self="adding = false">
      <div class="sheet" role="dialog" data-testid="reco-add-sheet">
        <div class="sheet-head"><b>{{ t('rcs.add_title') }}</b></div>
        <div class="sheet-body">
          <div v-if="error" class="banner bad" data-testid="reco-add-error">{{ error }}</div>
          <p v-if="!rest.length" class="none">{{ t('rcs.add_none') }}</p>
          <div class="chips">
            <button v-for="x in rest" :key="x.id" type="button" :class="{ on: chosen.includes(x.id) }" :aria-pressed="chosen.includes(x.id)" :disabled="full && !chosen.includes(x.id)" :data-tag="x.id" @click="toggle(x.id)">{{ x.name }}</button>
          </div>
        </div>
        <div class="sheet-foot"><p v-if="full" class="most" role="status" data-testid="reco-add-most">{{ t('rcs.add_most', { n: MOST }) }}</p>
          <button type="button" class="btn primary block" :disabled="busy || !chosen.length" data-testid="reco-add-ok" @click="add">{{ t('rcs.add_ok', { n: chosen.length }) }}</button></div>
      </div>
    </div>
    <div v-if="toast" class="me-toast" role="status" data-testid="reco-saved">{{ toast }}</div>
  </MePage>
</template>

<style scoped>
.how { margin: 0; background: #fffaf2; border: 1px solid #ecdcc4; border-radius: 12px; padding: 10px 12px; font-size: 12.5px; line-height: 1.65; color: #6f5a4b; }
.sec { margin: 6px 2px -4px; font-size: 12.5px; font-weight: 400; color: var(--muted); }
.sw { justify-content: space-between; }
.sw small, .clear small, .mix small, .mh small { color: var(--muted); font-size: 12px; display: block; font-weight: 400; line-height: 1.5; }
.sw input { appearance: none; -webkit-appearance: none; width: 46px; height: 28px; border-radius: 14px; background: #e3d6c4; position: relative; cursor: pointer; flex: none; border: 0; transition: background .2s; }
.sw input::after { content: ""; position: absolute; top: 3px; inset-inline-start: 3px; width: 22px; height: 22px; border-radius: 50%; background: #fff; box-shadow: 0 1px 3px rgba(0, 0, 0, .25); transition: inset-inline-start .2s; }
.sw input:checked { background: var(--red); }
.sw input:checked::after { inset-inline-start: 21px; }
.me-rows > .mine, .me-rows > .less { display: block; cursor: default; padding: 10px 0; }
.mh { display: grid; gap: 2px; }
.none { margin: 8px 0 0; font-size: 13px; color: var(--muted); }
.tags { list-style: none; margin: 6px 0 0; padding: 0; }
.tags li { display: flex; align-items: center; gap: 8px; min-height: 40px; padding: 4px 0; border-bottom: 1px solid var(--line); }
.tn { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.tn b { font-weight: 600; font-size: 14.5px; }
.tn i { font-style: normal; font-size: 10.5px; line-height: 16px; padding: 0 5px; border-radius: 4px; background: #fdeeea; color: var(--red); }
.ws { display: inline-flex; gap: 4px 8px; flex-wrap: wrap; min-width: 0; }
.ws button { border: 0; background: none; min-height: 0; padding: 0; font-size: 12px; color: #8a6d4f; cursor: pointer; display: inline-flex; align-items: center; gap: 2px; }
.ws em { font-style: normal; color: #c2b09a; }
.x { flex: none; border: 0; background: none; min-height: 0; width: 30px; height: 30px; padding: 0; font-size: 18px; line-height: 1; color: #b9a793; cursor: pointer; }
.more { padding-top: 10px; }
.addb { border: 1px dashed #d9b98a; background: #fffaf2; border-radius: 999px; min-height: 0; padding: 4px 14px; font-size: 13px; color: var(--red); cursor: pointer; }
.less { display: flex !important; flex-wrap: wrap; align-items: center; gap: 6px 8px; }
.less.col .lh { flex-basis: 100%; }
.lh { font-size: 12.5px; color: var(--muted); }
.chip { display: inline-flex; align-items: center; gap: 8px; background: #f3ead9; border-radius: 999px; padding: 3px 4px 3px 12px; font-size: 12.5px; color: #6f5a4b; }
.chip button { border: 0; background: none; min-height: 0; padding: 2px 8px; font-size: 12.5px; font-weight: 600; color: var(--red); cursor: pointer; }
.mix { display: grid; gap: 4px; }
.mix b { font-weight: 600; }
.seg { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; margin-top: 8px; }
.seg button { border: 1px solid #e3d2b8; background: #fffaf2; border-radius: 10px; min-height: 40px; padding: 6px 4px; font-size: 13.5px; color: #5a4636; cursor: pointer; }
.seg button.on { border-color: var(--red); background: #fdeeea; color: var(--red); font-weight: 700; }
.clear span:first-child { display: grid; gap: 2px; }
.clear b { color: var(--red); font-weight: 600; }
.chips { display: flex; flex-wrap: wrap; gap: 8px; }
.chips button { border: 1px solid #e3d2b8; background: #fffaf2; border-radius: 999px; min-height: 0; padding: 6px 14px; font-size: 14px; color: #5a4636; cursor: pointer; }
.chips button:disabled { opacity: .5; cursor: default; }
.most { margin: 0 0 8px; font-size: 12.5px; color: var(--muted); text-align: center; }
.chips button.on { border-color: var(--red); background: #fdeeea; color: var(--red); font-weight: 600; }
</style>
