<script setup lang="ts" generic="K extends string">
// The filters over a list of conversations (customer messages, customer
// groups, rider chats): one row of tabs, a number in a dot. The ones the row
// has no room for are listed under a button at its end; the row used to
// scroll without showing it, and the last ones could not be found.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../../i18n'
import '../../chat' // ch.more
import DeskIcon from './DeskIcon.vue'
import { fitTabs, type DeskTab } from './deskTabs'

const props = defineProps<{ tabs: DeskTab<K>[]; on: K }>()
const emit = defineEmits<{ pick: [key: K] }>()

const GAP = 2, BUTTON = 29 // .dk-tabs gap; .dk-tabs-more with its margin
const bar = ref<HTMLElement>(), row = ref<HTMLElement>(), more = ref<HTMLButtonElement>()
const shown = ref<number[] | null>(null) // null until measured: all of them
const open = ref(false)
const inRow = (i: number) => !shown.value || shown.value.includes(i)
const rest = computed(() => props.tabs.filter((_, i) => !inRow(i)))
const count = (n: number) => (n > 99 ? '99+' : String(n))

function measure() {
  if (!bar.value || !row.value) return
  const css = getComputedStyle(bar.value)
  const room = bar.value.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight)
  if (room <= 0) return // put away: a phone shows the conversation instead of the list
  const widths = [...row.value.children].map(e => e.getBoundingClientRect().width)
  shown.value = fitTabs(widths, GAP, room, BUTTON, props.tabs.findIndex(x => x.key === props.on))
  if (!rest.value.length) open.value = false
}
// other words, another number, another one chosen (it is bolder)
watch(() => [props.on, ...props.tabs.map(x => `${x.label} ${x.n ? count(x.n) : ''}`)].join('|'), () => void nextTick(measure))
let ro: ResizeObserver | null = null
onMounted(() => {
  measure()
  if (typeof ResizeObserver !== 'undefined') { ro = new ResizeObserver(measure); ro.observe(bar.value!) }
  document.fonts?.addEventListener('loadingdone', measure) // Burmese and Khmer letters come later
})
onBeforeUnmount(() => { ro?.disconnect(); document.fonts?.removeEventListener('loadingdone', measure) })

function pick(k: K) { open.value = false; emit('pick', k) }
function pickRest(k: K) { pick(k); more.value?.focus() }
</script>

<template>
  <div ref="bar" class="dk-tabbar" @keydown.esc="open = false">
    <div ref="row" class="dk-tabs" role="tablist">
      <button v-for="(x, i) in tabs" :key="x.key" type="button" role="tab" :class="{ on: x.key === on, off: !inRow(i) }" :aria-selected="x.key === on" :aria-hidden="!inRow(i) || undefined"
        :tabindex="inRow(i) ? undefined : -1" :title="x.title" :data-testid="x.testid" @click="pick(x.key)">{{ x.label }}<b v-if="x.n" :class="{ amber: x.amber }">{{ count(x.n) }}</b></button>
    </div>
    <button v-if="rest.length" ref="more" type="button" class="dk-tabs-more" :class="{ on: open }" data-testid="desk-tabs-more" :title="t('ch.more')" :aria-label="t('ch.more')"
      aria-haspopup="menu" :aria-expanded="open" @click="open = !open"><DeskIcon name="down" :size="15" /><i v-if="rest.some(x => x.n)" :class="{ amber: !rest.some(x => x.n && !x.amber) }"></i></button>
    <template v-if="open && rest.length">
      <div class="dk-menu-mask" @click="open = false"></div>
      <div class="dk-menu dk-tabs-menu" role="menu" data-testid="desk-tabs-menu">
        <button v-for="x in rest" :key="x.key" type="button" role="menuitem" :title="x.title" :data-testid="`${x.testid}-more`" @click="pickRest(x.key)">{{ x.label }}<b v-if="x.n" :class="{ amber: x.amber }">{{ count(x.n) }}</b></button>
      </div>
    </template>
  </div>
</template>
