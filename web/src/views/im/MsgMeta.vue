<script setup lang="ts">
// The time in the corner of a bubble, and for one's own message how far it
// got (docs/IM_UX_DESIGN.md §6.3, Q18): ⏱ waiting, ✓ sent, gold ✓✓ read,
// ❗ not sent. No "delivered": a web page cannot know that. In the back
// offices the ticks are followed by the words "已读" / "未读"
// (docs/READ_RECEIPT_DESIGN.md §5.1, Q5): the staff read many messages a day.
import { t } from '../../i18n'
import { hm } from '../../im/msgs'
import '../../im/receipt'

export type Tick = '' | 'wait' | 'sending' | 'sent' | 'read' | 'failed'
defineProps<{ at: number | string; tick?: Tick; over?: boolean; label?: boolean }>()
</script>

<template>
  <span class="ix-meta" :class="[tick ? 'tk-' + tick : '', { over }]" data-testid="msg-meta" :data-tick="tick || null">
    <time>{{ hm(at) }}</time>
    <i v-if="tick" class="tk" :title="t('ix.t_' + (tick === 'sending' ? 'sending' : tick))" :aria-label="t('ix.t_' + (tick === 'sending' ? 'sending' : tick))">
      <svg v-if="tick === 'wait' || tick === 'sending'" viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><circle cx="8" cy="8" r="6" /><path d="M8 4.8V8l2.2 1.4" /></svg>
      <svg v-else-if="tick === 'sent'" viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m3 8.5 3 3 7-7" /></svg>
      <svg v-else-if="tick === 'read'" viewBox="0 0 20 16" width="18" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m1.5 8.5 3 3 7-7M8.5 11.5l7-7" /></svg>
      <svg v-else viewBox="0 0 16 16" width="15" height="15"><circle cx="8" cy="8" r="7" fill="#d92d20" /><path d="M8 4.2v4.6M8 11.2v.3" stroke="#fff" stroke-width="1.8" stroke-linecap="round" /></svg>
    </i>
    <b v-if="label && (tick === 'read' || tick === 'sent')" class="tk-w" data-testid="msg-read-word">{{ t(tick === 'read' ? 'rcp.read' : 'rcp.unread') }}</b>
  </span>
</template>
