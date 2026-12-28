<script setup lang="ts">
// 交资料核验 (docs/HOMES_DESIGN.md FY59, §23.10): /me/homes/<码>/check, and
// /merchant/homes/<码>/check (bid set). What to send for which kind of
// papers, the photos one at a time (sealed by the server; only the ones
// added here are shown again, from this device), a note, then all at once to
// the platform; while it waits, a way to take them back; its answer, and the
// mark the home carries.
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { houseDate, papersText } from '../../homes'
import { CHECK_NOTE_MAX, addCheckPhoto, checkError, dropCheckPhoto, houseCheck, sendCheck, takeBackCheck, type HouseCheck } from '../../homesCheck'
import PlazaPage from '../plaza/PlazaPage.vue'
import StoreFrame from './store/StoreFrame.vue'

const props = defineProps<{ code: string; bid?: number }>()
const store = !!props.bid
const c = ref<HouseCheck | null>(null)
const error = ref(''), busy = ref(false), adding = ref(0)
const f = reactive({ kind: '', note: '' })
// the photos added from here: shown again from this device
const seen = reactive(new Map<number, string>())

const editable = computed(() => !c.value || c.value.status === 'none' || c.value.status === 'draft')
// after a decision one may send again; till then the last answer shows
const again = ref(false)
const showForm = computed(() => editable.value || again.value)
const soon = computed(() => !!c.value?.papers && new Date(c.value.papers.until).getTime() - Date.now() < 30 * 86400000)

async function load() {
  try {
    c.value = await houseCheck(props.code, props.bid)
    if (!f.kind || !c.value.kinds.includes(f.kind)) f.kind = c.value.status === 'draft' && c.value.kind ? c.value.kind : c.value.kinds[0]
    error.value = ''
  } catch (e) { error.value = checkError(e) }
}
onMounted(load)
onBeforeUnmount(() => { for (const u of seen.values()) URL.revokeObjectURL(u) })

async function add(e: Event) {
  const el = e.target as HTMLInputElement, files = [...(el.files ?? [])]
  el.value = ''
  error.value = ''
  for (const file of files) {
    // those of an answer given are not this one's: it starts with none
    if (c.value?.status === 'draft' && c.value.files.length >= c.value.max) { error.value = t('fy.ck.e.full'); break }
    adding.value++
    try {
      // a decided one's photos are not this draft's
      const before = new Set(c.value?.status === 'draft' ? c.value.files : [])
      c.value = await addCheckPhoto(props.code, file, props.bid)
      const n = c.value.files.find(x => !before.has(x))
      if (n) seen.set(n, URL.createObjectURL(file))
    } catch (err) { error.value = checkError(err); adding.value--; break }
    adding.value--
  }
}
async function drop(n: number) {
  busy.value = true
  try {
    c.value = await dropCheckPhoto(props.code, n, props.bid)
    const u = seen.get(n)
    if (u) { URL.revokeObjectURL(u); seen.delete(n) }
  } catch (e) { error.value = checkError(e) }
  busy.value = false
}
async function send() {
  busy.value = true; error.value = ''
  try { c.value = await sendCheck(props.code, f.kind, f.note.trim(), props.bid); again.value = false; window.scrollTo(0, 0) } catch (e) { error.value = checkError(e) }
  busy.value = false
}
async function takeBack() {
  if (!confirm(t('fy.ck.back_ok'))) return
  busy.value = true; error.value = ''
  try {
    c.value = await takeBackCheck(props.code, props.bid)
    for (const u of seen.values()) URL.revokeObjectURL(u)
    seen.clear()
  } catch (e) { error.value = checkError(e) }
  busy.value = false
}

const frame = computed(() => store ? { title: t('fy.ck.title'), back: '/merchant/homes', narrow: true }
  : { channel: 'homes', title: t('fy.ck.title'), back: '/me/homes', open: false, narrow: true, tab: 'me' })
</script>

<template>
  <component :is="store ? StoreFrame : PlazaPage" v-bind="frame">
    <div v-if="!c && !error" class="muted">{{ t('loading') }}</div>
    <div v-if="error" class="banner bad" data-testid="hc-error">{{ error }}</div>
    <template v-if="c">
      <section class="card hk-head">
        <router-link :to="`/homes/${c.code}`" class="hk-home"><b>{{ c.title }}</b><small>{{ c.code }}</small></router-link>
        <p class="small muted">{{ t('fy.ck.why') }}</p>
        <div v-if="c.papers" class="hk-mark" data-testid="hc-mark" :data-kind="c.papers.kind">
          <b>✓ {{ papersText(c.papers) }}</b><small>{{ t('fy.ck.until', { d: houseDate(c.papers.until) }) }}</small>
        </div>
      </section>

      <section v-if="c.status !== 'none'" class="card hk-state" data-testid="hc-state" :data-status="c.status">
        <b :class="c.status">{{ t('fy.ck.st.' + c.status) }}</b>
        <small v-if="c.kind && c.status !== 'draft'">{{ t('fy.ck.kind.' + c.kind) }}<template v-if="c.sent_at"> · {{ t('fy.ck.sent_on', { d: houseDate(c.sent_at) }) }}</template></small>
        <p v-if="c.status === 'refused' && c.reason" class="why" data-testid="hc-reason">{{ t('fy.ck.why_not', { r: c.reason }) }}</p>
        <div class="acts">
          <button v-if="c.status === 'pending'" type="button" class="btn small link bad" :disabled="busy" data-testid="hc-back" @click="takeBack">{{ t('fy.ck.back') }}</button>
          <button v-if="(c.status === 'refused' || c.status === 'ok' && (soon || !c.papers)) && !again" type="button" class="btn small primary" data-testid="hc-again"
            @click="again = true">{{ c.status === 'ok' ? t('fy.ck.renew') : t('fy.ck.again') }}</button>
        </div>
      </section>

      <form v-if="showForm" class="card hk-form" data-testid="hc-form" @submit.prevent="send">
        <h3>{{ t('fy.ck.kind_h') }}</h3>
        <label v-for="k in c.kinds" :key="k" class="hk-kind" :class="{ on: f.kind === k }" :data-kind="k">
          <input v-model="f.kind" type="radio" name="kind" :value="k" />
          <span><b>{{ t('fy.ck.kind.' + k) }}</b><small>{{ t('fy.ck.kind.' + k + '_d') }}</small></span>
        </label>

        <h3>{{ t('fy.ck.photos_h', { n: c.max }) }}</h3>
        <div class="hk-photos">
          <div v-for="n in (c.status === 'draft' ? c.files : [])" :key="n" class="hk-ph" data-testid="hc-photo" :data-n="n">
            <img v-if="seen.get(n)" :src="seen.get(n)" alt="" />
            <span v-else class="kept">🔒 {{ t('fy.ck.kept') }}</span>
            <small>{{ t('fy.ck.photo_n', { n }) }}</small>
            <button type="button" class="x" :disabled="busy" :aria-label="t('fy.ck.drop')" data-testid="hc-photo-drop" @click="drop(n)">×</button>
          </div>
          <label v-if="(c.status === 'draft' ? c.files.length : 0) < c.max" class="hk-add" :class="{ busy: adding }" data-testid="hc-add">
            <input type="file" accept="image/*" multiple hidden data-testid="hc-file" :disabled="!!adding" @change="add" />
            {{ adding ? t('fy.ck.adding') : t('fy.ck.add') }}
          </label>
        </div>
        <p class="small muted hk-privacy">🔒 {{ t('fy.ck.privacy') }}</p>

        <label class="hk-note"><span>{{ t('fy.ck.note') }}</span>
          <textarea v-model="f.note" rows="2" :maxlength="CHECK_NOTE_MAX" :placeholder="t('fy.ck.note_ph')" data-testid="hc-note"></textarea></label>
        <div class="acts">
          <button class="btn primary" :disabled="busy || !!adding || c.status !== 'draft' || !c.files.length" data-testid="hc-send">{{ t('fy.ck.send') }}</button>
          <button v-if="c.status === 'draft'" type="button" class="btn small link bad" :disabled="busy" data-testid="hc-drop-all" @click="takeBack">{{ t('fy.ck.back') }}</button>
        </div>
      </form>
    </template>
  </component>
</template>

<style scoped>
.card h3 { margin: 12px 0 8px; font-size: 15px; }
.card h3:first-child { margin-top: 0; }
.hk-head { display: grid; gap: 6px; }
.hk-home { display: flex; gap: 8px; align-items: baseline; text-decoration: none; color: var(--ink); }
.hk-home small { color: var(--muted); }
.hk-mark { display: grid; gap: 2px; background: #e7f4ec; border-radius: 10px; padding: 8px 12px; }
.hk-mark b { color: #23784b; }
.hk-mark small { color: #3f6b52; font-size: 12.5px; }
.hk-state { display: grid; gap: 4px; }
.hk-state b { font-size: 15px; color: #a15c07; }
.hk-state b.ok { color: #23784b; }
.hk-state b.refused { color: var(--red); }
.hk-state small { color: var(--muted); }
.why { margin: 4px 0 0; color: var(--red); font-size: 13.5px; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 8px; }
.hk-kind { display: flex; gap: 10px; align-items: flex-start; border: 1px solid #eadbc6; border-radius: 10px; padding: 10px 12px; margin-bottom: 8px; cursor: pointer; }
.hk-kind.on { border-color: var(--red); background: #fdf4ef; }
.hk-kind input { margin-top: 3px; accent-color: var(--red); }
.hk-kind span { display: grid; gap: 2px; }
.hk-kind small { color: var(--muted); font-size: 12.5px; line-height: 1.5; }
.hk-photos { display: grid; grid-template-columns: repeat(auto-fill, minmax(104px, 1fr)); gap: 8px; }
.hk-ph { position: relative; display: grid; grid-template-rows: 1fr auto; aspect-ratio: 3 / 4; background: #f6efe4; border-radius: 8px; overflow: hidden; }
.hk-ph img { width: 100%; height: 100%; object-fit: cover; min-height: 0; }
.hk-ph .kept { display: grid; place-items: center; font-size: 12px; color: var(--muted); text-align: center; padding: 6px; }
.hk-ph small { font-size: 12px; text-align: center; padding: 2px 0 4px; color: #6b5444; background: rgba(255, 255, 255, .85); }
.hk-ph .x { position: absolute; top: 4px; right: 4px; width: 26px; height: 26px; min-height: 0; padding: 0; border: 0; border-radius: 50%; background: rgba(30, 20, 14, .6); color: #fff; font-size: 16px; line-height: 1; cursor: pointer; }
.hk-add { display: grid; place-items: center; aspect-ratio: 3 / 4; border: 1.5px dashed #d4b897; border-radius: 8px; color: var(--red); font-size: 13.5px; cursor: pointer; text-align: center; padding: 6px; }
.hk-add.busy { opacity: .6; cursor: progress; }
.hk-privacy { margin: 10px 0 0; line-height: 1.6; }
.hk-note { display: grid; gap: 4px; margin-top: 12px; font-size: 14px; }
.hk-note textarea { width: 100%; box-sizing: border-box; }
</style>
