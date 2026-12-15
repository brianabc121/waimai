<script setup lang="ts">
// The head office's members (docs/CHAIN_DESIGN.md §9.1, mockup 10): a
// brand's members are one list at every outlet, one number each; the page
// says where they joined, where they order most and where last.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { get } from '../../api'
import { intlTag, t } from '../../i18n'
import { currentHQ } from '../../session'
import { hqError } from '../../hq'
import { memberNo, type HQBrandsView, type HQMember } from '../../hqBrands'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const brands = ref<HQBrandsView | null>(null)
const items = ref<HQMember[]>([])
const total = ref(0)
const page = ref(1)
const PAGE = 50
const brand = ref(0), usual = ref(0), last = ref(0), q = ref('')
const error = ref('')
const brandsError = ref('')
// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const loadTurn = latest()
async function load() {
  const mine = loadTurn.next()
  error.value = ''
  const p = new URLSearchParams({ page: String(page.value), page_size: String(PAGE) })
  if (brand.value) p.set('brand_id', String(brand.value))
  if (usual.value) p.set('usual', String(usual.value))
  if (last.value) p.set('last', String(last.value))
  if (q.value.trim()) p.set('q', q.value.trim())
  try {
    const r = await get<{ items: HQMember[]; total: number }>(`${base.value}/members?${p}`)
    if (!mine()) return
    items.value = r.items; total.value = r.total
  } catch (e) { if (mine()) error.value = hqError(e) }
}
onMounted(async () => {
  // the brands not read stay said, apart from the list's own error (review 5b80f72 F06-17)
  try { brands.value = await get<HQBrandsView>(`${base.value}/brands`) } catch (e) { brandsError.value = hqError(e) }
  await load()
})
let timer = 0
watch([brand, usual, last], () => { page.value = 1; void load() })
watch(q, () => { clearTimeout(timer); timer = window.setTimeout(() => { page.value = 1; void load() }, 300) })
const stores = computed(() => brands.value?.stores ?? [])
const day = (s: string | null) => s ? new Date(s).toLocaleDateString(intlTag()) : '—'
const pages = computed(() => Math.max(1, Math.ceil(total.value / PAGE)))
function go(p: number) { page.value = p; void load() }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-members">
    <div class="ox-head">
      <div><h1>{{ t('ls.nav.members') }}</h1><p class="ox-sub">{{ t('ls.mb.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="brandsError" class="banner bad" data-testid="hq-members-brands-error">{{ brandsError }}</div>
    <div v-if="brands && !brands.brands.length" class="banner info" data-testid="hq-members-nobrand">{{ t('ls.mb.no_brand') }}
      <router-link to="/hq/brands">{{ t('ls.nav.brands') }} ›</router-link></div>
    <div class="row mb-filters">
      <select v-model.number="brand" data-testid="hq-members-brand"><option :value="0">{{ t('ls.mb.all') }}</option>
        <option v-for="b in brands?.brands ?? []" :key="b.id" :value="b.id">{{ b.name }} {{ b.code }}</option></select>
      <select v-model.number="usual" data-testid="hq-members-usual"><option :value="0">{{ t('ls.mb.usual_any') }}</option>
        <option v-for="s in stores" :key="s.id" :value="s.id">{{ t('ls.mb.usual', { s: s.name }) }}</option></select>
      <select v-model.number="last" data-testid="hq-members-last"><option :value="0">{{ t('ls.mb.last_any') }}</option>
        <option v-for="s in stores" :key="s.id" :value="s.id">{{ t('ls.mb.last', { s: s.name }) }}</option></select>
      <input v-model="q" type="search" :placeholder="t('ls.mb.search')" data-testid="hq-members-q" />
      <span class="muted small" data-testid="hq-members-total">{{ t('ls.mb.total', { n: total }) }}</span>
    </div>
    <section class="ox-panel flush">
      <div class="ox-scroll">
        <table class="data" data-testid="hq-members-list">
          <thead><tr><th>{{ t('ls.mb.c.no') }}</th><th>{{ t('ls.mb.c.name') }}</th><th>{{ t('ls.mb.c.phone') }}</th><th>{{ t('ls.mb.c.joined') }}</th>
            <th class="right">{{ t('ls.mb.c.orders') }}</th><th>{{ t('ls.mb.c.usual') }}</th><th>{{ t('ls.mb.c.last') }}</th></tr></thead>
          <tbody>
            <tr v-if="!items.length"><td colspan="7" class="ox-empty">{{ t('ls.mb.empty') }}</td></tr>
            <tr v-for="m in items" :key="m.id" :data-member="memberNo(m.code, m.no)">
              <td class="mono nowrap"><b>{{ memberNo(m.code, m.no) }}</b> <span v-if="m.status === 'temp'" class="tag">{{ t('ls.mb.temp') }}</span></td>
              <td>{{ m.name || '—' }}</td><td class="mono small">{{ m.phone || '—' }}</td>
              <td class="small">{{ m.joined_store }}<div class="muted">{{ day(m.joined_at) }}</div></td>
              <td class="right">{{ m.orders }}</td>
              <td class="small" data-testid="hq-member-usual">{{ m.usual_store || '—' }}</td>
              <td class="small" data-testid="hq-member-last">{{ m.last_store || '—' }}<div v-if="m.last_at" class="muted">{{ day(m.last_at) }}</div></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <div v-if="pages > 1" class="row" style="gap:8px;justify-content:center;margin-top:12px">
      <button class="btn small" :disabled="page <= 1" @click="go(page - 1)">‹</button><span class="small">{{ page }} / {{ pages }}</span>
      <button class="btn small" :disabled="page >= pages" @click="go(page + 1)">›</button>
    </div>
  </div>
  </div>
</template>

<style scoped>
.mb-filters { gap: 8px; flex-wrap: wrap; margin-bottom: 12px; align-items: center; }
.mb-filters select, .mb-filters input { width: auto; min-width: 150px; }
</style>
