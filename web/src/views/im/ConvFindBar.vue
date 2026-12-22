<script setup lang="ts">
// Searching one conversation (docs/IM_UX_DESIGN.md §6.17, mockup 07 right):
// a box under the title, "1 / 3", and the arrows from one message found to
// the next; the page scrolls to each and lets it flash.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import { findInConv, type ConvHit } from '../../im/find'

// id: the conversation as convId names it (inbox.ts)
const props = defineProps<{ kind: string; id: number | string; q?: string }>()
const emit = defineEmits<{ go: [msg: string]; close: [] }>()
const q = ref(props.q ?? ''), hits = ref<ConvHit[]>([]), at = ref(0), busy = ref(false)
const input = ref<HTMLInputElement | null>(null)
let timer = 0, seq = 0
async function look() {
  const words = q.value.trim(), mine = ++seq
  if (!words) { hits.value = []; return }
  busy.value = true
  try {
    const r = await findInConv(props.kind, String(props.id), words)
    if (mine !== seq) return
    hits.value = r.hits; at.value = 0
    if (r.hits.length) emit('go', r.hits[0].msg)
  } catch { if (mine === seq) hits.value = [] } finally { if (mine === seq) busy.value = false }
}
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(() => void look(), 300) })
onMounted(() => { void nextTick(() => input.value?.focus()); if (q.value) void look() })
onBeforeUnmount(() => clearTimeout(timer))
// up goes back in time: the hits are the newest first
function step(d: number) {
  const n = hits.value.length
  if (!n) return
  at.value = Math.max(0, Math.min(n - 1, at.value + d))
  emit('go', hits.value[at.value].msg)
}
const label = computed(() => hits.value.length ? `${at.value + 1} / ${hits.value.length}` : q.value.trim() && !busy.value ? '0' : '')
function key(e: KeyboardEvent) {
  if (e.key === 'Enter') { e.preventDefault(); step(e.shiftKey ? -1 : 1) }
  else if (e.key === 'Escape') { e.preventDefault(); emit('close') } // taken: not also the messages window's (imPop.ts)
}
</script>

<template>
  <div class="ix-find" data-testid="conv-find">
    <input ref="input" v-model="q" type="search" maxlength="50" :placeholder="t('ix.find_in')" data-testid="conv-find-input" @keydown="key" />
    <span class="n" data-testid="conv-find-count">{{ label }}</span>
    <button type="button" :disabled="at >= hits.length - 1" :aria-label="t('ix.find_up')" :title="t('ix.find_up')" data-testid="conv-find-up" @click="step(1)">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 15 6-6 6 6" /></svg></button>
    <button type="button" :disabled="at <= 0" :aria-label="t('ix.find_down')" :title="t('ix.find_down')" data-testid="conv-find-down" @click="step(-1)">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
    <button type="button" class="x" :aria-label="t('close')" data-testid="conv-find-close" @click="emit('close')">×</button>
  </div>
</template>
