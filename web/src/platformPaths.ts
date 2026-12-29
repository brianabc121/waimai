// The customer's pages of the platform rather than of one store, which a
// store's own page does not have (site.ts ownSiteRedirect). No imports here,
// so that tests/ownsite.test.mjs reads them as they are.
//
// The plaza and people's pages are the platform's too (docs/FEED_PLAZA_DESIGN.md §7.1).
// The events channel too; an event by itself (/events/ABCD2345) opens, as a
// store's own events are linked from its posts (review d70f746 F12-14). The
// directory and the homes channel the same: an entry or a home by itself
// opens, an agent's own page lists its homes; the lists, a building with
// everybody's homes, what people look for, and the exchange rates are the
// platform's (review bea0966 F06…F11a-8).
const OF_PLATFORM = new RegExp('^/(' + [
  'mall(/|$)', 's/', 'plaza(/|$)', 'news(/|$)', 'events(/?$|/new$|/[a-z]{2}/)', 'u/', 'rates(/|$)',
  'directory(?!/[A-Za-z0-9]{8}/?$)(/|$)', 'homes(?!/[A-Za-z0-9]{8}/?$)(/|$)',
  'me/(favorites|wallet|support|reviews|apply|about|feedback|help|privacy|blocks|news|level|events|directory|homes|saves|reco|promote)(/|$)',
].join('|') + ')')
export const platformPage = (path: string) => OF_PLATFORM.test(path)
