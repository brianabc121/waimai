<script setup lang="ts">
// The badge of a store's own account (docs/IM_UX_DESIGN.md §5.2): its
// conversations, its staff in a group, its posts and comments. Like the
// platform's "官方" (OfficialBadge.vue) it goes by who the account is, never
// by a name or a picture, so a customer who calls themselves after a store
// does not get it.
import { extend, t } from '../../i18n'

extend({
  'ix.merchant': ['商家', 'Merchant'],
  'ix.merchant_hint': ['在河马点餐开店的商家账户。顾客的名字或头像改得再像，也不会有这个标识。', 'A business with a store on Hippo Order. No customer can have this badge, whatever their name or picture.'],
})
</script>

<template>
  <span class="merb" :title="t('ix.merchant_hint')" data-testid="merchant-badge">
    <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 9.5 5.6 4h12.8L20 9.5" /><path d="M4 9.5a2.7 2.7 0 0 0 5.3 0 2.7 2.7 0 0 0 5.4 0 2.7 2.7 0 0 0 5.3 0" /><path d="M5.5 12v8h13v-8" /><path d="M10 20v-4.5h4V20" /></svg>{{ t('ix.merchant') }}
  </span>
</template>

<style scoped>
.merb { display: inline-flex; align-items: center; gap: 2px; flex: none; height: 17px; padding: 0 5px 0 3px; border-radius: 5px;
  background: #fbeecb; color: #8a3414; border: 1px solid #e3c06a; box-sizing: border-box; font-size: 11px; font-weight: 700; line-height: 1;
  letter-spacing: .5px; white-space: nowrap; vertical-align: 2px; cursor: help; font-style: normal; }
.merb svg { color: #b0701a; flex: none; }
</style>
