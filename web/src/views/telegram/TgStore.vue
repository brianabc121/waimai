<script setup lang="ts">
// A store's Telegram bot (/merchant/telegram, docs/TELEGRAM_DESIGN.md §7):
// connected by the owner and whoever may set up the messages; who answers
// the customers sees whose it is and the links to hand out.
import { ref } from 'vue'
import { t } from '../../i18n'
import { can, session } from '../../session'
import { teleBase } from '../../telegram'
import '../../officeStrings'
import TgBot from './TgBot.vue'
import TgLinks from './TgLinks.vue'

const base = teleBase(session.branchId!), may = can('chat.settings')
// the links are of the bot: read again when it is another one, or gone
const n = ref(0)
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page tg-store" data-testid="tele-store">
      <div class="ox-head">
        <div><h1>{{ t('tele.title') }}</h1><p class="ox-sub">{{ t('tele.sub_store') }}</p></div>
        <router-link class="dk-hbtn" to="/merchant/messages" data-testid="tele-store-back">{{ t('tele.to_msgs') }} ›</router-link>
      </div>
      <div class="tg-store-cols">
        <TgBot :base="base" side="store" links="" :may="may" @changed="n++" />
        <TgLinks :key="n" :base="base" side="store" home="" :chat="id => `/merchant/messages?tg=${id}`" :may="may" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.tg-store-cols { display: grid; grid-template-columns: minmax(0, 560px) minmax(0, 560px); gap: 18px; align-items: start; }
@media (max-width: 1100px) { .tg-store-cols { grid-template-columns: minmax(0, 640px); } }
</style>
