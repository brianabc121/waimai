<script setup lang="ts">
// 关于运营号 (docs/OPS_API_DESIGN.md YY13): why the platform has accounts of
// its own, what they post, what they never do, how to hide them or keep
// them away, how to complain, how to ask that one's information or work
// be taken down (YY92). Open to anyone.
import { onMounted } from 'vue'
import { t } from '../../i18n'
import { pageTitle } from '../../seo'
import { opsTakedownPath } from '../../ops'
import MePage from '../me/MePage.vue'

const parts = ['why', 'what', 'not', 'off', 'report', 'td'] as const
onMounted(() => { pageTitle(t('ops.ab.title')) })
</script>

<template>
  <MePage :title="t('ops.ab.title')" open back="/plaza" active="plaza" layout="narrow">
    <div class="ops-about" data-testid="ops-about">
      <section v-for="p in parts" :key="p" class="card">
        <h2>{{ t('ops.ab.' + p + '_t') }}</h2>
        <p>{{ t('ops.ab.' + p) }}</p>
        <router-link v-if="p === 'off'" to="/me/privacy" class="go" data-testid="ops-about-privacy">{{ t('pz.privacy') }} ›</router-link>
        <router-link v-if="p === 'report'" to="/me/support/chat" class="go" data-testid="ops-about-support">{{ t('ops.ab.support') }} ›</router-link>
        <router-link v-if="p === 'td'" :to="opsTakedownPath" class="go" data-testid="ops-about-takedown">{{ t('ops.ab.td_go') }} ›</router-link>
      </section>
    </div>
  </MePage>
</template>

<style scoped>
.ops-about { display: grid; gap: 10px; }
.ops-about h2 { margin: 0 0 6px; font-size: 15px; }
.ops-about p { margin: 0; font-size: 14px; line-height: 1.65; color: var(--ink); }
.ops-about .go { display: inline-block; margin-top: 8px; color: var(--red); font-weight: 600; font-size: 13px; }
</style>
