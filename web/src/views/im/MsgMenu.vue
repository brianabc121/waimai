<script setup lang="ts">
// The menu of one message (docs/IM_UX_DESIGN.md §6.6): a long press on a
// phone, a right click or the "⌄" on a computer. A row of reactions on top,
// then what can be done with it. The page says which apply.
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { t } from '../../i18n'
import '../../im/msgs'

export interface MenuItem { key: string; label: string; danger?: boolean }
// note: a grey line on top, what is known of its reading (docs/READ_RECEIPT_DESIGN.md §5.2)
const props = defineProps<{ anchor: DOMRect | null; note?: string; react?: boolean; mineEmoji?: string; reply?: boolean; copy?: boolean; recall?: boolean; items?: MenuItem[] }>()
const emit = defineEmits<{ react: [emoji: string]; reply: []; copy: []; recall: []; pick: [key: string]; close: [] }>()

const QUICK = ['👍', '❤️', '😂', '😮', '😢', '🙏']
const MORE = ['🔥', '🎉', '👏', '😍', '🤔', '😅', '😭', '😡', '👌', '🙌', '💯', '✅', '❌', '🍜', '🍚', '🥤', '🛵', '⏰']
const more = ref(false)
const box = ref<HTMLElement | null>(null)

// under the message when there is room, else over it; always on the screen
const place = computed(() => {
  const a = props.anchor, w = Math.min(300, window.innerWidth - 16)
  if (!a) return { left: '50%', bottom: '16px', transform: 'translateX(-50%)', width: w + 'px' }
  const left = Math.max(8, Math.min(a.left, window.innerWidth - w - 8)) + 'px'
  return a.bottom < window.innerHeight * 0.58
    ? { left, top: Math.max(8, a.bottom + 6) + 'px', width: w + 'px' }
    : { left, bottom: Math.max(8, window.innerHeight - a.top + 6) + 'px', width: w + 'px' }
})
const pickEmoji = (e: string) => emit('react', e === props.mineEmoji ? '' : e)
// (marked taken: in the messages window this Esc closes the menu, not the window; imPop.ts)
const key = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); emit('close') } }
onMounted(() => {
  document.addEventListener('keydown', key)
  void nextTick(() => box.value?.querySelector<HTMLElement>('button')?.focus())
  if (navigator.vibrate) try { navigator.vibrate(8) } catch { /* not on every phone */ }
})
onBeforeUnmount(() => document.removeEventListener('keydown', key))
</script>

<template>
  <div class="ix-mm-back" data-testid="msg-menu-back" @click.self="emit('close')" @contextmenu.prevent="emit('close')">
    <div ref="box" class="ix-mm" :style="place" role="menu" :aria-label="t('ix.a_menu')" data-testid="msg-menu">
      <div v-if="note" class="ix-mm-note" role="note" data-testid="msg-receipt">{{ note }}</div>
      <div v-if="react" class="ix-mm-emo">
        <button v-for="e in QUICK" :key="e" type="button" :class="{ on: e === mineEmoji }" :aria-pressed="e === mineEmoji" data-testid="msg-react" :data-e="e" @click="pickEmoji(e)">{{ e }}</button>
        <button type="button" class="plus" :class="{ on: more }" :aria-label="t('ix.a_more')" :title="t('ix.a_more')" data-testid="msg-react-more" @click="more = !more">＋</button>
      </div>
      <div v-if="react && more" class="ix-mm-all">
        <button v-for="e in MORE" :key="e" type="button" :class="{ on: e === mineEmoji }" data-testid="msg-react" :data-e="e" @click="pickEmoji(e)">{{ e }}</button>
      </div>
      <button v-if="reply" type="button" role="menuitem" data-testid="msg-reply" @click="emit('reply')">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5" /><path d="M4 9h10.500a5.500 5.500 0 0 1 0 11H11" /></svg>{{ t('ix.a_reply') }}</button>
      <button v-if="copy" type="button" role="menuitem" data-testid="msg-copy" @click="emit('copy')">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="8" y="8" width="12" height="12" rx="2" /><path d="M16 8V5a1 1 0 0 0-1-1H5a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h3" /></svg>{{ t('ix.a_copy') }}</button>
      <button v-for="x in items ?? []" :key="x.key" type="button" role="menuitem" :class="{ danger: x.danger }" :data-testid="'msg-' + x.key" @click="emit('pick', x.key)">{{ x.label }}</button>
      <button v-if="recall" type="button" role="menuitem" class="danger" data-testid="msg-recall" @click="emit('recall')">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 7h13a5 5 0 0 1 0 10H9" /><path d="m7 3-4 4 4 4" /></svg>{{ t('ix.a_recall') }}</button>
    </div>
  </div>
</template>
