<script setup lang="ts">
// How forwarding goes, in four steps, for a first timer: on a forwarder's
// page and in the comparison. last: how the boxes reach the customer.
import { t } from '../../i18n'

defineProps<{ last: string; pc?: boolean }>()
</script>

<template>
  <ol class="steps4" :class="{ pc }">
    <li v-for="(k, i) in ['s1', 's2', 's3', 's4']" :key="k"><span class="ic"><i>{{ i + 1 }}</i>
      <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">
        <path v-if="k === 's1'" d="M8.5 14.5a4.5 4.5 0 1 1 3.2-1.3L20 21m-4-4 2-2" />
        <path v-else-if="k === 's2'" d="M5 8h14l-1.2 12H6.2zM9 8V6.5a3 3 0 0 1 6 0V8" />
        <path v-else-if="k === 's3'" d="M4 8h3l1.5-2h7L17 8h3v11H4zM12 16.5a3 3 0 1 0 0-6 3 3 0 0 0 0 6z" />
        <path v-else d="M2.5 6.5h11v9h-11zM13.5 9.5h4l3 3v3h-7M6.5 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6zM17 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z" />
      </svg></span>
      <b>{{ t('jy.h.' + k) }}</b><span>{{ k === 's4' ? last : t('jy.h.' + k + 'd') }}</span></li>
  </ol>
</template>

<style scoped>
/* four steps along a dashed line */
.steps4 { list-style: none; margin: 4px 0 0; padding: 0; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 4px; position: relative; }
.steps4::before { content: ''; position: absolute; inset-inline: 12%; top: 20px; border-top: 1.5px dashed #e3c78e; }
.steps4 li { display: grid; justify-items: center; text-align: center; gap: 4px; font-size: 12px; line-height: 1.35; position: relative; z-index: 1; }
.steps4 .ic { width: 40px; height: 40px; border-radius: 50%; background: #fff3d6; color: var(--red); display: grid; place-items: center; box-shadow: inset 0 0 0 1.5px #ecc97a; position: relative; }
.steps4 .ic i { position: absolute; top: -4px; inset-inline-end: -6px; font-style: normal; width: 17px; height: 17px; border-radius: 50%; background: var(--red); color: #fff; font-size: 11px; font-weight: 700; display: grid; place-items: center; }
.steps4 b { font-size: 13px; }
.steps4 span { color: var(--muted); }
.steps4.pc { margin-top: 10px; }
.steps4.pc .ic { width: 52px; height: 52px; }
.steps4.pc::before { top: 26px; }
.steps4.pc b { font-size: 15px; }
.steps4.pc li { font-size: 13px; gap: 6px; }
</style>
