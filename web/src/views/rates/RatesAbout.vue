<script setup lang="ts">
// 汇率从哪来 (HL35): where the numbers come from, what a mid rate is, why a
// bank's differs, how often they change, the central banks' own rates, why
// some are behind and what to do about a wrong number. For customers, and
// for search engines and AI answers (§14).
import { ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { pageTitle } from '../../seo'
import { loadBoard } from '../../rates'
import '../../ratesTexts'
import CustomerNav from '../me/CustomerNav.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import './rates.css'

const router = useRouter()
const parts = ['what', 'bank', 'when', 'official', 'old', 'wrong'] as const
// the server's title stays on the first page (seo.ts)
watch(() => t('xr.about_t'), v => { pageTitle(v) }, { immediate: true })
// where the latest prices are read, as the board says
const source = ref('')
loadBoard().then(b => { source.value = b.source }, () => {})
function back() { if (window.history.state?.back) router.back(); else void router.replace('/rates') }
</script>

<template>
  <div class="phone xr warm" data-testid="rates-about">
    <CustomerNav active="home" />
    <header class="xr-bar">
      <button class="xr-ib" :aria-label="t('back')" @click="back"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <b>{{ t('xr.about_t') }}</b><span></span>
    </header>
    <div class="xr-crumb"><router-link to="/rates">{{ t('xr.title') }}</router-link><span aria-hidden="true">›</span><b>{{ t('xr.about_t') }}</b></div>
    <div class="xr-about-wrap">
      <div class="xr-body xr-about" style="padding-top: 12px">
        <section v-for="p in parts" :key="p" class="xr-card">
          <h2>{{ t('xr.ab.' + p + '_t') }}</h2>
          <p>{{ t('xr.ab.' + p) }}</p>
          <router-link v-if="p === 'wrong'" to="/me/support/chat" class="xr-link">{{ t('xr.wrong') }} ›</router-link>
        </section>
        <section class="xr-card">
          <h2>{{ t('xr.source_t') }}</h2>
          <p>{{ t(source === 'oxr' ? 'xr.source_oxr' : 'xr.source') }} · <a href="https://frankfurter.dev" target="_blank" rel="noopener">frankfurter.dev</a></p>
          <p class="xr-fine">{{ t('xr.disclaimer') }}</p>
        </section>
        <router-link to="/rates" class="xr-b" style="justify-self: start">{{ t('xr.all_rates') }} ›</router-link>
      </div>
    </div>
    <CustomerTabs active="home" />
  </div>
</template>
