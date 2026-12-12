<script setup lang="ts">
// The coupons a store lets customers claim, as a row of small tickets on its
// page (docs/COUPON_DESIGN.md §3.5). Claiming needs an account.
import { storePath } from '../site'
import { nextTick, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../api'
import { chainPlace, couponName, couponStub } from '../coupons'
import { money, t } from '../i18n'
import { loadCustomer, loginRoute } from '../customer'
import { copyCard } from '../cardClip'
import type { ClaimableCoupon } from '../types'

const props = defineProps<{ slug: string; currency: string; store?: string }>()
const router = useRouter()
const list = ref<ClaimableCoupon[]>([])
const note = ref(''), busy = ref(0)
async function load() {
  try { list.value = (await get<{ coupons: ClaimableCoupon[] }>(`/stores/${props.slug}/coupons`)).coupons } catch { list.value = [] }
}
// ?coupon=<id>: the coupon a copied card leads to, lit up (docs/CARD_MESSAGE_DESIGN.md §6.6.2)
const lit = Number(useRoute().query.coupon) || 0
onMounted(async () => {
  await load()
  if (lit && list.value.some(c => c.id === lit)) void nextTick(() => document.querySelector(`[data-claim-id="${lit}"]`)?.scrollIntoView({ block: 'nearest', inline: 'center', behavior: 'smooth' }))
})
// "copy card": this claim, which whoever opens it can claim for themselves
function copy(c: ClaimableCoupon) {
  const words = c.threshold > 0 ? t('cm.coupon_threshold', { min: money(c.threshold, props.currency), off: money(c.value, props.currency) })
    : c.kind === 'store_delivery' ? couponName(c) : t('cm.coupon_off', { off: money(c.value, props.currency) })
  void copyCard({ card: { k: 'coupon', id: c.id }, name: words, store: props.store || undefined, slug: props.slug },
    props.store ? t('cc.coupon', { store: props.store, words }) : words)
}
async function claim(c: ClaimableCoupon) {
  if (!(await loadCustomer())) { router.push(loginRoute(storePath(props.slug), props.slug)); return }
  busy.value = c.id; note.value = ''
  try { await post(`/stores/${props.slug}/coupons/${c.id}/claim`); note.value = t('cb.got') } catch (e) { note.value = (e as Error).message }
  finally { busy.value = 0; await load() }
}
</script>

<template>
  <div v-if="list.length" class="scp" data-testid="store-coupons">
    <div class="scp-list">
      <div v-for="c in list" :key="c.id" class="scp-c" :class="{ done: c.claimed || c.gone, lit: lit === c.id }" data-testid="store-coupon" :data-claim-id="c.id">
        <button type="button" class="cc" :aria-label="t('cc.copy')" :title="t('cc.copy')" data-testid="claim-copy-card" @click="copy(c)">
          <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><rect x="8" y="8" width="12" height="12" rx="2.500" /><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2" /></svg></button>
        <span class="amt"><b>{{ couponStub(c, currency)[0] }}</b><small>{{ couponStub(c, currency)[1] }}</small></span>
        <span class="nm"><span>{{ couponName(c) }}</span><em v-if="c.chain" class="chain" :title="t('cp.chain_usable', { place: chainPlace(c) })" data-testid="claim-chain">{{ t('cp.chain_usable', { place: chainPlace(c) }) }}</em></span>
        <button type="button" :disabled="c.claimed || c.gone || busy === c.id" data-testid="claim-btn" @click="claim(c)">
          {{ c.claimed ? t('cb.claimed') : c.gone ? t('cb.gone') : t('cb.claim') }}</button>
      </div>
    </div>
    <div v-if="note" class="small scp-note" data-testid="claim-note">{{ note }}</div>
  </div>
</template>

<style scoped>
.scp { margin-top: 8px; }
.scp-list { display: flex; gap: 8px; overflow-x: auto; padding-bottom: 2px; scrollbar-width: none; }
.scp-c { position: relative; flex: none; display: flex; align-items: center; gap: 8px; border: 1px solid #f0c9a8; background: #fff6ee; border-radius: 8px; padding: 5px 6px 5px 10px; max-width: 260px; }
.scp-c .amt { display: flex; flex-direction: column; line-height: 1.1; color: #b8392a; }
.scp-c .amt b { font-size: 16px; } .scp-c .amt small { font-size: 11px; }
.scp-c .nm { font-size: 12px; color: #7b6657; max-width: 110px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.scp-c button { border: 0; border-radius: 6px; background: #b8392a; color: #fff; font: inherit; font-size: 12.5px; font-weight: 600; padding: 4px 10px; cursor: pointer; white-space: nowrap; }
.scp-c.done { opacity: .65; } .scp-c button:disabled { background: #c9b8a8; cursor: default; }
.scp-note { color: #18794e; margin-top: 4px; }
.scp-c .nm { display: flex; flex-direction: column; }
.scp-c .nm > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.scp-c .nm .chain { font-style: normal; font-size: 10.5px; color: #8a5a00; }
.scp-list { padding-top: 6px; }
.scp-c .cc { position: absolute; top: -6px; inset-inline-end: -4px; width: 20px; height: 20px; padding: 0; border-radius: 50%; border: 1px solid #b8392a; background: #fff; color: #b8392a; display: grid; place-items: center; }
.scp-c.done .cc { opacity: 1; }
.scp-c.lit { box-shadow: 0 0 0 2px #e0b866; }
.scp-list { padding-inline-end: 4px; }
</style>
