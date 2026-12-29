<script setup lang="ts">
// Why an order is cancelled, rejected or closed (and what was agreed on an
// after-sales request), asked in the page's own dialog instead of the
// browser's prompt box: the order it is about, the common reasons to tap, the
// box, and who will read it. What is in the box is what is saved.
import { computed, nextTick, onMounted, ref } from 'vue'
import { imeKey } from '../ime'
import { isZh, t } from '../i18n'
import { noteParts, sentNote, toggleUsual } from '../handNote'
import { REASON_MAX } from '../reasonPicks'
import '../reasonWords'
import MxIcon from './MxIcon.vue'

const props = defineProps<{
  title: string
  // the order: its number, and its amount or customer
  no: string; sub?: string
  // what comes of it, over the reasons
  note?: string
  label: string
  // the common reasons, rs.r.* codes
  picks: string[]
  required: boolean
  // the customer reads it on their order
  seen?: boolean
  goText: string
  tone?: 'bad' | 'primary'
}>()
const emit = defineEmits<{ done: [reason: string]; close: [] }>()

const text = ref('')
const box = ref<HTMLTextAreaElement | null>(null)
const sep = () => isZh() ? '，' : ', '
const words = (k: string) => t('rs.r.' + k)
const on = (k: string) => noteParts(text.value).includes(words(k))
// the focus stays on the reason: on a phone the box would bring up the keyboard over them
function tap(k: string) { text.value = toggleUsual(text.value, words(k), REASON_MAX, sep()) }
const reason = computed(() => sentNote(text.value.trim()))
const ready = computed(() => !props.required || !!reason.value)
function send() { if (ready.value) emit('done', reason.value) }
// Enter sends, as the browser's box did; Shift+Enter is a new line, and the
// Enter that picks a Chinese word is the input method's
function enter(e: KeyboardEvent) {
  if (e.shiftKey || imeKey(e)) return
  e.preventDefault()
  send()
}

// on a computer the box is ready to type in; on a phone the keyboard would
// hide the reasons, so the dialog itself has the focus until a tap
const form = ref<HTMLFormElement | null>(null)
onMounted(() => {
  void nextTick(() => requestAnimationFrame(() => (matchMedia('(pointer: fine)').matches ? box.value : form.value)?.focus({ preventScroll: true })))
})
// Tab stays in the dialog
function trap(e: KeyboardEvent) {
  const els = [...form.value?.querySelectorAll<HTMLElement>('button, textarea') ?? []].filter(el => !el.matches(':disabled'))
  const first = els[0], last = els[els.length - 1]
  if (!first) return
  const at = document.activeElement
  if (e.shiftKey ? at === first || at === form.value : at === last) {
    e.preventDefault()
    ;(e.shiftKey ? last : first).focus()
  }
}
</script>

<template>
  <!-- on the body, over the opening guide's tips (z-index 61) as the browser's box was -->
  <Teleport to="body">
  <div class="rs-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')" @keydown.tab="trap">
    <form ref="form" class="rs" :class="tone ?? 'bad'" role="dialog" aria-modal="true" aria-labelledby="rs-title" tabindex="-1"
      data-testid="reason-sheet" @submit.prevent="send">
      <header class="rs-head">
        <span class="rs-icon" aria-hidden="true">
          <svg v-if="(tone ?? 'bad') === 'bad'" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
            <circle cx="12" cy="12" r="9" /><path d="M5.8 5.8l12.4 12.4" /></svg>
          <MxIcon v-else name="check" :size="20" />
        </span>
        <div class="rs-heading">
          <h3 id="rs-title">{{ title }}</h3>
          <p class="rs-order">{{ no }}<template v-if="sub"><span class="rs-dot">·</span>{{ sub }}</template></p>
        </div>
      </header>

      <div class="rs-body">
        <p v-if="note" class="rs-note" data-testid="reason-note">{{ note }}</p>
        <template v-if="picks.length">
          <div class="rs-label">{{ t('rs.picks') }}</div>
          <div class="rs-picks" role="group" :aria-label="t('rs.picks')">
            <button v-for="k in picks" :key="k" type="button" class="rs-pick" :class="{ on: on(k) }" :aria-pressed="on(k)"
              data-testid="reason-pick" :data-reason="k" @click="tap(k)">
              <svg v-if="on(k)" class="rs-tick" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5" /></svg>
              {{ words(k) }}
            </button>
          </div>
        </template>
        <label class="rs-label" for="rs-text">{{ label }}<span class="rs-need" :class="{ req: required }">{{ t(required ? 'rs.required' : 'rs.optional') }}</span></label>
        <textarea id="rs-text" ref="box" v-model="text" class="rs-text" rows="3" :maxlength="REASON_MAX"
          :placeholder="t(picks.length ? 'rs.ph' : 'rs.ph_own')" data-testid="reason-text" @keydown.enter="enter"></textarea>
        <div class="rs-under">
          <span v-if="seen" class="rs-seen"><MxIcon name="eye" :size="14" />{{ t('rs.seen') }}</span>
          <span class="rs-count" :class="{ full: [...text].length >= REASON_MAX }">{{ [...text].length }}/{{ REASON_MAX }}</span>
        </div>
      </div>

      <footer class="rs-foot">
        <button type="button" class="btn rs-keep" data-testid="reason-keep" @click="emit('close')">{{ t('rs.keep') }}</button>
        <button type="submit" class="btn rs-go" :disabled="!ready" data-testid="reason-go">{{ goText }}</button>
      </footer>
    </form>
  </div>
  </Teleport>
</template>

<style scoped>
/* the order details' colours (OrdersView .detail): paper, deep red, quiet greys */
.rs-mask { position: fixed; inset: 0; z-index: 70; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.rs { --rs-paper: #fffdf9; --rs-quiet: #f8f5f0; --rs-border: #ebe2d7; --rs-line: #e3d8cc; --rs-muted: #7a6c62;
  --rs-tone: #b42318; --rs-tone-dark: #8f1c13; --rs-tone-bg: #fbeae6;
  width: min(460px, 100%); max-height: calc(100vh - 32px); display: flex; flex-direction: column; box-sizing: border-box;
  background: var(--rs-paper); border: 1px solid var(--rs-border); border-radius: 16px; overflow: hidden;
  box-shadow: 0 24px 60px rgba(40, 20, 10, .28), 0 2px 8px rgba(40, 20, 10, .08); }
.rs:focus { outline: none; }
.rs.primary { --rs-tone: var(--brand); --rs-tone-dark: var(--brand-dark); --rs-tone-bg: var(--brand-soft); }

.rs-head { display: flex; align-items: center; gap: 12px; padding: 18px 20px 14px; }
.rs-icon { flex: none; width: 40px; height: 40px; border-radius: 50%; display: grid; place-items: center; background: var(--rs-tone-bg); color: var(--rs-tone); }
.rs-heading { min-width: 0; }
.rs-heading h3 { margin: 0; font-size: 17px; font-weight: 800; line-height: 1.3; }
.rs-order { margin: 2px 0 0; color: var(--rs-muted); font-size: 12.5px; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.rs-dot { margin-inline: 6px; color: #c4b6aa; }

.rs-body { padding: 2px 20px 16px; overflow: auto; overscroll-behavior: contain; }
.rs-note { margin: 0 0 14px; padding: 9px 12px; border-radius: 10px; background: var(--rs-tone-bg); color: var(--ink); font-size: 13px; line-height: 1.5; }
.rs-label { display: flex; align-items: center; gap: 6px; margin: 0 0 8px; font-size: 13px; font-weight: 700; color: var(--ink); }
.rs-label + .rs-picks { margin-block-end: 16px; }
.rs-need { font-size: 11px; font-weight: 600; color: var(--rs-muted); background: var(--rs-quiet); border-radius: 999px; padding: 1px 7px; }
.rs-need.req { color: var(--rs-tone); background: var(--rs-tone-bg); }

.rs-picks { display: flex; flex-wrap: wrap; gap: 8px; }
.rs-pick { display: inline-flex; align-items: center; gap: 4px; min-height: 34px; padding: 6px 13px; border: 1px solid var(--rs-line); border-radius: 999px;
  background: #fff; color: var(--ink); font: inherit; font-size: 13.5px; line-height: 1.3; cursor: pointer; text-align: start;
  transition: border-color .12s, background-color .12s, color .12s; }
@media (hover: hover) { .rs-pick:not(.on):hover { border-color: #c9b8a8; background: var(--rs-quiet); } }
.rs-pick.on { border-color: var(--rs-tone); background: var(--rs-tone-bg); color: var(--rs-tone-dark); font-weight: 650; }
.rs-pick:focus-visible { outline: 2px solid var(--rs-tone); outline-offset: 2px; }
.rs-tick { flex: none; }

.rs-text { display: block; width: 100%; box-sizing: border-box; min-height: 84px; resize: vertical; padding: 10px 12px; border: 1px solid var(--rs-line);
  border-radius: 10px; background: #fff; font: inherit; font-size: 14px; line-height: 1.5; transition: border-color .12s, box-shadow .12s; }
.rs-text::placeholder { color: #a89a8e; }
.rs-text:focus { outline: none; border-color: var(--rs-tone); box-shadow: 0 0 0 3px color-mix(in srgb, var(--rs-tone) 16%, transparent); }
.rs-under { display: flex; align-items: center; gap: 8px; margin-block-start: 7px; font-size: 12.5px; color: var(--rs-muted); }
.rs-seen { display: inline-flex; align-items: center; gap: 5px; }
.rs-count { margin-inline-start: auto; font-variant-numeric: tabular-nums; }
.rs-count.full { color: var(--rs-tone); }

.rs-foot { display: flex; justify-content: flex-end; gap: 8px; padding: 12px 20px 16px; background: var(--rs-quiet); border-block-start: 1px solid var(--rs-border); }
.rs-foot .btn { min-height: 40px; min-width: 96px; border-radius: 9px; }
.rs-keep { background: #fff; border-color: var(--rs-line); color: var(--ink); }
.rs-go { background: var(--rs-tone); border-color: var(--rs-tone); color: #fff; }
.rs-go:hover:not(:disabled) { background: var(--rs-tone-dark); border-color: var(--rs-tone-dark); }
.rs-go:disabled { opacity: .45; cursor: not-allowed; }

/* a phone: a sheet from the bottom, the buttons side by side across it */
@media (max-width: 575px) {
  .rs-mask { place-items: end stretch; padding: 0; }
  .rs { width: 100%; max-height: 92vh; border-radius: 16px 16px 0 0; border-inline: 0; border-block-end: 0; }
  .rs-foot { padding-block-end: calc(14px + env(safe-area-inset-bottom)); }
  .rs-foot .btn { flex: 1; }
}
</style>
