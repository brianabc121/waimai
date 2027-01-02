<script setup lang="ts">
// Choosing who does it (docs/SERVICE_STORE_STYLE_DESIGN.md FD12): the people
// side by side, each with their stars and when they are free first; "不指定"
// first (the store assigns, at the base price). A price is written under each
// only when they differ. A row that scrolls on a phone, rows of four in the
// panel beside the services (grid).
import { computed, ref } from 'vue'
import { money, t } from '../../i18n'
import type { PublicStaff } from '../../service'
import { shortSoon } from './svcWords'

// next: each person's first time, "2027-01-02 17:15", '' none (see useTimes); absent: not known
const props = defineProps<{ people: PublicStaff[]; on: number; next: (id: number) => string | undefined; today: string; currency: string; price?: (p: PublicStaff | null) => number; grid?: boolean }>()
defineEmits<{ pick: [id: number] }>()
const all = ref(false)
// two rows in the panel, the one picked among them
const shown = computed(() => {
  if (!props.grid || all.value || props.people.length <= 7) return props.people
  const l = props.people.slice(0, 7), on = props.people.find(p => p.id === props.on)
  return !on || l.includes(on) ? l : [...l.slice(0, 6), on]
})
const from = (id: number) => { const n = props.next(id); return n === undefined ? '' : n ? t('bk.s.from', { time: shortSoon(n, props.today) }) : t('bk.p.none') }
</script>

<template>
  <div class="who" :class="{ grid }">
    <button type="button" class="wp" :class="{ on: !on }" :aria-pressed="!on" data-testid="book-anyone" @click="$emit('pick', 0)">
      <span class="ph any" aria-hidden="true"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M13 3 5 13.500h5.500L10 21l8.500-11H13z" /></svg></span>
      <b data-fit>{{ t('bk.anyone') }}</b><small v-if="!grid">{{ t('bk.store_pick') }}</small>
      <small v-if="price" class="pr">{{ money(price(null), currency) }}</small>
      <small v-if="from(0)" class="nx" :class="{ no: !next(0) }">{{ from(0) }}</small></button>
    <button v-for="p in shown" :key="p.id" type="button" class="wp" :class="{ on: on === p.id }" :aria-pressed="on === p.id" :data-testid="'book-person-' + p.name" @click="$emit('pick', p.id)">
      <img v-if="p.photo" v-small="44" :src="p.photo" alt="" class="ph" /><span v-else class="ph" aria-hidden="true">{{ p.name.slice(0, 1) }}</span>
      <b data-fit>{{ p.name }}</b>
      <small v-if="!grid && p.level_name" class="lv">{{ p.level_name }}</small>
      <small v-if="p.stars && !grid" class="st">★ {{ p.stars.toFixed(1) }}</small>
      <small v-if="price" class="pr">{{ money(price(p), currency) }}</small>
      <small v-if="from(p.id)" class="nx" :class="{ no: !next(p.id) }">{{ from(p.id) }}</small></button>
    <button v-if="shown.length < people.length" type="button" class="mo" data-testid="book-people-all" @click="all = true">{{ t('bk.s.people_n', { n: people.length }) }} ›</button>
  </div>
</template>

<style scoped>
.who { display: flex; gap: 8px; overflow-x: auto; margin: 0 -14px; padding: 1px 14px 2px; scrollbar-width: none; }
.who::-webkit-scrollbar { display: none; }
button { font: inherit; color: var(--ink); cursor: pointer; }
.wp { flex: none; width: 88px; display: flex; flex-direction: column; align-items: center; gap: 2px; border: 1px solid #e3d3bb; background: #fffdf9; border-radius: 12px; padding: 9px 5px 8px; text-align: center; }
.wp.on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff4f2; }
.ph { width: 44px; height: 44px; border-radius: 50%; object-fit: cover; background: #f4e7d3; display: grid; place-items: center; font-weight: 700; font-size: 16px; color: var(--brand); flex: none; margin-bottom: 2px; }
.any { background: #fdeec6; }
b { font-size: 13.5px; line-height: 1.3; max-width: 100%; overflow-wrap: anywhere; }
small { font-size: 12px; line-height: 1.35; color: var(--muted); max-width: 100%; overflow-wrap: anywhere; }
.lv { color: #8a5a10; } .st { color: #b8741a; font-weight: 600; } .pr { color: var(--red, var(--brand)); font-weight: 700; }
.nx { color: #1f7a3f; font-weight: 600; } .nx.no { color: var(--muted); font-weight: 400; }
.mo { border: 0; background: none; color: var(--muted); font-size: 12.5px; padding: 4px; }
.grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 7px; overflow: visible; margin: 0; padding: 0; }
.grid .wp { width: auto; padding: 8px 3px 7px; } .grid .ph { width: 38px; height: 38px; font-size: 14px; } .grid .mo { grid-column: 1 / -1; }
@media (min-width: 768px) { .who:not(.grid) { flex-wrap: wrap; overflow: visible; margin: 0; padding: 0; } .who:not(.grid) .wp { width: 100px; } }
</style>
