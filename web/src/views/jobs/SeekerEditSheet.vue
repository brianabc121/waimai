<script setup lang="ts">
// One part of the job card at a time (docs/SEEKER_CARD_DESIGN.md §5): a sheet
// from the bottom (a dialog on a wide screen) with the part's title, how many
// are chosen, what the store will see, and "完成", which saves the whole card
// at once. Closing it without "完成" keeps the card as it was.
import { computed, reactive, ref } from 'vue'
import { t } from '../../i18n'
import { HIRE_LANGS, SEEKER_SPANS, catName, jobCats, jobError, langName, startText, whenText, type SeekerCard } from '../../jobs'
import { LANGS_SHOWN, contactIn, hasPhrase, langOrder, phrasesFor, togglePhrase, type SeekerField } from '../../seekerCard'
import SeekerTime from './SeekerTime.vue'
import SeekerWants from './SeekerWants.vue'

const props = defineProps<{
  card: SeekerCard; field: SeekerField; exp?: number
  // the country the customer is in, for the common languages; the place the marketplace has them in; their nickname
  country?: string; here?: string; nick?: string
  save: (c: SeekerCard) => Promise<unknown>
}>()
const emit = defineEmits<{ close: [] }>()

const draft = reactive<SeekerCard>(JSON.parse(JSON.stringify(props.card)))
const busy = ref(false), error = ref('')
// the job being added or changed (§5 "经验")
const editing = props.field === 'exp' && props.exp != null && props.exp >= 0 && props.exp < draft.experience.length
const job = reactive(editing ? { ...draft.experience[props.exp!] } : { cat: draft.wants[0] ?? '', span: '', note: '' })
// the kinds on offer, and this job's own if it is no longer offered
const expCats = computed(() => job.cat && !jobCats.value.includes(job.cat) ? [...jobCats.value, job.cat] : jobCats.value)
const moreLangs = ref(false)

const title = computed(() => ({
  name: t('jb.c.name'), wants: t('jb.sc.wants_title'), time: t('jb.sc.sec_time'), area: t('jb.c.area'),
  langs: t('jb.c.langs'), exp: editing ? t('jb.sc.exp_edit') : t('jb.sc.exp_add'), intro: t('jb.c.intro'),
}[props.field]))
const count = computed(() => {
  switch (props.field) {
    case 'name': return `${[...draft.name].length} / 20`
    case 'wants': return t('jb.sc.chosen', { n: draft.wants.length, max: 3 })
    case 'langs': return t('jb.sc.chosen', { n: draft.langs.length, max: 6 })
    case 'exp': return t('jb.sc.exp_n', { n: editing ? props.exp! + 1 : draft.experience.length + 1 })
    case 'intro': return `${[...draft.intro].length} / 200`
  }
  return ''
})
const sees = computed(() => [whenText(draft), startText(draft.start_on)].filter(Boolean).join(' · '))
const order = computed(() => langOrder(HIRE_LANGS, props.country).filter(l => !draft.langs.some(x => x.code === l)))
const shownLangs = computed(() => moreLangs.value ? order.value : order.value.slice(0, LANGS_SHOWN))
const phrases = computed(() => phrasesFor(draft.wants))
const sep = computed(() => t('jb.sc.intro_sep'))
const contact = computed(() => props.field === 'intro' || props.field === 'name' ? contactIn(props.field === 'intro' ? draft.intro : draft.name) : '')
const ready = computed(() => {
  if (busy.value || contact.value) return false
  if (props.field === 'name') return !!draft.name.trim()
  if (props.field === 'wants') return draft.wants.length > 0
  if (props.field === 'exp') return !!job.cat && !!job.span
  return true
})

function addLang(code: string) { if (draft.langs.length < 6) draft.langs.push({ code, level: 'speak' }) }
const phrase = (k: string) => t('jb.ph.' + k)
function tapPhrase(k: string) {
  const next = togglePhrase(draft.intro, phrase(k), sep.value)
  if ([...next].length <= 200) draft.intro = next
}

// what "完成" saves: the draft, with the job added, changed or taken out on a
// copy, so that pressing it again after a failure changes it once only
// (review 2e50bcc M12)
function toSave(drop: boolean): SeekerCard {
  const c: SeekerCard = JSON.parse(JSON.stringify(draft))
  if (props.field === 'exp') {
    const e = { cat: job.cat, span: job.span, note: (job.note ?? '').trim() }
    if (drop && editing) c.experience.splice(props.exp!, 1)
    else if (editing) c.experience.splice(props.exp!, 1, e)
    else if (c.experience.length < 5) c.experience.push(e)
  }
  return c
}

async function done(drop = false) {
  if (busy.value) return
  busy.value = true; error.value = ''
  try { await props.save(toSave(drop)); emit('close') } catch (e) { error.value = jobError(e) }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask scs-mask" @click.self="emit('close')">
    <form class="sheet scs" :data-testid="'seeker-sheet-' + field" @submit.prevent="done()">
      <div class="hd">
        <div class="t"><b>{{ title }}</b><span v-if="count" class="cnt">{{ count }}</span>
          <button type="button" class="x" :aria-label="t('close')" data-testid="seeker-sheet-close" @click="emit('close')">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button></div>
        <p v-if="field === 'wants'" class="s">{{ t('jb.sc.wants_sub') }}</p>
        <p v-else-if="field === 'name'" class="s">{{ t('jb.sc.name_sub') }}</p>
      </div>

      <div class="bd">
        <template v-if="field === 'name'">
          <input v-model="draft.name" maxlength="20" :placeholder="t('jb.c.name_ph')" data-testid="seeker-name" autofocus />
          <div v-if="nick && nick !== draft.name" class="chips"><button type="button" data-testid="seeker-use-nick" @click="draft.name = [...nick].slice(0, 20).join('')">{{ t('jb.sc.use_nick', { name: nick }) }}</button></div>
        </template>

        <SeekerWants v-else-if="field === 'wants'" v-model="draft.wants" />

        <template v-else-if="field === 'time'">
          <p class="sees" data-testid="seeker-sees">{{ t('jb.sc.sees', { text: sees || '—' }) }}</p>
          <SeekerTime v-model="draft" />
        </template>

        <template v-else-if="field === 'area'">
          <input v-model="draft.area" maxlength="60" :placeholder="t('jb.c.area_ph')" data-testid="seeker-area" />
          <p class="hint">{{ t('jb.sc.area_hint') }}</p>
          <div v-if="here && here !== draft.area" class="chips"><button type="button" data-testid="seeker-use-here" @click="draft.area = here.slice(0, 60)">{{ t('jb.sc.use_here', { place: here }) }}</button></div>
        </template>

        <template v-else-if="field === 'langs'">
          <div v-for="(l, i) in draft.langs" :key="l.code" class="lrow" :data-lang-row="l.code">
            <b>{{ langName(l.code) }}</b>
            <span class="seg" role="group">
              <button type="button" :class="{ on: l.level === 'speak' }" :data-level="l.code + ':speak'" @click="l.level = 'speak'">{{ t('jb.level.speak') }}</button>
              <button type="button" :class="{ on: l.level === 'fluent' }" :data-level="l.code + ':fluent'" @click="l.level = 'fluent'">{{ t('jb.level.fluent') }}</button>
            </span>
            <button type="button" class="rm" :aria-label="t('jb.c.remove')" @click="draft.langs.splice(i, 1)">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
          </div>
          <template v-if="draft.langs.length < 6">
            <div class="lbl">{{ t('jb.sc.langs_add') }}<small>{{ t('jb.sc.langs_add_sub') }}</small></div>
            <div class="chips">
              <button v-for="l in shownLangs" :key="l" type="button" :data-lang="l" @click="addLang(l)">+ {{ langName(l) }}</button>
              <button v-if="!moreLangs && order.length > LANGS_SHOWN" type="button" class="more" data-testid="seeker-langs-more" @click="moreLangs = true">{{ t('jb.sc.langs_more', { n: order.length - LANGS_SHOWN }) }} ▾</button>
            </div>
          </template>
        </template>

        <template v-else-if="field === 'exp'">
          <div class="lbl">{{ t('jb.sc.exp_cat') }}</div>
          <div class="chips"><button v-for="c in expCats" :key="c" type="button" :class="{ sel: job.cat === c }" :data-exp-cat="c" @click="job.cat = c">{{ catName(c) }}</button></div>
          <div class="lbl">{{ t('jb.sc.exp_span') }}</div>
          <div class="chips"><button v-for="s in SEEKER_SPANS" :key="s" type="button" :class="{ sel: job.span === s }" :data-exp-span="s" @click="job.span = s">{{ t('jb.span.' + s) }}</button></div>
          <div class="lbl">{{ t('jb.sc.exp_where') }}<small>{{ t('jb.sc.optional') }}</small></div>
          <input v-model="job.note" maxlength="30" :placeholder="t('jb.sc.exp_where_ph')" data-testid="seeker-exp-note" />
        </template>

        <template v-else-if="field === 'intro'">
          <div class="ta"><textarea v-model="draft.intro" rows="3" maxlength="200" :placeholder="t('jb.c.intro_ph')" data-testid="seeker-intro"></textarea></div>
          <div class="lbl">{{ t('jb.sc.intro_tap') }}<small v-if="draft.wants.length">{{ t('jb.sc.intro_for') }}</small></div>
          <div class="chips"><button v-for="k in phrases" :key="k" type="button" :class="{ sel: hasPhrase(draft.intro, phrase(k), sep) }" :data-phrase="k" @click="tapPhrase(k)">{{ phrase(k) }}</button></div>
        </template>

        <p v-if="field === 'intro' || field === 'name'" class="warnline" :class="{ bad: contact }" data-testid="seeker-contact">
          {{ contact ? t('jb.e.contact', { found: contact }) : t('jb.sc.no_contact') }}</p>
        <div v-if="error" class="banner bad small" data-testid="seeker-error">{{ error }}</div>
      </div>

      <div class="ft">
        <button v-if="field === 'exp' && editing" type="button" class="btn link" :disabled="busy" data-testid="seeker-exp-del" @click="done(true)">{{ t('jb.sc.exp_del') }}</button>
        <button class="btn primary block big" :disabled="!ready" data-testid="seeker-sheet-done">{{ field === 'exp' ? t('jb.sc.exp_save') : t('jb.sc.done') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.scs-mask { z-index: 70; background: rgba(40, 20, 10, .45); }
.scs { background: var(--paper, #fffaf2); border-radius: 20px 20px 0 0; max-height: 90vh; color: var(--ink, #3b1f14); }
.hd { padding: 8px 16px 6px; display: grid; gap: 2px; }
.hd::before { content: ""; width: 38px; height: 4px; border-radius: 2px; background: #ddcdb8; justify-self: center; margin-bottom: 6px; }
.t { display: flex; align-items: center; gap: 8px; }
.t b { font-size: 17px; font-weight: 600; }
.cnt { font-size: 12.5px; font-weight: 600; color: #9a6a12; background: #fbe7b3; border-radius: 999px; padding: 1px 8px; white-space: nowrap; }
.x { margin-inline-start: auto; border: 0; background: none; color: #a8968a; padding: 4px; cursor: pointer; display: grid; }
.s { margin: 0; font-size: 12.5px; color: var(--muted, #7b6657); }
.bd { padding: 8px 16px 4px; display: grid; gap: 12px; overflow-y: auto; min-height: 0; }
.ft { padding: 10px 16px calc(14px + env(safe-area-inset-bottom)); display: flex; align-items: center; gap: 10px; }
.ft .btn.primary { flex: 1; border-radius: 999px; min-height: 46px; }
.ft .btn.link { color: var(--muted, #7b6657); flex: none; }
input, textarea { font: inherit; font-size: 15px; border: 1px solid #e3d3bd; border-radius: 12px; padding: 11px 12px; background: #fff; color: var(--ink, #3b1f14); min-width: 0; width: 100%; box-sizing: border-box; }
input:focus, textarea:focus { outline: none; border-color: var(--red, #a02c20); box-shadow: 0 0 0 3px rgba(160, 44, 32, .12); }
textarea { resize: vertical; line-height: 1.6; }
.hint { margin: -6px 2px 0; font-size: 12px; color: #a8968a; }
.sees { margin: 0; font-size: 12.5px; color: #6f5a4b; background: #f6ecdc; border-radius: 10px; padding: 8px 10px; line-height: 1.5; }
.lbl { display: flex; align-items: center; gap: 8px; font-size: 13.5px; font-weight: 600; flex-wrap: wrap; }
.lbl small { font-weight: 400; color: #a8968a; font-size: 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 7px; }
.chips button { font: inherit; font-size: 13px; line-height: 30px; padding: 0 12px; border-radius: 999px; background: #fff; border: 1px solid #e3d3bd; color: #5b4636; cursor: pointer; max-width: 100%; overflow-wrap: anywhere; }
.chips button.sel { background: #fff3ee; border-color: var(--red, #a02c20); color: var(--red, #a02c20); font-weight: 600; }
.chips button.more { border-style: dashed; color: var(--muted, #7b6657); }
.lrow { display: flex; align-items: center; gap: 10px; padding: 8px 10px 8px 12px; background: #fff; border: 1px solid #eadbc6; border-radius: 12px; }
.lrow b { flex: 1; font-size: 14.5px; font-weight: 500; min-width: 0; overflow-wrap: anywhere; }
.seg { display: inline-flex; background: #f3eadc; border-radius: 999px; padding: 2px; flex: none; }
.seg button { font: inherit; border: 0; background: none; font-size: 12.5px; padding: 0 11px; line-height: 26px; border-radius: 999px; color: #8a7666; cursor: pointer; }
.seg button.on { background: #fff; color: var(--red, #a02c20); font-weight: 700; box-shadow: 0 1px 3px rgba(90, 40, 15, .16); }
.rm { border: 0; background: none; color: #c4b29c; padding: 2px; cursor: pointer; display: grid; }
.warnline { margin: 0; font-size: 12px; color: #8a6d4f; background: rgba(251, 231, 179, .45); border-radius: 8px; padding: 6px 10px; }
.warnline.bad { color: #9a3b00; background: #ffe7c7; font-weight: 600; }
@media (min-width: 768px) {
  .scs { border-radius: 16px; max-width: 480px; }
  .hd::before { display: none; }
  .hd { padding-top: 14px; }
}
</style>
