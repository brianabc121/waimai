<script setup lang="ts">
// The summary view (汇总, docs/KITCHEN_SCREEN_DESIGN.md KS20): instead of the
// tickets, a card for each good still to make on this screen: how many in all,
// by its choices (a line with a note of its own on a row of its own, a round's
// or an order's note with the good), and
// which tickets they are on; a number takes the screen back to its ticket.
// Only to look at: things are made on the tickets (Q8).
import { inject, ref, type Ref } from 'vue'
import { t } from '../../i18n'
import type { DayCard } from '../../kitchenScreen'
import KsText from './KsText.vue'
import './ksStrings'

// never: nothing was read yet, so no cards is not "nothing to make"
defineProps<{ cards: DayCard[]; never?: boolean }>()
const emit = defineEmits<{ go: [order: number] }>()
const sec = inject<Ref<number>>('ks-sec', ref(Date.now()))
const mins = (since: number) => Math.max(0, Math.floor((sec.value - since) / 60000))
</script>

<template>
  <div class="ks-day" data-testid="ks-day-view">
    <div v-if="!cards.length && !never" class="ks-dempty">{{ t('kitchen_empty') }}</div>
    <div class="ks-dgrid">
      <section v-for="c in cards" :key="c.name" class="ks-dc" data-testid="ks-day-card" :data-name="c.name">
        <header><b>{{ c.name }}</b><span class="ks-dn" data-testid="ks-day-qty">{{ c.qty }}</span></header>
        <div v-for="(r, i) in c.rows" :key="i" class="ks-dr" :class="{ red: r.red, plain: !r.label }">
          <span v-if="r.label" class="ks-dl"><KsText :text="r.label" /></span>
          <b v-if="r.label" class="ks-dq">{{ r.qty }}</b>
          <span class="ks-drefs">
            <button v-for="x in r.refs" :key="x.order" class="ks-dref" data-act="day-go" :data-order="x.order" @click="emit('go', x.order)">{{ x.label }}<template v-if="x.qty > 1"> ×{{ x.qty }}</template><small v-if="x.started">{{ t('ks.day_doing') }}</small></button>
          </span>
        </div>
        <p class="ks-dw">{{ t('ks.day_wait', { m: mins(c.since) }) }}</p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.ks-day { height: 100%; overflow-y: auto; padding: 12px; }
.ks-dempty { color: var(--sub); text-align: center; padding: 3em 1em; font-size: 1.1em; }
.ks-dgrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr)); gap: 12px; align-items: start; }
.ks-dc { background: var(--tk); color: var(--fg); border-radius: 10px; padding: .7em .9em; }
.ks-dc header { display: flex; align-items: baseline; justify-content: space-between; gap: .5em; padding-bottom: .4em; border-bottom: 1px solid var(--line); }
.ks-dc header b { font-size: 1.3em; }
.ks-dn { font-size: 1.9em; font-weight: 800; font-variant-numeric: tabular-nums; }
.ks-dr { display: flex; flex-wrap: wrap; align-items: baseline; gap: .35em .5em; padding: .5em 0; border-bottom: 1px solid var(--line); }
.ks-dr:last-of-type { border-bottom: 0; }
.ks-dr.red .ks-dl, .ks-dr.red .ks-dq { color: #d92d20; }
.ks-dl { flex: 1 1 auto; font-size: 1.05em; min-width: 0; }
.ks-dq { font-size: 1.15em; font-variant-numeric: tabular-nums; }
.ks-drefs { flex: 1 0 100%; display: flex; flex-wrap: wrap; gap: 6px; }
.ks-dref { border: 1px solid var(--line); background: var(--chip, rgba(0, 0, 0, .05)); color: var(--fg); border-radius: 999px; padding: .25em .75em; min-height: 2em; font: inherit; font-size: .9em; font-weight: 600; cursor: pointer; white-space: nowrap; }
.ks-dref small { margin-inline-start: .3em; font-weight: 400; color: var(--sub); }
.ks-dw { margin: .4em 0 0; color: var(--sub); font-size: .8em; }
</style>
