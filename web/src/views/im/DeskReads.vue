<script setup lang="ts">
// "这个会话谁看过" beside a conversation, at a store or the platform's support
// desk (docs/READ_RECEIPT_DESIGN.md §6.1, 效果图 03 ⑨): who of the team read,
// the latest first, and how far the other side read. Only the team sees it.
import { t } from '../../i18n'
import type { DeskReads } from '../../chat'
import { stepText, stepWhen } from '../../im/receipt'

defineProps<{
  reads: DeskReads | null
  note: string // "只有店里看得到"
  peerTitle: string // "顾客读到哪"
}>()
</script>

<template>
  <section class="dkr" data-testid="desk-reads">
    <h4>{{ t('rcp.reads') }} <small>{{ note }}</small></h4>
    <div v-if="reads?.steps.length" class="dkr-list">
      <div v-for="(s, i) in reads.steps" :key="i" data-testid="desk-read-step"><time>{{ stepWhen(s.at) }}</time><span>{{ t('rcp.reads_step', { who: s.by || '—', x: stepText(s) }) }}</span></div>
    </div>
    <p v-else class="dkr-none" data-testid="desk-read-none">{{ t('rcp.reads_none') }}</p>
    <h4>{{ peerTitle }}</h4>
    <div class="dkr-list" data-testid="desk-read-peer">
      <div v-if="reads?.peer"><span>{{ reads.peer.at ? t('rcp.peer_read', { t: stepWhen(reads.peer.at), x: stepText(reads.peer) }) : t('rcp.peer_read_hidden', { x: stepText(reads.peer) }) }}</span></div>
      <div v-else><span>{{ t('rcp.peer_none') }}</span></div>
      <div v-if="reads?.unseen" class="dkr-wait" data-testid="desk-read-unseen"><span>{{ reads.unseen.by ? t('rcp.peer_unseen', { t: stepWhen(reads.unseen.at), who: reads.unseen.by }) : t('rcp.peer_unseen_anon', { t: stepWhen(reads.unseen.at) }) }}</span></div>
    </div>
  </section>
</template>

<style scoped>
.dkr { display: grid; gap: 7px; }
.dkr h4 { margin: 4px 0 0; font-size: 13.5px; color: #2f1810; font-weight: 700; }
.dkr h4 small { font-weight: 400; font-size: 12px; color: var(--muted, #8a7a6c); margin-inline-start: 4px; }
.dkr-list { display: grid; background: #fff; border: 1px solid var(--line, #eadcc6); border-radius: 12px; overflow: hidden; }
.dkr-list > div { display: flex; gap: 8px; align-items: baseline; padding: 7px 12px; font-size: 12.5px; border-top: 1px solid #f0e6d8; color: #4a3428; }
.dkr-list > div:first-child { border-top: 0; }
.dkr-list time { flex: none; color: #a8927f; font-size: 12px; font-variant-numeric: tabular-nums; min-width: 40px; }
.dkr-list span { min-width: 0; overflow-wrap: anywhere; }
.dkr-wait { color: #8a7a6c; }
.dkr-none { margin: 0; font-size: 12.5px; color: var(--muted, #8a7a6c); }
</style>
