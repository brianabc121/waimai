<script setup lang="ts">
// Which conversations the platform's "all conversations" page shows
// (docs/RIDER_CHAT_DESIGN.md §7.2): customers and stores, customers and
// riders, or platform support.
import { extend, t } from '../../i18n'

defineProps<{ here: 'store' | 'rider' }>()
extend({
  'ax.k_store': ['顾客和商家', 'Customers and stores'], 'ax.k_rider': ['骑手会话', 'Rider chats'], 'ax.k_support': ['平台客服', 'Support'],
})
</script>

<template>
  <nav class="ax-kinds" data-testid="ax-kinds">
    <router-link to="/admin/chats" :class="{ on: here === 'store' }" data-testid="ax-k-store">{{ t('ax.k_store') }}</router-link>
    <router-link to="/admin/rider-chats" :class="{ on: here === 'rider' }" data-testid="ax-k-rider">{{ t('ax.k_rider') }}</router-link>
    <router-link to="/admin/support" data-testid="ax-k-support">{{ t('ax.k_support') }}</router-link>
  </nav>
</template>
