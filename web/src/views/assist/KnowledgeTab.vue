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
    <div v-if="k && !k.learn_on" class="banner warn" data-testid="kb-learn-off">{{ t('kb.learn_off') }}</div>

    <!-- what it learnt this week, and why nothing here needs you -->
    <div v-if="k" class="kb-week">
      <b data-testid="kb-week">✦ {{ t('kb.week', { l: k.week.learned, u: k.week.updated, p: k.week.paused, b: k.week.blocked }) }}</b>
      <span>{{ t('kb.sub') }}</span>
    </div>
    <p v-else-if="!error" class="small muted kb-sub">{{ t('kb.sub') }}</p>

    <section v-if="u" class="ox-panel kb-use" data-testid="kb-usage" :data-state="state">
      <div class="kb-use-l">
        <b class="kb-pct">{{ t('kb.usage') }} {{ u.pct }}%</b>
        <span class="ox-pill" :class="state === 'ok' ? 'ok' : state === 'near' ? 'warn' : 'bad'">{{ t('kb.state.' + state) }}</span>
        <div class="kb-bar"><i :style="{ width: Math.min(100, u.pct) + '%' }" :class="state"></i><s :style="{ insetInlineStart: u.limits.compress_at + '%' }"></s></div>
      </div>
      <div class="kb-use-m small muted">
        <span>{{ t('kb.u_faqs', { n: u.faqs, max: u.limits.max_faqs }) }}</span>
        <span>{{ t('kb.u_rules', { n: u.rules, max: u.limits.max_rules }) }}</span>
        <span>{{ t('kb.u_tokens', { n: u.tokens, max: u.limits.max_tokens }) }}</span>
        <span v-if="u.people || u.people_dropped" data-testid="kb-people">{{ t('kb.u_people', { n: u.people, max: u.limits.max_people }) }}<template v-if="u.people_dropped"> · {{ t('kb.u_dropped', { n: u.people_dropped }) }}</template></span>
      </div>
    </section>

    <div class="ox-chips kb-views">
      <button v-for="v in VIEWS" :key="v" type="button" :class="{ on: view === v }" :data-testid="'kb-view-' + v" @click="view = v">{{ t('kb.f.' + v) }}<span class="n">{{ count(v) }}</span></button>
    </div>

    <!-- the timeline: learnt, updated, paused, not learnt -->
    <section v-if="view === 'events'" class="kb-cards">
      <p v-if="!k?.events.length" class="ox-panel ox-empty">{{ t('kb.empty.events') }}</p>
      <article v-for="e in k?.events ?? []" :key="e.id" class="kb-card" :class="evClass(e)" data-testid="kb-event" :data-kind="e.kind" :data-reason="e.reason || null">
        <div class="kb-ev-h">
          <span class="ox-pill" :class="evClass(e)">{{ t('kb.ev.' + e.kind) }}</span>
          <span class="ox-tag">{{ t('kb.k.' + (e.item_kind || 'faq')) }}</span>
          <span class="grow"></span>
          <span class="small muted kb-at">{{ day(e.at) }}</span>
        </div>
        <div v-if="e.question" class="kb-q">{{ e.question }}</div>
        <div v-if="e.answer" class="kb-a">{{ e.answer }}</div>
        <div v-if="e.reason" class="small kb-why">{{ reasonText(e.reason) }}</div>
        <div class="kb-foot">
          <span class="small muted grow"><template v-if="e.staff">{{ e.staff }}</template><template v-if="e.actor">{{ e.staff ? ' · ' : '' }}{{ t('kb.by', { who: e.actor }) }}</template></span>
          <span class="ox-ops">
            <router-link v-if="chat(e.customer_id)" :to="chat(e.customer_id)" class="op">{{ t('kb.see_chat') }}</router-link>
            <button v-if="e.item_id && item(e.item_id) && e.can_undo && item(e.item_id)!.can_undo" type="button" class="op red" :disabled="busy" data-testid="kb-undo"
              @click="act(e.item_id, 'undo', e.kind === 'learned' ? t('kb.undo_new') : '')">{{ t('kb.do.undo') }}</button>
          </span>
        </div>
      </article>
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
        <div v-for="f in k.hq" :key="f.id" class="kb-hq-item" data-testid="kb-hq-item" :data-id="f.id">
          <span class="ox-tag brand">{{ t('kb.hq.tag') }}</span>
          <div><div class="kb-q">{{ f.question }}</div><div class="kb-a">{{ f.answer }}</div></div>
        </div>
      </div>
      <p v-if="!lists[view].length" class="ox-empty">{{ t('kb.empty.' + view) }}</p>
      <div v-for="i in lists[view]" :key="i.id" class="kb-item" :class="{ editing: editing?.id === i.id, review: i.status === 'review' }" data-testid="kb-item" :data-id="i.id" :data-origin="i.origin" :data-status="i.status">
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
            <span class="grow"></span>
            <div class="kb-acts">
              <template v-if="i.status === 'review'">
                <button class="btn primary small" :disabled="busy" data-testid="kb-adopt" @click="act(i.id, 'adopt')">{{ t('kb.do.adopt') }}</button>
                <button class="btn small" :disabled="busy" data-testid="kb-reject" @click="act(i.id, 'reject')">{{ t('kb.do.reject') }}</button>
              </template>
              <span class="ox-ops">
                <router-link v-if="chat(i.customer_id)" :to="chat(i.customer_id)" class="op">{{ t('kb.see_chat') }}</router-link>
                <button type="button" class="op" :disabled="busy" data-testid="kb-edit" @click="editing = { id: i.id, question: i.question, answer: i.answer }">{{ t('kb.do.edit') }}</button>
                <button v-if="live(i) && i.status !== 'review'" type="button" class="op" :disabled="busy" data-testid="kb-pause" @click="act(i.id, 'pause')">{{ t('kb.do.pause') }}</button>
                <button v-if="!live(i)" type="button" class="op red" :disabled="busy" data-testid="kb-resume" @click="act(i.id, 'resume')">{{ t('kb.do.resume') }}</button>
                <button v-if="i.can_undo" type="button" class="op" :disabled="busy" data-testid="kb-undo" @click="act(i.id, 'undo')">{{ t('kb.do.undo') }}</button>
                <button type="button" class="op bad" :disabled="busy" data-testid="kb-delete" @click="act(i.id, 'delete', t('kb.del_confirm'))">{{ t('kb.do.delete') }}</button>
              </span>
            </div>
          </div>
          <div class="kb-q">{{ i.question }}</div>
          <div class="kb-a">{{ i.answer }}</div>
          <div v-if="i.variants?.length" class="small muted">{{ t('kb.variants', { v: i.variants.join(' / ') }) }}</div>
          <div v-if="checks(i)" class="small kb-checks">✓ {{ checks(i) }}</div>
          <div class="small muted">{{ t('kb.used', { n: i.used_count, w: i.used_week }) }}<template v-if="i.taught_by"> · {{ i.taught_by }} {{ day(i.created_at) }}</template></div>
        </template>
      </div>
    </section>

    <!-- the tone samples -->
    <section v-else-if="view === 'styles'" class="ox-panel">
      <p class="small muted kb-styles-hint">{{ t('kb.styles_hint') }}</p>
      <p v-if="!k?.styles.length" class="ox-empty">{{ t('kb.empty.styles') }}</p>
      <div v-else class="kb-styles">
        <figure v-for="s in k?.styles ?? []" :key="s.id" class="kb-style" data-testid="kb-style">
          <blockquote>“{{ s.text }}”</blockquote>
          <figcaption class="small muted">{{ s.staff }} · {{ day(s.at) }}</figcaption>
        </figure>
      </div>
    </section>

    <!-- the tidy-ups -->
    <section v-else class="kb-cards one">
      <p v-if="!k?.runs.length" class="ox-panel ox-empty">{{ t('kb.empty.runs') }}</p>
      <article v-for="r in k?.runs ?? []" :key="r.id" class="kb-card" data-testid="kb-run" :data-status="r.status">
        <div class="kb-ev-h">
          <span class="ox-pill" :class="r.status === 'done' ? 'ok' : r.status === 'failed' ? 'bad' : 'info'">{{ t('kb.run.status.' + r.status) }}</span>
          <span class="ox-tag">{{ t('kb.run.' + r.trigger) }}</span>
          <span class="grow"></span>
          <span class="small muted kb-at">{{ day(r.started_at) }}</span>
        </div>
        <div class="kb-run-line">{{ t('kb.run.line', { a: r.before.faqs ?? 0, b: r.after.faqs ?? 0, c: r.before.tokens ?? 0, d: r.after.tokens ?? 0 }) }}</div>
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
        <div v-if="r.can_undo" class="kb-foot"><span class="grow"></span>
          <span class="ox-ops"><button type="button" class="op red" :disabled="busy" data-testid="kb-run-undo" @click="undoRun(r)">{{ t('kb.run.undo') }}</button></span></div>
      </article>
    </section>
  </div>
</template>

<style>
.kb { display: grid; gap: 12px; }
.kb-sub { margin: 0; }
/* this week, in a green box: nothing to do */
.kb-week { display: grid; gap: 2px; background: #eef7ea; border: 1px solid #cfe6c6; border-radius: 12px; padding: 11px 14px; color: #2f5d27; }
.kb-week b { font-size: 14.5px; } .kb-week span { font-size: 12.5px; color: #4f6f48; }
/* how full the knowledge is */
.kb-use { display: grid; gap: 8px; }
.kb-use-l { display: flex; flex-wrap: wrap; gap: 8px 12px; align-items: center; }
.kb-pct { font-size: 16px; color: #2f1810; }
.kb-bar { flex: 1 1 240px; position: relative; height: 10px; border-radius: 5px; background: #f0e8dc; overflow: hidden; }
.kb-bar i { display: block; height: 100%; background: #3f8f3a; border-radius: 5px; }
.kb-bar i.near { background: #d48a0b; } .kb-bar i.full { background: #c0392b; }
.kb-bar s { position: absolute; top: 0; bottom: 0; width: 2px; background: rgba(140, 100, 60, .35); }
.kb-use-m { display: flex; flex-wrap: wrap; gap: 4px 18px; }
.kb-views { flex-wrap: nowrap; overflow-x: auto; scrollbar-width: none; padding-bottom: 2px; }
.kb-views::-webkit-scrollbar { display: none; }
/* the timeline as cards, two a row on a wide screen */
.kb-cards { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; align-items: stretch; }
.kb-cards.one { grid-template-columns: minmax(0, 1fr); }
.kb-cards > .ox-empty { grid-column: 1 / -1; margin: 0; }
.kb-card { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; display: flex; flex-direction: column; gap: 6px; min-width: 0;
  border-inline-start: 4px solid #e4d8c6; }
.kb-card.ok { border-inline-start-color: #7cb66f; } .kb-card.warn { border-inline-start-color: #e0a33a; } .kb-card.info { border-inline-start-color: #8aa7d8; }
.kb-ev-h { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.kb-ev-h .grow, .kb-foot .grow { flex: 1; min-width: 0; }
.kb-at { white-space: nowrap; font-variant-numeric: tabular-nums; }
.kb-why { color: #a15c07; }
.kb-checks { color: #2f7a2a; }
.kb-q { font-weight: 700; color: #2f1810; overflow-wrap: anywhere; font-size: 15px; }
.kb-a { overflow-wrap: anywhere; white-space: pre-wrap; color: #4a3426; background: #faf5ec; border-inline-start: 3px solid #e8cf98; border-radius: 0 8px 8px 0; padding: 6px 10px; font-size: 14px; }
.kb-foot { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; margin-top: auto; padding-top: 4px; }
.kb-foot .ox-ops { margin-inline-end: -10px; }
.kb .ox-ops > .op { font-size: 13.5px; padding: 2px 10px; }
/* questions and corrections: the text on the left, what to do on the right */
.kb-list { display: grid; gap: 0; padding-top: 6px; padding-bottom: 6px; }
.kb-item { display: grid; gap: 6px; padding: 12px 0; border-top: 1px solid var(--line); min-width: 0; }
.kb-item.review { background: #f4f7fd; margin: 0 -14px; padding-inline: 14px; }
.kb-item:first-child, .kb-add + .kb-item, .kb-add + .ox-empty, .kb-hq + .kb-item, .kb-hq + .ox-empty { border-top: 0; }
.kb-acts { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; justify-content: flex-end; margin-inline-end: -10px; }
.kb-add { padding: 6px 0 12px; }
.kb-edit { display: grid; gap: 8px; }
.kb-edit input, .kb-edit textarea { background: #fff; }
.kb-hq { border: 1px solid #f1d9a6; border-radius: 10px; padding: 10px 12px; margin-bottom: 10px; background: #fffaf0; display: grid; gap: 8px; }
.kb-hq-item { display: flex; gap: 10px; align-items: flex-start; padding-top: 8px; border-top: 1px solid #f3e6c8; }
.kb-hq-item > div { display: grid; gap: 4px; flex: 1; min-width: 0; }
/* tone samples */
.kb-styles-hint { margin: 0 0 10px; }
.kb-styles { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 10px; }
.kb-style { margin: 0; background: #f7f1e7; border-radius: 12px 12px 12px 4px; padding: 10px 12px; display: grid; gap: 4px; }
.kb-style blockquote { margin: 0; color: #3d2a1e; overflow-wrap: anywhere; }
/* tidy-ups */
.kb-run-line { font-weight: 600; color: #2f1810; }
.kb-group { border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; background: #fff; }
.kb-group summary { cursor: pointer; font-size: 13.5px; }
.kb-group ul { margin: 4px 0; padding-inline-start: 18px; font-size: 13.5px; }
.kb-group p { margin: 4px 0; font-size: 13.5px; }
@media (max-width: 1099px) { .kb-cards { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 699px) {
  .kb-item .kb-ev-h .grow { flex-basis: 100%; height: 0; }
  .kb-acts { justify-content: flex-start; margin-inline: -10px 0; order: 9; }
  .kb-acts .btn { margin-inline-start: 10px; } .kb-acts .btn + .btn { margin-inline-start: 0; }
  .kb-item.review { margin: 0 -14px; }
}
</style>
