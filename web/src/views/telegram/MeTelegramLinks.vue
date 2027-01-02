<script setup lang="ts">
// Inviting people on Telegram to one's own bot (mockup 03).
import { t } from '../../i18n'
import { TELE_HOME, teleBase, telePath } from '../../telegram'
import MePage from '../me/MePage.vue'
import TgLinks from './TgLinks.vue'
</script>

<template>
  <MePage :title="t('tele.invite')" :back="TELE_HOME" active="messages" layout="narrow" class="tele-me"><TgLinks :base="teleBase()" side="customer" :home="TELE_HOME" :chat="telePath" /></MePage>
</template>

<style src="./pane.css"></style>
