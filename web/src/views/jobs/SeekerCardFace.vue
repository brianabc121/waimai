<script setup lang="ts">
// The job card as a store gets it (docs/SEEKER_CARD_DESIGN.md §7): the card
// page's "preview", the apply sheet, "my jobs" and the store's applicants all
// show this one, so what the applicant sees is what the store sees. `short`
// stops after the languages. Empty lines are left out.
import { computed } from 'vue'
import { t } from '../../i18n'
import { catName, expText, kindName, langText, startText, whenText, type SeekerCard } from '../../jobs'
import { startsNow } from '../../seekerCard'

const props = defineProps<{ card: SeekerCard; short?: boolean; edit?: boolean }>()
defineEmits<{ edit: [] }>()
const initial = computed(() => [...props.card.name.trim()][0] ?? '?')
const when = computed(() => whenText(props.card))
const start = computed(() => startText(props.card.start_on))
const now = computed(() => startsNow(props.card.start_on))
</script>

<template>
  <div class="scf" data-testid="seeker-face">
    <div class="top">
      <span class="av">{{ initial }}</span>
      <div class="who">
        <b data-testid="seeker-face-name">{{ card.name }}</b>
        <div class="tags">
          <span v-for="k in card.kinds" :key="k" class="tg">{{ kindName(k) }}</span>
          <span v-if="now" class="tg go" data-testid="seeker-face-now">{{ t('jb.sc.now') }}</span>
        </div>
      </div>
      <button v-if="edit" type="button" class="ed" data-testid="seeker-face-edit" @click="$emit('edit')">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16zM14 6l4 4" /></svg>{{ t('jb.edit_card') }}</button>
    </div>
    <dl>
      <template v-if="card.wants.length"><dt>{{ t('jb.sc.want') }}</dt><dd class="want" data-testid="seeker-face-wants">{{ card.wants.map(catName).join(t('jb.sc.sep')) }}</dd></template>
      <template v-if="when || (start && !now)"><dt>{{ t('jb.sc.f.when') }}</dt><dd>{{ when }}<template v-if="start && !now">{{ when ? ' · ' : '' }}{{ start }}</template></dd></template>
      <template v-if="card.area"><dt>{{ t('jb.sc.f.area') }}</dt><dd>{{ card.area }}</dd></template>
      <template v-if="card.langs.length"><dt>{{ t('jb.sc.langs') }}</dt><dd>{{ card.langs.map(langText).join(' · ') }}</dd></template>
      <template v-if="!short && card.experience.length"><dt>{{ t('jb.sc.exp') }}</dt><dd>{{ card.experience.map(expText).join(' · ') }}</dd></template>
      <template v-if="!short && card.intro"><dt>{{ t('jb.sc.f.intro') }}</dt><dd class="intro">{{ card.intro }}</dd></template>
    </dl>
    <slot />
  </div>
</template>

<style scoped>
/* its own colours: the card looks the same in the customer's pages and the store's back office */
.scf { --c-red: #a02c20; --c-red-deep: #8f251b; --c-ink: #3b1f14; --c-faint: #a8968a; --c-green: #2f7d4f;
  display: grid; gap: 8px; padding: 12px 13px; border-radius: 14px; border: 1px solid #efdcbc; color: var(--c-ink);
  background: linear-gradient(160deg, #fffaf2 60%, #fdf0d6); font-size: 13px; line-height: 1.5; min-width: 0; text-align: start; }
.top { display: flex; gap: 10px; align-items: center; min-width: 0; }
.av { flex: none; width: 40px; height: 40px; border-radius: 50%; display: grid; place-items: center; font-size: 17px; font-weight: 700;
  color: var(--c-red-deep); background: linear-gradient(150deg, #fff1cc, #f4cf73); border: 2px solid #fff; box-shadow: 0 2px 8px rgba(154, 106, 18, .28); }
.who { flex: 1; min-width: 0; }
.who b { display: block; font-size: 16px; font-weight: 600; overflow-wrap: anywhere; }
.tags { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 2px; }
.tg { font-size: 11.5px; line-height: 19px; padding: 0 7px; border-radius: 5px; background: #f6ecdc; color: #6f5a4b; white-space: nowrap; }
.tg.go { background: #e3f1ea; color: var(--c-green); font-weight: 600; }
.tg.go::before { content: "●"; font-size: 8px; margin-inline-end: 3px; vertical-align: 1px; }
.ed { flex: none; align-self: flex-start; border: 0; background: none; color: var(--c-red); font: inherit; font-size: 13px; display: inline-flex; align-items: center; gap: 3px; padding: 2px 0; cursor: pointer; }
dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 4px 10px; margin: 0; }
dt { color: var(--c-faint); min-width: 30px; max-width: 72px; overflow-wrap: anywhere; }
dd { margin: 0; overflow-wrap: anywhere; }
dd.want { color: var(--c-red); font-weight: 600; }
dd.intro { white-space: pre-wrap; }
</style>
