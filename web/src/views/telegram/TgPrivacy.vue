<script setup lang="ts">
// What is kept of someone who writes to a bot of ours from Telegram (HT21,
// HT22): the page the bots link to. Anyone can read it.
import { t } from '../../i18n'
import '../../telegram'
import MePage from '../me/MePage.vue'
</script>

<template>
  <MePage :title="t('tele.cmd_privacy')" open back="/" layout="narrow">
    <div class="card tpv" data-testid="tele-privacy"><h2>{{ t('tele.pv_h') }}</h2><p>{{ t('tele.pv_0') }}</p>
      <ul><li v-for="n in 6" :key="n">{{ t('tele.pv_' + n) }}</li></ul></div>
  </MePage>
</template>

<style scoped>
.tpv h2 { margin: 4px 0 8px; } .tpv p { margin: 0; line-height: 1.7; } .tpv ul { margin: 10px 0 4px; padding-inline-start: 20px; display: grid; gap: 8px; line-height: 1.65; }
</style>
