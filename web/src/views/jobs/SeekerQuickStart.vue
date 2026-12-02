<script setup lang="ts">
// The first job card in three steps (docs/SEEKER_CARD_DESIGN.md §6), one
// question a screen: what work, when, and what to call you. About thirty
// seconds; the rest can wait. Saved once, at the third step. Opened by the
// card page and by "投递" when there is no card yet; from "投递" the way on is
// back to applying.
import { computed, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { ApiError } from '../../api'
import { HIRE_LANGS, emptyCard, jobError, langName, mySeekerCard, saveSeekerCard, type SeekerCard } from '../../jobs'
import { LANGS_SHOWN, langOrder } from '../../seekerCard'
import SeekerCardFace from './SeekerCardFace.vue'
import SeekerTime from './SeekerTime.vue'
import SeekerWants from './SeekerWants.vue'

const props = defineProps<{ applyTitle?: string; country?: string; nick?: string }>()
const emit = defineEmits<{ close: []; made: [card: SeekerCard]; apply: []; more: [] }>()
const router = useRouter()

const card = reactive<SeekerCard>({ ...emptyCard(), name: props.nick ? [...props.nick].slice(0, 20).join('') : '' })
const step = ref(1)
const busy = ref(false), error = ref('')
// a card was made on another page meanwhile: that one is kept and shown
const had = ref(false)
const moreLangs = ref(false)
const order = computed(() => langOrder(HIRE_LANGS, props.country))
const shown = computed(() => moreLangs.value ? order.value : order.value.slice(0, LANGS_SHOWN))
const hasLang = (c: string) => card.langs.some(l => l.code === c)
function flipLang(c: string) {
  const i = card.langs.findIndex(l => l.code === c)
  if (i >= 0) card.langs.splice(i, 1); else if (card.langs.length < 6) card.langs.push({ code: c, level: 'speak' })
}
const ok = computed(() => step.value === 1 ? card.wants.length > 0 : step.value === 3 ? !!card.name.trim() : true)

async function next() {
  if (!ok.value) return
  if (step.value < 3) { step.value++; return }
  busy.value = true; error.value = ''
  try {
    const saved = (await saveSeekerCard(card, true)).card
    Object.assign(card, saved)
    emit('made', saved)
    step.value = 4
  } catch (e) {
    error.value = jobError(e)
    if (e instanceof ApiError && e.code === 'CARD_EXISTS') {
      // never written over (review 2e50bcc M11): the card they have is read instead
      try {
        const old = (await mySeekerCard()).card
        if (old) { Object.assign(card, old); had.value = true; error.value = ''; emit('made', old); step.value = 4 }
      } catch (e2) { error.value = jobError(e2) }
    }
  }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask sqs-mask">
    <form class="sqs" data-testid="seeker-qs" :data-step="step" @submit.prevent="next">
      <template v-if="step <= 3">
        <div class="top">
          <button type="button" class="x" :aria-label="t('close')" data-testid="seeker-qs-close" @click="emit('close')">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
          <div class="bar"><i v-for="i in 3" :key="i" :class="{ on: i <= step }"></i></div>
          <span class="n">{{ step }}/3</span>
        </div>
        <div class="q">
          <small>{{ t('jb.qs.step', { n: step }) }}</small>
          <h3>{{ t('jb.qs.q' + step) }}</h3>
          <p>{{ step === 1 ? t('jb.qs.s1') : step === 2 ? t('jb.qs.s2') : t('jb.c.name_ph') }}</p>
        </div>
        <div class="bd">
          <SeekerWants v-if="step === 1" v-model="card.wants" />
          <SeekerTime v-else-if="step === 2" v-model="card" />
          <template v-else>
            <input v-model="card.name" maxlength="20" :placeholder="t('jb.c.name_ph')" data-testid="seeker-name" />
            <div class="lbl">{{ t('jb.qs.langs') }}<small>{{ t('jb.qs.langs_sub') }}</small></div>
            <div class="chips">
              <button v-for="l in shown" :key="l" type="button" :class="{ sel: hasLang(l) }" :aria-pressed="hasLang(l)" :data-lang="l" @click="flipLang(l)">{{ langName(l) }}</button>
              <button v-if="!moreLangs && order.length > LANGS_SHOWN" type="button" class="more" @click="moreLangs = true">{{ t('jb.sc.langs_more', { n: order.length - LANGS_SHOWN }) }} ▾</button>
            </div>
          </template>
          <div v-if="error" class="banner bad small" data-testid="seeker-error">{{ error }}</div>
        </div>
        <div class="ft">
          <p v-if="step === 1" class="privacy">{{ t('jb.sc.privacy') }}</p>
          <button class="btn primary block big" :disabled="!ok || busy" data-testid="seeker-qs-next">{{ step < 3 ? t('jb.qs.next') : t('jb.qs.make') }}</button>
          <button v-if="step > 1" type="button" class="btn link" data-testid="seeker-qs-prev" @click="step--">{{ t('jb.qs.prev') }}</button>
        </div>
      </template>

      <div v-else class="done" data-testid="seeker-qs-done">
        <div class="ok">
          <span class="ring"><svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l4.5 4.5L19 7.5" /></svg></span>
          <h3>{{ t('jb.qs.done') }}</h3><p>{{ t('jb.qs.done_sub') }}</p>
          <p v-if="had" class="had" data-testid="seeker-qs-had">{{ t('jb.qs.had') }}</p>
        </div>
        <SeekerCardFace :card="card" short />
        <p class="tip">{{ t('jb.qs.more_tip') }}</p>
        <div class="acts">
          <button v-if="applyTitle" type="button" class="btn primary block big" data-testid="seeker-qs-apply" @click="emit('apply')">{{ t('jb.qs.go_apply', { title: applyTitle }) }}</button>
          <button type="button" class="btn block big" :class="{ primary: !applyTitle }" data-testid="seeker-qs-more" @click="emit('more')">{{ t('jb.qs.more') }}</button>
          <button v-if="!applyTitle" type="button" class="btn link" @click="router.push('/jobs')">{{ t('jb.go_jobs') }}</button>
        </div>
      </div>
    </form>
  </div>
</template>

<style scoped>
.sqs-mask { z-index: 75; background: rgba(40, 20, 10, .45); align-items: stretch; }
.sqs { width: 100%; max-width: 560px; margin: 0 auto; background: var(--paper, #fffaf2); color: var(--ink, #3b1f14); display: flex; flex-direction: column; min-height: 100%; max-height: 100%;
  padding-top: env(safe-area-inset-top); }
.top { flex: none; display: flex; align-items: center; gap: 10px; padding: 10px 14px 6px; }
.x { border: 0; background: none; color: var(--ink, #3b1f14); padding: 4px; cursor: pointer; display: grid; }
.bar { flex: 1; display: grid; grid-template-columns: repeat(3, 1fr); gap: 5px; }
.bar i { height: 4px; border-radius: 2px; background: #eadfce; }
.bar i.on { background: var(--red, #a02c20); }
.n { font-size: 13px; color: var(--muted, #7b6657); }
.q { flex: none; padding: 14px 18px 4px; }
.q small { color: #9a6a12; font-weight: 700; font-size: 12.5px; }
.q h3 { margin: 4px 0 3px; font-size: 23px; line-height: 1.3; font-weight: 700; }
.q p { margin: 0; color: var(--muted, #7b6657); font-size: 13px; }
.bd { flex: 1; min-height: 0; overflow-y: auto; padding: 12px 18px; display: grid; gap: 12px; align-content: start; }
.ft { flex: none; padding: 10px 18px calc(16px + env(safe-area-inset-bottom)); display: grid; gap: 6px; }
.ft .btn.primary, .acts .btn.big { border-radius: 999px; min-height: 46px; }
.ft .btn.link, .acts .btn.link { color: var(--muted, #7b6657); justify-self: center; }
.privacy { margin: 0 0 4px; font-size: 12px; color: var(--muted, #7b6657); line-height: 1.55; }
input { font: inherit; font-size: 16px; border: 1px solid #e3d3bd; border-radius: 12px; padding: 11px 12px; background: #fff; color: var(--ink, #3b1f14); width: 100%; box-sizing: border-box; }
input:focus { outline: none; border-color: var(--red, #a02c20); box-shadow: 0 0 0 3px rgba(160, 44, 32, .12); }
.lbl { display: flex; align-items: center; gap: 8px; font-size: 13.5px; font-weight: 600; }
.lbl small { font-weight: 400; color: #a8968a; font-size: 12px; }
.chips { display: flex; flex-wrap: wrap; gap: 7px; }
.chips button { font: inherit; font-size: 13px; line-height: 30px; padding: 0 12px; border-radius: 999px; background: #fff; border: 1px solid #e3d3bd; color: #5b4636; cursor: pointer; }
.chips button.sel { background: #fff3ee; border-color: var(--red, #a02c20); color: var(--red, #a02c20); font-weight: 600; }
.chips button.sel::before { content: "✓ "; }
.chips button.more { border-style: dashed; color: var(--muted, #7b6657); }
.done { flex: 1; display: flex; flex-direction: column; gap: 12px; padding: 0 16px calc(18px + env(safe-area-inset-bottom)); background: var(--bg, #f8efe1); overflow-y: auto; }
.ok { display: grid; justify-items: center; gap: 4px; padding: 26px 0 4px; text-align: center; }
.ring { width: 58px; height: 58px; border-radius: 50%; background: #e3f1ea; color: #2f7d4f; display: grid; place-items: center; }
.ok h3 { margin: 6px 0 0; font-size: 21px; }
.ok p { margin: 0; color: var(--muted, #7b6657); font-size: 13px; }
.ok p.had { margin-top: 6px; padding: 6px 10px; border-radius: 8px; background: #fff6e0; color: #8a5a00; line-height: 1.5; }
.tip { margin: 0; font-size: 12.5px; color: #8a6d4f; background: rgba(251, 231, 179, .5); border-radius: 10px; padding: 8px 10px; line-height: 1.5; }
.acts { margin-top: auto; display: grid; gap: 10px; padding-top: 12px; }
.acts .btn:not(.primary):not(.link) { background: #fff; color: var(--red, #a02c20); border: 1px solid #e2b8ac; }
@media (min-width: 768px) {
  .sqs-mask { align-items: center; }
  .sqs { min-height: 0; max-height: 92vh; height: 720px; border-radius: 18px; overflow: hidden; box-shadow: 0 16px 48px rgba(0, 0, 0, .25); }
}
</style>
