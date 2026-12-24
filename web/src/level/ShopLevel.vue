<script setup lang="ts">
// A customer's level on the platform as a store sees it
// (docs/USER_LEVEL_DESIGN.md §10): "平台等级 Lv6" on an order's customer, on
// the member with a registered number and in the title of a conversation.
// The level and nothing else: never their growth, nor what they spent at
// other stores. Nothing (lv 0 or none) when levels are not shown or the
// customer keeps theirs to themselves.
import { extend, t } from '../i18n'
import LevelBadge from './LevelBadge.vue'

extend({
  'lv.shop': ['平台等级', 'Platform level'],
  'lv.shop_hint': ['这位顾客在平台上的用户等级，按最近一年在全平台的消费和参与算。这里只显示等级，看不到顾客在别的店的消费。',
    'This customer’s level on the platform, from what they ordered and did across it in the last year. Only the level shows here: never what they spent at other stores.'],
})

defineProps<{ lv?: number }>()
</script>

<template>
  <span v-if="lv && lv > 0" class="shlv" :title="t('lv.shop_hint')" data-testid="shop-lv" :data-lv="lv"><small>{{ t('lv.shop') }}</small><LevelBadge :lv="lv" /></span>
</template>

<style scoped>
.shlv { display: inline-flex; align-items: center; gap: 4px; flex: none; white-space: nowrap; vertical-align: middle; cursor: help; }
.shlv small { font-size: 11px; font-weight: 400; color: #7a6a5c; }
</style>
