<script setup lang="ts">
// The job card's form (docs/SECONDHAND_JOBS_DESIGN.md §7.4): on its own page
// and inside "apply". No birthday, age, sex, photo, papers or visa (Q20, Q22).
import { t } from '../../i18n'
import { HIRE_CATS, HIRE_LANGS, JOB_KINDS, SEEKER_PARTS, SEEKER_SPANS, catName, langName, type SeekerCard } from '../../jobs'

const card = defineModel<SeekerCard>({ required: true })

function toggle<T>(list: T[], v: T, max = 99) {
  const i = list.indexOf(v)
  if (i >= 0) list.splice(i, 1)
  else if (list.length < max) list.push(v)
}
function toggleLang(code: string) {
  const i = card.value.langs.findIndex(l => l.code === code)
  if (i >= 0) card.value.langs.splice(i, 1)
  else if (card.value.langs.length < 6) card.value.langs.push({ code, level: 'speak' })
}
const hasLang = (code: string) => card.value.langs.some(l => l.code === code)
function addExp() { if (card.value.experience.length < 5) card.value.experience.push({ cat: card.value.wants[0] ?? 'waiter', span: 'y1', note: '' }) }
</script>

<template>
  <div class="scard" data-testid="seeker-form">
    <label class="f"><span>{{ t('jb.c.name') }}</span>
      <input v-model="card.name" maxlength="20" :placeholder="t('jb.c.name_ph')" data-testid="seeker-name" /></label>

    <div class="f"><span>{{ t('jb.c.wants') }}</span>
      <div class="chips"><button v-for="c in HIRE_CATS" :key="c" type="button" :class="{ on: card.wants.includes(c) }" :data-want="c"
        :disabled="!card.wants.includes(c) && card.wants.length >= 3" @click="toggle(card.wants, c, 3)">{{ catName(c) }}</button></div></div>

    <div class="f"><span>{{ t('jb.c.kinds') }}</span>
      <div class="chips"><button v-for="k in JOB_KINDS" :key="k" type="button" :class="{ on: card.kinds.includes(k) }" :data-kind="k" @click="toggle(card.kinds, k)">{{ t('jb.kind.' + k) }}</button></div></div>

    <div class="f"><span>{{ t('jb.c.when') }}</span>
      <div class="chips days"><button v-for="d in 7" :key="d" type="button" :class="{ on: card.days.includes(d) }" :data-day="d" @click="toggle(card.days, d)">{{ t('jb.day.' + d) }}</button></div>
      <div class="chips"><button v-for="p in SEEKER_PARTS" :key="p" type="button" :class="{ on: card.parts.includes(p) }" :data-part="p" @click="toggle(card.parts, p)">{{ t('jb.part.' + p) }}</button></div>
      <label class="inline small">{{ t('jb.c.start_on') }} <input v-model="card.start_on" type="date" data-testid="seeker-start" /></label></div>

    <label class="f"><span>{{ t('jb.c.area') }}</span>
      <input v-model="card.area" maxlength="60" :placeholder="t('jb.c.area_ph')" data-testid="seeker-area" /></label>

    <div class="f"><span>{{ t('jb.c.langs') }}</span>
      <div class="chips"><button v-for="l in HIRE_LANGS" :key="l" type="button" :class="{ on: hasLang(l) }" :data-lang="l" @click="toggleLang(l)">{{ langName(l) }}</button></div>
      <div v-for="l in card.langs" :key="l.code" class="lvl">
        <span>{{ langName(l.code) }}</span>
        <select v-model="l.level" :data-level="l.code"><option value="speak">{{ t('jb.level.speak') }}</option><option value="fluent">{{ t('jb.level.fluent') }}</option></select>
      </div></div>

    <div class="f"><span>{{ t('jb.c.exp') }}</span>
      <div v-for="(e, i) in card.experience" :key="i" class="exp" data-testid="seeker-exp">
        <select v-model="e.cat"><option v-for="c in HIRE_CATS" :key="c" :value="c">{{ catName(c) }}</option></select>
        <select v-model="e.span"><option v-for="s in SEEKER_SPANS" :key="s" :value="s">{{ t('jb.span.' + s) }}</option></select>
        <input v-model="e.note" maxlength="30" :placeholder="t('jb.c.exp_note_ph')" />
        <button type="button" class="btn link small" @click="card.experience.splice(i, 1)">{{ t('jb.c.remove') }}</button>
      </div>
      <button v-if="card.experience.length < 5" type="button" class="btn small" data-testid="seeker-add-exp" @click="addExp">+ {{ t('jb.c.add_exp') }}</button></div>

    <label class="f"><span>{{ t('jb.c.intro') }}</span>
      <textarea v-model="card.intro" rows="3" maxlength="200" :placeholder="t('jb.c.intro_ph')" data-testid="seeker-intro"></textarea>
      <small class="muted cnt">{{ card.intro.length }} / 200</small></label>
  </div>
</template>

<style scoped>
.scard { display: grid; gap: 14px; }
.f { display: grid; gap: 6px; }
.f > span { font-size: 13px; font-weight: 600; color: #5b4636; }
input, select, textarea { font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; background: #fff; min-width: 0; }
textarea { resize: vertical; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 4px 12px; font-size: 13px; cursor: pointer; }
.chips button.on { border-color: var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff3ee; }
.chips button:disabled { opacity: .45; cursor: default; }
.chips.days button { min-width: 38px; }
.inline { display: flex; align-items: center; gap: 8px; }
.lvl { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 14px; }
.exp { display: grid; grid-template-columns: 1fr 1fr; gap: 6px; padding: 8px; border-radius: 10px; background: #faf5ec; }
.exp input { grid-column: 1 / 2; }
.cnt { justify-self: end; }
</style>
