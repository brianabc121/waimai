<script setup lang="ts">
// What was picked on a service store's page and the way on to the booking
// page (docs/SERVICE_STORE_STYLE_DESIGN.md FD9): a bar at the foot of a phone
// or a tablet, there only once something is picked. A computer has the panel
// beside the services instead (BookSide). The amount is what the store lists;
// offers are worked out by the server once there is a time.
import { computed } from 'vue'
import { t } from '../../i18n'
import type { StoreBooking } from '../../service'
import type { Storefront } from '../../types'
import type { BookPick } from './svcLook'
import { isTable, lenText, listed, minsOf, sumText } from './svcWords'

const props = defineProps<{ store: Storefront; info: StoreBooking | null; pick: BookPick; canBook: boolean }>()
const emit = defineEmits<{ go: [] }>()
const byId = computed(() => new Map(props.store.categories.flatMap(c => c.items).map(i => [i.id, i])))
const rows = computed(() => props.pick.lines.filter(l => byId.value.has(l.item_id)).map(l => ({ l, it: byId.value.get(l.item_id)! })))
const mins = computed(() => rows.value.reduce((n, r) => n + minsOf(r.it, r.l.option_ids), 0))
const sum = computed(() => rows.value.reduce((n, r) => n + listed(r.it, r.l.option_ids), 0))
const about = computed(() => !sum.value && rows.value.some(r => isTable(r.it)) ? t('bk.v.est')
  : t(home.value ? 'bk.s.est_home' : 'bk.s.est', { amt: sumText(sum.value, rows.value.map(r => r.it), props.store.branch.currency) }))
const home = computed(() => !!props.info && !props.info.settings.visit)
</script>

<template>
  <div v-if="rows.length" class="bar" data-testid="book-bar">
    <div class="grow"><b>{{ t('bk.c.picked', { n: rows.length }) }} · {{ lenText(mins) }}</b>
      <small>{{ about }}</small></div>
    <button type="button" class="btn primary" :disabled="!canBook" data-help="svc-time" data-testid="book-go" @click="emit('go')">{{ t('bk.c.pick_time') }}</button>
  </div>
</template>

<style scoped>
.grow { flex: 1; min-width: 0; display: grid; }
.bar { position: fixed; inset-inline: 0; bottom: var(--tabs, 0px); z-index: 20; display: flex; align-items: center; gap: 12px; padding: 9px 16px; background: var(--paper, #fff); border-top: 1px solid #efe3d1; box-shadow: 0 -4px 14px rgba(59, 31, 20, .06); }
.bar b { font-size: 14.5px; } .bar small { color: var(--muted); font-size: 12.5px; }
.bar .btn { padding: 10px 20px; border-radius: 12px; font-weight: 700; }
@media (min-width: 1024px) { .bar { display: none; } }
</style>
