<script setup lang="ts">
// One setting of a template's page or of a block, as the owner sets it
// (docs/STORE_THEME_API.md §6.2 setting types): a choice of a few, words
// (empty: the template's own), on or off, a whole number, goods picked in
// order, a category, a promotional picture. disabled: seen, not changed (a
// head office's locked look, but for the store's picks).
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import './editor.css'
import type { ThemeSetting } from '../../types'
import { idsOf, type Stock } from './stock'

const props = defineProps<{ setting: ThemeSetting; value: unknown; name: string; option: (o: string) => string; stock: Stock | null; disabled?: boolean }>()
const emit = defineEmits<{ set: [value: unknown] }>()
const s = computed(() => props.setting)
// the most words, as the server holds them (store_themes_sections.go)
const most = computed(() => s.value.type === 'textarea' ? Math.min(s.value.max || 300, 1000) : Math.min(s.value.max || 60, 200))
const words = computed(() => String(props.value ?? ''))

// ---- a whole number ----
const num = computed(() => Number(props.value ?? s.value.min ?? 0))
const step = (d: number) => emit('set', Math.min(s.value.max ?? num.value + d, Math.max(s.value.min ?? 0, num.value + d)))

// ---- goods picked (items) ----
const picked = computed(() => idsOf(props.value))
const mostItems = computed(() => Math.min(s.value.max || 8, 24))
const goods = computed(() => props.stock?.categories.flatMap(c => c.items) ?? [])
const goodsName = (id: number) => goods.value.find(g => g.id === id)?.name ?? t('tm.bk.gone')
const picking = ref(false)
const q = ref('')
const found = computed(() => {
  const w = q.value.trim().toLowerCase()
  return (props.stock?.categories ?? []).map(c => ({ ...c, items: c.items.filter(i => !w || i.name.toLowerCase().includes(w) || i.code.toLowerCase() === w) }))
    .filter(c => c.items.length)
})
function toggleGoods(id: number) {
  const l = picked.value
  if (l.includes(id)) emit('set', l.filter(x => x !== id))
  else if (l.length < mostItems.value) emit('set', [...l, id])
}
function moveGoods(i: number, d: number) {
  const l = [...picked.value]
  const j = i + d
  if (j < 0 || j >= l.length) return
  ;[l[i], l[j]] = [l[j], l[i]]
  emit('set', l)
}
</script>

<template>
  <fieldset class="sf" :disabled="disabled" :data-setting="setting.id" :data-type="setting.type">
    <template v-if="setting.type === 'toggle'">
      <label class="row sf-toggle">
        <span class="grow">{{ name }}</span>
        <input type="checkbox" role="switch" class="tm-switch" :checked="!!value" :aria-label="name" @change="emit('set', ($event.target as HTMLInputElement).checked)" />
      </label>
    </template>
    <template v-else>
      <div class="sf-name small muted">{{ name }}</div>
      <div v-if="setting.type === 'select'" class="tm-seg wrap">
        <button v-for="o in setting.options" :key="o" type="button" :class="{ on: String(value) === o }" :data-option="o" @click="emit('set', o)">{{ option(o) }}</button>
      </div>
      <template v-else-if="setting.type === 'text' || setting.type === 'textarea'">
        <input v-if="setting.type === 'text'" :value="words" :maxlength="most" :placeholder="t('tm.bk.own_words')" :aria-label="name"
          @input="emit('set', ($event.target as HTMLInputElement).value)" />
        <textarea v-else :value="words" :maxlength="most" rows="3" :placeholder="t('tm.bk.own_words')" :aria-label="name"
          @input="emit('set', ($event.target as HTMLTextAreaElement).value)"></textarea>
        <div class="small muted sf-count">{{ words.length }}/{{ most }}</div>
      </template>
      <div v-else-if="setting.type === 'number'" class="row sf-num">
        <button type="button" class="btn small" :disabled="num <= (setting.min ?? 0)" :aria-label="'-'" data-test="less" @click="step(-1)">−</button>
        <b data-test="num">{{ num }}</b>
        <button type="button" class="btn small" :disabled="num >= (setting.max ?? num)" :aria-label="'+'" data-test="more" @click="step(1)">+</button>
      </div>
      <template v-else-if="setting.type === 'items'">
        <p v-if="!picked.length" class="small muted sf-none">{{ t('tm.bk.no_items') }}</p>
        <ol v-else class="sf-picked">
          <li v-for="(id, i) in picked" :key="id" class="row" :data-item="id">
            <span class="grow">{{ goodsName(id) }}</span>
            <button type="button" class="tm-mv" :disabled="i === 0" :aria-label="t('tm.bk.up')" @click="moveGoods(i, -1)"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3v10M3.5 7.5 8 3l4.5 4.5" /></svg></button>
            <button type="button" class="tm-mv" :disabled="i === picked.length - 1" :aria-label="t('tm.bk.down')" @click="moveGoods(i, 1)"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13V3M3.5 8.5 8 13l4.5-4.5" /></svg></button>
            <button type="button" class="tm-mv" :aria-label="t('tm.bk.take_out')" :title="t('tm.bk.take_out')" data-test="unpick" @click="toggleGoods(id)"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" /></svg></button>
          </li>
        </ol>
        <button type="button" class="btn small" data-test="pick-items" @click="picking = !picking">{{ picking ? t('tm.bk.done') : t('tm.bk.pick_items', { n: mostItems }) }}</button>
        <div v-if="picking" class="sf-picker">
          <input v-model="q" type="search" :placeholder="t('tm.bk.search')" data-test="pick-search" />
          <div v-for="c in found" :key="c.id" class="sf-cat">
            <div class="small muted">{{ c.name }}</div>
            <label v-for="g in c.items" :key="g.id" class="row sf-goods" :data-goods="g.id">
              <input type="checkbox" :checked="picked.includes(g.id)" :disabled="!picked.includes(g.id) && picked.length >= mostItems" @change="toggleGoods(g.id)" />
              <img v-if="g.image" v-small="40" :src="g.image" alt="" loading="lazy" /><span class="grow">{{ g.name }}</span>
            </label>
          </div>
          <p v-if="!found.length" class="small muted">{{ t('tm.bk.none_found') }}</p>
        </div>
      </template>
      <select v-else-if="setting.type === 'category'" :value="Number(value) || 0" :aria-label="name" @change="emit('set', Number(($event.target as HTMLSelectElement).value))">
        <option :value="0">{{ t('tm.bk.no_category') }}</option>
        <option v-for="c in stock?.categories ?? []" :key="c.id" :value="c.id">{{ c.name }}</option>
      </select>
      <div v-else-if="setting.type === 'media'" class="sf-media">
        <button type="button" class="pic none" :class="{ on: !Number(value) }" data-media="0" @click="emit('set', 0)">{{ t('tm.bk.no_media') }}</button>
        <button v-for="m in stock?.media ?? []" :key="m.id" type="button" class="pic" :class="{ on: Number(value) === m.id }" :data-media="m.id" :title="m.title" @click="emit('set', m.id)">
          <img :src="m.kind === 'video' ? m.poster : m.url" :alt="m.title" loading="lazy" />
        </button>
        <p v-if="!stock?.media.length" class="small muted">{{ t('tm.bk.no_pics') }}
          <router-link to="/merchant/media">{{ t('tm.bk.pics_go') }} ›</router-link></p>
      </div>
    </template>
  </fieldset>
</template>

<style scoped>
.sf { margin: 0 0 12px; border: 0; padding: 0; min-width: 0; }
.sf:disabled { opacity: .6; }
.sf-name { margin-bottom: 6px; }
.sf input:not([type]), .sf input[type=search], .sf textarea, .sf select { width: 100%; box-sizing: border-box; }
.sf-count { text-align: end; margin-top: 2px; }
.sf-toggle { gap: 8px; cursor: pointer; }
.sf-num { gap: 10px; }
.sf-num b { min-width: 24px; text-align: center; }
.sf-none { margin: 0 0 6px; }
.sf-picked { list-style: decimal; margin: 0 0 8px; padding-inline-start: 22px; }
.sf-picked li { gap: 2px; padding: 2px 0; }
.sf-picker { margin-top: 8px; border: 1px solid var(--line); border-radius: 8px; padding: 8px; max-height: 320px; overflow: auto; }
.sf-cat { margin-top: 8px; }
.sf-goods { gap: 8px; padding: 4px 0; cursor: pointer; }
.sf-goods img { width: 32px; height: 32px; object-fit: cover; border-radius: 4px; }
.sf-media { display: flex; flex-wrap: wrap; gap: 6px; }
.pic { width: 72px; height: 48px; border: 2px solid var(--line); border-radius: 6px; padding: 0; overflow: hidden; background: #f6f1ea; cursor: pointer; font: inherit; font-size: 12px; }
.pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.pic.on { border-color: #1d6fd8; }
</style>
