<script setup lang="ts">
// 关注礼 on the store's page of followers (docs/FOLLOW_DESIGN.md GS77, GS79,
// mockup 08): the coupon a new follower gets, once a lifetime a brand. Read
// by whoever sees the followers; set by whoever may set the store's offers.
// The coupon is one of the store's: it is also listed, and may be paused or
// ended, with its coupons.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { couponTitle } from '../../coupons'
import { money, t, toMajor, toMinor } from '../../i18n'
import { can } from '../../session'
import { followGift, saveFollowGift, type FollowGift } from '../../storeFans'

const props = defineProps<{ bid: number; brand: number }>()
const KINDS: FollowGift['kind'][] = ['store_free', 'store_threshold', 'store_delivery']
const gift = ref<FollowGift | null>(null), editing = ref(false), busy = ref(false), error = ref(''), note = ref('')
const f = reactive({ kind: 'store_free' as FollowGift['kind'], value: 10 as number | string, threshold: 0 as number | string,
  days: 7 as number | string, day: '' as number | string, total: '' as number | string })
async function load() {
  error.value = ''
  try { gift.value = await followGift(props.bid, props.brand) } catch (e) { error.value = (e as Error).message }
}
onMounted(load)
watch(() => props.brand, () => { editing.value = false; note.value = ''; error.value = ''; gift.value = null; void load() })
const maySet = computed(() => can('promo'))
const cur = computed(() => gift.value?.currency ?? '')

function edit() {
  const g = gift.value
  if (!g) return
  Object.assign(f, { kind: g.kind, value: toMajor(g.value), threshold: toMajor(g.threshold), days: g.valid_days, day: g.day ?? '', total: g.total ?? '' })
  editing.value = true; note.value = ''; error.value = ''
}
// what the form would give, as the customer reads it
const drawn = computed(() => ({ kind: f.kind, value: toMinor(f.value), threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold) }))
async function send(on: boolean) {
  const g = gift.value
  if (!g || busy.value) return
  busy.value = true; error.value = ''; note.value = ''
  try {
    gift.value = await saveFollowGift(props.bid, on
      ? { brand_id: g.brand_id, on, ...drawn.value, valid_days: Number(f.days), day: f.day === '' ? null : Number(f.day), total: f.total === '' ? null : Number(f.total) }
      : { brand_id: g.brand_id, on, kind: g.kind, value: g.value, threshold: g.threshold, valid_days: g.valid_days, day: g.day, total: g.total })
    editing.value = false
    note.value = t(on ? 'fo.sm.g.saved' : 'fo.sm.g.off_done')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<template>
  <!-- it could not be read: said, with a way to try again (review bea0966 F30a-19) -->
  <section v-if="!gift && error" class="ox-panel fg" data-testid="fans-gift-failed">
    <div class="ox-panel-h"><h2>{{ t('fo.sm.g.title') }}</h2></div>
    <div class="banner bad" role="alert">{{ error }}</div>
    <button type="button" class="btn small" data-testid="fans-gift-again" @click="load">{{ t('retry') }}</button>
  </section>
  <section v-if="gift?.sells" class="ox-panel fg" data-testid="fans-gift" data-help="fans-gift" :data-on="gift.on">
    <div class="ox-panel-h">
      <h2>{{ t('fo.sm.g.title') }} <span class="tag" :class="{ ok: gift.on }" data-testid="fans-gift-state">{{ t(gift.on ? 'fo.sm.g.on' : 'fo.sm.g.off') }}</span></h2>
      <span class="grow"></span>
      <template v-if="maySet && !editing">
        <button type="button" class="btn small" :class="{ primary: !gift.on }" data-testid="fans-gift-edit" @click="edit">{{ t(gift.on ? 'fo.sm.g.edit' : 'fo.sm.g.set') }}</button>
        <button v-if="gift.on" type="button" class="btn small" :disabled="busy" data-testid="fans-gift-off" @click="send(false)">{{ t('fo.sm.g.turn_off') }}</button>
      </template>
    </div>
    <div v-if="error" class="banner bad" data-testid="fans-gift-error">{{ error }}</div>
    <form v-if="editing" class="fg-form" data-testid="fans-gift-form" @submit.prevent="send(true)">
      <label class="field"><span>{{ t('cr.kind') }}</span>
        <select v-model="f.kind" data-testid="fans-gift-kind"><option v-for="k in KINDS" :key="k" :value="k">{{ t('cr.k.' + k) }}</option></select></label>
      <label class="field"><span>{{ t('cr.value') }}</span><input v-model="f.value" type="number" min="0" step="0.01" required data-testid="fans-gift-value" />
        <small v-if="f.kind === 'store_delivery'" class="muted">{{ t('cr.value_fee_h') }}</small></label>
      <label v-if="f.kind !== 'store_free'" class="field"><span>{{ t('cr.threshold') }}</span><input v-model="f.threshold" type="number" min="0" step="0.01" data-testid="fans-gift-threshold" /></label>
      <label class="field"><span>{{ t('cb.days') }}</span><input v-model="f.days" type="number" min="1" max="90" required data-testid="fans-gift-days" /></label>
      <label class="field"><span>{{ t('fo.sm.g.f_day') }}</span><input v-model="f.day" type="number" min="1" max="10000" :placeholder="t('fo.sm.g.f_blank')" data-testid="fans-gift-day" /></label>
      <label class="field"><span>{{ t('fo.sm.g.f_total') }}</span><input v-model="f.total" type="number" min="1" max="100000" :placeholder="t('fo.sm.g.f_blank')" data-testid="fans-gift-total" /></label>
      <p class="small muted full" data-testid="fans-gift-preview">{{ t('cr.preview') }}：{{ couponTitle(drawn, cur) }}</p>
      <p class="small muted full">{{ t('fo.sm.g.cost') }}</p>
      <div class="row full fg-end"><button class="btn primary" :disabled="busy" data-testid="fans-gift-save">{{ t(gift.on ? 'save' : 'fo.sm.g.save_on') }}</button>
        <button type="button" class="btn" @click="editing = false">{{ t('cancel') }}</button></div>
    </form>
    <template v-else>
      <p class="fg-p">{{ t('fo.sm.g.what') }}</p>
      <template v-if="gift.on">
        <p class="fg-p" data-testid="fans-gift-line"><b>{{ t('fo.sm.g.line', { c: couponTitle(gift, cur), n: gift.valid_days }) }}</b></p>
        <p class="fg-p sub" data-testid="fans-gift-limits">{{ gift.day ? t('fo.sm.g.day', { n: gift.day, m: gift.today }) : t('fo.sm.g.day_none', { m: gift.today }) }} ·
          {{ gift.total ? t('fo.sm.g.total', { n: gift.total }) : t('fo.sm.g.total_none') }}</p>
      </template>
      <p v-if="gift.given" class="fg-p sub" data-testid="fans-gift-stats">{{ t('fo.sm.g.stats', { g: gift.given, u: gift.used, m: money(gift.spent, cur) }) }}</p>
      <p v-if="!maySet" class="fg-p sub" data-testid="fans-gift-no-right">{{ t('fo.sm.g.no_right') }}</p>
      <p v-if="note" class="fg-p ok" data-testid="fans-gift-note">{{ note }}</p>
    </template>
  </section>
</template>

<style scoped>
.fg-p { margin: 0 0 6px; font-size: 14px; color: #3b1f14; }
.fg-p:last-child { margin-bottom: 0; }
.fg-p.sub { color: #6f5a4b; font-size: 13px; }
.fg-p.ok { color: #18794e; }
.fg-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 0 12px; }
.fg-form .full { grid-column: 1 / -1; margin: 0 0 8px; }
.fg-end { gap: 8px; margin-bottom: 0; }
</style>
