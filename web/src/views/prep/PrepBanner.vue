<script setup lang="ts">
// The bar on top of every page of the back office while the store gets ready
// (docs/MERCHANT_SIGNUP_DESIGN.md §6.1). The owner can try an order with the
// link only they get, and open the store; everyone else is only told.
import '../signup/signupStrings'
import QRCode from 'qrcode'
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { loadPrep, newTryLink, openStore, prep } from '../../prep'
import { tryLink } from '../../tryMode'

const props = defineProps<{ branch: number; owner: boolean }>()

watch(() => props.branch, b => { if (b) void loadPrep(b) }, { immediate: true })
const info = computed(() => prep.branch === props.branch ? prep.info : null)

// ---- try an order ----
const trying = ref(false), qr = ref(''), copied = ref(false), error = ref(''), busy = ref(false)
const link = computed(() => info.value?.try_token ? tryLink(info.value) : '')
watch([trying, link], async ([on, u]) => { qr.value = on && u ? await QRCode.toDataURL(u, { width: 360, margin: 1 }).catch(() => '') : '' })
async function copy() {
  try { await navigator.clipboard.writeText(link.value); copied.value = true; setTimeout(() => { copied.value = false }, 2000) } catch { /* the link is on the page */ }
}
async function another() {
  busy.value = true; error.value = ''
  try { await newTryLink(props.branch) } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- open the store ----
const opening = ref(false), mall = ref(true), opened = ref(false)
async function open() {
  busy.value = true; error.value = ''
  try {
    await openStore(props.branch, !!info.value?.sells && mall.value)
    opening.value = false; opened.value = true
    window.dispatchEvent(new CustomEvent('store-opened'))
    setTimeout(() => { opened.value = false }, 6000)
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
function close() { trying.value = false; opening.value = false; error.value = '' }
</script>

<template>
  <div v-if="info?.preparing" class="prepbar no-print" data-testid="prep-banner">
    <span class="grow">{{ owner ? t('op.banner') : t('op.banner_staff') }}</span>
    <template v-if="owner">
      <button class="btn small" data-testid="prep-try" @click="trying = true">{{ t('op.try') }}</button>
      <button class="btn small primary" data-testid="prep-open" @click="opening = true">{{ t('op.open') }}</button>
    </template>
  </div>
  <div v-else-if="opened" class="banner ok no-print" style="border-radius:0" data-testid="prep-opened">{{ t('op.opened') }}</div>

  <template v-if="trying || opening">
    <div class="prep-mask" @click="close"></div>
    <div v-if="trying" class="prep-box card stack" data-testid="prep-try-dialog">
      <h2>{{ t('op.try_title') }}</h2>
      <p class="muted small">{{ t('op.try_hint') }}</p>
      <img v-if="qr" :src="qr" alt="" class="prep-qr" />
      <a :href="link" target="_blank" rel="noopener" class="prep-link" data-testid="prep-link">{{ link }}</a>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <button class="btn primary" data-testid="prep-copy" @click="copy">{{ copied ? t('op.copied') : t('op.copy') }}</button>
        <button class="btn" :disabled="busy || !info?.try_left" data-testid="prep-new-link" @click="another">{{ t('op.new_link') }}</button>
        <span class="small muted">{{ t('op.new_left', { n: info?.try_left ?? 0 }) }}</span>
      </div>
      <p class="small muted" style="margin:0">{{ t('op.link_note') }}</p>
      <div class="row" style="justify-content:flex-end"><button class="btn" @click="close">{{ t('close') }}</button></div>
    </div>
    <div v-else class="prep-box card stack" data-testid="prep-open-dialog">
      <h2>{{ t('op.open_title') }}</h2>
      <p class="muted small">{{ t('op.open_hint') }}</p>
      <label v-if="info?.sells" class="prep-mall"><input v-model="mall" type="checkbox" data-testid="prep-mall" />
        <span><b>{{ t('op.mall') }}</b><small>{{ t('op.mall_hint') }}</small></span></label>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="row" style="justify-content:flex-end;gap:8px">
        <button class="btn" @click="close">{{ t('cancel') }}</button>
        <button class="btn primary" :disabled="busy" data-testid="prep-confirm" @click="open">{{ t('op.confirm') }}</button>
      </div>
    </div>
  </template>
</template>

<style scoped>
.prepbar { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; background: var(--warn-soft); color: var(--warn); padding: 8px 16px; font-size: 14px; border-bottom: 1px solid #f3dfa8; }
.prepbar .grow { min-width: 200px; }
.prep-mask { position: fixed; inset: 0; background: rgba(0, 0, 0, .35); z-index: 40; }
.prep-box { position: fixed; left: 50%; top: 8vh; transform: translateX(-50%); width: min(440px, calc(100vw - 32px)); max-height: 84vh; overflow-y: auto; z-index: 41; }
.prep-box h2 { margin: 0; font-size: 17px; }
.prep-box p { margin: 0; line-height: 1.6; }
.prep-qr { display: block; width: 200px; height: 200px; margin: 0 auto; }
.prep-link { display: block; font-size: 13px; word-break: break-all; color: var(--info); }
.prep-mall { display: flex; gap: 10px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; cursor: pointer; }
.prep-mall input { margin-top: 3px; }
.prep-mall span { display: grid; gap: 2px; }
.prep-mall small { color: var(--muted); font-size: 12.5px; }
</style>
