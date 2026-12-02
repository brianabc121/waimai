<script setup lang="ts">
// Google's "Add to favorites" (docs/NEWS_DESIGN.md §7.7; Google first called
// it 首选来源, "preferred sources"): a reader who adds us sees more of our
// news in Top Stories. Google's documented link, with no script of Google's
// on the page; the news pages only, not the stores'.
import { t } from '../../i18n'

const href = `https://www.google.com/preferences/favorites?q=${encodeURIComponent(location.hostname)}`
</script>

<template>
  <a :href="href" target="_blank" rel="noopener" class="nwg" data-testid="news-google">
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><path fill="#4285f4" d="M21.6 12.2c0-.7-.1-1.4-.2-2H12v3.8h5.4a4.6 4.6 0 0 1-2 3v2.5h3.2c1.9-1.7 3-4.3 3-7.3z" /><path fill="#34a853" d="M12 22c2.7 0 5-.9 6.6-2.5l-3.2-2.5c-.9.6-2 1-3.4 1-2.6 0-4.8-1.8-5.6-4.1H3.1v2.6A10 10 0 0 0 12 22z" /><path fill="#fbbc05" d="M6.4 13.9a6 6 0 0 1 0-3.8V7.5H3.1a10 10 0 0 0 0 9z" /><path fill="#ea4335" d="M12 6c1.5 0 2.8.5 3.8 1.5l2.9-2.9A10 10 0 0 0 3.1 7.5l3.3 2.6C7.2 7.8 9.4 6 12 6z" /></svg>
    <span><b>{{ t('nw.google') }}</b><small>{{ t('nw.google_h') }}</small></span>
  </a>
</template>

<style scoped>
.nwg { display: flex; align-items: center; gap: 10px; justify-self: center; align-self: center; width: fit-content; max-width: 100%; padding: 8px 14px; border: 1px solid #dadce0; border-radius: 20px; background: #fff; color: #3c4043; text-decoration: none; font-size: 13px; }
.nwg span { display: grid; }
.nwg small { color: var(--muted); font-size: 11px; }
</style>
