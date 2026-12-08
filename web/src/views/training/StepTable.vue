<script setup lang="ts">
// A step's ingredient table (docs/TRAINING_DESIGN.md §5.2): a row an
// ingredient, a column a size. The reader may switch to one size on a narrow
// screen; the recipe card marks the order line's size (§7.3).
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { TTable } from '../../training'
import './itemStrings'

const props = defineProps<{ table: TTable; tx?: (key: string, orig: string) => string; mark?: string[]; big?: boolean }>()
const tr = (key: string, orig: string) => props.tx ? props.tx(key, orig) : orig
// the marked column: the one whose name is among the order line's choices
const marked = computed(() => props.table.cols.findIndex(c => !!c && (props.mark ?? []).includes(c)))
// one size at a time when there are many on a phone
const one = ref<number | null>(null)
watch(marked, i => { if (i >= 0) one.value = null }, { immediate: true })
const rows = computed(() => props.table.rows.filter(r => r.name.trim() || r.qty.some(q => q.trim())))
const cols = computed(() => props.table.cols.map((c, i) => ({ c, i })).filter(x => one.value === null || x.i === one.value))
</script>

<template>
  <div v-if="rows.length" class="tst" :class="{ big }" data-testid="step-table">
    <div v-if="table.cols.length > 2 && marked < 0" class="tst-pick">
      <button :class="{ on: one === null }" @click="one = null">{{ t('trn.all') }}</button>
      <button v-for="(c, i) in table.cols" :key="i" :class="{ on: one === i }" @click="one = i">{{ tr('c' + i, c) }}</button>
    </div>
    <table>
      <thead><tr><th>{{ t('trn.tbl.name') }}</th>
        <th v-for="x in cols" :key="x.i" :class="{ mark: x.i === marked }" :data-col="x.c">{{ tr('c' + x.i, x.c) }}</th></tr></thead>
      <tbody>
        <tr v-for="(r, ri) in rows" :key="ri"><th>{{ tr('r' + table.rows.indexOf(r), r.name) }}</th>
          <td v-for="x in cols" :key="x.i" :class="{ mark: x.i === marked }">{{ r.qty[x.i] || '—' }}</td></tr>
      </tbody>
    </table>
  </div>
</template>

<style>
.tst { display: grid; gap: 6px; }
.tst-pick { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; }
.tst-pick button { flex: none; padding: 4px 10px; border-radius: 999px; border: 1px solid var(--line); background: #fff; font: inherit; font-size: 12.5px; cursor: pointer; }
.tst-pick button.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.tst table { width: 100%; border-collapse: collapse; font-size: 14px; background: #fff; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
.tst th, .tst td { padding: 7px 10px; border-bottom: 1px solid #f0e7da; text-align: start; }
.tst thead th { background: #f7efe3; font-size: 12.5px; color: #6b5a4e; font-weight: 600; }
.tst tbody th { font-weight: 600; }
.tst td { font-variant-numeric: tabular-nums; }
.tst .mark { background: #fff1c7; font-weight: 700; color: #5a4300; }
.tst thead th.mark { background: #f6d96b; color: #3f2f00; }
.tst.big table { font-size: 20px; } .tst.big th, .tst.big td { padding: 10px 14px; }
</style>
