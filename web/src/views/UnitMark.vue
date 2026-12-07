<script setup lang="ts">
// The unit seen in an address box, marked where it was typed
// (docs/ADDRESS_UNIT_DESIGN.md section 5): a textarea or an input cannot colour
// part of its own text, so a layer with the same text lies over the box, all of
// it see-through but the unit. The box below is untouched: the caret, typing,
// input methods and copying are its own. A click on the mark says "not a unit".
// Put it right after the box, in the same positioned parent. A unit written in two
// places ("Room 2306 | … | rear loading bay", section 18) is marked in both (spans).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'

const props = defineProps<{ box: HTMLTextAreaElement | HTMLInputElement | null | undefined; text: string; from: number; to: number; title: string
  spans?: { from: number; to: number }[] }>()
const emit = defineEmits<{ cancel: [] }>()
const layer = ref<HTMLDivElement>()
const look = ref<Record<string, string>>({})

const COPY = ['fontFamily', 'fontSize', 'fontWeight', 'fontStyle', 'lineHeight', 'letterSpacing', 'wordSpacing', 'textAlign', 'textIndent', 'textTransform',
  'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft', 'borderTopWidth', 'borderRightWidth', 'borderBottomWidth', 'borderLeftWidth', 'boxSizing', 'tabSize'] as const
function place() {
  const b = props.box
  if (!b) return
  const c = getComputedStyle(b)
  const s: Record<string, string> = {}
  for (const k of COPY) s[k] = c[k]
  const area = b instanceof HTMLTextAreaElement
  // a scroll bar takes its width from the text
  const bar = b.offsetWidth - b.clientWidth - parseFloat(c.borderLeftWidth) - parseFloat(c.borderRightWidth)
  Object.assign(s, {
    left: b.offsetLeft + 'px', top: b.offsetTop + 'px', width: b.offsetWidth + 'px', height: b.offsetHeight + 'px',
    paddingRight: parseFloat(c.paddingRight) + Math.max(0, bar) + 'px', borderStyle: 'solid', borderColor: 'transparent',
    whiteSpace: area ? 'pre-wrap' : 'pre', overflowWrap: area ? 'break-word' : 'normal',
    display: area ? 'block' : 'flex', alignItems: 'center',
  })
  look.value = s
  void nextTick(scroll)
}
function scroll() {
  const b = props.box, l = layer.value
  if (b && l) { l.scrollTop = b.scrollTop; l.scrollLeft = b.scrollLeft }
}
let seen: ResizeObserver | null = null
watch(() => props.box, (b, old) => {
  old?.removeEventListener('scroll', scroll); old?.removeEventListener('input', scroll)
  seen?.disconnect()
  if (!b) return
  b.addEventListener('scroll', scroll); b.addEventListener('input', scroll)
  seen = new ResizeObserver(place); seen.observe(b)
  place()
}, { immediate: true })
watch(() => [props.text, props.from, props.to, props.spans], () => void nextTick(scroll))
// the text in runs, marked or not
const runs = computed(() => {
  const out: { s: string; mark: boolean }[] = []
  let k = 0
  for (const x of props.spans?.length ? props.spans : [{ from: props.from, to: props.to }]) {
    if (x.from < k) continue
    out.push({ s: props.text.slice(k, x.from), mark: false }, { s: props.text.slice(x.from, x.to), mark: true })
    k = x.to
  }
  out.push({ s: props.text.slice(k), mark: false })
  return out
})
onBeforeUnmount(() => { props.box?.removeEventListener('scroll', scroll); props.box?.removeEventListener('input', scroll); seen?.disconnect() })
</script>

<template>
  <div ref="layer" class="um-layer" :style="look" aria-hidden="true"><span class="um-run"><template v-for="(r, i) in runs" :key="i"><mark v-if="r.mark" class="um-mark"
    data-testid="unit-mark" :title="title" @mousedown.prevent @click="emit('cancel')">{{ r.s }}</mark><template v-else>{{ r.s }}</template></template>&#8203;</span></div>
</template>

<style scoped>
.um-layer { position: absolute; z-index: 2; pointer-events: none; overflow: hidden; color: transparent; background: transparent; margin: 0; }
.um-run { white-space: inherit; }
.um-mark { pointer-events: auto; cursor: pointer; color: transparent; background: rgba(244, 190, 66, .42); border-radius: 3px;
  box-shadow: inset 0 -2px 0 rgba(196, 136, 16, .75); padding: 0; }
.um-mark:hover { background: rgba(244, 190, 66, .25); text-decoration: line-through; text-decoration-color: #a02c20; }
</style>
