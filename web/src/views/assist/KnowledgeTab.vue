<script setup lang="ts">
// The knowledge tab of the store's assistant page (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
// §7.4, §8.2): what the assistant learnt, updated, paused and did not learn,
// each with why and from whom; the store's own questions with the learnt
// ones; the staff's corrections; the tone samples; the tidy-ups. Nothing
// here has to be done: every button is for an owner who wants to.
import { computed, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import { saveStoreFAQ } from '../../assist'
import '../../hqSettings' // 总部通用问答's texts
import { actOnKB, reasonText, storeKnowledge, undoStoreRun, type KBEvent, type KBItem, type KBRun, type Knowledge } from './kb'

const props = defineProps<{ bid: number }>()
const k = ref<Knowledge | null>(null), error = ref(''), busy = ref(false)
type View = 'events' | 'faqs' | 'rules' | 'styles' | 'off' | 'runs'
const view = ref<View>('events')

async function load() {
  try { k.value = await storeKnowledge(props.bid); error.value = '' } catch (e) { error.value = (e as Error).message }
}
onMounted(load)

const live = (i: KBItem) => i.status !== 'paused' && i.status !== 'archived'
const lists = computed(() => {
  const items = k.value?.items ?? []
  return {
    faqs: items.filter(i => i.kind === 'faq' && live(i)),
    rules: items.filter(i => i.kind === 'rule' && live(i)),
    off: items.filter(i => !live(i)),
  }
})
const count = (v: View) => v === 'events' ? k.value?.events.length ?? 0 : v === 'styles' ? k.value?.styles.length ?? 0
  : v === 'runs' ? k.value?.runs.length ?? 0 : lists.value[v].length
const VIEWS: View[] = ['events', 'faqs', 'rules', 'styles', 'off', 'runs']

const u = computed(() => k.value?.usage)
const state = computed(() => !u.value ? 'ok' : u.value.full ? 'full' : u.value.pct >= u.value.limits.compress_at ? 'near' : 'ok')
const day = (s: string | null) => {
  if (!s) return ''
  const d = new Date(s)
  return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
const chat = (customer: number) => customer ? `/merchant/messages?c=${customer}` : ''
function checks(i: KBItem): string {
  const c = i.checks?.checks ?? []
  const names = c.map(x => t('kb.c.' + x)).filter(x => !x.startsWith('kb.c.'))
  if (i.checks?.trials) names.push(t('kb.c.trial', { n: i.checks.trials }))
  return names.length ? t('kb.checks', { c: names.join(' · ') }) : ''
}

// ---- doing something to a piece ----
const editing = ref<{ id: number; question: string; answer: string } | null>(null)
async function act(id: number, d: string, ask = '') {
  if (ask && !confirm(ask)) return
  busy.value = true; error.value = ''
  try {
    if (d === 'edit' && editing.value) await actOnKB(props.bid, id, 'edit', editing.value.question, editing.value.answer)
    else await actOnKB(props.bid, id, d)
    editing.value = null
    await load()
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const adding = ref<{ question: string; answer: string } | null>(null)
async function add() {
  if (!adding.value) return
  busy.value = true; error.value = ''
  try { await saveStoreFAQ(props.bid, adding.value); adding.value = null; await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
async function undoRun(r: KBRun, group = 0) {
  if (!group && !confirm(t('kb.run.undo_confirm'))) return
  busy.value = true; error.value = ''
  try { await undoStoreRun(props.bid, r.id, group); await load() } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const item = (id: number) => k.value?.items.find(i => i.id === id)
const evClass = (e: KBEvent) => e.kind === 'learned' || e.kind === 'resumed' || e.kind === 'adopted' ? 'ok'
  : e.kind === 'blocked' || e.kind === 'paused' || e.kind === 'bad' ? 'warn' : 'info'
</script>

<template>
  <div class="kb" data-testid="kb-tab">
    <div v-if="error" class="banner bad" data-testid="kb-error">{{ error }}</div>
    <p class="small muted kb-sub">{{ t('kb.sub') }}</p>
    <div v-if="k && !k.learn_on" class="banner warn" data-testid="kb-learn-off">{{ t('kb.learn_off') }}</div>

    <section v-if="u" class="ox-panel kb-use" data-testid="kb-usage" :data-state="state">
      <div class="kb-bar"><i :style="{ width: Math.min(100, u.pct) + '%' }" :class="state"></i></div>
      <div class="kb-use-l">
        <b>{{ t('kb.usage') }} {{ u.pct }}%</b>
        <span class="ox-pill" :class="state === 'ok' ? 'ok' : state === 'near' ? 'warn' : 'bad'">{{ t('kb.state.' + state) }}</span>
        <span class="small muted">{{ t('kb.u_faqs', { n: u.faqs, max: u.limits.max_faqs }) }} · {{ t('kb.u_tokens', { n: u.tokens, max: u.limits.max_tokens }) }} · {{ t('kb.u_rules', { n: u.rules, max: u.limits.max_rules }) }}</span>
      </div>
      <div v-if="u.people || u.people_dropped" class="small muted" data-testid="kb-people">{{ t('kb.u_people', { n: u.people, max: u.limits.max_people }) }}<template v-if="u.people_dropped"> · {{ t('kb.u_dropped', { n: u.people_dropped }) }}</template></div>
      <div class="small" data-testid="kb-week">{{ t('kb.week', { l: k!.week.learned, u: k!.week.updated, p: k!.week.paused, b: k!.week.blocked }) }}</div>
    </section>

    <div class="ox-chips kb-views">
      <button v-for="v in VIEWS" :key="v" type="button" :class="{ on: view === v }" :data-testid="'kb-view-' + v" @click="view = v">{{ t('kb.f.' + v) }}<span class="n">{{ count(v) }}</span></button>
    </div>

    <!-- the timeline: learnt, updated, paused, not learnt -->
    <section v-if="view === 'events'" class="ox-panel kb-list">
      <p v-if="!k?.events.length" class="ox-empty">{{ t('kb.empty.events') }}</p>
      <div v-for="e in k?.events ?? []" :key="e.id" class="kb-ev" data-testid="kb-event" :data-kind="e.kind" :data-reason="e.reason || null">
        <div class="kb-ev-h">
          <span class="ox-pill" :class="evClass(e)">{{ t('kb.ev.' + e.kind) }}</span>
          <span class="ox-tag">{{ t('kb.k.' + (e.item_kind || 'faq')) }}</span>
          <span v-if="e.reason" class="small kb-why">{{ reasonText(e.reason) }}</span>
          <span class="small muted grow">{{ day(e.at) }}<template v-if="e.staff"> · {{ e.staff }}</template><template v-if="e.actor"> · {{ t('kb.by', { who: e.actor }) }}</template></span>
          <router-link v-if="chat(e.customer_id)" :to="chat(e.customer_id)" class="btn link small">{{ t('kb.see_chat') }}</router-link>
        </div>
        <div v-if="e.question" class="kb-q">{{ e.question }}</div>
        <div v-if="e.answer" class="kb-a">{{ e.answer }}</div>
        <div v-if="e.item_id && item(e.item_id)" class="kb-acts">
          <button v-if="e.can_undo && item(e.item_id)!.can_undo" class="btn link small" :disabled="busy" data-testid="kb-undo"
            @click="act(e.item_id, 'undo', e.kind === 'learned' ? t('kb.undo_new') : '')">{{ t('kb.do.undo') }}</button>
        </div>
      </div>
    </section>

    <!-- questions, corrections, paused and archived -->
    <section v-else-if="view === 'faqs' || view === 'rules' || view === 'off'" class="ox-panel kb-list">
      <div v-if="view === 'faqs'" class="kb-add">
        <button v-if="!adding" class="btn small" data-testid="kb-add" @click="adding = { question: '', answer: '' }">+ {{ t('kb.add') }}</button>
        <form v-else class="kb-edit" data-testid="kb-add-form" @submit.prevent="add">
          <input v-model="adding.question" maxlength="200" :placeholder="t('ast.s.q')" data-testid="kb-add-q" />
          <textarea v-model="adding.answer" rows="2" maxlength="1000" :placeholder="t('ast.s.a')" data-testid="kb-add-a"></textarea>
          <div class="ox-acts"><button class="btn primary small" :disabled="busy || !adding.question.trim() || !adding.answer.trim()" data-testid="kb-add-save">{{ t('save') }}</button>
            <button type="button" class="btn small" @click="adding = null">{{ t('cancel') }}</button></div>
        </form>
      </div>
      <div v-if="view === 'faqs' && k?.hq?.length" class="kb-hq" data-testid="kb-hq">
        <div class="kb-ev-h"><b>{{ t('kb.hq.title') }}</b><span class="small muted grow">{{ t('kb.hq.hint') }}</span></div>
        <div v-for="f in k.hq" :key="f.id" class="kb-item" data-testid="kb-hq-item" :data-id="f.id">
          <div class="kb-ev-h"><span class="ox-tag brand">{{ t('kb.hq.tag') }}</span></div>
          <div class="kb-q">{{ f.question }}</div>
          <div class="kb-a">{{ f.answer }}</div>
        </div>
      </div>
      <p v-if="!lists[view].length" class="ox-empty">{{ t('kb.empty.' + view) }}</p>
      <div v-for="i in lists[view]" :key="i.id" class="kb-item" data-testid="kb-item" :data-id="i.id" :data-origin="i.origin" :data-status="i.status">
        <template v-if="editing?.id === i.id">
          <form class="kb-edit" data-testid="kb-edit-form" @submit.prevent="act(i.id, 'edit')">
            <input v-model="editing.question" maxlength="200" :placeholder="t('ast.s.q')" data-testid="kb-edit-q" />
            <textarea v-model="editing.answer" rows="2" maxlength="1000" :placeholder="t('ast.s.a')" data-testid="kb-edit-a"></textarea>
            <small class="muted">{{ t('kb.edit_note') }}</small>
            <div class="ox-acts"><button class="btn primary small" :disabled="busy || !editing.question.trim() || !editing.answer.trim()" data-testid="kb-edit-save">{{ t('save') }}</button>
              <button type="button" class="btn small" @click="editing = null">{{ t('cancel') }}</button></div>
          </form>
        </template>
        <template v-else>
          <div class="kb-ev-h">
            <span class="ox-tag" :class="{ gold: i.origin === 'learned', blue: i.origin === 'corrected' }">{{ t('kb.o.' + i.origin) }}</span>
            <span class="ox-pill" :class="i.status === 'active' ? 'ok' : i.status === 'watch' || i.status === 'review' ? 'info' : 'warn'">{{ t('kb.st.' + i.status) }}</span>
            <span v-if="i.paused_reason" class="small kb-why">{{ reasonText(i.paused_reason) }}</span>
            <span class="small muted grow">{{ t('kb.used', { n: i.used_count, w: i.used_week }) }}<template v-if="i.taught_by"> · {{ i.taught_by }} {{ day(i.created_at) }}</template></span>
            <router-link v-if="chat(i.customer_id)" :to="chat(i.customer_id)" class="btn link small">{{ t('kb.see_chat') }}</router-link>
          </div>
          <div class="kb-q">{{ i.question }}</div>
          <div class="kb-a">{{ i.answer }}</div>
          <div v-if="i.variants?.length" class="small muted">{{ t('kb.variants', { v: i.variants.join(' / ') }) }}</div>
          <div v-if="checks(i)" class="small muted">{{ checks(i) }}</div>
          <div class="kb-acts">
            <template v-if="i.status === 'review'">
              <button class="btn primary small" :disabled="busy" data-testid="kb-adopt" @click="act(i.id, 'adopt')">{{ t('kb.do.adopt') }}</button>
              <button class="btn small" :disabled="busy" data-testid="kb-reject" @click="act(i.id, 'reject')">{{ t('kb.do.reject') }}</button>
            </template>
            <button class="btn link small" :disabled="busy" data-testid="kb-edit" @click="editing = { id: i.id, question: i.question, answer: i.answer }">{{ t('kb.do.edit') }}</button>
            <button v-if="live(i) && i.status !== 'review'" class="btn link small" :disabled="busy" data-testid="kb-pause" @click="act(i.id, 'pause')">{{ t('kb.do.pause') }}</button>
            <button v-if="!live(i)" class="btn link small" :disabled="busy" data-testid="kb-resume" @click="act(i.id, 'resume')">{{ t('kb.do.resume') }}</button>
            <button v-if="i.can_undo" class="btn link small" :disabled="busy" data-testid="kb-undo" @click="act(i.id, 'undo')">{{ t('kb.do.undo') }}</button>
            <button class="btn link small danger" :disabled="busy" data-testid="kb-delete" @click="act(i.id, 'delete', t('kb.del_confirm'))">{{ t('kb.do.delete') }}</button>
          </div>
        </template>
      </div>
    </section>

    <!-- the tone samples -->
    <section v-else-if="view === 'styles'" class="ox-panel kb-list">
      <p class="small muted">{{ t('kb.styles_hint') }}</p>
      <p v-if="!k?.styles.length" class="ox-empty">{{ t('kb.empty.styles') }}</p>
      <div v-for="s in k?.styles ?? []" :key="s.id" class="kb-item" data-testid="kb-style">
        <div class="kb-a">“{{ s.text }}”</div>
        <div class="small muted">{{ s.staff }} · {{ day(s.at) }}</div>
      </div>
    </section>

    <!-- the tidy-ups -->
    <section v-else class="ox-panel kb-list">
      <p v-if="!k?.runs.length" class="ox-empty">{{ t('kb.empty.runs') }}</p>
      <div v-for="r in k?.runs ?? []" :key="r.id" class="kb-item" data-testid="kb-run" :data-status="r.status">
        <div class="kb-ev-h">
          <span class="ox-pill" :class="r.status === 'done' ? 'ok' : r.status === 'failed' ? 'bad' : 'info'">{{ t('kb.run.status.' + r.status) }}</span>
          <span class="ox-tag">{{ t('kb.run.' + r.trigger) }}</span>
          <span class="small muted grow">{{ day(r.started_at) }}</span>
          <button v-if="r.can_undo" class="btn link small" :disabled="busy" data-testid="kb-run-undo" @click="undoRun(r)">{{ t('kb.run.undo') }}</button>
        </div>
        <div class="small">{{ t('kb.run.line', { a: r.before.faqs ?? 0, b: r.after.faqs ?? 0, c: r.before.tokens ?? 0, d: r.after.tokens ?? 0 }) }}</div>
        <div class="small muted">{{ t('kb.run.more', { m: r.groups.filter(g => g.merged && !g.undone).length, c: r.cleaned, a: r.archived, s: r.replay.same ?? 0, q: r.replay.asked ?? 0 }) }}</div>
        <div v-if="r.still_full" class="small kb-why">{{ t('kb.run.still_full') }}</div>
        <div v-if="r.error" class="small kb-why">{{ r.error }}</div>
        <details v-for="g in r.groups" :key="g.n" class="kb-group" data-testid="kb-run-group">
          <summary>
            <span class="ox-tag">{{ t('kb.k.' + (g.kind || 'faq')) }}</span>
            {{ g.merged ? g.question : t('kb.run.withdrawn', { why: reasonText(g.why || '') }) }}
            <i v-if="g.undone" class="ox-tag">{{ t('kb.run.status.undone') }}</i>
          </summary>
          <div class="small muted">{{ t('kb.run.before') }}</div>
          <ul><li v-for="(q, j) in g.questions" :key="j"><b>{{ q }}</b> {{ g.answers[j] }}</li></ul>
          <template v-if="g.merged">
            <div class="small muted">{{ t('kb.run.after') }}</div>
            <p><b>{{ g.question }}</b> {{ g.answer }}</p>
            <button v-if="r.can_undo && !g.undone" class="btn link small" :disabled="busy" data-testid="kb-group-undo" @click="undoRun(r, g.n)">{{ t('kb.run.undo_group') }}</button>
          </template>
        </details>
      </div>
    </section>
  </div>
</template>

<style>
.kb { display: grid; gap: 12px; }
.kb-sub { margin: 0; }
.kb-use { display: grid; gap: 8px; }
.kb-bar { height: 8px; border-radius: 4px; background: #f0e8dc; overflow: hidden; }
.kb-bar i { display: block; height: 100%; background: #3f8f3a; border-radius: 4px; }
.kb-bar i.near { background: #d48a0b; } .kb-bar i.full { background: #c0392b; }
.kb-use-l { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
.kb-list { display: grid; gap: 0; padding-top: 4px; padding-bottom: 4px; }
.kb-ev, .kb-item { display: grid; gap: 4px; padding: 10px 0; border-top: 1px solid var(--line); }
.kb-ev:first-child, .kb-item:first-child, .kb-add + .kb-item, .kb-add + .ox-empty { border-top: 0; }
.kb-ev-h { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.kb-ev-h .grow { flex: 1; min-width: 0; }
.kb-why { color: #a15c07; }
.kb-q { font-weight: 600; overflow-wrap: anywhere; }
.kb-a { overflow-wrap: anywhere; white-space: pre-wrap; color: #3d2a1e; }
.kb-acts { display: flex; flex-wrap: wrap; gap: 4px 10px; }
.kb-acts:empty { display: none; }
.kb-acts .danger { color: #b42318; }
.kb-add { padding: 6px 0 10px; }
.kb-edit { display: grid; gap: 8px; }
.kb-group { border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; margin-top: 4px; }
.kb-group summary { cursor: pointer; font-size: 13.5px; }
.kb-group ul { margin: 4px 0; padding-inline-start: 18px; font-size: 13.5px; }
.kb-group p { margin: 4px 0; font-size: 13.5px; }
.kb-hq { border: 1px solid var(--line); border-radius: 10px; padding: 8px 12px; margin-bottom: 8px; background: #fffaf2; }
.kb-hq .kb-item:first-of-type { border-top: 1px solid var(--line); }
</style>
