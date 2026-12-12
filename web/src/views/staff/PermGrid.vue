<script setup lang="ts">
// The table of what order takers and managers may do, ticked by role: a
// store's own role permissions page (docs/STAFF_ACCESS_DESIGN.md §6) and the
// head office's table it sends down (docs/CHAIN_DESIGN.md §11.3) share it.
import { computed } from 'vue'
import { t } from '../../i18n'
// every module that names permissions (rp.p.*), so the head office, which
// loads none of the store's pages, shows them all
import '../../perms'
import '../../credit'
import '../../checkout'
import '../../stored'
import '../../workShifts'

export interface PermDef { code: string; group: string; cashier: boolean; manager: boolean; locked_cashier?: boolean; requires?: string[] }
export type PermRole = 'cashier' | 'manager'
export type PermTable = Record<PermRole, string[]>

const props = defineProps<{ catalog: PermDef[]; modelValue: PermTable; base?: PermTable | null; readOnly?: boolean
  cashierCount?: number; managerCount?: number }>()
const emit = defineEmits<{ 'update:modelValue': [PermTable] }>()

const groups = computed(() => {
  const out: { group: string; defs: PermDef[] }[] = []
  for (const d of props.catalog) {
    const g = out.find(x => x.group === d.group)
    g ? g.defs.push(d) : out.push({ group: d.group, defs: [d] })
  }
  return out
})
const def = (code: string) => props.catalog.find(d => d.code === code)
const locked = (r: PermRole, d: PermDef) => r === 'cashier' && !!d.locked_cashier

// Ticking a permission ticks what it needs; unticking one unticks what needs it.
function toggle(r: PermRole, code: string) {
  const list = new Set(props.modelValue[r])
  const on = !list.has(code)
  const add = (c: string) => { if (list.has(c)) return; list.add(c); def(c)?.requires?.forEach(add) }
  const drop = (c: string) => {
    if (!list.has(c) || locked(r, def(c)!)) return
    list.delete(c)
    props.catalog.filter(d => d.requires?.includes(c)).forEach(d => drop(d.code))
  }
  on ? add(code) : drop(code)
  emit('update:modelValue', { ...props.modelValue, [r]: props.catalog.map(d => d.code).filter(c => list.has(c)) })
}
const changed = (r: PermRole, code: string) => !!props.base && props.base[r].includes(code) !== props.modelValue[r].includes(code)
const colLabel = (r: PermRole) => {
  const n = r === 'cashier' ? props.cashierCount : props.managerCount
  return n === undefined ? t('role.' + r) : t('rp.col.' + r, { n })
}
</script>

<template>
  <div class="perm-scroll">
    <table class="perm" data-testid="perm-table">
      <thead><tr><th>{{ t('rp.col.perm') }}</th>
        <th class="c">{{ colLabel('cashier') }}</th>
        <th class="c">{{ colLabel('manager') }}</th>
        <th class="c">{{ t('rp.col.owner') }}</th></tr></thead>
      <tbody v-for="g in groups" :key="g.group">
        <tr class="grp"><td colspan="4">{{ t('rp.g.' + g.group) }}</td></tr>
        <tr v-for="d in g.defs" :key="d.code" :class="{ chg: changed('cashier', d.code) || changed('manager', d.code) }" :data-perm="d.code">
          <td>{{ t('rp.p.' + d.code) }}<span v-if="changed('cashier', d.code) || changed('manager', d.code)" class="chgdot"></span>
            <div class="d">{{ t('rp.d.' + d.code) }}</div></td>
          <td v-for="r in (['cashier', 'manager'] as PermRole[])" :key="r" class="c">
            <input type="checkbox" :checked="modelValue[r].includes(d.code)" :disabled="locked(r, d) || readOnly" :data-role="r" :aria-label="t('role.' + r) + ' · ' + t('rp.p.' + d.code)" @change="toggle(r, d.code)" />
            <div v-if="locked(r, d)" class="lock">{{ t('rp.locked') }}</div></td>
          <td class="c"><input type="checkbox" checked disabled :aria-label="t('rp.col.owner')" /></td>
        </tr>
      </tbody>
      <tbody>
        <tr class="grp"><td colspan="4">{{ t('rp.owner_only') }}</td></tr>
        <tr><td colspan="4" class="muted small">{{ t('rp.owner_only_list') }}</td></tr>
      </tbody>
    </table>
  </div>
</template>

<style>
.perm-scroll { overflow-x: auto; }
table.perm { width: 100%; border-collapse: collapse; background: #fff; min-width: 520px; }
table.perm th, table.perm td { padding: 9px 12px; border-bottom: 1px solid var(--line); text-align: start; vertical-align: middle; }
table.perm thead th { background: #fafafa; font-size: 12.5px; color: var(--muted); }
table.perm th.c, table.perm td.c { text-align: center; width: 120px; }
table.perm tr.grp td { background: #f6f6f4; font-weight: 700; font-size: 13px; color: #3f4650; padding: 7px 12px; }
table.perm td .d { font-size: 12.5px; color: var(--muted); margin-top: 1px; }
table.perm tr.chg td { background: #fff8f1; }
table.perm input:disabled { opacity: .55; }
table.perm .lock { color: #8b949e; font-size: 12px; }
.chgdot { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: var(--brand); margin-inline-start: 6px; vertical-align: middle; }
</style>
