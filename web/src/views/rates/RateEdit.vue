<script setup lang="ts">
// My currencies (HL14): move up and down, take out, add from every currency
// (by its name in the reader's language, its English name or its code), at
// most 15; kept on this phone with no login; "back to the default" in one
// tap. The big card's currency stays and is not in the list.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { ccyName, flag, loadCurrencies, rates, saveList, type RateBoard, type RateCurrency } from '../../rates'

const MAX = 15
const props = defineProps<{ board: RateBoard }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const hero = computed(() => props.board.hero?.base ?? '')
// the list kept on this phone, with those the board leaves out for now (no
// price for 15 days); the big card's money and the local one are on it in
// another country, and stay where they were
const aside = (c: string) => c === hero.value || c === props.board.local
const start = rates.list.length ? rates.list.filter(c => !aside(c)) : props.board.rows.map(r => r.base).filter(c => !aside(c))
const kept = rates.list.flatMap((c, i) => aside(c) ? [{ c, i }] : [])
const list = ref<string[]>([...start])
const full = computed(() => list.value.length + kept.length >= MAX)
const all = ref<RateCurrency[]>([])
const failed = ref(false)
function loadAll() { failed.value = false; loadCurrencies().then(r => { all.value = r.currencies }, () => { failed.value = true }) }
loadAll()
const q = ref('')
const english = (c: string) => { try { return new Intl.DisplayNames(['en'], { type: 'currency' }).of(c) ?? '' } catch { return '' } }
const found = computed(() => {
  const s = q.value.trim().toLowerCase()
  if (!s) return []
  return all.value.filter(c => c.code !== hero.value && c.code !== props.board.local && !list.value.includes(c.code))
    .filter(c => [c.code, ccyName(c.code), english(c.code)].some(x => x.toLowerCase().includes(s))).slice(0, 30)
})
function move(i: number, d: number) {
  const l = [...list.value]
  ;[l[i], l[i + d]] = [l[i + d], l[i]]
  list.value = l
}
function drop(i: number) { list.value = list.value.filter((_, k) => k !== i) }
function add(c: string) { if (!full.value) { list.value = [...list.value, c]; q.value = '' } }
const whole = computed(() => {
  const l = [...list.value]
  for (const k of kept) l.splice(Math.min(k.i, l.length), 0, k.c)
  return l
})
// an empty list is the default one: nothing to be done with, "back to the
// default" says it; one not touched stays the country's own
function done() {
  if (rates.list.length || list.value.join() !== start.join()) saveList(whole.value)
  emit('saved')
}
function reset() { saveList([]); emit('saved') }
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet xr-sheet picker" role="dialog" aria-modal="true" :aria-label="t('xr.edit_t')" data-testid="rate-edit-sheet">
      <div class="sheet-head"><b>{{ t('xr.edit_t') }}</b>
        <button class="xr-ib" :aria-label="t('close')" @click="emit('close')"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
      </div>
      <div class="sheet-body">
        <p class="xr-fine">{{ t('xr.edit_hint', { n: MAX }) }}</p>
        <div v-if="hero" class="xr-pick"><span class="fl" aria-hidden="true">{{ flag(hero) }}</span><span class="nm">{{ ccyName(hero) }} <small>{{ hero }}</small></span><small>{{ t('xr.fixed_card') }}</small></div>
        <div v-for="(c, i) in list" :key="c" class="xr-pick" :data-testid="'rate-edit-' + c">
          <span class="fl" aria-hidden="true">{{ flag(c) }}</span><span class="nm">{{ ccyName(c) }} <small>{{ c }}</small></span>
          <span class="ops">
            <button :disabled="i === 0" :aria-label="t('xr.up')" :title="t('xr.up')" @click="move(i, -1)"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 15 6-6 6 6" /></svg></button>
            <button :disabled="i === list.length - 1" :aria-label="t('xr.down')" :title="t('xr.down')" @click="move(i, 1)"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
            <button :aria-label="t('xr.remove')" :title="t('xr.remove')" :data-testid="'rate-edit-drop-' + c" @click="drop(i)"><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 12h12" /></svg></button>
          </span>
        </div>
        <input v-model="q" type="search" :placeholder="t('xr.search_ccy')" :disabled="full" data-testid="rate-edit-search" />
        <p v-if="failed" class="xr-fine" data-testid="rate-edit-failed">{{ t('xr.load_failed') }} <button class="xr-link" @click="loadAll">{{ t('retry') }}</button></p>
        <p v-if="full" class="xr-fine">{{ t('xr.full', { n: MAX }) }}</p>
        <button v-for="c in found" :key="c.code" class="xr-pick" :data-testid="'rate-edit-add-' + c.code" @click="add(c.code)">
          <span class="fl" aria-hidden="true">{{ flag(c.code) }}</span><span class="nm">{{ ccyName(c.code) }} <small>{{ c.code }}</small></span><small>{{ t('xr.add') }}</small></button>
      </div>
      <div class="sheet-foot xr-sheetfoot">
        <button class="xr-b ln" data-testid="rate-edit-reset" @click="reset">{{ t('xr.reset') }}</button>
        <span class="grow"></span>
        <button class="xr-b" style="background: var(--red); color: #fff" data-testid="rate-edit-done" :disabled="!whole.length" @click="done">{{ t('xr.done') }}</button>
      </div>
    </div>
  </div>
</template>
