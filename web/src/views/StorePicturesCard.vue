<script lang="ts">
// the texts are needed before the card is drawn: the settings page lists the card by its title
import { extend } from '../i18n'
extend({
  'spic.title': ['店铺头像和封面', 'Logo and cover'],
  'spic.hint': ['商城、订单、消息和店铺页都用这两张图，换模板也不会变。', 'Used in the marketplace, orders, messages and on your page. Changing templates keeps them.'],
})
</script>

<script setup lang="ts">
// 店铺头像和封面 (docs/STORE_THEME_DESIGN.md Q5): the store's picture and its
// cover are part of the store's details, not of a template, so changing
// templates never loses them. The marketplace, orders, messages, the queue
// screen and the store's page all show them.
import { computed, reactive, ref, watch } from 'vue'
import { put } from '../api'
import { t } from '../i18n'
import ImageUpload from './ImageUpload.vue'

interface Pictures { logo_url: string; cover_url: string }
const props = defineProps<{ branchId: number; logo: string; cover: string }>()
const emit = defineEmits<{ saved: [p: Pictures] }>()
const f = reactive<Pictures>({ logo_url: props.logo, cover_url: props.cover })
const was = reactive<Pictures>({ logo_url: props.logo, cover_url: props.cover })
watch(() => [props.logo, props.cover], ([logo, cover]) => {
  Object.assign(f, { logo_url: logo, cover_url: cover }); Object.assign(was, { logo_url: logo, cover_url: cover })
})
const dirty = computed(() => f.logo_url !== was.logo_url || f.cover_url !== was.cover_url)
const error = ref(''), saved = ref(false), busy = ref(false)

async function save() {
  busy.value = true; error.value = ''; saved.value = false
  try {
    const sent = { ...f }
    const p = await put<Pictures>(`/merchant/branches/${props.branchId}/pictures`, sent)
    // a picture chosen while the save was on its way stays chosen and still
    // waits to be saved: the answer is what is kept, not what the form now
    // holds (review 21f1e0c F12-19)
    for (const k of ['logo_url', 'cover_url'] as const) if (f[k] === sent[k]) f[k] = p[k]
    Object.assign(was, p)
    saved.value = true
    emit('saved', p)
  } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <form class="ox-panel stack" data-testid="store-pictures" @submit.prevent="save">
    <h2>{{ t('spic.title') }}</h2>
    <p class="muted small" style="margin:0">{{ t('spic.hint') }}</p>
    <div class="spic-grid">
      <ImageUpload v-model="f.logo_url" :base="`/merchant/branches/${branchId}`" :ratio="1" :width="400" :label="t('im.logo')" testid="store-logo" data-guide="pic-logo" />
      <ImageUpload v-model="f.cover_url" :base="`/merchant/branches/${branchId}`" :ratio="16 / 9" :width="1280" :label="t('im.cover')" :hint="t('im.cover_hint')" testid="store-cover" data-guide="pic-cover" />
    </div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div class="row" style="gap:10px;align-items:center">
      <button class="btn primary" :disabled="busy || !dirty" data-testid="pictures-save" data-guide="pic-save">{{ t('save') }}</button>
      <span v-if="saved && !dirty" class="tag ok" data-testid="pictures-saved">{{ t('saved') }}</span>
    </div>
  </form>
</template>

<style scoped>
.spic-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; align-items: start; }
@media (max-width: 700px) { .spic-grid { grid-template-columns: 1fr; } }
</style>
