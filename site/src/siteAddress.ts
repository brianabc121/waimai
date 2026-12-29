import { standInHost } from './standInHosts.mjs'

// The website's own address is SITE_URL (astro.config.mjs). A build without
// it gets a stand-in, https://example.com: good for trying the website out,
// and never to be handed to a search engine as where the pages live. The
// same goes for localhost, an address of numbers and the names kept for
// tests, left over from trying it out (review bea0966 X1-2). So a
// build with the stand-in marks every page noindex (the bare address too)
// and says the stand-in's address nowhere: no canonical and hreflang links,
// no og:url and picture, no structured data, an empty sitemap, and llms.txt
// with the paths alone (review 21f1e0c X1-6: an image built with SITE_URL
// forgotten went live telling search engines that every page was a copy of
// one on example.com; review d70f746 X1-4). Its robots.txt lets search
// engines in, so that they read the noindex: kept out, they could still list
// an address others link to, and kept what they had listed before (review
// d70f746 X1-8). The ordering system's address (ORDER_URL, brand.ts) has a
// stand-in too, https://order.example.com, and no page says that either:
// signing in and opening a store are then the paths alone (i18n.ts).
export const standIn = (site: URL | undefined): boolean => !site || standInHost(site.hostname)
