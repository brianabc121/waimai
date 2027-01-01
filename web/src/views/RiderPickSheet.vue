<script setup lang="ts">
// The riders to give an order to, in a dialog of its own over the order details (docs/ORDER_ACTIONS_DESIGN.md §1):
// the next in turn first, what each is doing under the name; a tap on a name gives the order to that rider.
import { nextTick, onMounted, ref } from 'vue'
import { t } from '../i18n'
import '../dispatch'
import type { QueuedRider } from '../types'
import MxIcon from './MxIcon.vue'

defineProps<{
  title: string
  // the order: its number and customer
  no: string; sub?: string
  riders: QueuedRider[]
  // who has the order now, 0 for nobody
  current: number
  state: (r: QueuedRider) => string
  // the list is on its way, or could not be read: not "no riders" (review 1184f67 F17-15)
  missing?: '' | 'loading' | 'failed'
}>()
const emit = defineEmits<{ pick: [id: number]; close: []; retry: [] }>()

const box = ref<HTMLElement | null>(null)
onMounted(() => { void nextTick(() => requestAnimationFrame(() => box.value?.focus({ preventScroll: true }))) })
// Tab stays in the dialog
function trap(e: KeyboardEvent) {
  const els = [...box.value?.querySelectorAll<HTMLElement>('button') ?? []]
  const first = els[0], last = els[els.length - 1], at = document.activeElement
  if (first && (e.shiftKey ? at === first || at === box.value : at === last)) {
    e.preventDefault()
    ;(e.shiftKey ? last : first).focus()
  }
}
const initial = (name: string) => [...name.replace(/^骑手\s*/, '').trim()][0]?.toUpperCase() ?? ''
</script>

<template>
  <Teleport to="body">
    <div class="rp-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')" @keydown.tab="trap">
      <section ref="box" class="rp" role="dialog" aria-modal="true" aria-labelledby="rp-title" tabindex="-1" data-testid="rider-list">
        <header class="rp-head">
          <span class="rp-icon" aria-hidden="true"><MxIcon name="bike" :size="20" /></span>
          <div class="rp-heading">
            <h3 id="rp-title">{{ title }}</h3>
            <p>{{ no }}<template v-if="sub"><span class="rp-dot">·</span>{{ sub }}</template></p>
          </div>
          <button type="button" class="rp-close" :aria-label="t('close')" data-testid="rider-list-close" @click="emit('close')">×</button>
        </header>
        <div class="rp-body">
          <button v-for="r in riders" :key="r.id" type="button" class="rp-rider" :class="{ on: r.id === current, off: !r.on_duty }"
            :data-rider="r.username" :aria-pressed="r.id === current" @click="emit('pick', r.id)">
            <span class="rp-face" aria-hidden="true">{{ initial(r.display_name) }}</span>
            <span class="rp-who">
              <span class="rp-name"><b>{{ r.display_name }}</b><span v-if="r.next" class="rp-next">{{ t('dsp.r.next') }}</span></span>
              <small :class="{ bad: !!r.trouble }">{{ state(r) }}</small>
            </span>
            <MxIcon v-if="r.id === current" class="rp-tick" name="check" :size="18" />
          </button>
          <p v-if="!riders.length && missing === 'loading'" class="rp-none" data-testid="rider-list-loading">{{ t('loading') }}</p>
          <p v-else-if="!riders.length && missing" class="rp-none" role="alert" data-testid="rider-list-failed">{{ t('oq.riders_unread') }}
            <button type="button" class="btn small" data-testid="rider-list-retry" @click="emit('retry')">{{ t('retry') }}</button></p>
          <p v-else-if="!riders.length" class="rp-none">{{ t('oq.no_riders') }}</p>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
/* the order details' colours, as ReasonSheet */
.rp-mask { position: fixed; inset: 0; z-index: 70; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.rp { --rp-line: #ebe2d7; --rp-quiet: #f8f5f0; --rp-muted: #7a6c62; --rp-accent: #963c25;
  width: min(440px, 100%); max-height: min(620px, calc(100vh - 32px)); display: flex; flex-direction: column; box-sizing: border-box; overflow: hidden;
  background: #fffdf9; border: 1px solid var(--rp-line); border-radius: 16px; box-shadow: 0 24px 60px rgba(40, 20, 10, .28), 0 2px 8px rgba(40, 20, 10, .08); }
.rp:focus { outline: none; }
.rp-head { flex: none; display: flex; align-items: center; gap: 12px; padding: 18px 20px 14px; }
.rp-icon { flex: none; width: 40px; height: 40px; border-radius: 50%; display: grid; place-items: center; background: #f6e9e3; color: var(--rp-accent); }
.rp-heading { flex: 1; min-width: 0; }
.rp-heading h3 { margin: 0; font-size: 17px; font-weight: 800; line-height: 1.3; }
.rp-heading p { margin: 2px 0 0; color: var(--rp-muted); font-size: 12.5px; overflow-wrap: anywhere; }
.rp-dot { margin-inline: 6px; color: #c4b6aa; }
.rp-close { flex: none; width: 36px; height: 36px; border: 1px solid var(--rp-line); border-radius: 9px; background: #fff; color: var(--ink); font: inherit; font-size: 20px; line-height: 1; cursor: pointer; }
.rp-body { display: grid; gap: 8px; padding: 2px 20px 20px; overflow-y: auto; overscroll-behavior: contain; }
.rp-rider { display: flex; align-items: center; gap: 12px; width: 100%; box-sizing: border-box; min-height: 60px; padding: 9px 14px; border: 1px solid var(--rp-line);
  border-radius: 12px; background: #fff; color: var(--ink); font: inherit; text-align: start; cursor: pointer; transition: border-color .12s, background-color .12s; }
@media (hover: hover) { .rp-rider:not(.on):hover, .rp-close:hover { border-color: #c9b8a8; background: var(--rp-quiet); } }
.rp-rider.on { border-color: var(--rp-accent); background: #fbf1ec; }
.rp-rider:focus-visible, .rp-close:focus-visible { outline: 2px solid var(--rp-accent); outline-offset: 2px; }
.rp-face { flex: none; width: 38px; height: 38px; border-radius: 50%; display: grid; place-items: center; background: #e3f2e7; color: #166345; font-weight: 700; font-size: 15px; }
.rp-rider.off .rp-face { background: #eee8e1; color: #85776c; }
.rp-who { flex: 1; min-width: 0; display: grid; gap: 2px; }
.rp-name { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; font-size: 14.5px; }
.rp-next { padding: 1px 8px; border-radius: 999px; background: #e5f4e9; color: #166345; font-size: 11.5px; font-weight: 650; }
.rp-who small { color: var(--rp-muted); font-size: 12.5px; line-height: 1.4; }
.rp-who small.bad { color: var(--bad, #b3261e); font-weight: 650; }
.rp-tick { flex: none; color: var(--rp-accent); }
.rp-none { margin: 0; padding: 18px 0; color: var(--rp-muted); font-size: 13.5px; text-align: center; }
/* a phone: a sheet from the bottom */
@media (max-width: 575px) {
  .rp-mask { place-items: end stretch; padding: 0; }
  .rp { width: 100%; max-height: 85vh; border-radius: 16px 16px 0 0; border-inline: 0; border-block-end: 0; }
  .rp-body { padding-block-end: calc(18px + env(safe-area-inset-bottom)); }
}
</style>
