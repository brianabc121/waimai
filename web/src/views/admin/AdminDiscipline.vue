<script setup lang="ts">
// Fines by country (docs/STAFF_REQUEST_DESIGN.md §8.3): whether a store's
// fines carry money there (off: recorded only, as warnings are), and the
// words on the local law shown when a fine is written and read. Empty words:
// the system's own for the country.
import { onMounted, ref } from 'vue'
import { get, put } from '../../api'
import { extend, t, whenText } from '../../i18n'
import { jgError, lawText, type DisciplineCountry } from '../../discipline'

extend({
  'ad.jg.hint': ['按店铺所在国家：关掉“罚款带金额”后，这个国家的店开罚款单只能记录、不收钱。当地规定提示会显示在开罚款单的页面和员工看到的罚款单上，不填就用系统默认文字。',
    'By the store\'s country: with "Fines carry money" off, the stores there write fines down only, with no money. The local law note shows when a fine is written and on the fine the person reads; empty uses the system\'s words.'],
  'ad.jg.country': ['国家', 'Country'],
  'ad.jg.stores': ['门店', 'Stores'],
  'ad.jg.money': ['罚款带金额', 'Fines carry money'],
  'ad.jg.law': ['当地规定提示', 'Local law note'],
  'ad.jg.default': ['不填就显示：{text}', 'Empty shows: {text}'],
  'ad.jg.add': ['加国家（两位代码，例如 PH）', 'Add a country (2-letter code, e.g. PH)'],
  'ad.jg.save': ['保存', 'Save'],
  'ad.jg.saved': ['已保存 {cc}', '{cc} saved'],
  'ad.jg.updated': ['{when} 改过', 'Changed {when}'],
})

const list = ref<DisciplineCountry[]>([])
const error = ref(''), notice = ref(''), busy = ref(false)
const newCC = ref('')
async function load() {
  try { list.value = (await get<{ countries: DisciplineCountry[] }>('/admin/discipline-countries')).countries } catch (e) { error.value = jgError(e) }
}
async function save(c: DisciplineCountry) {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    const v = await put<DisciplineCountry>(`/admin/discipline-countries/${c.country}`, { fine_money: c.fine_money, law_note: c.law_note })
    Object.assign(c, { ...v, stores: c.stores })
    notice.value = t('ad.jg.saved', { cc: c.country })
  } catch (e) { error.value = jgError(e) }
  busy.value = false
}
function add() {
  const cc = newCC.value.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(cc) || list.value.some(c => c.country === cc)) return
  list.value.push({ country: cc, fine_money: true, law_note: '', stores: 0, updated_at: null })
  newCC.value = ''
}
onMounted(load)
</script>

<template>
  <section class="stack" data-testid="admin-discipline">
    <h1>{{ t('ad.jg.nav') }}</h1>
    <p class="muted small">{{ t('ad.jg.hint') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="adj-notice">{{ notice }}</div>
    <div class="card stack">
      <div v-for="c in list" :key="c.country" class="adj-row" data-testid="adj-row" :data-cc="c.country">
        <div class="adj-cc"><b>{{ c.country }}</b><span class="small muted">{{ t('ad.jg.stores') }} {{ c.stores }}</span>
          <span v-if="c.updated_at" class="small muted">{{ t('ad.jg.updated', { when: whenText(c.updated_at) }) }}</span></div>
        <label class="adj-money"><input v-model="c.fine_money" type="checkbox" data-testid="adj-money" /> {{ t('ad.jg.money') }}</label>
        <label class="adj-law">{{ t('ad.jg.law') }}
          <textarea v-model="c.law_note" rows="2" maxlength="600" data-testid="adj-law"></textarea>
          <span class="small muted">{{ t('ad.jg.default', { text: lawText(null, c.country) }) }}</span></label>
        <button class="btn small" :disabled="busy" data-testid="adj-save" @click="save(c)">{{ t('ad.jg.save') }}</button>
      </div>
      <div class="row">
        <input v-model="newCC" maxlength="2" :placeholder="t('ad.jg.add')" class="adj-new" data-testid="adj-new" @keyup.enter="add" />
        <button class="btn small" :disabled="!/^[a-zA-Z]{2}$/.test(newCC.trim())" @click="add">＋</button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.adj-row { display: grid; grid-template-columns: 110px 150px minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 10px 0; border-bottom: 1px solid var(--line); }
.adj-cc { display: flex; flex-direction: column; gap: 2px; }
.adj-money { display: flex; gap: 6px; align-items: center; padding-top: 4px; }
.adj-law { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.adj-law textarea { width: 100%; color: var(--ink); }
.adj-new { width: 260px; }
@media (max-width: 760px) { .adj-row { grid-template-columns: minmax(0, 1fr); } }
</style>
