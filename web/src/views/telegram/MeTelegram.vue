<script setup lang="ts">
// The customer's Telegram bot (HT1): from the message settings, or from the
// "+" of the messages while there is none.
import { t } from '../../i18n'
import { TELE_LINKS, teleBase } from '../../telegram'
import MePage from '../me/MePage.vue'
import TgBot from './TgBot.vue'
</script>

<template>
  <MePage :title="t('tele.title')" back="/me/message-settings" active="messages" layout="narrow" class="tele-me"><TgBot :base="teleBase()" side="customer" :links="TELE_LINKS" /></MePage>
</template>

<style src="./pane.css"></style>
