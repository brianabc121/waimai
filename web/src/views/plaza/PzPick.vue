<script setup lang="ts">
// One filter in the plaza's second row on a computer (docs/PLAZA_PC_DESIGN.md
// §21, 效果图 plaza-simple-screens/04 and 05): a button that says what is
// chosen ("5 km", "家具"), red once something is, and a small panel under it
// to choose in. What is chosen takes effect at once; a press outside or Esc
// closes the panel. The panel opens towards the page's end, or back from it
// when it would run past the window.
import { nextTick, ref, watch } from 'vue'
import { settle, usePop } from './pop'

const props = withDefaults(defineProps<{ label: string; on?: boolean; tid?: string; width?: number }>(), { width: 280 })
const root = ref<HTMLElement | null>(null)
const open = usePop(root)
const back = ref(false)
watch(open, async o => {
  if (!o || !root.value) return
  await nextTick()
  const r = root.value.getBoundingClientRect()
  back.value = document.dir === 'rtl' ? r.right - props.width < 12 : r.left + props.width > window.innerWidth - 12
})
const close = () => { settle(root.value); open.value = false }
</script>

<template>
  <div ref="root" class="pzk" :class="{ open }">
    <button type="button" class="pzk-b" :class="{ on }" :aria-expanded="open" aria-haspopup="dialog" :data-testid="tid" @click="open = !open">
      <span>{{ label }}</span>
      <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" :style="{ transform: open ? 'rotate(180deg)' : '' }"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    <div v-if="open" class="pzk-p" :class="{ back }" :style="{ width: width + 'px' }" role="dialog" :aria-label="label" :data-testid="tid ? tid + '-panel' : undefined">
      <slot :close="close" />
    </div>
  </div>
</template>

<style>
/* the buttons of the second row (also the plain on/off ones) and what is in their panels */
.pzk { position: relative; flex: none; }
.pzk-b { display: inline-flex; align-items: center; gap: 4px; height: 34px; min-height: 0; padding: 0 10px 0 14px; border: 0; border-radius: 999px; background: var(--paper); box-shadow: inset 0 0 0 1px #e3d5c0; color: #5b4636; font: inherit; font-size: 14px; line-height: 1; white-space: nowrap; cursor: pointer; }
.pzk-b svg { flex: none; color: #a48a73; transition: transform .15s; }
.pzk-b:hover { box-shadow: inset 0 0 0 1px #d2b893; }
.pzk-b.on { background: #fff3ee; box-shadow: inset 0 0 0 1.5px var(--red); color: var(--red); font-weight: 600; }
.pzk-b.on svg { color: var(--red); }
.pzk-b.tog { padding: 0 14px; }
.pzk.open > .pzk-b { box-shadow: inset 0 0 0 1.5px var(--ink); }
.pzk-p { position: absolute; top: calc(100% + 8px); inset-inline-start: 0; z-index: 40; max-width: calc(100vw - 24px); max-height: min(70vh, 520px); overflow-y: auto; display: grid; gap: 8px; padding: 12px; border-radius: 14px; background: #fff; box-shadow: 0 12px 36px rgba(60, 30, 10, .22), 0 0 0 1px rgba(90, 40, 15, .06); color: var(--ink); text-align: start; }
.pzk-p.back { inset-inline-start: auto; inset-inline-end: 0; }
.pzk-p h4 { margin: 4px 2px 0; font-size: 12.5px; font-weight: 600; color: var(--muted); }
.pzk-p .k-list { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px; }
.pzk-p .k-list button { display: flex; align-items: center; gap: 6px; text-align: start; border: 0; background: none; min-height: 0; padding: 7px 10px; border-radius: 9px; color: #4b3528; font: inherit; font-size: 14px; line-height: 1.35; overflow-wrap: anywhere; cursor: pointer; }
.pzk-p .k-list button svg { flex: none; color: #a48a73; }
.pzk-p .k-list button:hover { background: rgba(251, 231, 179, .45); }
.pzk-p .k-list button.on { background: var(--gold-soft); color: var(--red-deep); font-weight: 700; }
.pzk-p .k-list button.on svg { color: var(--red); }
.pzk-p .k-list .k-all { grid-column: 1 / -1; color: var(--red); font-size: 13px; }
.pzk-p .k-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.pzk-p .k-chips button { border: 1px solid #e3d5c0; background: var(--paper); color: #5b4636; border-radius: 999px; min-height: 0; padding: 4px 12px; font: inherit; font-size: 13.5px; line-height: 1.45; cursor: pointer; }
.pzk-p .k-chips button:hover { border-color: #d2b893; }
.pzk-p .k-chips button.on { border-color: var(--red); color: var(--red); background: #fff3ee; font-weight: 600; }
.pzk-p .k-range { display: flex; align-items: center; gap: 8px; color: var(--muted); }
.pzk-p .k-range input { flex: 1; min-width: 0; width: 0; font: inherit; font-size: 14px; border: 1px solid var(--line); border-radius: 9px; padding: 7px 10px; background: #fff; color: var(--ink); }
.pzk-p .k-foot { display: flex; align-items: center; justify-content: space-between; gap: 10px; border-top: 1px solid #f0e4d3; padding-top: 8px; margin-top: 2px; }
.pzk-p .k-foot button { border: 0; background: none; min-height: 0; padding: 4px 2px; color: var(--muted); font: inherit; font-size: 13px; cursor: pointer; }
.pzk-p .k-foot button.k-done { padding: 6px 18px; border-radius: 999px; background: var(--red); color: #fff; font-weight: 700; }
</style>
