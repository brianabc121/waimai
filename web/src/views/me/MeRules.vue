<script setup lang="ts">
// The community rules in full (docs/FEED_PLAZA_DESIGN.md §8.3): readable by
// anyone, signed in or not.
import { t } from '../../i18n'
import '../../plaza'
import '../../posts'
import MePage from './MePage.vue'
</script>

<template>
  <MePage :title="t('pz.rules')" open back="/me/privacy" layout="narrow">
    <div class="card" data-testid="rules">
      <p>{{ t('pz.rules_intro') }}</p>
      <ol class="rules"><li v-for="n in 6" :key="n">{{ t('fd.rule_' + n) }}</li></ol>
      <p>{{ t('fd.rules_note') }}</p>
      <p class="note">{{ t('pz.rules_report') }}</p>
      <p class="note">{{ t('pz.rules_appeal') }}</p>
      <!-- how a post gets to "热门" and to other cities (docs/PLAZA_HEAT_DESIGN.md §10.2) -->
      <h3 data-testid="rules-hot">{{ t('pz.rules_hot_t') }}</h3>
      <p class="note">{{ t('pz.rules_hot') }}</p>
    </div>
  </MePage>
</template>

<style scoped>
.card p { margin: 6px 0; line-height: 1.6; }
.rules { margin: 8px 0; padding-inline-start: 22px; line-height: 1.7; }
.rules li { margin: 4px 0; }
h3 { margin: 14px 0 0; font-size: 15px; }
</style>
