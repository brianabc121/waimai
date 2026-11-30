import { ownSite, ownSlug } from '../../site'
// onSite: "paste" leads to the messages page, which on a store's own page
// keeps to that store (docs/IM_UX_DESIGN.md §5.9).
export const onSite = () => !ownSite() || !!ownSlug()
