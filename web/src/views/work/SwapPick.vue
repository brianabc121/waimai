<script setup lang="ts">
// Choosing a swap (docs/STAFF_REQUEST_DESIGN.md §6.7): swap one of my shifts
// for a colleague's, give it to a colleague, give it up for the post to
// take, or take an open shift. Only shifts not started, as the store sent
// them and not changed since (they have a number), and not asked about
// already, can be chosen. The week this and the next.
import { computed, onMounted, ref } from 'vue'
import { get } from '../../api'
import { locale, t } from '../../i18n'
import { session } from '../../session'
import { dayText, type RequestPerson, type SwapInput } from '../../requests'
import { rotaError, spanLabel, spanTimes, weekFrom, type MyRota, type MyRotaShift } from '../../rota'
import '../rota/strings'
import '../request/strings'

const props = defineProps<{ mates: RequestPerson[] }>()
const ask = defineModel<SwapInput>({ required: true })
const bid = session.branchId!
const weeks = ref<MyRota[]>([])
const error = ref('')
onMounted(async () => {
  try {
    const now = await get<MyRota>(`/work/rota?branch=${bid}&lang=${locale.value}`)
    const next = await get<MyRota>(`/work/rota?branch=${bid}&week=${weekFrom(now.monday, 1)}&lang=${locale.value}`)
    weeks.value = [now, next]
  } catch (e) { error.value = rotaError(e) }
})
const me = computed(() => `u${session.user?.id ?? 0}`)
const today = computed(() => weeks.value[0]?.today ?? '')
const free = (s: MyRotaShift) => s.id > 0 && !s.ask && s.day >= today.value
const mine = computed(() => weeks.value.flatMap(w => w.mine.filter(free)))
const theirs = computed(() => weeks.value.flatMap(w => w.people.filter(p => p.who !== me.value && p.who.startsWith('u'))
  .flatMap(p => p.shifts.filter(free).map(s => ({ s, name: p.name })))))
const opens = computed(() => weeks.value.flatMap(w => w.open.filter(free)))
const text = (s: MyRotaShift) => `${dayText(s.day)} ${[spanLabel(s), spanTimes(s)].filter(Boolean).join(' ')}`

// the four ways, "give" split into to someone and up to the post
type How = 'swap' | 'give' | 'up' | 'pickup'
const how = computed<How>(() => ask.value.mode === 'give' ? (ask.value.to ? 'give' : 'up') : ask.value.mode)
function choose(h: How) {
  const keep = h === 'pickup' ? 0 : ask.value.mode === 'pickup' ? 0 : ask.value.shift_id
  ask.value = { mode: h === 'up' ? 'give' : h, shift_id: keep, with_id: 0, to: h === 'give' ? (ask.value.to || props.mates[0]?.id || 0) : 0 }
}
</script>

<template>
  <div class="stack swp" data-testid="swap-pick">
    <div class="swp-how">
      <button v-for="h in (['swap', 'give', 'up', 'pickup'] as const)" :key="h" type="button" :class="{ on: how === h }" :data-how="h"
        @click="choose(h)">{{ t('ro.sw.' + h) }}</button>
    </div>
    <p class="small muted">{{ t('ro.sw.' + how + '_hint') }}</p>
    <div v-if="error" class="banner bad small">{{ error }}</div>

    <template v-if="how !== 'pickup'">
      <b class="swp-h">{{ t('ro.sw.my_shift') }}</b>
      <label v-for="s in mine" :key="s.id" class="swp-opt" :class="{ on: ask.shift_id === s.id }" data-testid="sw-mine" :data-day="s.day">
        <input v-model="ask.shift_id" type="radio" :value="s.id" /> {{ text(s) }}</label>
      <p v-if="weeks.length && !mine.length" class="small muted">{{ t('ro.sw.no_mine') }}</p>
    </template>

    <template v-if="how === 'swap'">
      <b class="swp-h">{{ t('ro.sw.their_shift') }}</b>
      <label v-for="x in theirs" :key="x.s.id" class="swp-opt" :class="{ on: ask.with_id === x.s.id }" data-testid="sw-with" :data-day="x.s.day"
        :data-name="x.name"><input v-model="ask.with_id" type="radio" :value="x.s.id" /> <b>{{ x.name }}</b> · {{ text(x.s) }}</label>
      <p v-if="weeks.length && !theirs.length" class="small muted">{{ t('ro.sw.no_theirs') }}</p>
    </template>
    <label v-else-if="how === 'give'" class="swp-l">{{ t('ro.sw.to') }}
      <select v-model.number="ask.to" data-testid="sw-to"><option v-for="m in mates" :key="m.id" :value="m.id">{{ m.name }}</option></select></label>
    <template v-else-if="how === 'pickup'">
      <b class="swp-h">{{ t('ro.sw.open_shift') }}</b>
      <label v-for="s in opens" :key="s.id" class="swp-opt" :class="{ on: ask.shift_id === s.id }" data-testid="sw-open" :data-day="s.day">
        <input v-model="ask.shift_id" type="radio" :value="s.id" /> {{ text(s) }}</label>
      <p v-if="weeks.length && !opens.length" class="small muted">{{ t('ro.sw.no_open') }}</p>
    </template>
  </div>
</template>

<style scoped>
.swp-how { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 6px; }
.swp-how button { border: 1px solid var(--line); border-radius: 10px; background: #fff; padding: 8px 4px; font: inherit; cursor: pointer; color: var(--ink); }
.swp-how button.on { border-color: var(--brand); background: var(--brand-soft, #fff1ea); color: var(--brand); font-weight: 700; }
.swp-h { font-size: 14px; margin-top: 4px; }
.swp-opt { display: flex; gap: 8px; align-items: center; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.swp-opt.on { border-color: var(--brand); background: #fff8f3; }
.swp-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.swp-l select { color: var(--ink); }
</style>
