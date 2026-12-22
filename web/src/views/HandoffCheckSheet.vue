<script setup lang="ts">
// The desk's sheet of 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md §6.1, 图
// 05): a row for every bag the hand-over sends, each checked as it is typed;
// the button lights once all are right. Kept by useHandoffCheck
// (handoffStaff.ts), which sends the hand-over with the digits.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { t } from '../i18n'
import { waitLeft } from '../handoffCheck'
import type { CheckSheet, Digits } from '../handoffStaff'
import HandoffCheckRow from './HandoffCheckRow.vue'

const props = defineProps<{ sheet: CheckSheet }>()
const emit = defineEmits<{ go: [digits: Digits]; close: [] }>()

const right = ref<Digits>({})
const rows = ref<Record<number, InstanceType<typeof HandoffCheckRow> | null>>({})
const ids = computed(() => props.sheet.orders.map(o => o.order_id!))
const n = computed(() => ids.value.filter(id => right.value[id]).length)
const all = computed(() => n.value === ids.value.length)
const goText = computed(() => all.value ? props.sheet.go : t('hc.sh.n', { go: props.sheet.go, n: n.value, m: ids.value.length }))

// 5 wrong in a row: every box waits (Q6)
const now = ref(Date.now())
const clock = setInterval(() => { now.value = Date.now() }, 1000)
onBeforeUnmount(() => clearInterval(clock))
const wait = ref(props.sheet.wait)
const waiting = computed(() => !!wait.value && new Date(wait.value).getTime() > now.value)
function waitFor(until: string) { wait.value = until; now.value = Date.now() }
watch(() => props.sheet.wait, w => { if (w) waitFor(w) })

// the next bag to type, once one is right
function next() {
  const id = ids.value.find(x => !right.value[x])
  if (id) void nextTick(() => rows.value[id]?.focus())
}
onMounted(next)
function ok(id: number, d: string) { right.value = { ...right.value, [id]: d }; next() }
function reset(id: number) { const r = { ...right.value }; delete r[id]; right.value = r }
// the hand-over found a bag wrong after all
watch(() => props.sheet.wrong, id => { if (id) { rows.value[id]?.wrong(props.sheet.err); reset(id) } })
function go() { if (all.value && !props.sheet.busy) emit('go', { ...right.value }) }
// not while the hand-over is on its way (review R11 F17-5)
function shut() { if (!props.sheet.busy) emit('close') }
</script>

<template>
  <div class="hcs-mask" @click.self="shut">
    <div class="hcs" role="dialog" :aria-label="sheet.title" data-testid="hc-sheet">
      <h3>{{ sheet.title }}</h3>
      <p class="hcs-sub">🧾 {{ t('hc.sh.sub') }}</p>
      <HandoffCheckRow v-for="o in sheet.orders" :key="o.order_id" :ref="el => { rows[o.order_id!] = el as InstanceType<typeof HandoffCheckRow> | null }"
        :order="o" :disabled="waiting || sheet.busy" @ok="d => ok(o.order_id!, d)" @reset="reset(o.order_id!)" @wait="waitFor" />
      <div v-if="waiting" class="hcs-err" data-testid="hc-sheet-wait">{{ t('hc.st.wait_t', { time: waitLeft(wait, now) }) }}</div>
      <div v-else-if="sheet.err && !sheet.wrong" class="hcs-err" data-testid="hc-sheet-err">{{ sheet.err }}</div>
      <div class="hcs-foot">
        <span class="muted small">{{ sheet.note }}</span>
        <span class="sp"></span>
        <button type="button" class="btn" :disabled="sheet.busy" data-testid="hc-sheet-cancel" @click="shut">{{ t('cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!all || sheet.busy || waiting" data-testid="hc-sheet-go" @click="go">{{ goText }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hcs-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 60; display: grid; place-items: center; padding: 16px; }
.hcs { background: var(--card, #fff); border-radius: 14px; padding: 16px; width: min(620px, 100%); display: grid; gap: 10px;
  max-height: calc(100vh - 32px); overflow: auto; box-sizing: border-box; }
.hcs h3 { margin: 0; font-size: 17px; }
.hcs-sub { margin: 0; background: #fff4d6; color: #7a5200; border: 1px solid #f0d9a0; border-radius: 9px; padding: 8px 10px; font-size: 13px; }
.hcs-err { color: var(--bad, #c0392b); font-size: 13px; }
.hcs-foot { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.sp { flex: 1; }
@media (max-width: 560px) { .hcs-mask { place-items: end stretch; padding: 0; } .hcs { border-radius: 14px 14px 0 0; width: 100%; } }
</style>
