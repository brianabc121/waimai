import { ownSite, ownSlug } from '../../site'
// onSite: "paste" leads to the messages page, which on a store's own page
// is the chat with that store (site.ts ownSiteRedirect).
export const onSite = () => !ownSite() || !!ownSlug()
