<script setup lang="ts">
// "Why you see this ad" (docs/MALL_ADS_DESIGN.md TG9): where the store paid
// to be (stores nearby, a search word, in-store services), how ads are
// ranked and what they are not; and reporting the ad (§11, §18.6 point 2),
// from the card's own token, signed in or not. A sheet from the bottom on
// a phone, a box in the middle from a tablet up. StoreCard and the
// in-store services list.
import { computed, ref } from 'vue'
import { ApiError, post } from '../../api'
import { t } from '../../i18n'
import { deviceID } from '../../postStats'
import { TG_REPORT_REASONS } from '../../tg'
import '../../tgAd'

const props = defineProps<{ ad: { kind?: string; term?: string; token?: string } }>()
const emit = defineEmits<{ (e: 'close'): void }>()
const lines = computed(() => {
  const k = props.ad.kind
  if (k === 'search') return [t('tg.ad.why_search', { w: props.ad.term ?? '' }), t('tg.ad.why_2_search'), t('tg.ad.why_3_search'), t('tg.ad.why_4')]
  if (k === 'services') return [t('tg.ad.why_services'), t('tg.ad.why_2_services'), t('tg.ad.why_3_services'), t('tg.ad.why_4')]
  return [t('tg.ad.why_1'), t('tg.ad.why_2'), t('tg.ad.why_3'), t('tg.ad.why_4')]
})

const reporting = ref(false), sent = ref(false), busy = ref(false)
const reason = ref(''), detail = ref(''), error = ref('')
async function send() {
  if (busy.value) return
  if (!reason.value) { error.value = t('tg.ad.rp.pick'); return }
  busy.value = true; error.value = ''
  try {
    await post('/mall/tg/report', { token: props.ad.token, device: deviceID(), reason: reason.value, detail: detail.value.trim() })
    sent.value = true
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'TG_REPORTED' ? t('tg.e.TG_REPORTED') : code === 'VALIDATION' ? t('tg.ad.rp.old') : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <Teleport to="body">
    <div class="adwhy" role="dialog" aria-modal="true" :aria-label="t('tg.ad.why')" data-testid="mall-ad-why" @click.self="emit('close')">
      <div class="sheet">
        <template v-if="!reporting">
          <h4>{{ t('tg.ad.why') }}</h4>
          <ul><li v-for="(l, i) in lines" :key="i">{{ l }}</li></ul>
          <button class="ok" data-testid="mall-ad-why-ok" @click="emit('close')">{{ t('tg.ad.ok') }}</button>
          <button v-if="ad.token" class="link" data-testid="mall-ad-report" @click="reporting = true">{{ t('tg.ad.report') }}</button>
        </template>
        <template v-else-if="sent">
          <h4>{{ t('tg.ad.report') }}</h4>
          <p class="said" data-testid="mall-ad-report-sent">{{ t('tg.ad.rp.thanks') }}</p>
          <button class="ok" @click="emit('close')">{{ t('tg.ad.ok') }}</button>
        </template>
        <form v-else data-testid="mall-ad-report-form" @submit.prevent="send">
          <h4>{{ t('tg.ad.rp.title') }}</h4>
          <label v-for="r in TG_REPORT_REASONS" :key="r" class="pick"><input v-model="reason" type="radio" name="tg-report" :value="r" :data-testid="'mall-ad-report-' + r" /> {{ t('tg.ad.rp.' + r) }}</label>
          <textarea v-model="detail" maxlength="500" rows="3" :placeholder="t('tg.ad.rp.detail')" data-testid="mall-ad-report-detail"></textarea>
          <p v-if="error" class="err" data-testid="mall-ad-report-error">{{ error }}</p>
          <button class="ok" :disabled="busy" data-testid="mall-ad-report-send">{{ t('tg.ad.rp.send') }}</button>
          <button type="button" class="link" @click="reporting = false; error = ''">{{ t('tg.ad.rp.back') }}</button>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.adwhy { position: fixed; inset: 0; z-index: 90; background: rgba(40, 20, 10, .45); display: flex; align-items: flex-end; justify-content: center; }
.adwhy .sheet { width: 100%; max-width: 520px; background: var(--paper, #fffaf3); color: var(--ink, #3b1f14); border-radius: 18px 18px 0 0; padding: 18px 20px calc(16px + env(safe-area-inset-bottom)); }
.adwhy h4 { font-size: 17px; font-weight: 800; margin: 0 0 8px; }
.adwhy ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 6px; font-size: 14px; line-height: 1.55; color: #5b4636; }
.adwhy .ok { margin-top: 14px; width: 100%; height: 44px; border: 0; border-radius: 22px; background: var(--red, #9a2a1c); color: #fff; font-size: 15px; font-weight: 700; cursor: pointer; }
.adwhy .ok:disabled { opacity: .6; }
.adwhy .link { display: block; margin: 10px auto 0; border: 0; background: none; color: #8a6a55; font-size: 13px; text-decoration: underline; cursor: pointer; padding: 4px; }
.adwhy .pick { display: flex; gap: 8px; align-items: center; font-size: 14px; color: #4a3428; padding: 7px 0; border-bottom: 1px solid #efe3d4; cursor: pointer; }
.adwhy textarea { width: 100%; margin-top: 10px; border: 1px solid #e2d3c1; border-radius: 10px; padding: 8px 10px; font: inherit; font-size: 14px; resize: vertical; background: #fff; }
.adwhy .err { margin: 8px 0 0; color: #a3261a; font-size: 13px; }
.adwhy .said { margin: 0; font-size: 14px; line-height: 1.6; color: #5b4636; }
@media (min-width: 768px) { .adwhy { align-items: center; } .adwhy .sheet { border-radius: 16px; padding-bottom: 18px; } }
</style>
