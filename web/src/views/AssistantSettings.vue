<script setup lang="ts">
// A store's message assistant in four tabs (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §8.2):
// the settings (on or off, how it answers, its name and first sentence, the
// kinds of request it takes, this month's counts), the knowledge it learnt,
// the weekly report, and a box to try it (docs/MESSAGE_ASSISTANT_DESIGN.md §7.4).
// Only counts: the store never sees tokens or costs (Q9).
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../i18n'
import { currentRole, session } from '../session'
import '../officeStrings'
import './chat/chatpane.css'
import AssistCards from './chat/AssistCards.vue'
import KnowledgeTab from './assist/KnowledgeTab.vue'
import WeeklyTab from './assist/WeeklyTab.vue'
import { STORE_INTENTS, intentName, saveStoreAssistant, storeAssistTry, storeAssistant, storeAssistStats, storeMemoryPeople,
  type AssistPlatform, type AssistSettings, type AssistStats, type AssistTryLine, type AssistTryOut, type MemoryPerson } from '../assist'
import { get } from '../api'
import { fmtSetting, type StoreHQSettings } from '../hqSettings'

const bid = session.branchId!
const set = ref<AssistSettings | null>(null), platform = ref<AssistPlatform | null>(null)
const stats = ref<AssistStats | null>(null)
const error = ref(''), note = ref(''), saving = ref(false)
const store = computed(() => currentRole()?.branch_name ?? '')

async function load() {
  try {
    const r = await storeAssistant(bid)
    set.value = r.settings; platform.value = r.platform
  } catch (e) { error.value = (e as Error).message }
  hqs.value = await get<StoreHQSettings>(`/merchant/branches/${bid}/hq-settings`).catch(() => null)
  stats.value = await storeAssistStats(bid).catch(() => null)
}
onMounted(load)

// the head office may lock the switch and when it answers, or suggest them
// (docs/CHAIN_DESIGN.md §24.21)
const hqs = ref<StoreHQSettings | null>(null)
const hqLocked = computed(() => !!hqs.value?.locks.assist)
const hqSuggest = computed(() => {
  const v = hqs.value?.suggested.assist
  const s = set.value
  if (!v || !s || hqLocked.value) return ''
  const mine = fmtSetting('assist', { on: s.enabled, when: s.mode as 'instant' | 'idle' | 'closed' }, '')
  return fmtSetting('assist', v, '') === mine ? '' : t('ls.st.suggested', { v: fmtSetting('assist', v, '') })
})

// the tab is in the address, so a link can open the knowledge or the report
type Tab = 'settings' | 'knowledge' | 'weekly' | 'try'
const TABS: Tab[] = ['settings', 'knowledge', 'weekly', 'try']
const route = useRoute(), router = useRouter()
const tab = ref<Tab>(TABS.includes(route.query.tab as Tab) ? route.query.tab as Tab : 'settings')
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v === 'settings' ? undefined : v } }) })

function fail(e: unknown) {
  const code = (e as { code?: string }).code ?? ''
  error.value = code === 'ASSIST_NEEDS_AI' ? t('ast.s.needs_ai') : code === 'HQ_SETTING' ? t('ls.e.HQ_SETTING') : (e as Error).message
}
async function save() {
  if (!set.value) return
  saving.value = true; error.value = ''; note.value = ''
  try { set.value = await saveStoreAssistant(bid, set.value); note.value = t('saved') } catch (e) { fail(e) }
  saving.value = false
}
function toggleIntent(k: string) {
  const s = set.value!
  s.intents = s.intents.includes(k) ? s.intents.filter(x => x !== k) : STORE_INTENTS.filter(x => x === k || s.intents.includes(x))
}
// the extra booking questions and the words that always go to the staff
function addTo(list: string[], v: { value: string }, most: number) {
  const x = v.value.trim()
  if (x && !list.includes(x) && list.length < most) list.push(x)
  v.value = ''
}

// ---- try it: the staff play the customer ----
interface TryLine extends AssistTryLine { out?: AssistTryOut; gate?: boolean }
const lines = ref<TryLine[]>([]), ask = ref(''), trying = ref(false), tryError = ref('')
const tryBox = ref<HTMLElement | null>(null)
// "以某位顾客的身份试": with what it remembers of one of the store's customers (§8.2)
const people = ref<MemoryPerson[] | null>(null), as = ref(0)
watch(tab, async v => {
  if (v !== 'try' || people.value) return
  people.value = (await storeMemoryPeople(bid).catch(() => null))?.people ?? []
}, { immediate: true })
// run: each start over is a conversation of its own; an answer to the one
// before is dropped, not put into this one (review 5b80f72 F10b-6)
let run = 0
function restart() { run++; lines.value = []; trying.value = false; tryError.value = '' }
watch(as, restart)
async function tryIt(text = ask.value) {
  text = text.trim()
  if (!text || trying.value) return
  lines.value.push({ from: 'customer', text }); ask.value = ''; tryError.value = ''
  trying.value = true
  const n = run, asked = lines.value[lines.value.length - 1]
  void nextTick(() => { if (tryBox.value) tryBox.value.scrollTop = tryBox.value.scrollHeight })
  try {
    const out = await storeAssistTry(bid, lines.value.map(l => ({ from: l.from, text: l.text })), '', as.value)
    if (n !== run) return
    // a pleasantry: the code answers nothing (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §4)
    if (out.gate) asked.gate = true
    else lines.value.push({ from: 'assistant', text: out.reply, out })
  } catch (e) { if (n === run) tryError.value = (e as Error).message }
  if (n !== run) return
  trying.value = false
  void nextTick(() => { if (tryBox.value) tryBox.value.scrollTop = tryBox.value.scrollHeight })
}
const lastOut = computed(() => { const l = lines.value[lines.value.length - 1]; return l?.from === 'assistant' ? l.out : undefined })

const pct = (a: number, b: number) => b ? Math.round(a * 100 / b) + '%' : '—'
const off = computed(() => !!platform.value && !platform.value.on)
const greetingHint = computed(() => t('ast.s.greeting_default', { store: store.value, name: set.value?.name || t('ast.default_name') }))
const word = reactive({ value: '' }), q = reactive({ value: '' })
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page as-page" data-testid="assistant-page">
    <div class="ox-head">
      <div><h1>{{ t('ast.nav') }}</h1><p class="ox-sub">{{ t('ast.s.sub') }}</p></div>
      <div v-if="tab === 'settings'" class="ox-acts"><button class="btn primary" :disabled="!set || saving" data-testid="as-save" @click="save">{{ t('save') }}</button></div>
    </div>
    <nav class="ox-tabs as-tabs" data-testid="as-tabs">
      <button v-for="x in TABS" :key="x" type="button" :class="{ on: tab === x }" :data-testid="'as-tab-' + x" @click="tab = x">{{ t('kb.tab.' + x) }}</button>
    </nav>
    <div v-if="error" class="banner bad" data-testid="as-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="as-note">{{ note }}</div>
    <div v-if="off" class="banner warn" data-testid="as-platform-off">{{ t('ast.s.platform_off') }}</div>

    <div v-if="set && tab === 'settings'" class="ox-split wide as-body">
      <div class="ox-stack">
        <section class="ox-panel as-main">
          <label class="as-on">
            <input v-model="set.enabled" type="checkbox" class="as-switch" data-testid="as-enabled" :disabled="hqLocked" />
            <b>{{ t('ast.s.on') }}</b>
            <span v-if="hqLocked" class="hq-mark lock" data-hq="assist" :title="t('ls.st.locked_hint')">{{ t('ls.st.locked') }}</span>
            <span v-else-if="hqSuggest" class="hq-mark" data-hq="assist">{{ hqSuggest }}</span>
            <span v-if="platform?.on" class="small muted">{{ t('ast.s.platform_on', { n: platform.daily_cases }) }}</span>
          </label>
          <div class="as-two">
            <fieldset class="as-modes" :disabled="!set.enabled || hqLocked">
              <legend>{{ t('ast.s.mode') }}</legend>
              <label><input v-model="set.mode" type="radio" value="instant" data-testid="as-mode-instant" /> <span>{{ t('ast.s.mode_instant') }}<small>{{ t('ast.s.mode_instant_hint') }}</small></span></label>
              <label><input v-model="set.mode" type="radio" value="idle" data-testid="as-mode-idle" /> <span>{{ t('ast.s.mode_idle') }}
                <select v-model.number="set.idle_minutes" :disabled="set.mode !== 'idle'" data-testid="as-idle"><option v-for="n in [1, 3, 5]" :key="n" :value="n">{{ t('ast.s.wait', { n }) }}</option></select></span></label>
              <label><input v-model="set.mode" type="radio" value="closed" data-testid="as-mode-closed" /> <span>{{ t('ast.s.mode_closed') }}<small>{{ t('ast.s.mode_closed_hint') }}</small></span></label>
            </fieldset>
            <div class="as-fields">
              <label>{{ t('ast.s.name') }}<input v-model="set.name" maxlength="12" :placeholder="t('ast.default_name')" data-testid="as-name" /></label>
              <small class="muted">{{ t('ast.s.name_hint') }}</small>
              <label>{{ t('ast.s.greeting') }}<textarea v-model="set.greeting" rows="3" maxlength="200" :placeholder="greetingHint" data-testid="as-greeting"></textarea></label>
              <small class="muted">{{ t('ast.s.greeting_hint') }}</small>
            </div>
          </div>
        </section>

        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('ast.s.intents') }}</h2><span class="small muted">{{ t('ast.s.intents_hint') }}</span></div>
          <div class="as-intents">
            <label v-for="k in STORE_INTENTS" :key="k"><input type="checkbox" :checked="set.intents.includes(k)" data-testid="as-intent" :data-k="k" @change="toggleIntent(k)" /> {{ intentName(k) }}</label>
          </div>
          <div class="as-chips">
            <span class="small muted">{{ t('ast.s.booking') }}</span>
            <i v-for="(x, i) in set.booking_questions" :key="x" class="as-chip">{{ x }}<button type="button" :aria-label="t('delete')" @click="set.booking_questions.splice(i, 1)">×</button></i>
            <form v-if="set.booking_questions.length < 5" class="as-add" @submit.prevent="addTo(set.booking_questions, q, 5)">
              <input v-model="q.value" maxlength="60" :placeholder="t('ast.s.q_ph')" data-testid="as-q-new" /><button class="btn small" :disabled="!q.value.trim()">+ {{ t('ast.s.add_q') }}</button>
            </form>
          </div>
          <label class="as-on as-promote">
            <input v-model="set.promote" type="checkbox" class="as-switch" data-testid="as-promote" />
            <span><b>{{ t('ast.s.promote') }}</b><small class="muted">{{ t('ast.s.promote_hint') }}</small></span>
          </label>
          <label class="as-on as-promote">
            <input v-model="set.learn_review" type="checkbox" class="as-switch" data-testid="as-learn-review" />
            <span><b>{{ t('kb.review') }}</b><small class="muted">{{ t('kb.review_hint') }}</small></span>
          </label>
          <label class="as-on as-promote">
            <input v-model="set.remember" type="checkbox" class="as-switch" data-testid="as-remember" />
            <span><b>{{ t('ast.s.remember') }}</b><small class="muted">{{ t('ast.s.remember_hint') }}</small>
              <small v-if="platform && platform.memory === false" class="as-warn" data-testid="as-remember-off">{{ t('ast.s.remember_platform_off') }}</small></span>
          </label>
        </section>

        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('ast.s.words') }}</h2><span class="small muted">{{ t('ast.s.words_hint') }}</span></div>
          <div class="as-chips">
            <i class="as-chip locked">🔒 {{ t('ast.s.locked') }}</i>
            <i v-for="(x, i) in set.handoff_words" :key="x" class="as-chip">{{ x }}<button type="button" :aria-label="t('delete')" @click="set.handoff_words.splice(i, 1)">×</button></i>
            <form v-if="set.handoff_words.length < 30" class="as-add" @submit.prevent="addTo(set.handoff_words, word, 30)">
              <input v-model="word.value" maxlength="20" :placeholder="t('ast.s.word_ph')" data-testid="as-word-new" /><button class="btn small" :disabled="!word.value.trim()">+ {{ t('ast.s.add_word') }}</button>
            </form>
          </div>
        </section>
      </div>

      <div class="ox-stack">
        <section class="ox-panel" data-testid="as-stats">
          <div class="ox-panel-h"><h2>{{ t('ast.s.month') }}</h2></div>
          <div class="as-stats">
            <div><b>{{ stats?.cases ?? 0 }}</b><small>{{ t('ast.s.st_cases') }}</small></div>
            <div><b>{{ stats?.handed ?? 0 }}</b><small>{{ t('ast.s.st_handed') }}</small></div>
            <div><b>{{ stats?.answered ?? 0 }}</b><small>{{ t('ast.s.st_answered') }}</small></div>
            <div><b>{{ pct(stats?.good ?? 0, stats?.rated ?? 0) }}</b><small>{{ t('ast.s.st_good') }}</small></div>
          </div>
        </section>
      </div>
    </div>
    <KnowledgeTab v-if="tab === 'knowledge'" :bid="bid" />
    <WeeklyTab v-else-if="tab === 'weekly'" :bid="bid" />
    <div v-else-if="set && tab === 'try'" class="as-try-tab">
        <section class="ox-panel as-try" data-testid="as-try">
          <div class="ox-panel-h"><h2>{{ t('ast.s.try') }}</h2><span class="small muted grow">{{ t('ast.s.try_hint') }}</span>
            <button v-if="lines.length" class="btn link small" @click="restart">{{ t('ast.s.try_reset') }}</button></div>
          <label v-if="people?.length" class="as-try-as" data-testid="as-try-as">{{ t('ast.s.try_as') }}
            <select v-model.number="as" data-testid="as-try-person">
              <option :value="0">{{ t('ast.s.try_nobody') }}</option>
              <option v-for="p in people" :key="p.customer_id" :value="p.customer_id">{{ t('ast.s.try_person', { name: p.name || t('ch.guest'), phone: p.phone, n: p.items }) }}</option>
            </select>
            <small v-if="as" class="muted">{{ t('ast.s.try_as_hint') }}</small>
          </label>
          <div ref="tryBox" class="as-try-list">
            <p v-if="!lines.length" class="small muted">{{ t('ast.s.try_empty') }}</p>
            <template v-for="(l, i) in lines" :key="i">
              <div v-if="l.from === 'assistant'" class="cp-who">{{ store }} · {{ set.name || t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
              <div class="as-bub" :class="l.from" data-testid="as-try-line" :data-from="l.from">{{ l.text }}</div>
              <AssistCards v-if="l.out?.cards?.length" :cards="l.out.cards" />
              <div v-if="l.out?.mentioned" class="as-try-note" data-testid="as-try-mentioned">{{ t('ast.s.try_mentioned', { t: l.out.mentioned }) }}</div>
              <div v-if="l.gate" class="as-try-note" data-testid="as-try-gate">{{ t('ast.s.try_gate') }}</div>
              <div v-if="l.out?.held" class="as-try-note bad">{{ t('ast.s.try_held') }}</div>
              <div v-if="l.out?.handed" class="as-try-note" data-testid="as-try-handed">{{ t('ast.s.try_handed', { r: t('ast.r.' + l.out.handed) }) }}</div>
            </template>
            <div v-if="lastOut?.choices?.length" class="cp-choices">
              <button v-for="c in lastOut.choices" :key="c.t" type="button" :class="{ main: c.a === 'confirm' }" @click="tryIt(c.t)">{{ c.t }}</button>
            </div>
            <div v-if="trying" class="as-try-note">{{ t('ast.s.try_wait') }}</div>
            <div v-if="tryError" class="banner bad">{{ tryError }}</div>
          </div>
          <form class="as-try-box" @submit.prevent="tryIt()">
            <input v-model="ask" maxlength="500" :placeholder="t('ast.s.try_ph')" :disabled="trying" data-testid="as-try-input" />
            <button class="btn primary" :disabled="!ask.trim() || trying" data-testid="as-try-send">{{ t('ch.send') }}</button>
          </form>
        </section>
    </div>
  </div>
  </div>
</template>

<style>
.as-body { margin-top: 4px; }
.as-tabs { margin: 0 0 12px; }
.as-try-tab { max-width: 760px; }
.as-on { display: flex; gap: 10px; align-items: center; flex-wrap: wrap; margin-bottom: 12px; }
.as-promote { margin: 14px 0 0; align-items: flex-start; }
.as-promote span { display: grid; gap: 2px; flex: 1; min-width: 0; }
input[type=checkbox].as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; flex: none; margin: 0; transition: background .15s; }
input[type=checkbox].as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; }
input[type=checkbox].as-switch:checked { background: var(--brand); } input[type=checkbox].as-switch:checked::after { inset-inline-start: 21px; }
.as-two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.2fr); gap: 18px; }
.hq-mark { display: inline-block; padding: 0 6px; border-radius: 6px; background: #f6ead6; color: #8a5a12; font-size: 11px; font-weight: 500; }
.hq-mark.lock { background: #8b1e1e; color: #fff; }
.as-modes { border: 0; padding: 0; margin: 0; display: grid; gap: 10px; min-width: 0; }
.as-modes legend, .as-fields > label { font-size: 13.5px; color: var(--muted); padding: 0; margin-bottom: 4px; }
.as-modes label { display: flex; gap: 8px; align-items: flex-start; cursor: pointer; }
.as-modes label > span { display: grid; gap: 2px; } .as-modes small { color: var(--muted); font-size: 12.5px; }
.as-modes select { width: auto; display: inline-block; margin-inline-start: 6px; }
.as-fields { display: grid; gap: 4px; align-content: start; }
.as-fields > label { display: grid; gap: 4px; margin-top: 6px; }
.as-fields input, .as-fields textarea { font: inherit; color: var(--ink); }
.as-intents { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px 12px; margin-bottom: 12px; }
.as-intents label { display: flex; gap: 6px; align-items: center; cursor: pointer; }
.as-chips { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.as-chip { font-style: normal; display: inline-flex; gap: 4px; align-items: center; background: #fdeee4; color: #c2410c; border-radius: 8px; padding: 3px 10px; font-size: 13.5px; }
.as-chip button { border: 0; background: none; color: inherit; cursor: pointer; font-size: 15px; padding: 0; line-height: 1; }
.as-chip.locked { background: #f3eee7; color: #6b5a4c; }
.as-add { display: inline-flex; gap: 6px; } .as-add input { width: 200px; max-width: 50vw; }
.as-faq { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.6fr) auto; gap: 12px; padding: 8px 0; border-top: 1px solid var(--line); font-size: 14px; align-items: baseline; }
.as-faq span { overflow-wrap: anywhere; }
.as-faq-edit { display: grid; gap: 8px; padding-top: 10px; border-top: 1px solid var(--line); }
.as-try { padding: 0; overflow: hidden; display: flex; flex-direction: column; }
.as-try-as { display: flex; flex-wrap: wrap; gap: 6px 10px; align-items: center; padding: 8px 14px 10px; font-size: 13.5px; color: var(--muted); }
.as-try-as select { width: auto; max-width: 100%; }
.as-warn { color: #9a6700; }
.as-try .ox-panel-h { padding: 12px 14px 0; }
.as-try-list { background: #f3ece1; padding: 12px; display: flex; flex-direction: column; gap: 8px; height: 380px; overflow-y: auto; }
.as-bub { max-width: 85%; padding: 8px 12px; border-radius: 14px 14px 14px 4px; background: #fff; border: 1px solid #f1e3c4; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 14.5px; }
.as-bub.customer { align-self: flex-end; background: var(--brand); color: #fff; border: 0; border-radius: 14px 14px 4px 14px; }
.as-try-note { font-size: 12.5px; color: #6b5a4c; background: #ece3d6; border-radius: 8px; padding: 3px 10px; align-self: flex-start; }
.as-try-note.bad { background: #fde8e7; color: #b42318; }
.as-try-box { display: flex; gap: 8px; padding: 10px 12px; border-top: 1px solid var(--line); }
.as-try-box input { flex: 1; min-width: 0; }
.as-stats { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.as-stats > div { background: #f7f3ee; border-radius: 10px; padding: 12px 14px; display: grid; gap: 2px; }
.as-stats b { font-size: 24px; color: #2f1810; } .as-stats small { color: var(--muted); font-size: 12.5px; }
@media (max-width: 1099px) { .as-intents { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 899px) { .as-body.ox-split { grid-template-columns: minmax(0, 1fr); } .as-two { grid-template-columns: minmax(0, 1fr); } }
</style>
