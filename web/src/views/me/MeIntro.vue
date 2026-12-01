<script setup lang="ts">
// The head of a page under "me": the red of the bar runs on under a card that
// says what the page is for, and ends in a curve. `icon` is a 24×24 path; a
// page may put its own drawing in the "icon" slot instead. With `to` the
// card is a link (the job card on "我的求职").
import { RouterLink } from 'vue-router'
defineProps<{ title: string; sub?: string; icon?: string; to?: string }>()
</script>

<template>
  <div class="me-intro">
    <component :is="to ? RouterLink : 'div'" :to="to" class="info">
      <span class="ic"><slot name="icon"><svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path :d="icon" /></svg></slot></span>
      <p><b>{{ title }}</b><span v-if="sub">{{ sub }}</span></p>
      <slot />
    </component>
  </div>
</template>

<style>
.me-intro { margin: -12px -12px 2px; padding: 6px 12px 0; position: relative; }
/* the bar's red and pattern run on (the bar is 52px tall) and end in a curve behind the card, so no red shows below it */
.me-intro::before { content: ""; position: absolute; inset-inline-start: 0; inset-inline-end: 0; top: 0; height: 50px; --motif-y: -52px; background: var(--red-bg); border-radius: 0 0 50% 50% / 0 0 16px 16px; }
.me-intro .info { position: relative; display: flex; align-items: center; gap: 12px; background: var(--paper); border-radius: 14px; padding: 12px 14px; box-shadow: 0 6px 18px rgba(90, 40, 15, .12); }
.me-intro .ic { flex: none; width: 44px; height: 44px; border-radius: 50%; background: #f9dcd6; color: var(--red); display: grid; place-items: center; }
.me-intro p { flex: 1; display: grid; gap: 2px; min-width: 0; padding-inline-start: 12px; border-inline-start: 1px solid var(--line); }
.me-intro b { font-size: 15px; font-weight: 600; line-height: 1.4; }
.me-intro p span { color: var(--muted); font-size: 12px; line-height: 1.5; }
.me-intro .ic svg { width: 24px; height: 24px; }
.me-intro a.info { color: var(--ink); text-decoration: none; }
/* an iPad or a computer: the bar above is red already, the card stands alone */
@media (min-width: 768px) {
  .me-intro { margin: 0; padding: 0; }
  .me-intro::before { display: none; }
  .me-intro .info { padding: 14px 18px; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); background: linear-gradient(100deg, var(--paper) 55%, #fdf0d6); }
}
@media (max-width: 380px) { .me-intro .info { gap: 10px; } .me-intro p { padding-inline-start: 10px; } .me-intro .ic { width: 40px; height: 40px; } }
</style>
