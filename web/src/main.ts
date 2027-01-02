import { createApp, watch } from 'vue'
import App from './App.vue'
import { router } from './router'
import { listenGo } from './swGo'
import './styles.css'
import './pageWidth.css'
import './office.css'
import { labelTables } from './tables'
import { fitTexts } from './fit'
import { fallBackToFull, vSmall } from './pics'
import { watchStaleBuild } from './stale'
import { initLocale, langFiles, shown } from './i18n'
import { lazy } from './lazy'
import { brought } from './bring'
import { dropFrame } from './frame'
import { loadSite } from './site'
import { noteCameFrom } from './cameFrom'
import { keepToMessages, popped } from './imPop'

watchStaleBuild(router)
lazy.myanmar = brought(() => import('myanmar-tools'))
lazy.leave = () => import('./views/work/leave')
// where the languages' texts are, filled in by the build (scripts/texts.mjs)
langFiles.lists = '__TEXTS_LISTS__'
langFiles.first = '__TEXTS_FIRST__'
langFiles.whole = import.meta.glob<{ default: Record<string, string> }>('./locales/[a-z]*.json')
fallBackToFull(window)
// before the address loses its utm_ part
noteCameFrom()
// the messages in the window over a page on a computer keep to the messages (imPop.ts)
keepToMessages(router)
// a reminder pressed while this page is open: the page goes there itself
// (swGo.ts); the messages' window over a page leaves that to the page under it
if (!popped) listenGo(router)
// the customers' home screen app (its file, the offer to install, the number
// on the icon) loads beside the page, not in the entry script (docs/SEO_DESIGN.md §12);
// in the messages' window the page under it has them
if (!popped) void import('./homeApp').then(m => m.setupHomeApp(router))

// a language other than Chinese or English loads its texts before the first paint
// and the site (the mall or a store's own page) is known before the first route
void Promise.all([initLocale(), loadSite()]).finally(() => {
  // Burmese and Khmer: the site's own letters (fonts.ts)
  watch(shown, l => { if (l === 'my' || l === 'km') void import('./fonts') }, { immediate: true })
  createApp(App).use(router).directive('small', vSmall).mount('#app')
  dropFrame(router)
  labelTables(document.getElementById('app')!)
  fitTexts(document.getElementById('app')!)
})
