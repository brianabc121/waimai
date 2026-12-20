<script setup lang="ts">
// The store page's template (docs/STORE_THEME_DESIGN.md): each way in
// (delivery, the table's QR menu, the tablet) has its own look: the classic
// template's colour scheme and how it lists the goods. Edits are a draft
// previewed here; guests see it only after publishing. The store's logo and
// cover are the store's own, in Settings (Q5). The template market comes in
// the second batch (§9).
import { computed, onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../api'
import { extend, money, pick, t } from '../i18n'
import { currentRole, session } from '../session'
import { brandVars } from '../theme'
import type { Channel, ChannelTheme, Layout, Storefront, ThemeDef, ThemeLook } from '../types'
import MenuList from './MenuList.vue'

extend({
  'th.scheme': ['配色', 'Colours'],
  'th.preset.orange': ['活力橙', 'Orange'],
  'th.preset.red': ['中国红', 'Red'],
  'th.preset.teal': ['青绿', 'Teal'],
  'th.preset.violet': ['紫罗兰', 'Violet'],
  'th.pics_moved': ['店铺头像和封面图在“设置”里，换模板不会丢。', 'The store logo and cover are in Settings, and stay when you change templates.'],
  'th.pics_go': ['去设置', 'Go to Settings'],
})

const bid = session.branchId!
const role = currentRole()!
const channels = ref<ChannelTheme[]>([])
const themes = ref<ThemeDef[]>([])
const store = ref<Storefront | null>(null)
const channel = ref<Channel>('delivery')
const form = reactive<{ preset: string; layout: Layout }>({ preset: '', layout: 'list' })
const error = ref('')
const notice = ref('')
const busy = ref(false)
const layouts = ['list', 'featured', 'grid'] as const

const current = computed(() => channels.value.find(c => c.channel === channel.value) ?? null)
// the template the look is of (the first batch has classic only)
const def = computed(() => themes.value.find(d => d.key === (current.value?.draft ?? current.value?.published)?.theme) ?? themes.value[0] ?? null)
const presetOf = (key: string) => def.value?.presets.find(p => p.key === key) ?? def.value?.presets[0]
const layoutIn = (l?: ThemeLook | null) => (l?.settings?.layout as Layout | undefined) ?? (channel.value === 'ipad' ? 'grid' : 'list')
const dirty = computed(() => {
  const base = current.value?.draft ?? current.value?.published
  return !!base && (base.preset !== form.preset || layoutIn(base) !== form.layout)
})

function fill() {
  const l = current.value?.draft ?? current.value?.published
  if (l) Object.assign(form, { preset: l.preset, layout: layoutIn(l) })
}
async function load() {
  const r = await get<{ channels: ChannelTheme[]; themes: ThemeDef[] }>(`/merchant/branches/${bid}/themes`)
  channels.value = r.channels; themes.value = r.themes
  fill()
}
onMounted(async () => {
  try { store.value = await get<Storefront>(`/stores/${role.slug}`); await load() } catch (e) { error.value = (e as Error).message }
})
function pickChannel(c: Channel) { channel.value = c; error.value = ''; notice.value = ''; fill() }

async function run(fn: () => Promise<unknown>, done = '') {
  busy.value = true; error.value = ''; notice.value = ''
  try { await fn(); await load(); notice.value = done } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
const base = () => `/merchant/branches/${bid}/themes/${channel.value}`
const look = (): ThemeLook => ({ theme: def.value?.key ?? 'classic', version: '', preset: form.preset, settings: { layout: form.layout }, sections: [] })
const save = () => run(() => put(base(), look()), t('saved'))
const publish = () => run(async () => { if (dirty.value || !current.value?.draft) await put(base(), look()); await post(base() + '/publish') }, t('published_ok'))
const discard = () => run(() => post(base() + '/discard'))
</script>

<template>
  <div class="page">
    <h1 style="margin-bottom:12px">{{ t('templates') }}</h1>
    <div class="row wrap" style="gap:8px;margin-bottom:14px">
      <button v-for="c in channels" :key="c.channel" class="btn" :class="{ primary: c.channel === channel }" :data-channel="c.channel" @click="pickChannel(c.channel)">
        {{ t('ch.' + c.channel) }} · {{ t('ly.' + layoutIn(c.published)) }}<span v-if="c.draft" class="dot" :title="t('has_draft')"></span>
      </button>
    </div>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-test="tpl-notice">{{ notice }}</div>

    <div class="split" v-if="current && store && def">
      <div class="card stack">
        <div class="row between">
          <h2>{{ t('ch.' + channel) }}</h2>
          <span><span class="tag ok">{{ t('in_use') }}: {{ t('ly.' + layoutIn(current.published)) }}</span>
            <span v-if="current.draft" class="tag warn" style="margin-inline-start:6px" data-test="has-draft">{{ t('has_draft') }}</span></span>
        </div>
        <div>
          <div class="small muted" style="margin-bottom:6px">{{ t('layout') }}</div>
          <label v-for="l in layouts" :key="l" class="lay" :class="{ on: form.layout === l }">
            <input type="radio" name="layout" :value="l" v-model="form.layout" />
            <span><b>{{ t('ly.' + l) }}</b><br /><span class="small muted">{{ t('ly.' + l + '.d') }}</span></span>
          </label>
        </div>
        <div>
          <div class="small muted" style="margin-bottom:6px">{{ t('th.scheme') }}</div>
          <div class="row wrap" style="gap:8px">
            <label v-for="p in def.presets" :key="p.key" class="swatch" :class="{ on: form.preset === p.key }" :data-preset="p.key">
              <input type="radio" name="preset" :value="p.key" v-model="form.preset" />
              <i :style="{ background: String(p.tokens.brand ?? '') }"></i>{{ t('th.preset.' + p.key) }}
            </label>
          </div>
        </div>
        <p class="small muted" style="margin:0" data-test="pics-moved">{{ t('th.pics_moved') }}
          <router-link :to="{ path: '/merchant/settings', hash: '#set-pictures' }">{{ t('th.pics_go') }} ›</router-link></p>
        <div class="row wrap" style="gap:8px">
          <button class="btn" :disabled="busy || !dirty" data-test="save-draft" @click="save">{{ t('save_draft') }}</button>
          <button class="btn primary" :disabled="busy || (!dirty && !current.draft)" data-test="publish-tpl" @click="publish">{{ t('publish_tpl') }}</button>
          <button class="btn link" v-if="current.draft" :disabled="busy" @click="discard">{{ t('discard') }}</button>
        </div>
        <div class="small muted">{{ t('preview_hint') }}</div>
      </div>

      <div>
        <div class="small muted" style="margin-bottom:6px">{{ t('preview') }}</div>
        <div class="device" :class="channel" :style="brandVars(presetOf(form.preset)?.tokens.brand)" data-test="preview">
          <div class="topbar row between">
            <h1 class="row" style="gap:8px"><img v-if="store.logo" :src="store.logo" alt="" class="logo" />
              {{ pick(store.branch.name, store.branch.name_en) }}<span v-if="channel !== 'delivery'"> · {{ t('table') }} {{ t('preview_table') }}</span></h1>
          </div>
          <img v-if="store.cover" :src="store.cover" alt="" class="cover" :style="channel === 'delivery' ? { height: 'auto', aspectRatio: '16 / 9' } : undefined" />
          <MenuList :categories="store.categories" :currency="store.branch.currency" :layout="form.layout"
            :can-order="it => !it.sold_out" :qty-of="() => 0" />
          <div class="pbar"><span class="btn">{{ t('cart') }} · 2</span><span class="grow right bold">{{ money(23800, store.branch.currency) }}</span>
            <span class="btn primary">{{ channel === 'delivery' ? t('checkout') : t('send_to_kitchen') }}</span></div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.split { display: grid; grid-template-columns: minmax(300px, 420px) minmax(0, 1fr); gap: 18px; align-items: start; }
@media (max-width: 900px) { .split { grid-template-columns: minmax(0, 1fr); } }
.lay { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 10px; margin-bottom: 8px; cursor: pointer; }
.lay.on { border-color: var(--brand); background: var(--brand-soft); }
.swatch { display: inline-flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 999px; padding: 6px 12px 6px 8px; cursor: pointer; }
.swatch.on { border-color: var(--ink); box-shadow: 0 0 0 1px var(--ink); }
.swatch input { position: absolute; opacity: 0; pointer-events: none; }
.swatch i { width: 18px; height: 18px; border-radius: 50%; display: inline-block; }
.dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: var(--warn); margin-inline-start: 6px; }
.device { border: 8px solid #1f2328; border-radius: 22px; overflow: auto; background: var(--bg); width: 390px; max-width: 100%; height: 640px; position: relative; }
.device.ipad { width: 100%; max-width: 900px; height: 600px; }
.pbar { position: sticky; bottom: 0; display: flex; align-items: center; gap: 10px; padding: 10px 14px; background: #fff; border-top: 1px solid var(--line); pointer-events: none; z-index: 20; }
</style>
