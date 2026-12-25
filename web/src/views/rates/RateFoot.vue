<script setup lang="ts">
// The foot of every rates page: the data's day, when it was read and where
// from (HL33), "for reference only" in small grey type (HL34), a way to say
// a number is wrong (HL48), and the warning about private money changers
// with the consular lines (HL38) — not in China, where it does not apply.
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { t } from '../../i18n'
import { shareUrl } from '../../share'
import { dayText, timeText, yearDay, type RateBoard } from '../../rates'

// line: the number the page is about ("1 人民币 = 9.5886 比索"), for the message
const props = defineProps<{ board: RateBoard; line?: string; day?: string }>()
const route = useRoute()
// "数字不对？" opens the platform's support with the words written, not sent (HL48)
const wrong = computed(() => {
  if (!props.line) return '/me/support/chat'
  const say = t('xr.wrong_say', { line: props.line, day: dayText(props.day || props.board.day), link: shareUrl(location.origin, route.path) })
  return '/me/support/chat?say=' + encodeURIComponent(say)
})
const tel = (s: string) => 'tel:' + s.replace(/[^+\d]/g, '')
</script>

<template>
  <section class="xr-card" data-testid="rate-source">
    <h3>{{ t('xr.source_t') }}</h3>
    <div class="xr-src">
      <p><b>{{ t('xr.source_day', { day: dayText(board.day) }) }}</b><template v-if="board.updated_at"> · {{ t('xr.updated', { time: timeText(board.updated_at) }) }}</template></p>
      <p>{{ t('xr.source') }} · <router-link to="/rates/about" data-testid="rate-about-link">{{ t('xr.about') }}</router-link></p>
      <p>{{ t('xr.disclaimer') }}</p>
      <p><router-link :to="wrong" data-testid="rate-wrong">{{ t('xr.wrong') }}</router-link></p>
    </div>
  </section>
  <section v-if="board.country !== 'CN'" class="xr-scam" data-testid="rate-scam">
    <h3><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z" /><path d="M12 8v5M12 16h.01" /></svg>{{ t('xr.scam_t') }}</h3>
    <p>{{ t('xr.scam') }}</p>
    <div class="tel">
      <a href="tel:+861012308">{{ t('xr.call_12308') }}</a>
      <a v-if="board.consular" :href="tel(board.consular)" data-testid="rate-consular">{{ t('xr.call_embassy', { phone: board.consular }) }}<small v-if="board.consular_checked"> · {{ t('xr.checked', { day: yearDay(board.consular_checked) }) }}</small></a>
    </div>
  </section>
</template>
