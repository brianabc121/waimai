<script lang="ts">
// the texts are needed before the card is drawn: the settings page lists the card by its title
import { extend } from '../i18n'
extend({
  'sfc.title': ['给顾客和 AI 看的资料', 'Details for customers and AI'],
  'sfc.hint': ['顾客常问 AI“哪家店员会说中文”“哪里有包厢”。勾上了，店铺页面和 AI 才答得上。只能从清单里选，所有门店品牌共用。', 'Customers ask AI “where do staff speak Chinese” or “where is there a private room”. Tick them, and your page and AI can answer. Pick from the lists only; every brand of the store shares them.'],
  'sfc.langs': ['店员会说的语言', 'Languages your staff speak'],
  'sfc.more': ['更多语言', 'More languages'],
  'sfc.feats': ['本店特色', 'What your store has'],
  'sfc.none': ['以上都没有', 'None of these'],
})
</script>

<script setup lang="ts">
// "给顾客和 AI 看的资料" (docs/GEO_DESIGN.md §6.4, 效果图 05): the languages the
// store's staff speak and what the store has, picked from fixed lists (no
// free text: nothing to exaggerate, every language translated by the
// platform). The store's page, its glance and its structured data say them.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, put } from '../api'
import { t } from '../i18n'

interface Option { code: string; label: string; more?: boolean }
interface Facts { staff_langs: string[]; features: string[]; langs: Option[]; feats: Option[] }

const props = defineProps<{ branchId: number }>()
const facts = ref<Facts | null>(null)
const f = reactive({ langs: [] as string[], feats: [] as string[] })
const more = ref(false)
const error = ref(''), saved = ref(false), busy = ref(false)
const url = computed(() => `/merchant/branches/${props.branchId}/facts`)
const main = computed(() => facts.value?.langs.filter(o => !o.more || f.langs.includes(o.code)) ?? [])
const rest = computed(() => facts.value?.langs.filter(o => o.more && !f.langs.includes(o.code)) ?? [])

function load(v: Facts) {
  facts.value = v
  f.langs = [...v.staff_langs]; f.feats = [...v.features]
}
onMounted(async () => { try { load(await get<Facts>(url.value)) } catch (e) { error.value = (e as Error).message } })

function flip(list: string[], code: string) {
  const i = list.indexOf(code)
  if (i >= 0) list.splice(i, 1)
  else list.push(code)
}
function feat(code: string) {
  // "none" alone; a feature takes it off
  if (code === 'none') f.feats = f.feats.includes('none') ? [] : ['none']
  else { f.feats = f.feats.filter(x => x !== 'none'); flip(f.feats, code) }
}
async function save() {
  busy.value = true; error.value = ''; saved.value = false
  try {
    load(await put<Facts>(url.value, { staff_langs: f.langs, features: f.feats }))
    saved.value = true
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <form class="card stack" data-testid="store-facts" @submit.prevent="save">
    <h2>{{ t('sfc.title') }}</h2>
    <p class="muted small" style="margin:0">{{ t('sfc.hint') }}</p>
    <template v-if="facts">
      <fieldset class="sfc-set">
        <legend>{{ t('sfc.langs') }}</legend>
        <div class="sfc-chips">
          <label v-for="o in main" :key="o.code" class="sfc-chip" :class="{ on: f.langs.includes(o.code) }" :data-code="o.code" data-testid="sfc-lang">
            <input type="checkbox" :checked="f.langs.includes(o.code)" @change="flip(f.langs, o.code)" />{{ o.label }}</label>
          <template v-if="more">
            <label v-for="o in rest" :key="o.code" class="sfc-chip" :data-code="o.code" data-testid="sfc-lang">
              <input type="checkbox" :checked="false" @change="flip(f.langs, o.code)" />{{ o.label }}</label>
          </template>
          <button v-else-if="rest.length" type="button" class="btn link small" data-testid="sfc-more" @click="more = true">{{ t('sfc.more') }} ›</button>
        </div>
      </fieldset>
      <fieldset class="sfc-set">
        <legend>{{ t('sfc.feats') }}</legend>
        <div class="sfc-chips">
          <label v-for="o in facts.feats" :key="o.code" class="sfc-chip" :class="{ on: f.feats.includes(o.code) }" :data-code="o.code" data-testid="sfc-feat">
            <input type="checkbox" :checked="f.feats.includes(o.code)" @change="feat(o.code)" />{{ o.label }}</label>
          <label class="sfc-chip" :class="{ on: f.feats.includes('none') }" data-code="none" data-testid="sfc-feat">
            <input type="checkbox" :checked="f.feats.includes('none')" @change="feat('none')" />{{ t('sfc.none') }}</label>
        </div>
      </fieldset>
    </template>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div class="row" style="gap:10px;align-items:center">
      <button class="btn primary" :disabled="!facts || busy" data-testid="sfc-save">{{ t('save') }}</button>
      <span v-if="saved" class="tag ok" data-testid="sfc-saved">{{ t('saved') }}</span>
    </div>
  </form>
</template>

<style scoped>
.sfc-set { border: 0; padding: 0; margin: 0; display: grid; gap: 8px; min-width: 0; }
.sfc-set legend { padding: 0; margin-bottom: 8px; font-weight: 600; }
.sfc-chips { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.sfc-chip { display: inline-flex; align-items: center; gap: 6px; padding: 6px 12px; border: 1px solid var(--line); border-radius: 99px;
  background: #fff; cursor: pointer; font-size: 14px; line-height: 1.3; }
.sfc-chip input { margin: 0; accent-color: var(--brand); }
.sfc-chip.on { border-color: var(--brand); background: #fdf3ef; color: var(--brand); }
</style>
