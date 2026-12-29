<script setup lang="ts">
// "推荐试算" (docs/PLAZA_RECO_DESIGN.md §12.3, 效果图 08): a city and a kind
// of reader (a newcomer nothing is known of, one who picked a few interest
// tags, a real account), and the first page of "推荐" side by side: by the
// rules as saved, and by the numbers on the page "推荐规则", saved or not.
// Nothing is kept of it.
import { computed, onMounted, ref, watch } from 'vue'
import { countryName } from '../../../coupons'
import { t } from '../../../i18n'
import { communityError } from '../../../posts'
import { adminPlazas, type AdminPlaza } from './community'
import { recoTags, type RecoTag } from './reco'
import { loadRecoRules, recoReaders, rr, rrBad, rrDirty, rrRules, tryRecoRules, type RecoReaderHit, type RecoTry } from './recoRules'
import RecoTryList from './RecoTryList.vue'

const emit = defineEmits<{ rules: [] }>()
const cities = ref<AdminPlaza[]>([]), tags = ref<RecoTag[]>([])
const plaza = ref(0)
const reader = ref<'new' | 'tags' | 'customer'>('new')
const picked = ref<number[]>([])
const error = ref(''), busy = ref(false)
const out = ref<RecoTry | null>(null)

onMounted(async () => {
  try {
    const [ps, ts] = await Promise.all([adminPlazas(), recoTags(), loadRecoRules()])
    cities.value = ps.plazas.filter(p => p.shown).sort((a, b) => b.posts_30d - a.posts_30d || a.id - b.id)
    tags.value = ts.tags.filter(x => !x.off)
    plaza.value = cities.value[0]?.id ?? 0
  } catch (e) { error.value = communityError(e) }
})
function toggle(id: number) {
  const i = picked.value.indexOf(id)
  if (i >= 0) picked.value.splice(i, 1)
  else if (picked.value.length < 12) picked.value.push(id)
}

// a real account, found by its number, name or phone
const q = ref(''), hits = ref<RecoReaderHit[] | null>(null), who = ref<RecoReaderHit | null>(null)
async function find() {
  error.value = ''
  try { hits.value = q.value.trim() ? await recoReaders(q.value) : null } catch (e) { error.value = communityError(e) }
}

const ready = computed(() => !!plaza.value && !!rrRules.value && !busy.value
  && (reader.value === 'new' || (reader.value === 'tags' && picked.value.length > 0) || (reader.value === 'customer' && !!who.value)))
let seq = 0
async function go() {
  if (!ready.value || !rrRules.value) return
  const n = ++seq
  busy.value = true; error.value = ''
  try {
    const got = await tryRecoRules({ rules: rrRules.value, plaza_id: plaza.value, reader: reader.value,
      tags: reader.value === 'tags' ? picked.value : undefined, customer_id: reader.value === 'customer' ? who.value!.id : undefined })
    if (n === seq) out.value = got
  } catch (e) { if (n === seq) { out.value = null; error.value = communityError(e) } } finally { if (n === seq) busy.value = false }
}
// another city or reader: what is shown was not of them, and what is still
// being counted is not either (review bea0966 F30b-11)
watch([plaza, reader, picked, who], () => { seq++; busy.value = false; out.value = null }, { deep: true })
</script>

<template>
  <div class="rty" data-testid="reco-try">
    <p class="muted small intro">{{ t('cy.ry.intro') }}</p>
    <div v-if="error" class="banner bad" data-testid="ry-error">{{ error }}</div>
    <div v-if="rrBad.length" class="banner warn">{{ t('cy.rr.bad', { n: rrBad.length }) }}</div>
    <div class="card pickers">
      <label class="pk"><span>{{ t('cy.ry.city') }}</span>
        <select v-model.number="plaza" data-testid="ry-city">
          <option v-for="c in cities" :key="c.id" :value="c.id">{{ c.name }} · {{ countryName(c.country) }}</option>
        </select></label>
      <div class="pk"><span>{{ t('cy.ry.reader') }}</span>
        <div class="seg light">
          <button v-for="k in (['new', 'tags', 'customer'] as const)" :key="k" type="button" :class="{ on: reader === k }" :data-testid="'ry-reader-' + k" @click="reader = k">{{ t('cy.ry.r.' + k) }}</button>
        </div></div>
      <div v-if="reader === 'tags'" class="pk wide"><span>{{ t('cy.ry.pick_tags') }}</span>
        <div class="chips">
          <button v-for="x in tags" :key="x.id" type="button" class="chip" :class="{ on: picked.includes(x.id) }" data-testid="ry-tag" :data-code="x.code" @click="toggle(x.id)">{{ x.names.zh }}</button>
        </div></div>
      <div v-if="reader === 'customer'" class="pk wide">
        <template v-if="who">
          <span data-testid="ry-who" :data-id="who.id">{{ t('cy.ry.picked', { id: who.id, name: who.nickname || who.handle || who.phone }) }}
            <button type="button" class="btn link" data-testid="ry-unpick" @click="who = null">{{ t('cy.ry.unpick') }}</button></span>
        </template>
        <template v-else>
          <form class="find" @submit.prevent="find"><input v-model="q" type="search" :placeholder="t('cy.ry.find')" data-testid="ry-q" />
            <button type="submit" class="btn small" data-testid="ry-find">{{ t('cy.ry.find_go') }}</button></form>
          <p v-if="hits && !hits.length" class="muted small" data-testid="ry-find-none">{{ t('cy.ry.find_none') }}</p>
          <div v-else-if="hits" class="chips">
            <button v-for="h in hits" :key="h.id" type="button" class="chip" data-testid="ry-hit" :data-id="h.id" @click="who = h; hits = null">#{{ h.id }} {{ h.nickname || h.handle }} <small class="muted">{{ h.phone }}</small></button>
          </div>
        </template>
        <small class="muted">{{ t('cy.ry.real_note') }}</small>
      </div>
      <div class="pk go"><button type="button" class="btn primary" :disabled="!ready" data-testid="ry-go" @click="go">{{ busy ? t('cy.ry.going') : t('cy.ry.go') }}</button></div>
    </div>

    <template v-if="out">
      <div v-if="out.same" class="banner info" data-testid="ry-same">{{ t('cy.ry.same') }} <button type="button" class="btn link" @click="emit('rules')">{{ t('cy.ht.tab_reco') }}</button></div>
      <div v-else class="banner info" data-testid="ry-moved" :data-moved="out.moved">{{ t('cy.ry.moved', { n: out.then.rows.length, m: out.moved }) }}
        <template v-if="rrDirty"> {{ t('cy.ry.save_hint') }} <button type="button" class="btn link" data-testid="ry-to-rules" @click="emit('rules')">{{ t('cy.ht.tab_reco') }}</button></template></div>
      <div class="sides" :class="{ one: out.same }">
        <div class="card"><h3>{{ t('cy.ry.now') }} <small class="muted">{{ out.city }}</small></h3>
          <RecoTryList :page="out.now" name="now" :tight="!out.same" /></div>
        <div v-if="!out.same" class="card"><h3>{{ t('cy.ry.then') }} <small class="muted">{{ out.city }}</small></h3>
          <RecoTryList :page="out.then" :other="out.now" name="then" tight /></div>
      </div>
    </template>
  </div>
</template>

<style scoped>
.rty { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.intro { margin: 0; max-width: 980px; }
h3 { margin: 0 0 10px; font-size: 15px; }
h3 small { font-weight: 400; font-size: 12px; margin-inline-start: 6px; }
.pickers { display: flex; flex-wrap: wrap; gap: 12px 20px; align-items: flex-end; }
.pk { display: grid; gap: 4px; font-size: 14px; min-width: 0; }
.pk > span { font-weight: 600; font-size: 13px; }
.pk.wide { flex-basis: 100%; }
.pk.go { margin-inline-start: auto; }
select, .find input { font: inherit; padding: 6px 10px; border: 1px solid var(--line); border-radius: 8px; background: #fff; max-width: 100%; }
.find { display: flex; gap: 6px; }
.find input { width: 240px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { font: inherit; font-size: 13px; border: 1px solid var(--line); border-radius: 999px; padding: 4px 12px; background: #fff; cursor: pointer; }
.chip.on { background: #8c1c13; border-color: #8c1c13; color: #fff; }
.sides { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; align-items: start; }
.sides.one { grid-template-columns: minmax(0, 1fr); }
@media (max-width: 1100px) { .sides { grid-template-columns: minmax(0, 1fr); } }
</style>
