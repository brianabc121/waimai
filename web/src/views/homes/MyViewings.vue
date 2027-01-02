<script setup lang="ts">
// 我的看房, /me/viewings (docs/HOMES_DESIGN.md FY35, FY37, FY38): the visits
// one asked for and the visits of one's homes, the coming first. After a
// visit the visitor says how it was (?said=<id> from the notice): as listed,
// a bit different (how), not this home or no such home, money asked first,
// or it did not happen; the lister says whether they came (?came=<id>) and
// may answer once what a visitor said (?said=<id> on their side).
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { pinPrice } from '../../homesNav'
import {
  SAID_ANSWERS, SAID_DIFFERS, SAID_MISSED, moreError, myViewings, replySaid, saidText, sayViewing, viewingCame, whenText, type HouseViewing,
} from '../../homesMore'
import MeIntro from '../me/MeIntro.vue'
import PlazaPage from '../plaza/PlazaPage.vue'

const route = useRoute(), router = useRouter()
const saidId = Number(route.query.said) || 0, cameId = Number(route.query.came) || 0
const list = ref<HouseViewing[] | null>(null), error = ref(''), note = ref(''), busy = ref(0)
const tab = ref<'mine' | 'theirs'>('mine')
async function load() {
  try {
    const first = !list.value
    list.value = await myViewings(); error.value = ''
    // the one its notice is of says which tab, once: not after each answer
    const v = first ? list.value.find(x => x.id === (saidId || cameId)) : undefined
    if (v) tab.value = v.mine ? 'mine' : 'theirs'
  } catch (e) { error.value = moreError(e) }
}
onMounted(async () => { if (await loadCustomer()) void load(); else void router.replace(loginRoute(route.fullPath)) })
const rows = computed(() => (list.value ?? []).filter(v => v.mine === (tab.value === 'mine')))
const past = (v: HouseViewing) => new Date(v.at).getTime() < Date.now()
const say = (s: string) => { note.value = s; window.setTimeout(() => { if (note.value === s) note.value = '' }, 3500) }
// the visitor's word (FY37)
const form = reactive<Record<number, { answer: string; differs: string[]; missed: string; note: string }>>({})
const formOf = (v: HouseViewing) => (form[v.id] ??= { answer: '', differs: [], missed: '', note: '' })
const canSay = (v: HouseViewing) => v.mine && v.state === 'confirmed' && past(v) && !v.feedback
const fillable = (id: number) => { const f = form[id]; return !!f && !!f.answer && (f.answer !== 'differs' || f.differs.length > 0) && (f.answer !== 'missed' || !!f.missed) }
async function sendSaid(v: HouseViewing) {
  const f = formOf(v)
  if (!fillable(v.id)) return
  busy.value = v.id
  try {
    await sayViewing(v.id, { answer: f.answer, differs: f.answer === 'differs' ? f.differs : undefined, missed: f.answer === 'missed' ? f.missed : undefined, note: f.note.trim() })
    say(t('fy.s.done')); await load()
  } catch (e) { say(moreError(e)) } finally { busy.value = 0 }
}
const toggleDiffer = (v: HouseViewing, d: string) => { const f = formOf(v); f.differs = f.differs.includes(d) ? f.differs.filter(x => x !== d) : [...f.differs, d] }
// the lister's: did they come (FY38), and the answer once (FY40)
const canCame = (v: HouseViewing) => !v.mine && v.state === 'confirmed' && past(v) && !v.came
async function came(v: HouseViewing, yes: boolean) {
  busy.value = v.id
  try { await viewingCame(v.id, yes); say(t('fy.c.done')); await load() } catch (e) { say(moreError(e)) } finally { busy.value = 0 }
}
const replies = reactive<Record<number, string>>({})
const canReply = (v: HouseViewing) => !v.mine && !!v.feedback && !v.feedback.reply && v.feedback.answer === 'differs'
async function reply(v: HouseViewing) {
  const r = (replies[v.id] ?? '').trim()
  if (!r) return
  busy.value = v.id
  try { await replySaid(v.id, r); await load() } catch (e) { say(moreError(e)) } finally { busy.value = 0 }
}
const stateText = (v: HouseViewing) => v.state === 'cancelled' && v.cancel_by
  ? t('fy.mv.cancel_by', { who: v.cancel_by === (v.mine ? 'customer' : 'other') ? t('fy.mv.you') : t('fy.mv.they') }) : t('fy.mv.st.' + v.state)
</script>

<template>
  <PlazaPage channel="homes" :title="t('fy.mv.title')" back="/me/homes" :open="false" list tab="me">
    <MeIntro :title="t('fy.mv.title')" :sub="t('fy.mv.intro')" icon="M4 11 12 4l8 7M6 9.5V20h12V9.5M9 14h6" />
    <div class="tabs" role="tablist">
      <button v-for="k in (['mine', 'theirs'] as const)" :key="k" type="button" role="tab" :aria-selected="tab === k" :class="{ on: tab === k }" :data-tab="k" data-testid="viewings-tab" @click="tab = k">{{ t('fy.mv.' + k) }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="!list && !error" class="muted">{{ t('loading') }}</div>
    <div v-else-if="list && !rows.length" class="card empty" data-testid="viewings-none">{{ t('fy.mv.none') }}</div>
    <div class="own-list">
    <div v-for="v in rows" :key="v.id" class="card vr" :class="{ hot: v.id === saidId || v.id === cameId }" data-testid="viewing-row" :data-id="v.id" :data-state="v.state">
      <router-link :to="`/homes/${v.house.code}`" class="pin">
        <span class="cv"><img v-if="v.house.cover" v-small="60" :src="v.house.cover.url" alt="" /></span>
        <span class="tx"><b>{{ v.house.title }}</b><small>{{ pinPrice(v.house) }}</small></span>
      </router-link>
      <p class="ln"><b>{{ whenText(v.at) }}</b> · {{ t('fy.vc.n', { n: v.people }) }} · <span class="st" :class="v.state">{{ stateText(v) }}</span>
        <span v-if="past(v) && v.state === 'confirmed'" class="muted"> · {{ t('fy.mv.past') }}</span></p>
      <p class="small muted">{{ v.mine ? t('fy.mv.with', { who: v.who.name }) : t('fy.mv.by', { who: v.who.name }) }}
        <template v-if="v.agent"> · {{ t('fy.mv.agent', { n: v.agent }) }}</template>
        · <router-link :to="`/me/deals/${v.thread_id}`" class="lnk">{{ t('fy.v.go_chat') }} ›</router-link></p>
      <p v-if="v.cancel_note" class="small muted">“{{ v.cancel_note }}”</p>
      <p v-if="v.came" class="small" data-testid="viewing-came-said">{{ t('fy.mv.came.' + v.came) }}</p>

      <!-- the visitor says how it was (FY37) -->
      <div v-if="canSay(v)" class="said-f" data-testid="viewing-said-form">
        <b>{{ t('fy.s.h') }}</b>
        <label v-for="a in SAID_ANSWERS" :key="a" class="opt"><input v-model="formOf(v).answer" type="radio" :value="a" :data-answer="a" data-testid="said-answer" /> {{ t('fy.s.' + a) }}</label>
        <div v-if="formOf(v).answer === 'differs'" class="chips">
          <button v-for="d in SAID_DIFFERS" :key="d" type="button" :class="{ on: formOf(v).differs.includes(d) }" :data-differs="d" data-testid="said-differs" @click="toggleDiffer(v, d)">{{ t('fy.s.d.' + d) }}</button></div>
        <div v-if="formOf(v).answer === 'missed'" class="chips">
          <button v-for="m in SAID_MISSED" :key="m" type="button" :class="{ on: formOf(v).missed === m }" :data-missed="m" data-testid="said-missed" @click="formOf(v).missed = m">{{ t('fy.s.m.' + m) }}</button></div>
        <small v-if="formOf(v).answer === 'fake' || formOf(v).answer === 'pay_first'" class="warn">{{ t('fy.s.platform') }}</small>
        <input v-model="formOf(v).note" maxlength="100" :placeholder="t('fy.s.note')" data-testid="said-note" />
        <button type="button" class="btn primary small" :disabled="!fillable(v.id) || busy === v.id" data-testid="said-send" @click="sendSaid(v)">{{ t('fy.s.send') }}</button>
      </div>
      <p v-else-if="v.feedback" class="small fb" data-testid="viewing-feedback" :data-answer="v.feedback.answer">
        {{ v.mine ? t('fy.mv.said', { a: saidText(v.feedback) }) : saidText(v.feedback) }}<template v-if="v.feedback.note"> · “{{ v.feedback.note }}”</template>
        <template v-if="v.feedback.reply"><br /><span class="muted">{{ t('fy.seen.reply', { r: v.feedback.reply }) }}</span></template></p>

      <!-- the lister: did they come, and the answer once -->
      <div v-if="canCame(v)" class="acts" data-testid="viewing-came">
        <span>{{ t('fy.c.h') }}</span>
        <button type="button" class="btn small" :disabled="busy === v.id" data-testid="viewing-came-no" @click="came(v, false)">{{ t('fy.c.no') }}</button>
        <button type="button" class="btn small primary" :disabled="busy === v.id" data-testid="viewing-came-yes" @click="came(v, true)">{{ t('fy.c.yes') }}</button>
      </div>
      <div v-if="canReply(v)" class="rep" data-testid="viewing-reply">
        <input v-model="replies[v.id]" maxlength="100" :placeholder="t('fy.r.ph')" :aria-label="t('fy.r.h')" data-testid="viewing-reply-text" />
        <button type="button" class="btn small" :disabled="!(replies[v.id] ?? '').trim() || busy === v.id" data-testid="viewing-reply-send" @click="reply(v)">{{ t('fy.r.send') }}</button>
      </div>
    </div>
    </div>
    <div v-if="note" class="mv-note" role="status" data-testid="viewings-note">{{ note }}</div>
  </PlazaPage>
</template>

<style scoped>
.tabs { display: flex; gap: 6px; }
.tabs button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 5px 14px; font: inherit; font-size: 14px; cursor: pointer; color: #5b4636; }
.tabs button.on { border-color: var(--red); background: #fbeee9; color: var(--red); font-weight: 600; }
.empty { text-align: center; color: var(--muted); padding: 28px 12px; }
.vr { display: grid; gap: 6px; }
.vr.hot { box-shadow: 0 0 0 2px var(--red); }
.vr p { margin: 0; }
.pin { display: flex; gap: 10px; align-items: center; text-decoration: none; color: var(--ink); }
.cv { flex: none; width: 60px; height: 46px; border-radius: 6px; overflow: hidden; background: #efe6d8; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.tx { display: grid; min-width: 0; }
.tx b { font-size: 14.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tx small { color: var(--red); font-size: 13px; }
.ln { font-size: 14px; }
.st { font-weight: 600; color: #8a5a12; }
.st.confirmed { color: #23784b; }
.st.declined, .st.cancelled { color: var(--muted); }
.lnk { color: var(--red); }
.said-f { display: grid; gap: 6px; background: #faf5ec; border-radius: 10px; padding: 10px; }
.opt { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.opt input { accent-color: var(--red); }
.chips { display: flex; flex-wrap: wrap; gap: 6px; padding-inline-start: 22px; }
.chips button { border: 1px solid #e3d2bb; background: #fff; border-radius: 999px; min-height: 0; padding: 3px 12px; font: inherit; font-size: 13px; cursor: pointer; }
.chips button.on { border-color: var(--red); background: #fbeee9; color: var(--red); }
.warn { color: var(--red); }
.said-f input[maxlength], .rep input { font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 8px; padding: 6px 10px; }
.said-f .btn { justify-self: end; }
.fb { background: #f1f8f3; border-radius: 8px; padding: 6px 10px; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: 14px; }
.acts span { flex: 1; }
.rep { display: flex; gap: 8px; }
.rep input { flex: 1; min-width: 0; }
.mv-note { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
