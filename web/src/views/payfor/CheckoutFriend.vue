<script setup lang="ts">
// 让 TA 帮忙付款 as a way of paying at the checkout (docs/PAY_FOR_ME_DESIGN.md
// §4.1, mockup 01 ①): what a friend sees and does not, and till when the order
// waits. Whom to ask is chosen on the order's page, once it is placed.
import { computed } from 'vue'
import { t } from '../../i18n'
import '../../payFor'

const props = defineProps<{ offer: { until?: string; why?: string }; on: boolean; tz?: string; credit?: boolean }>()
const emit = defineEmits<{ pick: [] }>()
const until = computed(() => props.offer.until ? new Date(props.offer.until).toLocaleTimeString('en-GB', { timeZone: props.tz, hour: '2-digit', minute: '2-digit' }) : '')
</script>

<template>
  <div class="cof">
    <button type="button" role="radio" :aria-checked="on" class="cof-row" :class="{ on }" :disabled="!offer.until" data-help="co-friend-pay" data-testid="co-friend" @click="emit('pick')">
      <svg class="ic" viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="15" cy="6" r="3" /><path d="M3 14h3l3-1.500h3.500a1.700 1.700 0 0 1 0 3.400H10M3 19.500h9l7.500-4.300a1.500 1.500 0 0 0-1.600-2.500l-3.700 2" /></svg>
      <span class="grow"><b>{{ t('dfc.title') }}<i>{{ t('dfc.new') }}</i></b><small>{{ t(offer.until ? 'dfc.co.sub' : 'dfc.co.no_time') }}</small></span>
      <svg v-if="on" class="ok" viewBox="0 0 24 24" width="22" height="22"><circle cx="12" cy="12" r="11" fill="currentColor" /><path d="m7 12.5 3.2 3L17 9" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" /></svg>
      <span v-else class="no" aria-hidden="true"></span>
    </button>
    <template v-if="on">
      <div class="cof-two">
        <p class="yes"><b>{{ t('dfc.co.sees') }}</b>{{ t('dfc.co.sees_h') }}</p>
        <p><b>{{ t('dfc.co.hidden') }}</b>{{ t('dfc.co.hidden_h') }}</p>
      </div>
      <p class="cof-until" data-testid="co-friend-until">{{ t('dfc.co.until', { time: until }) }}</p>
      <p v-if="credit" class="cof-until" data-testid="co-friend-credit">{{ t('dfc.co.credit') }}</p>
    </template>
  </div>
</template>

<style scoped>
.cof { margin-top: 10px; padding-top: 10px; border-top: 1px solid var(--line); }
.cof-row { display: flex; align-items: center; gap: 12px; width: 100%; border: 0; background: none; padding: 2px 0; font: inherit; color: inherit; text-align: start; cursor: pointer; }
.cof-row:disabled { cursor: default; opacity: .6; }
.ic { flex: none; width: 36px; color: var(--red); } .ok { flex: none; color: var(--red); }
.no { flex: none; width: 20px; height: 20px; border: 1.5px solid #cdbda8; border-radius: 50%; box-sizing: border-box; margin: 1px; }
.grow { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.grow b { font-size: 15px; font-weight: 600; } .grow small { color: var(--muted); font-size: 12px; }
.grow i { font-style: normal; font-weight: 500; font-size: 11px; color: #fff; background: var(--red); border-radius: 6px; padding: 1px 6px; margin-inline-start: 6px; vertical-align: 1px; }
.cof-two { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-top: 10px; }
.cof-two p { margin: 0; border-radius: 10px; padding: 8px 10px; background: #f3ece3; color: #5d5046; font-size: 12.5px; line-height: 1.5; } .cof-two .yes { background: #e6f2ea; color: #1f6b41; }
.cof-two b { display: block; font-weight: 600; }
.cof-until { margin: 8px 0 0; color: var(--muted); font-size: 12.5px; line-height: 1.5; }
</style>
