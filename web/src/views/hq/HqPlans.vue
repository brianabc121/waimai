<script setup lang="ts">
// Price plans (docs/CHAIN_DESIGN.md §7.4, Q8): a store group's percentage on
// the head office's price, rounded up, say airport stores +15% up to ₱5. A
// store in two groups with plans takes the one higher up the list. A plan's
// change reaches the stores at the next hand-down.
import { computed, onMounted, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { money, t } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { pctText, planRule, type HQItemsView, type HQPlan } from '../../hqItems'
import { planPrice } from '../../hqPrice'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.items') && !session.user?.is_platform_admin)
const data = ref<HQItemsView | null>(null)
const error = ref('')
async function load() {
  error.value = ''
  try { data.value = await get<HQItemsView>(`${base.value}/items`) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)
const cur = computed(() => data.value?.currency ?? 'PHP')
const storeNames = (p: HQPlan) => p.stores.map(id => data.value?.stores.find(s => s.id === id)?.name ?? '').filter(Boolean).join('、') || '—'

// one plan in the drawer: the percentage in whole or decimal per cent
const ROUNDS = [1, 10, 100, 500, 1000]
const editing = ref<{ id: number; group_id: number; pct: number; round_to: number } | null>(null)
const formErr = ref(''), busy = ref(false)
const freeGroups = computed(() => (data.value?.groups ?? []).filter(g => g.id === editing.value?.group_id || !data.value?.plans.some(p => p.group_id === g.id)))
function edit(p?: HQPlan) {
  formErr.value = ''
  editing.value = p ? { id: p.id, group_id: p.group_id, pct: p.pct_bp / 100, round_to: p.round_to } : { id: 0, group_id: freeGroups.value[0]?.id ?? 0, pct: 10, round_to: 500 }
}
const example = computed(() => {
  const e = editing.value
  const hqP = data.value?.items[0]?.price ?? 38000
  return e ? t('ls.pl.example', { hq: money(hqP, cur.value), plan: money(planPrice(hqP, Math.round(Number(e.pct || 0) * 100), e.round_to), cur.value) }) : ''
})
async function save() {
  const e = editing.value
  if (!e) return
  busy.value = true; formErr.value = ''
  try {
    const body = { group_id: e.group_id, pct_bp: Math.round(Number(e.pct || 0) * 100), round_to: e.round_to }
    if (e.id) await put(`${base.value}/price-plans/${e.id}`, body)
    else await post(`${base.value}/price-plans`, body)
    editing.value = null; await load()
  } catch (x) { formErr.value = hqErr(x) }
  busy.value = false
}
async function remove(p: HQPlan) {
  if (!window.confirm(t('ls.pl.del_q', { name: p.group_name }))) return
  try { await del(`${base.value}/price-plans/${p.id}`); await load() } catch (x) { error.value = hqErr(x) }
}
async function move(i: number, d: number) {
  const ids = (data.value?.plans ?? []).map(p => p.id), j = i + d
  if (j < 0 || j >= ids.length) return
  ;[ids[i], ids[j]] = [ids[j], ids[i]]
  try { await put(`${base.value}/price-plans-order`, { ids }); await load() } catch (x) { error.value = hqErr(x) }
}
const roundText = (r: number) => r > 1 ? money(r, cur.value) : t('ls.pl.round1')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-plans">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.plans') }}</h1><p class="ox-sub">{{ t('ls.pl.sub') }}</p></div>
      <div v-if="may" class="ox-acts"><button data-help="hq-plan-new" class="btn primary" data-testid="hq-plan-new" :disabled="!data || !freeGroups.length" :title="data && !data.groups.length ? t('ls.pl.no_groups') : ''"
        @click="edit()">+ {{ t('ls.pl.new') }}</button></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="data && !data.groups.length" class="banner info">{{ t('ls.pl.no_groups') }} <router-link to="/hq/stores">{{ t('ls.nav.stores') }} ›</router-link></div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data" data-testid="hq-plan-list">
          <thead><tr><th>{{ t('ls.pl.c.order') }}</th><th>{{ t('ls.pl.c.group') }}</th><th>{{ t('ls.pl.c.pct') }}</th><th>{{ t('ls.pl.c.round') }}</th>
            <th>{{ t('ls.pl.c.stores') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-if="data && !data.plans.length"><td colspan="6" class="ox-empty">{{ t('ls.pl.empty') }}</td></tr>
            <tr v-for="(p, i) in data?.plans ?? []" :key="p.id" :data-plan="p.id">
              <td>{{ i + 1 }}</td><td><b>{{ p.group_name }}</b></td><td class="ox-money">{{ pctText(p.pct_bp) }}</td><td>{{ roundText(p.round_to) }}</td>
              <td class="small">{{ storeNames(p) }}</td>
              <td class="right nowrap"><div v-if="may" class="ox-ops">
                <button class="op" :disabled="i === 0" @click="move(i, -1)">{{ t('ls.pl.up') }}</button>
                <button class="op" :disabled="i === data!.plans.length - 1" @click="move(i, 1)">{{ t('ls.pl.down') }}</button>
                <button class="op red" data-testid="hq-plan-edit" @click="edit(p)">{{ t('edit') }}</button>
                <button class="op bad" data-testid="hq-plan-del" @click="remove(p)">{{ t('delete') }}</button></div></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <p class="small muted">{{ t('ls.pl.order_hint') }}</p>

    <div v-if="editing" class="ckdesk-mask" data-testid="hq-plan-form" @click.self="editing = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ editing.id ? t('ls.pl.edit') : t('ls.pl.new') }}</b><button class="btn link" :aria-label="t('close')" @click="editing = null">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <label class="stack">{{ t('ls.pl.group') }}<select v-model.number="editing.group_id" required data-testid="hq-plan-group">
            <option v-for="g in freeGroups" :key="g.id" :value="g.id">{{ g.name }}</option></select></label>
          <label class="stack">{{ t('ls.pl.pct') }}<input v-model.number="editing.pct" type="number" step="0.01" min="-90" max="1000" required data-testid="hq-plan-pct" /></label>
          <label class="stack">{{ t('ls.pl.round') }}<select v-model.number="editing.round_to" data-testid="hq-plan-round">
            <option v-for="r in ROUNDS" :key="r" :value="r">{{ roundText(r) }}</option></select></label>
          <p class="small muted" data-testid="hq-plan-example">{{ planRule(Math.round(Number(editing.pct || 0) * 100), editing.round_to, cur) }} · {{ example }}</p>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between"><button type="button" class="btn" @click="editing = null">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy" data-testid="hq-plan-save">{{ t('save') }}</button></div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>
