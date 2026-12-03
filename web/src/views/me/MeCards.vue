<script setup lang="ts">
// The cards stores keep about the customer (资料卡, docs/SERVICE_DESIGN.md
// §5.8): their answers before a massage, their pets, their cars, by store.
// Only that store reads them; the customer reads, changes and deletes their own.
import { computed, ref, watch } from 'vue'
import { del, get, put } from '../../api'
import { t } from '../../i18n'
import { answerText, type CardInput, type ProfileCard } from '../../service'
import CardForm from '../service/CardForm.vue'
import '../service/svcStrings2'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import { dateTime, describe, me } from './me'

const cards = ref<ProfileCard[] | null>(null), error = ref(''), busy = ref(false)
async function load() {
  try { cards.value = (await get<{ cards: ProfileCard[] }>('/customer/cards')).cards } catch (e) { error.value = describe(e) }
}
watch(() => me.profile?.id, id => { if (id) void load() }, { immediate: true })
const stores = computed(() => {
  const by = new Map<string, { name: string; slug: string; cards: ProfileCard[] }>()
  for (const c of cards.value ?? []) {
    const k = c.store_slug ?? ''
    if (!by.has(k)) by.set(k, { name: c.store_name ?? '', slug: k, cards: [] })
    by.get(k)!.cards.push(c)
  }
  return [...by.values()]
})
const answered = (c: ProfileCard) => (c.form?.questions ?? []).map(q => ({ q, a: answerText(q, c.answers[q.id]) })).filter(x => x.a)
const editing = ref<ProfileCard | null>(null)
async function save(input: CardInput) {
  const c = editing.value
  if (!c?.store_slug) return
  busy.value = true; error.value = ''
  try { await put(`/stores/${c.store_slug}/my-cards/${c.id}`, input); editing.value = null; await load() } catch (e) { error.value = describe(e) }
  busy.value = false
}
async function remove(c: ProfileCard) {
  if (!confirm(t('bk.pf.delete_q', { name: c.name }))) return
  try { await del(`/customer/cards/${c.id}`); await load() } catch (e) { error.value = describe(e) }
}
</script>

<template>
  <MePage :title="t('bk.pf.mine')" layout="two">
    <MeIntro :title="t('bk.pf.mine')" :sub="t('bk.pf.mine_sub')" icon="M4 6.5h16v11H4zM8 10.5h4M8 13.5h6M15.5 10a1 1 0 1 0 0 .01" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="cards && !cards.length" class="card empty" data-testid="cards-empty">{{ t('bk.pf.none') }}</div>
    <div v-for="s in stores" :key="s.slug" class="card stack cell" data-testid="my-cards-store">
      <b>{{ s.name }}</b>
      <div v-for="c in s.cards" :key="c.id" class="mc" data-testid="my-card" :data-name="c.name">
        <div class="row"><span class="grow"><b>{{ c.name }}</b> <small class="muted">{{ t('bk.pf.subject_' + c.subject) }}</small></span>
          <button v-if="c.form" class="btn small" data-testid="my-card-edit" @click="editing = c">{{ t('bk.pf.edit') }}</button>
          <button class="btn small" style="color:var(--bad)" data-testid="my-card-delete" @click="remove(c)">{{ t('bk.pf.delete') }}</button></div>
        <div v-for="x in answered(c)" :key="x.q.id" class="small"><span class="muted">{{ x.q.text }}：</span>{{ x.a }}</div>
        <div v-if="c.expired" class="warn small">{{ t('bk.pf.expired_tell', { names: c.name }) }}</div>
        <div class="small muted">{{ t('bk.pf.updated', { time: dateTime(c.updated_at) }) }}</div>
      </div>
    </div>
    <div v-if="editing && editing.form" class="sheet-mask" @click.self="editing = null">
      <div class="sheet">
        <div class="sheet-head row between"><h2>{{ editing.name }}</h2><button class="btn link" @click="editing = null">✕</button></div>
        <div class="sheet-body"><CardForm :form="editing.form" :card="editing" :busy="busy" @save="save" @cancel="editing = null" /></div>
      </div>
    </div>
  </MePage>
</template>

<style scoped>
.mc { border-top: 1px dashed #efe3d1; padding-top: 8px; display: grid; gap: 3px; }
.warn { background: #fff4cc; color: #7a5a00; border-radius: 8px; padding: 3px 8px; }
</style>
