<script setup lang="ts">
// The line after "copy card" (docs/CARD_MESSAGE_DESIGN.md §6.6.2): where to
// paste it, gone after three seconds.
import { clip } from '../../cardClip'
import { t } from '../../i18n'
import { onSite } from './clipSite'
</script>

<template>
  <div v-if="clip.toast" class="cliptoast" role="status" data-testid="clip-toast">
    <span>{{ clip.toast }}</span>
    <router-link v-if="onSite()" to="/me/messages" data-testid="clip-go" @click="clip.toast = ''">{{ t('cc.go_paste') }}</router-link>
  </div>
</template>

<style scoped>
.cliptoast { position: fixed; left: 50%; bottom: calc(78px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 90; display: flex; gap: 12px; align-items: center;
  max-width: calc(100vw - 32px); padding: 10px 14px; border-radius: 12px; background: rgba(40, 22, 14, .92); color: #fff; font-size: 13px; line-height: 1.4; box-shadow: 0 6px 20px rgba(0, 0, 0, .25); }
.cliptoast a { flex: none; color: #f3c86b; font-weight: 600; }
</style>
