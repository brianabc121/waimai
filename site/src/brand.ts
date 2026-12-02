// Everything about who we are that the pages print, in one place.
// docs/WEBSITE_DESIGN.md §12: brian chose the name, the domains and WeChat.
export const BRAND = {
  zh: '河马点餐系统',
  zhShort: '河马点餐',
  'zh-Hant': '河馬點餐系統',
  'zh-HantShort': '河馬點餐',
  // The English name, official since docs/GEO_DESIGN.md Q2: the same
  // everywhere (this site, the marketplace, app stores, social pages).
  en: 'Hippo Order',
  enShort: 'Hippo Order',
  wechat: 'abcfood123',
  // The ordering system itself (sign-in for stores and staff, the marketplace
  // for customers): the order. subdomain. Set ORDER_URL when building.
  orderUrl: (import.meta.env.ORDER_URL as string | undefined) || 'https://order.example.com',
  // The platform's other pages (YouTube, Facebook...), comma separated: the
  // same list as the back office's "平台的其他主页" (docs/GEO_DESIGN.md §11.2).
  sameAs: ((import.meta.env.SAME_AS as string | undefined) || '').split(',').map(s => s.trim()).filter(s => s.startsWith('https://')),
}
