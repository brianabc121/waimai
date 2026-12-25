import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import { listenGo } from './swGo'
import './styles.css'
import './office.css'
import { labelTables } from './tables'
import { fitTexts } from './fit'
import { fallBackToFull, vSmall } from './pics'
import { watchStaleBuild } from './stale'
import { initLocale } from './i18n'
import { loadSite } from './site'
import { noteCameFrom } from './cameFrom'
import { keepToMessages, popped } from './imPop'

watchStaleBuild(router)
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
  createApp(App).use(router).directive('small', vSmall).mount('#app')
  labelTables(document.getElementById('app')!)
  fitTexts(document.getElementById('app')!)
})
