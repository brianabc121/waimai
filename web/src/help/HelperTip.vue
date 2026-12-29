<script setup lang="ts">
// The hippo's bubble (docs/HELPER_DESIGN.md ZS48, ZS49): a line or two beside
// the button, at most one button (带我去 or 看看在哪) and 知道了, × in the
// corner for 这条别再说. It goes by itself after 8 seconds, not while a
// finger, the mouse or the keyboard is on it; a tap on its text opens the
// panel with what it said. The first time it says hello instead. Read out
// politely (aria-live), it never takes the focus. On a holiday the day's
// first stop is a greeting with only 知道了; 找什么？问我 (ZS29) has 问一问.
// "刚才问的是这个吗？" (docs/HELPER_GROW_DESIGN.md ZS53) has 是 and 不是, and a
// word for either before it goes.
import { t } from '../i18n'
import { bubble } from './tips'

defineProps<{ text: string; act: '' | 'go' | 'show' | 'ask'; at: 'left' | 'right'; bottom: number }>()
const emit = defineEmits<{ (e: 'go'): void; (e: 'ok'): void; (e: 'never'): void; (e: 'open'): void; (e: 'hello', quiet: boolean): void; (e: 'teach', a: 'yes' | 'no'): void }>()
const hold = (on: boolean) => { bubble.held = on }
</script>

<template>
  <div class="fh-tip" :class="at" :style="{ bottom: `calc(${bottom}px + env(safe-area-inset-bottom))` }" role="status" aria-live="polite"
    :aria-label="t('fh.b.aria')" data-testid="helper-bubble" :data-tip="bubble.teach ? 'teach' : bubble.tip?.id ?? (bubble.intro ? 'intro' : bubble.holiday?.id ?? '')"
    @pointerenter="hold(true)" @pointerleave="hold(false)" @focusin="hold(true)" @focusout="hold(false)" @touchstart.passive="hold(true)">
    <template v-if="bubble.teach">
      <p class="fh-tip-t" data-testid="helper-teach-text">{{ bubble.teach.answered === 'yes' ? t('fh.teach.thanks') : bubble.teach.answered === 'no' ? t('fh.teach.ok')
        : t('fh.teach.q', { q: bubble.teach.q, e: bubble.teach.title }) }}</p>
      <div v-if="!bubble.teach.answered" class="fh-tip-acts">
        <button type="button" class="btn primary small" data-testid="helper-teach-yes" @click="emit('teach', 'yes')">{{ t('fh.teach.yes') }}</button>
        <button type="button" class="btn small" data-testid="helper-teach-no" @click="emit('teach', 'no')">{{ t('fh.teach.no') }}</button>
      </div>
    </template>
    <template v-else-if="bubble.intro">
      <p class="fh-tip-t">{{ t('fh.intro') }}</p>
      <div class="fh-tip-acts">
        <button type="button" class="btn primary small" data-testid="helper-hello-ok" @click="emit('hello', false)">{{ t('fh.intro.ok') }}</button>
        <button type="button" class="btn small" data-testid="helper-hello-quiet" @click="emit('hello', true)">{{ t('fh.intro.quiet') }}</button>
      </div>
    </template>
    <template v-else-if="bubble.holiday">
      <p class="fh-tip-t" data-testid="helper-bubble-text">{{ text }}</p>
      <div class="fh-tip-acts">
        <button type="button" class="btn small" data-testid="helper-bubble-ok" @click="emit('ok')">{{ t('fh.b.ok') }}</button>
      </div>
    </template>
    <template v-else>
      <button type="button" class="fh-tip-x" :aria-label="t('fh.b.never')" :title="t('fh.b.never')" data-testid="helper-bubble-never" @click="emit('never')">×</button>
      <p class="fh-tip-t" data-testid="helper-bubble-text" @click="emit('open')"><span v-if="bubble.tip?.kind === 'news'" class="fh-tip-new">{{ t('fh.news') }}</span>{{ text }}</p>
      <div class="fh-tip-acts">
        <button v-if="act" type="button" class="btn primary small" data-testid="helper-bubble-go" @click="emit('go')">{{ t(act === 'go' ? 'fh.go' : act === 'ask' ? 'fh.b.ask' : 'fh.show') }}</button>
        <button type="button" class="btn small" data-testid="helper-bubble-ok" @click="emit('ok')">{{ t('fh.b.ok') }}</button>
      </div>
    </template>
  </div>
</template>

<style scoped>
.fh-tip { position: fixed; z-index: 91; width: min(300px, calc(100vw - 32px)); background: #fff; color: #2f1810; border: 1.5px solid #f0c25e; border-radius: 14px;
  padding: 10px 12px; box-shadow: 0 8px 24px rgba(60, 24, 12, .22); font-size: 14px; line-height: 1.45; text-align: start; animation: fh-tip-in .2s ease-out; }
.fh-tip.right { right: 16px; border-bottom-right-radius: 4px; }
.fh-tip.left { left: 16px; border-bottom-left-radius: 4px; }
.fh-tip-t { margin: 0 0 8px; padding-inline-end: 18px; cursor: pointer; }
.fh-tip-new { display: inline-block; margin-inline-end: 6px; padding: 0 6px; border-radius: 6px; background: #f2b632; color: #4a2a00; font-size: 12px; font-weight: 700; line-height: 18px; vertical-align: 1px; }
.fh-tip-acts { display: flex; gap: 8px; flex-wrap: wrap; }
.fh-tip-x { position: absolute; top: 4px; inset-inline-end: 6px; width: 24px; height: 24px; border: 0; background: none; color: #8b6f5f; font-size: 18px; line-height: 1; cursor: pointer; border-radius: 6px; }
.fh-tip-x:hover { background: #f6ead9; }
@keyframes fh-tip-in { from { opacity: 0; transform: translateY(6px); } to { opacity: 1; transform: none; } }
@media (prefers-reduced-motion: reduce) { .fh-tip { animation: none; } }
</style>
