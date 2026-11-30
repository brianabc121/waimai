<script setup lang="ts">
// "Install 河马点餐 to hear about replies sooner" at the top of the messages
// (docs/IM_UX_DESIGN.md §7.1): the browser's own install question where the
// browser offers one (Android, computers), the three steps on an iPhone.
// Gone once the page runs from the home screen; × hides it for two weeks.
import { computed, ref } from 'vue'
import { extend, t } from '../../i18n'
import { home, install, showGuide } from '../../homeApp'
import { ownSite, site } from '../../site'

extend({
  'hi.bar': ['安装{name}，收消息更及时', 'Install {name} to hear about replies sooner'],
  'hi.bar_ios': ['添加{name}到主屏幕，收消息更及时', 'Add {name} to your Home Screen to hear about replies sooner'],
})

const KEY = 'ix-install-x', WAIT = 14 * 86400e3
const hidden = ref((() => { try { return Date.now() - Number(localStorage.getItem(KEY) || 0) < WAIT } catch { return false } })())
const name = computed(() => ownSite() && site.store ? site.store.name : t('hg.app'))
const shows = computed(() => !hidden.value && !home.standalone && (home.canInstall || home.ios))
function hide() { hidden.value = true; try { localStorage.setItem(KEY, String(Date.now())) } catch { /* for this visit */ } }
async function go() { if (home.canInstall) { if (await install()) hide() } else showGuide() }
</script>

<template>
  <div v-if="shows" class="ib-install" data-testid="install-bar">
    <img src="/icons/hippo-192.png" width="30" height="30" alt="" />
    <span class="grow">{{ t(home.canInstall ? 'hi.bar' : 'hi.bar_ios', { name }) }}</span>
    <button type="button" class="ib-install-go" data-testid="install-go" @click="go">{{ t(home.canInstall ? 'hi.install' : 'hi.how') }}</button>
    <button type="button" class="ib-x" :aria-label="t('close')" data-testid="install-x" @click="hide">×</button>
  </div>
</template>

<style scoped>
.ib-install { display: flex; align-items: center; gap: 10px; margin: 8px 12px 0; padding: 9px 10px 9px 12px; border-radius: 12px;
  background: #fff4df; border: 1px solid #ecd3a6; color: #5b3519; font-size: 13px; line-height: 1.35; }
.ib-install img { flex: none; border-radius: 8px; }
.grow { flex: 1; min-width: 0; }
.ib-install-go { flex: none; height: 30px; padding: 0 14px; border-radius: 15px; border: 0; background: #a02c20; color: #fff; font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.ib-x { flex: none; width: 26px; height: 26px; border: 0; background: none; color: inherit; opacity: .6; font-size: 18px; line-height: 1; cursor: pointer; }
</style>
