<script setup lang="ts">
// 付款方式 → 现金和零钱 (docs/CASH_CHANGE_DESIGN.md §5.1, §6, mockup 06): each
// country's cash table. A country's table counts once the platform checked it
// (Q9): until then its stores get quick amounts from the currency and no
// rounding.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../../api'
import { extend, money, t, whenText } from '../../i18n'
import { cashKeys, type CashRule } from '../../cash'

extend({
  'ad.cash.hint': ['每个国家一张现金表：店里和骑手收现金时的整钞快捷键、顾客“用多少钱付”的几档、现金凑整（下一批）、建议骑手零钱都从这里取。表里是第一版数据，平台逐国核对后勾“已核对”才生效；没核对的国家快捷键按币种推算、不凑整。',
    "One cash table a country: the quick amounts of every cash box, the customer's \"what will you pay with\", cash rounding (next batch) and the rider's change come from it. The first version is filled in; it counts once the platform checks a country and ticks Checked. Countries not checked get quick amounts from the currency and no rounding."],
  'ad.cash.country': ['国家', 'Country'],
  'ad.cash.stores': ['{n} 家店', '{n} stores'],
  'ad.cash.verified': ['已核对', 'Checked'],
  'ad.cash.unverified': ['未核对', 'Not checked'],
  'ad.cash.currency': ['币种', 'Currency'],
  'ad.cash.notes': ['常用纸币（用逗号分开）', 'Notes in use (comma-separated)'],
  'ad.cash.coins': ['常用硬币（用逗号分开）', 'Coins in use (comma-separated)'],
  'ad.cash.min_unit': ['最小现金单位', 'Smallest cash unit'],
  'ad.cash.rounding': ['凑整方式', 'Rounding'],
  'ad.cash.r.down': ['向下（顾客不多付）', 'Down (the customer never pays more)'],
  'ad.cash.r.nearest': ['按当地规则四舍五入', 'To the nearest, as local rules say'],
  'ad.cash.r.none': ['不凑整', 'None'],
  'ad.cash.big': ['顾客常拿的大钞（最常见的在前）', 'Notes customers usually hold (most common first)'],
  'ad.cash.float': ['建议骑手零钱', "Suggested rider's change"],
  'ad.cash.habit': ['当地习惯', 'Local habit'],
  'ad.cash.check': ['已核对，这张表对这个国家的店生效', 'Checked: it counts for the stores of this country'],
  'ad.cash.by': ['{who} 核对于 {at}', 'Checked by {who} on {at}'],
  'ad.cash.keys': ['快捷键示例', 'Quick amounts'],
  'ad.cash.save': ['保存', 'Save'],
  'ad.cash.saved': ['已保存', 'Saved'],
  'ad.cash.none': ['这个国家还没有现金表，填好保存就有了', 'No cash table for this country yet: fill it in and save'],
})

const rules = ref<CashRule[]>([])
const cc = ref('')
const error = ref('')
const notice = ref('')
const rule = computed(() => rules.value.find(r => r.country === cc.value) ?? null)
const f = reactive({ notes: '', coins: '', min_unit: '', rounding: 'down' as CashRule['rounding'], big: '', float: '', habit: '', verified: false })

// amounts in whole units of money, the way people write them; cents kept
const major = (v: number[]) => v.map(x => String(x / 100)).join(', ')
const minor = (s: string) => s.split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean).map(x => Math.round(Number(x) * 100))
const bad = (v: number[]) => v.some(x => !Number.isFinite(x) || x <= 0)

async function load() {
  rules.value = (await get<{ rules: CashRule[] }>('/admin/cash-rules')).rules
  if (!cc.value && rules.value.length) choose(rules.value[0].country)
}
function choose(c: string) {
  cc.value = c; notice.value = ''; error.value = ''
  const r = rule.value
  Object.assign(f, { notes: major(r?.notes ?? []), coins: major(r?.coins ?? []), min_unit: r ? String(r.min_unit / 100) : '',
    rounding: r?.rounding ?? 'down', big: major(r?.big_notes ?? []), float: r ? String(r.float_suggest / 100) : '', habit: r?.habit ?? '',
    verified: !!r?.verified })
}
onMounted(() => load().catch(e => { error.value = (e as Error).message }))

const notes = computed(() => minor(f.notes))
const ok = computed(() => notes.value.length > 0 && !bad(notes.value) && !bad(minor(f.coins)) && !bad(minor(f.big)) && Number(f.min_unit) > 0)
// what a cash box would offer for a few amounts, as it is typed
const sample = computed(() => {
  if (!ok.value || !rule.value) return []
  const r = { ...rule.value, notes: [...notes.value].sort((a, b) => a - b), verified: true }
  const top = r.notes[r.notes.length - 1]
  return [top * 0.364, top * 0.0364, top * 1.5].map(x => Math.round(x / 100) * 100).filter(x => x > 0)
    .map(d => ({ due: d, keys: cashKeys(d, r) }))
})

async function save() {
  error.value = ''; notice.value = ''
  try {
    await put(`/admin/cash-rules/${cc.value}`, { notes: notes.value, coins: minor(f.coins), min_unit: Math.round(Number(f.min_unit) * 100),
      rounding: f.rounding, big_notes: minor(f.big), float_suggest: Math.round(Number(f.float || 0) * 100), habit: f.habit, verified: f.verified })
    const c = cc.value
    await load()
    choose(c)
    notice.value = t('ad.cash.saved')
  } catch (e) { error.value = (e as Error).message }
}
</script>

<template>
  <div class="stack">
    <p class="muted small" style="margin:0">{{ t('ad.cash.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="cr">
      <div class="card flush cr-side" data-testid="cash-countries">
        <div class="cr-h">{{ t('ad.cash.country') }}</div>
        <button v-for="r in rules" :key="r.country" class="cr-cc" :class="{ on: r.country === cc }" :data-cc="r.country" @click="choose(r.country)">
          <span class="row between" style="width:100%"><b>{{ r.country }} · {{ r.currency }}</b>
            <span class="tag small" :class="r.verified ? 'ok' : 'warn'">{{ r.verified ? t('ad.cash.verified') : t('ad.cash.unverified') }}</span></span>
          <span class="muted small">{{ t('ad.cash.stores', { n: r.stores ?? 0 }) }}</span></button>
      </div>
      <form v-if="rule" class="card stack" style="flex:1;min-width:0" data-testid="cash-form" @submit.prevent="save">
        <h2 style="margin:0">{{ rule.country }} · {{ rule.currency }}</h2>
        <div v-if="!rule.notes.length" class="muted small">{{ t('ad.cash.none') }}</div>
        <label class="field"><span>{{ t('ad.cash.notes') }}</span><input v-model="f.notes" data-testid="cash-notes" /></label>
        <label class="field"><span>{{ t('ad.cash.coins') }}</span><input v-model="f.coins" data-testid="cash-coins" /></label>
        <div class="cr-two">
          <label class="field"><span>{{ t('ad.cash.min_unit') }}</span><input v-model="f.min_unit" inputmode="decimal" data-testid="cash-min" /></label>
          <label class="field"><span>{{ t('ad.cash.rounding') }}</span>
            <select v-model="f.rounding" data-testid="cash-rounding"><option v-for="r in ['down', 'nearest', 'none']" :key="r" :value="r">{{ t('ad.cash.r.' + r) }}</option></select></label>
        </div>
        <div class="cr-two">
          <label class="field"><span>{{ t('ad.cash.big') }}</span><input v-model="f.big" data-testid="cash-big" /></label>
          <label class="field"><span>{{ t('ad.cash.float') }}</span><input v-model="f.float" inputmode="decimal" data-testid="cash-float" /></label>
        </div>
        <label class="field"><span>{{ t('ad.cash.habit') }}</span><input v-model="f.habit" maxlength="200" /></label>
        <div v-if="sample.length" class="small muted" data-testid="cash-sample">{{ t('ad.cash.keys') }}:
          <span v-for="x in sample" :key="x.due" class="cr-sample">{{ money(x.due, rule.currency) }} → {{ x.keys.map(k => money(k, rule!.currency)).join(' / ') }}</span></div>
        <label class="check"><input v-model="f.verified" type="checkbox" data-testid="cash-verified" />{{ t('ad.cash.check') }}</label>
        <div v-if="rule.verified && rule.verified_at" class="muted small">{{ t('ad.cash.by', { who: rule.verified_by || '—', at: whenText(rule.verified_at) }) }}</div>
        <div class="row" style="justify-content:flex-end;gap:8px">
          <span v-if="notice" class="small" style="color:var(--ok)" data-testid="cash-saved">{{ notice }}</span>
          <button class="btn primary" :disabled="!ok" data-testid="cash-save">{{ t('ad.cash.save') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.cr { display: flex; gap: 14px; align-items: flex-start; }
.cr-side { width: 220px; flex: none; max-height: 70vh; overflow: auto; }
.cr-h { padding: 10px 12px; font-weight: 600; border-bottom: 1px solid var(--line); }
.cr-cc { display: flex; flex-direction: column; align-items: flex-start; width: 100%; padding: 8px 12px; border: 0; border-bottom: 1px solid var(--line); background: none; cursor: pointer; text-align: start; font: inherit; }
.cr-cc.on { background: var(--brand-soft, #fdecea); }
.cr-two { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.cr-sample { margin-inline-start: 10px; white-space: nowrap; }
@media (max-width: 700px) { .cr { flex-direction: column; } .cr-side { width: 100%; max-height: none; } .cr-two { grid-template-columns: 1fr; } }
</style>
