<script setup lang="ts">
// "帮 TA 付的" among the customer's orders (docs/PAY_FOR_ME_DESIGN.md §11):
// what they paid for friends, where each is and what came back. Each opens
// the page it was paid on; never the friend's own order page.
import { onMounted, ref } from 'vue'
import { money, t } from '../../i18n'
import { shortStamp } from '../../orders'
import { goodsLine, paidFor, payPath, progressText, type PaidFor } from '../../payFor'

const list = ref<PaidFor[]>([]), next = ref(0)
const state = ref<'loading' | 'ready' | 'error'>('loading'), more = ref(false)
async function load(on = false) {
  if (more.value) return
  if (on) more.value = true
  else state.value = 'loading'
  try {
    const r = await paidFor(on ? next.value : 0)
    list.value = on ? [...list.value, ...r.orders] : r.orders
    next.value = r.next; state.value = 'ready'
  } catch { if (!on) state.value = 'error' }
  more.value = false
}
onMounted(() => load())
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
const where = (o: PaidFor) => progressText(o.progress, o.pickup)
</script>

<template>
  <div class="pfl" data-testid="paid-for" :data-state="state">
    <p v-if="state === 'loading'" class="note">{{ t('loading') }}</p>
    <div v-else-if="state === 'error'" class="note"><p>{{ t('offline') }}</p><button type="button" class="btn small" @click="load()">{{ t('retry') }}</button></div>
    <p v-else-if="!list.length" class="note" data-testid="paid-for-none">{{ t('dfc.l.empty') }}</p>
    <router-link v-for="o in list" :key="o.code" :to="payPath(o.code)" class="one" data-testid="paid-for-one" :data-at="o.progress">
      <div class="top"><b>{{ t('dfc.l.for', { n: o.asker.name }) }}</b><span :class="{ off: o.progress === 'closed', live: o.progress !== 'closed' && o.progress !== 'done' }">{{ where(o) }}</span></div>
      <div class="mid"><span class="grow"><b>{{ o.store }}</b><small>{{ goodsLine(o.goods, o.pieces) }}</small></span><b class="sum">{{ money(o.amount, o.currency) }}</b></div>
      <div class="foot"><small v-if="o.paid_at">{{ shortStamp(o.paid_at, zone) }}</small><i v-if="o.back" data-testid="paid-for-back">{{ t('dfc.l.back', { s: money(o.back, o.currency) }) }}</i>
        <i v-if="o.owed" class="due" data-testid="paid-for-owed">{{ t('dfc.l.owed', { s: money(o.owed, o.currency) }) }}</i></div>
    </router-link>
    <button v-if="next" type="button" class="btn small more" :disabled="more" data-testid="paid-for-more" @click="load(true)">{{ t('ol.load_more') }}</button>
  </div>
</template>

<style scoped>
.pfl { display: grid; gap: 10px; }
.note { text-align: center; color: var(--muted); padding: 64px 16px; font-size: 13px; }
.one { display: grid; gap: 8px; background: var(--paper); border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; color: var(--ink); text-decoration: none; min-width: 0; }
.top { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding-bottom: 8px; border-bottom: 1px solid var(--line); }
.top b { font-size: 15px; font-weight: 600; min-width: 0; overflow-wrap: anywhere; }
.top span { flex: none; max-width: 50%; font-size: 12px; padding: 1px 8px; border-radius: 999px; background: #e7e2d9; color: #6d6259; } .top .live { background: var(--gold-soft); color: var(--red); font-weight: 600; } .top .off { background: #fbe9e5; color: var(--red); }
.mid { display: flex; align-items: center; gap: 10px; } .grow { flex: 1; min-width: 0; display: grid; gap: 2px; } .grow b { font-weight: 500; } .grow small { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.sum { font-size: 17px; color: var(--red); font-variant-numeric: tabular-nums; }
.foot { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; color: var(--muted); font-size: 12px; } .foot i { font-style: normal; color: #23784b; } .foot .due { color: #b4561c; }
.more { justify-self: center; }
</style>
