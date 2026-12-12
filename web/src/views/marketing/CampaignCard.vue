<script setup lang="ts">
// One top-up offer and its tiers, as the store's marketing page and the head
// office's offers page show it (docs/STORED_VALUE_DESIGN.md §4.3,
// docs/CHAIN_DESIGN.md §24.18). The buttons are the page's (the slot).
import { money, t } from '../../i18n'
import { dayOf } from '../staff/time'
import { bonusRate, tierCoupon, tierLimits, type StoredCampaign } from '../../stored'

const props = defineProps<{ campaign: StoredCampaign; currency: string; timezone: string; send?: boolean }>()
const emit = defineEmits<{ (e: 'send', tierID: number): void }>()
const m = (v: number) => money(v, props.currency)
const period = (c: StoredCampaign) => !c.starts_at && !c.ends_at ? t('sv.m.always')
  : t('sv.m.period', { from: c.starts_at ? dayOf(c.starts_at, props.timezone) : '…', to: c.ends_at ? dayOf(c.ends_at, props.timezone) : '…' })
const stateCls: Record<string, string> = { running: 'ok', upcoming: 'gold', ended: 'off', paused: 'off' }
</script>

<template>
  <div class="camp" data-testid="mk-campaign" :data-id="campaign.id">
    <div class="camp-h">
      <b class="nm">{{ campaign.name }}</b>
      <span class="tag" :class="stateCls[campaign.state]" data-testid="mk-state">{{ t('sv.st.' + campaign.state) }}</span>
      <span class="small muted grow">{{ period(campaign) }}</span>
      <slot />
    </div>
    <div class="tiers">
      <div v-for="x in campaign.tiers" :key="x.id" class="tier" data-testid="mk-tier">
        <span v-if="x.label" class="hot">{{ x.label }}</span>
        <div class="pay">{{ t('sv.t.pay', { amt: '' }) }}<b>{{ m(x.pay) }}</b></div>
        <div class="give">{{ t('sv.t.give', { amt: m(x.bonus) }) }} <small v-if="bonusRate(x)">{{ t('sv.t.rate', { pct: bonusRate(x) }) }}</small></div>
        <div v-if="x.coupon_qty" class="cp">{{ tierCoupon(x, currency) }}</div>
        <div v-if="tierLimits(x).length" class="lim">{{ tierLimits(x).join(' · ') }}</div>
        <button v-if="send && campaign.state === 'running'" type="button" class="btn small tier-send" data-testid="mk-tier-send" @click="emit('send', x.id)">{{ t('sd.send_to') }}</button>
      </div>
      <div v-if="campaign.custom_ok" class="tier other"><div class="pay">{{ t('sv.t.custom', { min: m(campaign.custom_min) }) }}</div></div>
    </div>
    <div class="small muted" data-testid="mk-stats">{{ t('sv.m.stats', { n: campaign.count, paid: m(campaign.paid), given: m(campaign.given) }) }}</div>
  </div>
</template>

<style scoped>
.camp { border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; display: grid; gap: 10px; background: #fff; margin-bottom: 12px; }
.camp-h { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.camp-h .nm { font-size: 15px; }
.tag.ok { background: #e3f4ea; color: #18794e; } .tag.gold { background: #fbe7b3; color: #7a3e00; } .tag.off { background: #eee; color: #666; }
.tiers { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 10px; }
.tier { position: relative; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; background: #fffaf2; }
.tier .pay { font-size: 13px; color: var(--muted); } .tier .pay b { font-size: 19px; color: #2f1810; margin-inline-start: 2px; }
.tier .give { color: var(--brand, #a02c20); font-weight: 700; margin-top: 2px; } .tier .give small { font-weight: 600; color: #b45309; }
.tier .cp { font-size: 12px; color: #7a3e00; margin-top: 4px; }
.tier .lim { font-size: 12px; color: var(--muted); margin-top: 4px; }
.tier .hot { position: absolute; top: -9px; inset-inline-end: 8px; background: #f4cf73; color: #5a3200; font-size: 11px; font-weight: 700; border-radius: 6px; padding: 0 6px; }
.tier.other { display: grid; place-items: center; border-style: dashed; }
.tier .tier-send { margin-top: 8px; }
</style>
