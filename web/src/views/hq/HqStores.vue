<script setup lang="ts">
// The head office's stores and store groups (docs/CHAIN_DESIGN.md §6.1,
// §6.2, mockup 03): a store a row; the groups below, which decide which
// stores an area manager runs. A store can be in several groups.
import { computed, onMounted, ref } from 'vue'
import { del, get, post, put } from '../../api'
import { t } from '../../i18n'
import { currentHQ, enterStore, hqCan, session } from '../../session'
import { hqError, mark, markColor, type HQGroup, type HQStore, type HQStores } from '../../hq'

const hq = computed(() => currentHQ()!)
const data = ref<HQStores | null>(null)
const error = ref('')
const q = ref('')
const pick = ref(0)
async function load() {
  try { data.value = await get<HQStores>(`/hq/${hq.value.merchant_id}/stores`) } catch (e) { error.value = hqError(e) }
}
onMounted(load)

const mayEdit = computed(() => hqCan('hq.stores'))
const groupOf = (id: number) => data.value?.groups.find(g => g.id === id)
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  return (data.value?.stores ?? []).filter(x => (!pick.value || x.groups.includes(pick.value)) &&
    (!s || [x.name, x.city, x.province, x.slug].some(v => v.toLowerCase().includes(s))))
})
const inGroup = (g: HQGroup) => (data.value?.stores ?? []).filter(s => g.branches.includes(s.id))
const myRole = (bid: number) => session.user?.roles.find(r => r.branch_id === bid && r.role !== 'staff') ?? null
function open(s: HQStore) { const r = myRole(s.id); if (r) enterStore(r) }
const leaderText = (s: HQStore) => s.leaders.length ? s.leaders.slice(0, 2).map(l => `${l.name} · ${l.via === 'area' ? t('ls.role.area') : t('role.' + l.role)}`).join('、') : t('ls.s.no_leader')

// a group's drawer
const editing = ref<{ id: number; name: string; kind: 'area' | 'type'; branches: number[] } | null>(null)
const busy = ref(false)
const formErr = ref('')
function edit(g?: HQGroup) {
  formErr.value = ''
  editing.value = g ? { id: g.id, name: g.name, kind: g.kind, branches: [...g.branches] } : { id: 0, name: '', kind: 'area', branches: [] }
}
async function save() {
  const g = editing.value
  if (!g) return
  busy.value = true; formErr.value = ''
  try {
    const body = { name: g.name, kind: g.kind, branches: g.branches }
    if (g.id) await put(`/hq/${hq.value.merchant_id}/groups/${g.id}`, body)
    else await post(`/hq/${hq.value.merchant_id}/groups`, body)
    editing.value = null
    await load()
  } catch (e) { formErr.value = hqError(e) }
  busy.value = false
}
async function remove() {
  const g = editing.value
  if (!g?.id || !window.confirm(t('ls.g.del_q', { name: g.name }))) return
  busy.value = true; formErr.value = ''
  try { await del(`/hq/${hq.value.merchant_id}/groups/${g.id}`); editing.value = null; await load() } catch (e) { formErr.value = hqError(e) }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-stores">
    <div class="ox-head">
      <div><h1>{{ t('ls.s.title') }}</h1><p class="ox-sub">{{ t('ls.s.sub', { n: data?.stores.length ?? 0 }) }}</p></div>
      <div class="ox-acts">
        <button v-if="mayEdit" class="btn" data-testid="hq-group-new" @click="edit()">{{ t('ls.g.new') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <div class="ox-chips">
        <button :class="{ on: !pick }" @click="pick = 0">{{ t('ls.s.all') }}<span class="n">{{ data?.stores.length ?? 0 }}</span></button>
        <button v-for="g in data?.groups ?? []" :key="g.id" :class="{ on: pick === g.id }" :data-group="g.id" @click="pick = g.id">{{ g.name }}<span class="n">{{ inGroup(g).length }}</span></button>
      </div>
      <span class="grow"></span>
      <div class="ox-search"><input v-model="q" type="search" :placeholder="t('ls.s.search')" :aria-label="t('ls.s.search')" /></div>
    </div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data" data-testid="hq-store-list">
          <thead><tr><th>{{ t('ls.c.store') }}</th><th>{{ t('ls.s.c.groups') }}</th><th>{{ t('ls.s.c.brands') }}</th><th>{{ t('ls.s.c.leader') }}</th>
            <th>{{ t('ls.c.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-if="data && !shown.length"><td colspan="6" class="ox-empty">{{ t('ls.s.empty') }}</td></tr>
            <tr v-for="s in shown" :key="s.id" :data-store="s.id">
              <td><div class="hq-store"><span class="mk" :style="{ background: markColor(s.id) }">{{ mark(s.name) }}</span>
                <span><b>{{ s.name }}</b><small class="muted">{{ [s.city, s.country].filter(Boolean).join(' · ') || s.slug }}</small></span></div></td>
              <td><span v-for="g in s.groups" :key="g" class="ox-tag">{{ groupOf(g)?.name }}</span></td>
              <td><span v-for="b in s.brands" :key="b.id" class="ox-tag brand">{{ b.name }}</span></td>
              <td class="small">{{ leaderText(s) }}</td>
              <td><span class="st" :class="s.status">{{ s.status === 'paused' ? t('ls.st.paused0') : t('ls.st.' + s.status) }}</span></td>
              <td class="right"><button v-if="myRole(s.id)" class="btn small" data-testid="hq-store-enter" @click="open(s)">{{ t('ls.s.enter') }}</button></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <section class="ox-panel" data-testid="hq-groups">
      <div class="ox-panel-h"><h2>{{ t('ls.g.title') }}</h2><span class="small muted">{{ t('ls.g.hint') }}</span></div>
      <p v-if="data && !data.groups.length" class="muted small">{{ t('ls.g.empty') }}</p>
      <div v-for="g in data?.groups ?? []" :key="g.id" class="hq-grow" :data-group="g.id">
        <b>{{ g.name }}</b><span class="ox-tag">{{ t('ls.g.kind.' + g.kind) }}</span>
        <span class="grow small">{{ inGroup(g).map(s => s.name).join('、') || '—' }}</span>
        <span v-if="g.areas.length" class="small muted">{{ t('ls.g.areas', { names: g.areas.join('、') }) }}</span>
        <button v-if="mayEdit" class="btn small" data-testid="hq-group-edit" @click="edit(g)">{{ t('edit') }}</button>
      </div>
    </section>

    <div v-if="editing" class="ckdesk-mask" data-testid="hq-group-form" @click.self="editing = null">
      <aside class="ckdesk hq-drawer">
        <div class="row between ckdesk-h"><b>{{ editing.id ? t('ls.g.edit') : t('ls.g.new') }}</b><button class="btn link" :aria-label="t('close')" @click="editing = null">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <label class="stack">{{ t('ls.g.name') }}<input v-model="editing.name" maxlength="40" required data-testid="hq-group-name" /></label>
          <div class="stack">{{ t('ls.g.kind') }}
            <div class="row" style="gap:14px">
              <label v-for="k in (['area', 'type'] as const)" :key="k" class="opt"><input v-model="editing.kind" type="radio" :value="k" />{{ t('ls.g.kind.' + k) }}</label>
            </div>
          </div>
          <div class="stack">{{ t('ls.g.stores') }}
            <label v-for="s in data?.stores ?? []" :key="s.id" class="opt"><input v-model="editing.branches" type="checkbox" :value="s.id" :data-store="s.id" />{{ s.name }}</label>
          </div>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between">
            <button v-if="editing.id" type="button" class="btn link bad" :disabled="busy" @click="remove">{{ t('ls.g.del') }}</button><span v-else></span>
            <button class="btn primary" :disabled="busy" data-testid="hq-group-save">{{ t('save') }}</button>
          </div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style>
.hq-grow { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; padding: 10px 0; border-top: 1px solid #f0e6d8; }
.ox-tag.brand { background: #fff; border: 1px solid #e5d6c2; }
</style>
