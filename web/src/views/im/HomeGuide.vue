<script setup lang="ts">
// The three steps an iPhone needs before it can be reminded of a message
// (docs/IM_UX_DESIGN.md §7.1, mockup 08): Safari's share button, "Add to
// Home Screen", then open 河马点餐 from the home screen. It comes once after
// the customer's first message on an iPhone browser, and from the message
// settings; nothing asks again once the page runs from the home screen.
import { computed } from 'vue'
import { extend, t } from '../../i18n'
import { home } from '../../homeApp'
import { ownSite, site } from '../../site'

extend({
  'hg.title': ['在 iPhone 上收消息提醒', 'Get message alerts on iPhone'],
  'hg.why': ['iPhone 要先把{name}添加到主屏幕，才能收到店家和客服的回复提醒。', 'On iPhone, {name} has to be on your Home Screen before it can tell you about replies.'],
  'hg.s1': ['点 Safari 底部的“分享”按钮', 'Tap the Share button at the bottom of Safari'],
  'hg.s2': ['往下找到“添加到主屏幕”', 'Scroll down and tap “Add to Home Screen”'],
  'hg.s3': ['从主屏幕打开{name}，在消息里点“开启提醒”', 'Open {name} from your Home Screen and turn on alerts in Messages'],
  'hg.ok': ['知道了', 'Got it'],
})

const name = computed(() => ownSite() && site.store ? site.store.name : t('hg.app'))
const close = () => { home.guide = false }
</script>

<template>
  <div v-if="home.guide" class="hg-mask" data-testid="home-guide" @click.self="close">
    <div class="hg" role="dialog" aria-modal="true" :aria-label="t('hg.title')">
      <h3>{{ t('hg.title') }}</h3>
      <p class="hg-why">{{ t('hg.why', { name }) }}</p>
      <ol>
        <li><span class="hg-n">1</span><span class="hg-t">{{ t('hg.s1') }}</span>
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M12 3v12M7.5 7.5 12 3l4.5 4.5" /><path d="M6 11H5a1 1 0 0 0-1 1v8a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-8a1 1 0 0 0-1-1h-1" /></svg></li>
        <li><span class="hg-n">2</span><span class="hg-t">{{ t('hg.s2') }}</span>
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><rect x="4" y="4" width="16" height="16" rx="4" /><path d="M12 8.5v7M8.5 12h7" /></svg></li>
        <li><span class="hg-n">3</span><span class="hg-t">{{ t('hg.s3', { name }) }}</span>
          <img src="/icons/hippo-192.png" width="26" height="26" alt="" /></li>
      </ol>
      <button type="button" class="hg-ok" data-testid="home-guide-ok" @click="close">{{ t('hg.ok') }}</button>
    </div>
  </div>
</template>

<style scoped>
.hg-mask { position: fixed; inset: 0; z-index: 90; background: rgba(30, 14, 8, .45); display: flex; align-items: flex-end; justify-content: center; }
.hg { width: min(440px, 100%); background: #fffaf2; color: #3b1f14; border-radius: 18px 18px 0 0; padding: 20px 18px calc(16px + env(safe-area-inset-bottom)); box-shadow: 0 -6px 24px rgba(0,0,0,.18); }
@media (min-width: 700px) { .hg-mask { align-items: center; } .hg { border-radius: 18px; } }
.hg h3 { margin: 0 0 6px; font-size: 17px; }
.hg-why { margin: 0 0 14px; font-size: 13px; color: #7b6657; line-height: 1.5; }
.hg ol { list-style: none; margin: 0 0 16px; padding: 0; display: grid; gap: 10px; }
.hg li { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border-radius: 12px; background: #f8efe1; font-size: 14px; }
.hg li svg, .hg li img { flex: none; color: #2f6fde; border-radius: 6px; }
.hg-n { flex: none; width: 24px; height: 24px; border-radius: 50%; background: #a02c20; color: #fff; display: grid; place-items: center; font-size: 13px; font-weight: 700; }
.hg-t { flex: 1; min-width: 0; line-height: 1.4; }
.hg-ok { width: 100%; height: 44px; border: 0; border-radius: 22px; background: #a02c20; color: #fff; font: inherit; font-size: 15px; font-weight: 600; cursor: pointer; }
</style>
