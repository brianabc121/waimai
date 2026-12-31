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
  type AssistFAQ, type AssistPlatform, type AssistSettings, type AssistStats, type AssistTryLine, type AssistTryOut, type MemoryPerson } from '../assist'
import { once } from '../api'
import { fmtSetting, type StoreHQSettings } from '../hqSettings'

const bid = session.branchId!
const set = ref<AssistSettings | null>(null), platform = ref<AssistPlatform | null>(null)
const stats = ref<AssistStats | null>(null)
const error = ref(''), note = ref(''), saving = ref(false)
const store = computed(() => currentRole()?.branch_name ?? '')
// the store's own questions: a tap on one tries it on the "试一试" tab
const faqs = ref<AssistFAQ[]>([])
// what was last loaded or saved, so the save bar can say there are changes
const kept = ref('')
const dirty = computed(() => !!set.value && JSON.stringify(set.value) !== kept.value)
watch(dirty, d => { if (d) note.value = '' })

async function load() {
  try {
    const r = await storeAssistant(bid)
    set.value = r.settings; platform.value = r.platform; faqs.value = r.faqs ?? []
    kept.value = JSON.stringify(r.settings)
  } catch (e) { error.value = (e as Error).message }
  hqs.value = await once<StoreHQSettings>(`/merchant/branches/${bid}/hq-settings`).catch(() => null)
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
  try {
    set.value = await saveStoreAssistant(bid, set.value)
    kept.value = JSON.stringify(set.value); note.value = t('saved')
  } catch (e) { fail(e) }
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
// the pill beside the title: on and how it answers, or off (as saved, not as being edited)
const state = computed(() => {
  if (!kept.value) return null
  const s = JSON.parse(kept.value) as AssistSettings
  if (!s.enabled) return { on: false, text: t('ast.s.state_off') }
  const how = s.mode === 'idle' ? `${t('ast.s.mode_idle')} · ${t('ast.s.wait', { n: s.idle_minutes })}` : t('ast.s.mode_' + s.mode)
  return { on: true, text: how }
})
// a tap on one of the store's questions sends it on the "试一试" tab
const picks = computed(() => faqs.value.map(f => f.question).filter(Boolean).slice(0, 6))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page as-page" data-testid="assistant-page">
    <div class="ox-head">
      <div>
        <h1 class="as-title">{{ t('ast.nav') }}
          <span v-if="state" class="ox-pill as-state" :class="state.on ? 'ok' : 'plain'" data-testid="as-state" :data-on="state.on">{{ state.text }}</span></h1>
        <p class="ox-sub">{{ t('ast.s.sub') }}</p>
      </div>
    </div>
    <nav class="ox-tabs as-tabs" data-testid="as-tabs">
      <button v-for="x in TABS" :key="x" type="button" :class="{ on: tab === x }" :data-testid="'as-tab-' + x" @click="tab = x">{{ t('kb.tab.' + x) }}</button>
    </nav>
    <div v-if="error && !(set && tab === 'settings')" class="banner bad" data-testid="as-error">{{ error }}</div>
    <div v-if="off" class="banner warn" data-testid="as-platform-off">{{ t('ast.s.platform_off') }}</div>

    <!-- 设置 -->
    <div v-if="set && tab === 'settings'" class="as-body">
      <div class="ox-stack">
        <section class="ox-panel as-main">
          <label class="as-on as-on-main">
            <input v-model="set.enabled" type="checkbox" class="as-switch" data-testid="as-enabled" :disabled="hqLocked" />
            <span class="as-on-t"><b>{{ t('ast.s.on') }}</b>
              <span v-if="hqLocked" class="hq-mark lock" data-hq="assist" :title="t('ls.st.locked_hint')">{{ t('ls.st.locked') }}</span>
              <span v-else-if="hqSuggest" class="hq-mark" data-hq="assist">{{ hqSuggest }}</span>
              <small v-if="platform?.on" class="muted">{{ t('ast.s.platform_on', { n: platform.daily_cases }) }}</small></span>
          </label>
          <fieldset class="as-modes" :disabled="!set.enabled || hqLocked">
            <legend>{{ t('ast.s.mode') }}</legend>
            <label class="as-mode" :class="{ on: set.mode === 'instant' }">
              <input v-model="set.mode" type="radio" value="instant" data-testid="as-mode-instant" />
              <span><b>{{ t('ast.s.mode_instant') }}</b><small>{{ t('ast.s.mode_instant_hint') }}</small></span></label>
            <label class="as-mode" :class="{ on: set.mode === 'idle' }">
              <input v-model="set.mode" type="radio" value="idle" data-testid="as-mode-idle" />
              <span><b>{{ t('ast.s.mode_idle') }}</b>
                <select v-model.number="set.idle_minutes" :disabled="set.mode !== 'idle'" data-testid="as-idle"><option v-for="n in [1, 3, 5]" :key="n" :value="n">{{ t('ast.s.wait', { n }) }}</option></select></span></label>
            <label class="as-mode" :class="{ on: set.mode === 'closed' }">
              <input v-model="set.mode" type="radio" value="closed" data-testid="as-mode-closed" />
              <span><b>{{ t('ast.s.mode_closed') }}</b><small>{{ t('ast.s.mode_closed_hint') }}</small></span></label>
          </fieldset>
          <div class="as-fields">
            <label class="as-f-name"><span>{{ t('ast.s.name') }}</span><input v-model="set.name" maxlength="12" :placeholder="t('ast.default_name')" data-testid="as-name" />
              <small class="muted">{{ t('ast.s.name_hint') }}</small></label>
            <label class="as-f-greet"><span>{{ t('ast.s.greeting') }}</span><textarea v-model="set.greeting" rows="3" maxlength="200" :placeholder="greetingHint" data-testid="as-greeting"></textarea>
              <small class="muted">{{ t('ast.s.greeting_hint') }}</small></label>
          </div>
        </section>

        <section class="ox-panel">
          <div class="ox-panel-h"><h2>{{ t('ast.s.intents') }}</h2><span class="small muted">{{ t('ast.s.intents_hint') }}</span></div>
          <div class="as-intents">
            <label v-for="k in STORE_INTENTS" :key="k" class="as-check" :class="{ on: set.intents.includes(k) }">
              <input type="checkbox" :checked="set.intents.includes(k)" data-testid="as-intent" :data-k="k" @change="toggleIntent(k)" /> {{ intentName(k) }}</label>
          </div>
          <div class="as-line">
            <span class="as-line-l">{{ t('ast.s.booking') }}</span>
            <div class="as-chips">
              <i v-for="(x, i) in set.booking_questions" :key="x" class="as-chip">{{ x }}<button type="button" :aria-label="t('delete')" @click="set.booking_questions.splice(i, 1)">×</button></i>
              <form v-if="set.booking_questions.length < 5" class="as-add" @submit.prevent="addTo(set.booking_questions, q, 5)">
                <input v-model="q.value" maxlength="60" :placeholder="t('ast.s.q_ph')" data-testid="as-q-new" /><button class="btn small" :disabled="!q.value.trim()">+ {{ t('ast.s.add_q') }}</button>
              </form>
            </div>
          </div>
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

        <section class="ox-panel as-more">
          <div class="ox-panel-h"><h2>{{ t('ast.s.more') }}</h2></div>
          <label class="as-sw">
            <span><b>{{ t('ast.s.promote') }}</b><small class="muted">{{ t('ast.s.promote_hint') }}</small></span>
            <input v-model="set.promote" type="checkbox" class="as-switch" data-testid="as-promote" />
          </label>
          <label class="as-sw">
            <span><b>{{ t('kb.review') }}</b><small class="muted">{{ t('kb.review_hint') }}</small></span>
            <input v-model="set.learn_review" type="checkbox" class="as-switch" data-testid="as-learn-review" />
          </label>
          <label class="as-sw">
            <span><b>{{ t('ast.s.remember') }}</b><small class="muted">{{ t('ast.s.remember_hint') }}</small>
              <small v-if="platform && platform.memory === false" class="as-warn" data-testid="as-remember-off">{{ t('ast.s.remember_platform_off') }}</small></span>
            <input v-model="set.remember" type="checkbox" class="as-switch" data-testid="as-remember" />
          </label>
        </section>
      </div>

      <aside class="ox-stack as-side">
        <section class="ox-panel" data-testid="as-stats">
          <div class="ox-panel-h"><h2>{{ t('ast.s.month') }}</h2></div>
          <div class="as-stats">
            <div><b>{{ stats?.cases ?? 0 }}</b><small>{{ t('ast.s.st_cases') }}</small></div>
            <div><b>{{ stats?.handed ?? 0 }}</b><small>{{ t('ast.s.st_handed') }}</small></div>
            <div><b>{{ stats?.answered ?? 0 }}</b><small>{{ t('ast.s.st_answered') }}</small></div>
            <div><b>{{ pct(stats?.good ?? 0, stats?.rated ?? 0) }}</b><small>{{ t('ast.s.st_good') }}</small></div>
          </div>
        </section>
        <section class="ox-panel as-preview" data-testid="as-preview">
          <div class="ox-panel-h"><h2>{{ t('ast.s.preview') }}</h2></div>
          <div class="as-pv">
            <div class="cp-who">{{ store }} · {{ set.name || t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
            <div class="as-bub">{{ set.greeting.trim() || greetingHint }}</div>
          </div>
          <button type="button" class="btn small as-to-try" data-testid="as-to-try" @click="tab = 'try'">{{ t('ast.s.try') }} →</button>
        </section>
      </aside>

      <div class="as-savebar" :class="{ dirty }" data-testid="as-savebar">
        <span v-if="error" class="as-save-msg bad" data-testid="as-error">{{ error }}</span>
        <span v-else-if="note" class="as-save-msg ok" data-testid="as-note">✓ {{ note }}</span>
        <span v-else-if="dirty" class="as-save-msg">{{ t('ast.s.unsaved') }}</span>
        <button class="btn primary" :disabled="saving" data-testid="as-save" @click="save">{{ t('save') }}</button>
      </div>
    </div>

    <KnowledgeTab v-if="tab === 'knowledge'" :bid="bid" />
    <WeeklyTab v-else-if="tab === 'weekly'" :bid="bid" />

    <!-- 试一试 -->
    <div v-else-if="set && tab === 'try'" class="as-try-tab">
      <section class="ox-panel as-try" data-testid="as-try">
        <div class="as-try-h"><h2>{{ t('ast.s.try') }}</h2><span class="small muted grow">{{ t('ast.s.try_hint') }}</span>
          <button v-if="lines.length" class="btn link small" @click="restart">{{ t('ast.s.try_reset') }}</button></div>
        <div ref="tryBox" class="as-try-list">
          <p v-if="!lines.length" class="as-try-empty">{{ t('ast.s.try_empty') }}</p>
          <template v-for="(l, i) in lines" :key="i">
            <div v-if="l.from === 'assistant'" class="cp-who">{{ store }} · {{ set.name || t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
            <div class="as-bub" :class="l.from" data-testid="as-try-line" :data-from="l.from">{{ l.text }}</div>
            <AssistCards v-if="l.out?.cards?.length" :cards="l.out.cards" />
            <div v-if="l.out?.mentioned" class="as-try-note" data-testid="as-try-mentioned">{{ t('ast.s.try_mentioned', { t: l.out.mentioned }) }}</div>
            <div v-if="l.gate" class="as-try-note" data-testid="as-try-gate">{{ t('ast.s.try_gate') }}</div>
            <div v-if="l.out?.held" class="as-try-note bad">{{ t('ast.s.try_held') }}</div>
            <div v-if="l.out?.handed" class="as-try-note handed" data-testid="as-try-handed">{{ t('ast.s.try_handed', { r: t('ast.r.' + l.out.handed) }) }}</div>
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
      <aside v-if="people?.length || picks.length" class="ox-stack as-try-side">
        <section v-if="people?.length" class="ox-panel as-try-as" data-testid="as-try-as">
          <label><span>{{ t('ast.s.try_as') }}</span>
            <select v-model.number="as" data-testid="as-try-person">
              <option :value="0">{{ t('ast.s.try_nobody') }}</option>
              <option v-for="p in people" :key="p.customer_id" :value="p.customer_id">{{ t('ast.s.try_person', { name: p.name || t('ch.guest'), phone: p.phone, n: p.items }) }}</option>
            </select></label>
          <small v-if="as" class="muted">{{ t('ast.s.try_as_hint') }}</small>
        </section>
        <section v-if="picks.length" class="ox-panel" data-testid="as-try-picks">
          <div class="ox-panel-h"><h2>{{ t('ast.s.try_pick') }}</h2></div>
          <div class="as-picks">
            <button v-for="x in picks" :key="x" type="button" :disabled="trying" data-testid="as-try-pick" @click="tryIt(x)">{{ x }}</button>
          </div>
        </section>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.as-title { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; }
.as-title .as-state { font-size: 13px; letter-spacing: 0; }
.as-page { padding-bottom: 0; }

/* settings: the form on the left, this month and the preview on the right */
.as-body { display: grid; grid-template-columns: minmax(0, 1.75fr) minmax(280px, 1fr); gap: 14px; align-items: start; }
.as-body > * { min-width: 0; }
.as-side { position: sticky; top: 12px; }
.as-on { display: flex; gap: 12px; align-items: center; cursor: pointer; }
.as-on-t { display: flex; flex-wrap: wrap; gap: 4px 10px; align-items: center; min-width: 0; }
.as-on-main b { font-size: 17px; color: #2f1810; }
input[type=checkbox].as-switch { appearance: none; width: 42px; height: 24px; border-radius: 12px; background: #cfd4da; position: relative; cursor: pointer; flex: none; margin: 0; transition: background .15s; }
input[type=checkbox].as-switch::after { content: ''; position: absolute; top: 3px; inset-inline-start: 3px; width: 18px; height: 18px; border-radius: 50%; background: #fff; transition: inset-inline-start .15s; box-shadow: 0 1px 2px rgba(0,0,0,.15); }
input[type=checkbox].as-switch:checked { background: var(--brand); } input[type=checkbox].as-switch:checked::after { inset-inline-start: 21px; }
input[type=checkbox].as-switch:disabled { opacity: .5; cursor: not-allowed; }
.hq-mark { display: inline-block; padding: 0 6px; border-radius: 6px; background: #f6ead6; color: #8a5a12; font-size: 11px; font-weight: 500; }
.hq-mark.lock { background: #8b1e1e; color: #fff; }

/* how it answers: three cards to pick from */
.as-modes { border: 0; padding: 0; margin: 16px 0 0; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; min-width: 0; }
.as-modes legend { font-size: 13.5px; color: var(--muted); padding: 0; margin-bottom: 8px; }
.as-mode { display: flex; gap: 8px; align-items: flex-start; cursor: pointer; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fff; transition: border-color .15s, background .15s; }
.as-mode:hover { border-color: #dcc7ad; }
.as-mode.on { border-color: var(--brand); background: var(--pink); box-shadow: 0 0 0 1px var(--brand); }
.as-mode input { margin: 3px 0 0; accent-color: var(--brand); flex: none; }
.as-mode > span { display: grid; gap: 4px; min-width: 0; }
.as-mode b { font-size: 14.5px; color: #2f1810; }
.as-mode small { color: var(--muted); font-size: 12.5px; line-height: 1.4; }
.as-mode select { width: auto; max-width: 100%; padding: 4px 8px; height: auto; font-size: 13px; background: #fff; }
.as-modes:disabled .as-mode { opacity: .55; cursor: not-allowed; }
.as-fields { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: 12px 16px; margin-top: 16px; padding-top: 14px; border-top: 1px dashed var(--line); }
.as-fields > label { display: grid; gap: 5px; align-content: start; }
.as-fields > label > span { font-size: 13.5px; color: var(--muted); }
.as-fields input, .as-fields textarea { font: inherit; color: var(--ink); background: #fff; }
.as-fields small { font-size: 12.5px; line-height: 1.45; }

/* kinds of request: boxes that look like buttons */
.as-intents { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.as-check { display: flex; gap: 8px; align-items: center; cursor: pointer; border: 1px solid var(--line); border-radius: 9px; padding: 8px 10px; background: #fff; font-size: 14px; min-width: 0; }
.as-check.on { border-color: #e7b4a5; background: #fff7f3; }
.as-check input { margin: 0; accent-color: var(--brand); flex: none; }
.as-line { display: flex; flex-wrap: wrap; gap: 8px 10px; align-items: center; margin-top: 14px; padding-top: 12px; border-top: 1px dashed var(--line); }
.as-line-l { font-size: 13.5px; color: var(--muted); }
.as-line .as-chips { flex: 1 1 320px; min-width: 0; }
.as-chips { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.as-chip { font-style: normal; display: inline-flex; gap: 6px; align-items: center; background: #fdeee4; color: #a8361b; border-radius: 999px; padding: 4px 12px; font-size: 13.5px; }
.as-chip button { border: 0; background: none; color: inherit; cursor: pointer; font-size: 15px; padding: 0; line-height: 1; opacity: .7; }
.as-chip button:hover { opacity: 1; }
.as-chip.locked { background: #f3eee7; color: #6b5a4c; }
.as-add { display: flex; gap: 6px; align-items: center; flex: 0 1 300px; min-width: 0; }
.as-add input { flex: 1 1 auto; width: auto; min-width: 0; padding: 6px 10px; font-size: 13.5px; height: 34px; background: #fff; }
.as-add .btn { height: 34px; white-space: nowrap; flex: none; }

/* more: one switch per line, the switch on the right */
.as-more .ox-panel-h { margin-bottom: 4px; }
.as-sw { display: flex; gap: 16px; align-items: center; justify-content: space-between; padding: 12px 0; border-top: 1px solid var(--line); cursor: pointer; }
.as-sw:first-of-type { border-top: 0; }
.as-sw > span { display: grid; gap: 3px; min-width: 0; }
.as-sw b { font-size: 14.5px; color: #2f1810; }
.as-sw small { font-size: 12.5px; line-height: 1.45; }
.as-warn { color: #9a6700; }

/* this month */
.as-stats { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.as-stats > div { background: #f7f1e7; border-radius: 10px; padding: 12px 14px; display: grid; gap: 2px; min-width: 0; }
.as-stats b { font-size: 24px; color: #2f1810; font-variant-numeric: tabular-nums; line-height: 1.2; } .as-stats small { color: var(--muted); font-size: 12.5px; }
/* what the customers see */
.as-pv { background: #f3ece1; border-radius: 10px; padding: 12px; display: flex; flex-direction: column; gap: 8px; }
.as-to-try { margin-top: 10px; }

/* the save bar stays at the foot of the screen */
.as-savebar { grid-column: 1 / -1; position: sticky; bottom: 0; z-index: 5; display: flex; align-items: center; justify-content: flex-end; gap: 12px;
  margin: 0 -2px; padding: 10px 14px; background: rgba(255, 253, 249, .96); border: 1px solid var(--line); border-bottom: 0; border-radius: 12px 12px 0 0;
  box-shadow: 0 -4px 14px rgba(60, 30, 10, .06); backdrop-filter: blur(4px); }
.as-savebar .btn { min-width: 120px; }
.as-save-msg { flex: 1; min-width: 0; font-size: 13.5px; color: #8a5a00; }
.as-save-msg.ok { color: var(--ok); } .as-save-msg.bad { color: var(--bad); }
.as-savebar.dirty { border-color: #ecc8a0; background: #fffaf0; }

/* try it: a chat on the left, who to be and questions to tap on the right */
.as-try-tab { display: grid; grid-template-columns: minmax(0, 1fr) minmax(260px, 340px); gap: 14px; align-items: start; }
.as-try-tab > * { min-width: 0; }
.as-try { padding: 0; overflow: hidden; display: flex; flex-direction: column; }
.as-try-h { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; padding: 12px 14px; border-bottom: 1px solid var(--line); }
.as-try-h h2 { font-size: 17px; color: #2f1810; margin: 0; }
.as-try-h .grow { flex: 1; }
.as-try-list { background: #f3ece1; padding: 14px; display: flex; flex-direction: column; gap: 8px; height: clamp(380px, calc(100vh - 330px), 640px); overflow-y: auto; }
.as-try-empty { margin: auto; max-width: 300px; text-align: center; color: #8a7a6c; font-size: 13.5px; }
.as-bub { align-self: flex-start; max-width: min(85%, 560px); padding: 8px 12px; border-radius: 14px 14px 14px 4px; background: #fff; border: 1px solid #f1e3c4; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 14.5px; line-height: 1.5; }
.as-bub.customer { align-self: flex-end; background: var(--brand); color: #fff; border: 0; border-radius: 14px 14px 4px 14px; }
.as-try-note { font-size: 12.5px; color: #6b5a4c; background: #ece3d6; border-radius: 8px; padding: 3px 10px; align-self: flex-start; }
.as-try-note.handed { background: #fdf0d5; color: #8a5a00; }
.as-try-note.bad { background: #fde8e7; color: #b42318; }
.as-try-box { display: flex; gap: 8px; padding: 10px 12px; border-top: 1px solid var(--line); background: var(--card); }
.as-try-box input { flex: 1; min-width: 0; background: #fff; border-radius: 999px; padding-inline: 16px; }
.as-try-box .btn { border-radius: 999px; padding-inline: 20px; }
.as-try-side { position: sticky; top: 12px; }
.as-try-as label { display: grid; gap: 6px; font-size: 13.5px; color: var(--muted); }
.as-try-as select { width: 100%; background: #fff; }
.as-try-as small { display: block; margin-top: 6px; font-size: 12.5px; }
.as-picks { display: flex; flex-wrap: wrap; gap: 8px; }
.as-picks button { border: 1px solid var(--brand); color: var(--brand); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; font-size: 13.5px; cursor: pointer; text-align: start; max-width: 100%; overflow-wrap: anywhere; }
.as-picks button:hover { background: var(--pink); }
.as-picks button:disabled { opacity: .5; cursor: default; }

@media (min-width: 1100px) and (max-width: 1299px) { .as-intents { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 1099px) {
  .as-body, .as-try-tab { grid-template-columns: minmax(0, 1fr); }
  .as-side, .as-try-side { position: static; }
  .as-side { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .as-try-side { order: -1; }
}
@media (max-width: 699px) {
  .as-modes, .as-fields { grid-template-columns: minmax(0, 1fr); }
  .as-side { grid-template-columns: minmax(0, 1fr); }
  .as-intents { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .as-savebar { margin: 0 -16px; border-radius: 0; border-inline: 0; padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); }
  .as-savebar .btn { flex: none; min-width: 108px; }
  .as-try-list { height: calc(100vh - 300px); min-height: 340px; }
  .as-try-h { padding: 10px 12px; }
}
</style>
