<script setup lang="ts">
// "想做的岗位" as tiles with a picture each (docs/SEEKER_CARD_DESIGN.md §5):
// every kind of job on offer (as the server lists them, so new kinds show up
// by themselves, with their industry's picture until they get their own),
// under a row of industries (docs/OPEN_HIRING_DESIGN.md §11): "常用" first,
// then each industry; a red tick on the chosen, at most three across
// industries, the rest grey once three are chosen, and a line saying why.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { catIcon, catName, hireTree, indName, jobCats } from '../../jobs'

const wants = defineModel<string[]>({ required: true })
const MAX = 3
// "常用": the most asked-for kinds of a restaurant, then the chosen ones
const COMMON = ['waiter', 'cashier', 'cook', 'kitchen_help', 'dishwasher', 'rider', 'shop_assistant', 'housekeeper', 'moving_help']
const tab = ref('')
// the industries that have kinds on offer, in the platform's order
const tabs = computed(() => {
  const tr = hireTree.value
  if (!tr) return []
  return tr.industries.filter(i => tr.cats.some(c => c.industry === i.code && jobCats.value.includes(c.code))).map(i => i.code)
})
const ofTab = computed(() => {
  const tr = hireTree.value
  // no row of industries (one industry or none): every kind on offer, or
  // some could never be picked (F11b-10)
  if (!tr || tabs.value.length <= 1) return jobCats.value
  if (!tab.value) {
    const common = COMMON.filter(c => jobCats.value.includes(c))
    return [...common, ...wants.value.filter(w => !common.includes(w))]
  }
  return tr.cats.filter(c => c.industry === tab.value && jobCats.value.includes(c.code)).map(c => c.code)
})
// the ones on offer, and any chosen before that is no longer offered (on "常用")
const cats = computed(() => [...ofTab.value, ...(tab.value ? [] : wants.value.filter(w => !ofTab.value.includes(w)))])
function toggle(c: string) {
  const i = wants.value.indexOf(c)
  if (i >= 0) wants.value = wants.value.filter(w => w !== c)
  else if (wants.value.length < MAX) wants.value = [...wants.value, c]
}
</script>

<template>
  <div class="swt">
    <nav v-if="tabs.length > 1" class="itabs" data-testid="seeker-ind-tabs">
      <button type="button" :class="{ on: !tab }" @click="tab = ''">{{ t('jb.sc.common') }}</button>
      <button v-for="i in tabs" :key="i" type="button" :class="{ on: tab === i }" :data-ind="i" @click="tab = i">{{ indName(i) }}</button>
    </nav>
    <div v-if="wants.length" class="chosen" data-testid="seeker-chosen">
      <button v-for="w in wants" :key="w" type="button" :data-chosen="w" @click="toggle(w)">{{ catName(w) }} ×</button>
    </div>
    <div class="tiles" role="group">
      <button v-for="c in cats" :key="c" type="button" class="tile" :class="{ on: wants.includes(c), dim: !wants.includes(c) && wants.length >= MAX }"
        :aria-pressed="wants.includes(c)" :data-want="c" @click="toggle(c)">
        <span class="ti"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" :stroke-width="c === 'other' ? 3.2 : 1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="catIcon(c)" /></svg></span>
        <span class="tn">{{ catName(c) }}</span>
      </button>
    </div>
    <p v-if="wants.length >= MAX" class="limit" data-testid="seeker-wants-full">{{ t('jb.sc.wants_full') }}</p>
  </div>
</template>

<style scoped>
.swt { display: grid; gap: 8px; }
.tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.tile { position: relative; min-height: 76px; border-radius: 12px; background: #fff; border: 1px solid #eadbc6; display: grid; justify-items: center; align-content: center;
  gap: 5px; padding: 8px 4px; font: inherit; font-size: 13.5px; color: #5b4636; cursor: pointer; }
.tile .ti { width: 32px; height: 32px; border-radius: 50%; background: #fbf1df; color: #b07d2a; display: grid; place-items: center; }
.tile .tn { line-height: 1.25; text-align: center; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.tile.on { border: 1.5px solid var(--red, #a02c20); background: #fff3ee; color: var(--red, #a02c20); font-weight: 600; }
.tile.on .ti { background: #f9dcd6; color: var(--red, #a02c20); }
.tile.on::after { content: ""; position: absolute; top: -6px; inset-inline-end: -6px; width: 20px; height: 20px; border-radius: 50%; border: 2px solid var(--paper, #fffaf2);
  background: var(--red, #a02c20) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23fff' stroke-width='3.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M5 12.5l4.5 4.5L19 7.5'/%3E%3C/svg%3E") center / 12px no-repeat; }
.tile.dim { opacity: .42; }
.itabs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.itabs::-webkit-scrollbar { display: none; }
.itabs button { flex: none; border: 1px solid #eadbc6; background: #fff; color: #6b5a48; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; white-space: nowrap; }
.itabs button.on { border-color: var(--red, #a02c20); background: #fff3ee; color: var(--red, #a02c20); font-weight: 600; }
.chosen { display: flex; flex-wrap: wrap; gap: 6px; }
.chosen button { border: 0; border-radius: 999px; background: var(--red, #a02c20); color: #fff; font: inherit; font-size: 12.5px; padding: 3px 10px; cursor: pointer; }
.limit { margin: 0; font-size: 12px; color: #8a6d4f; background: rgba(251, 231, 179, .5); border-radius: 8px; padding: 6px 10px; }
</style>
