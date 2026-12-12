<script setup lang="ts">
// "改本店价" (docs/CHAIN_DESIGN.md §7.3, §7.8, mockup 07 right): the store's
// own price of a head office good, within what the head office allows (LS1);
// "恢复方案价" goes back to the plan price.
import { computed, ref } from 'vue'
import { put } from '../api'
import { money, t, toMajor, toMinor } from '../i18n'
import { hqErr, ruleText } from '../hqMenu'
import { localPriceOK } from '../hqPrice'
import type { Item } from '../types'

const props = defineProps<{ item: Item; base: string; cur: string }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const h = computed(() => props.item.hq!)
const v = ref<number | ''>(toMajor(props.item.price))
const error = ref(''), busy = ref(false)
const price = computed(() => v.value === '' ? null : toMinor(Number(v.value)))
const bad = computed(() => price.value != null && price.value !== h.value.plan_price && !localPriceOK(h.value.price_rule, h.value.plan_price, h.value.range_bp, price.value))
async function save(p: number | null) {
  busy.value = true; error.value = ''
  try { await put(`${props.base}/items/${props.item.id}/local-price`, { price: p }); emit('saved') } catch (e) { error.value = hqErr(e, props.cur) }
  busy.value = false
}
</script>

<template>
  <div class="ckdesk-mask" data-testid="local-price" @click.self="emit('close')">
    <aside class="ckdesk lp">
      <div class="row between ckdesk-h"><b>{{ t('ls.mi.lp.title') }}</b><button class="btn link" :aria-label="t('close')" @click="emit('close')">×</button></div>
      <form class="stack lp-form" @submit.prevent="save(price)">
        <div class="lp-it"><img v-if="item.image_url" :src="item.image_url" alt="" /><span><b>{{ item.name }}</b>
          <small class="muted">{{ t('ls.mi.lp.from') }}{{ item.code ? ' · ' + item.code : '' }}</small></span></div>
        <div class="lp-kv"><span>{{ t('ls.mi.lp.plan') }}</span><b>{{ money(h.plan_price, cur) }}</b></div>
        <div v-if="h.price_rule === 'range'" class="lp-kv"><span>{{ t('ls.mi.lp.range', { n: h.range_bp / 100 }) }}</span>
          <b data-testid="local-price-range">{{ money(h.low, cur) }} – {{ money(h.high, cur) }}</b></div>
        <div v-else class="lp-kv"><span>{{ t('ls.mi.lp.free') }}</span><b>{{ ruleText(h.price_rule, h.range_bp) }}</b></div>
        <label class="stack"><span class="small">{{ t('ls.mi.lp.price') }} ({{ cur }})</span>
          <input v-model.number="v" type="number" min="0" step="0.01" required class="lp-in" data-testid="local-price-input" /></label>
        <div v-if="bad" class="banner warn small" data-testid="local-price-bad">{{ t('ls.mi.lp.over', { low: money(h.low, cur), high: money(h.high, cur) }) }}</div>
        <div v-if="error" class="banner bad small">{{ error }}</div>
        <p class="small muted">{{ t('ls.mi.lp.note') }}</p>
        <div class="row between">
          <button type="button" class="btn" :disabled="busy || h.local_price == null" data-testid="local-price-reset" @click="save(null)">{{ t('ls.mi.lp.reset') }}</button>
          <button class="btn primary" :disabled="busy || bad || price == null" data-testid="local-price-save">{{ t('save') }}</button>
        </div>
      </form>
    </aside>
  </div>
</template>

<style scoped>
.lp { width: min(400px, 100vw); }
.lp-form { padding: 14px 16px; gap: 12px; }
.lp-it { display: flex; align-items: center; gap: 10px; }
.lp-it img { width: 44px; height: 44px; border-radius: 10px; object-fit: cover; }
.lp-it > span { display: grid; gap: 2px; }
.lp-kv { display: flex; justify-content: space-between; gap: 12px; font-size: 14px; }
.lp-kv span { color: var(--muted); }
.lp-in { font-size: 18px; font-weight: 800; }
</style>
