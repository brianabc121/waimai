// The website's own address is SITE_URL (astro.config.mjs). A build without
// it gets a stand-in, https://example.com: good for trying the website out,
// and never to be handed to a search engine as where the pages live. So a
// build with the stand-in marks every page noindex, leaves out the canonical
// and hreflang links, and its robots.txt lets nothing in (review 21f1e0c
// X1-6: an image built with SITE_URL forgotten went live telling search
// engines that every page was a copy of one on example.com).
export const standIn = (site: URL | undefined): boolean => !site || /(^|\.)example\.(com|org|net)$/i.test(site.hostname)
