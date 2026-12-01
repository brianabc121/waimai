<script setup lang="ts">
// "想做的岗位" as tiles with a picture each (docs/SEEKER_CARD_DESIGN.md §5):
// every kind of job on offer at a glance (as the server lists them, so new
// kinds show up by themselves, with a plain picture until they get their
// own), a red tick on the chosen, the rest grey once three are chosen, and a
// line saying why.
import { computed } from 'vue'
import { t } from '../../i18n'
import { catName, jobCats } from '../../jobs'

const wants = defineModel<string[]>({ required: true })
const MAX = 3
const ICONS: Record<string, string> = {
  waiter: 'M4 17h16M6 17a6 6 0 0 1 12 0M12 9V7M10 7h4M3 20h18', cashier: 'M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6M9 16h3',
  cook: 'M7 14a4 4 0 1 1 1.5-7.7 4 4 0 0 1 7 0A4 4 0 1 1 17 14v6H7zM7 17h10', kitchen_help: 'M3 21l9-9M12 12l7.5-7.5a1.5 1.5 0 0 1 2 2C19 10 16 13 13 13z',
  dishwasher: 'M12 3s6 6.5 6 11a6 6 0 0 1-12 0c0-4.5 6-11 6-11zM9.5 14.5a2.5 2.5 0 0 0 2.5 2.5', packer: 'M5 8h14l-1 12H6zM9 8V6a3 3 0 0 1 6 0v2',
  rider: 'M5.5 19a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM18.5 19a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM8 16.5h7l2.5-7H14M12 9.5l-1-3H8.5M17.5 9.5H20',
  drinks: 'M7 8h10l-1.5 12h-7zM6 8h12M12 8l2.5-5H17', manager: 'M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0M12 13.5l-1.2 3 1.2 2 1.2-2z',
  other: 'M6 12h.01M12 12h.01M18 12h.01',
}
// a kind without its own picture: a briefcase
const PLAIN = 'M4 8h16v11H4zM9 8V6a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M4 13h16'
// the ones on offer, and any chosen before that is no longer offered
const cats = computed(() => [...jobCats.value, ...wants.value.filter(w => !jobCats.value.includes(w))])
function toggle(c: string) {
  const i = wants.value.indexOf(c)
  if (i >= 0) wants.value = wants.value.filter(w => w !== c)
  else if (wants.value.length < MAX) wants.value = [...wants.value, c]
}
</script>

<template>
  <div class="swt">
    <div class="tiles" role="group">
      <button v-for="c in cats" :key="c" type="button" class="tile" :class="{ on: wants.includes(c), dim: !wants.includes(c) && wants.length >= MAX }"
        :aria-pressed="wants.includes(c)" :data-want="c" @click="toggle(c)">
        <span class="ti"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" :stroke-width="c === 'other' ? 3.2 : 1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS[c] ?? PLAIN" /></svg></span>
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
.limit { margin: 0; font-size: 12px; color: #8a6d4f; background: rgba(251, 231, 179, .5); border-radius: 8px; padding: 6px 10px; }
</style>
