// The test stores (docs/STORE_THEME_DESIGN.md §8.3), like WordPress's Theme
// Unit Test: every template is drawn on each of them before it may go on the
// market (MB8). Each is what GET /api/v1/stores/:slug answers, made here
// rather than kept as files because the big one has 1500 goods; e2e/theme_check.cjs
// holds the standard one against the real server's answer, so that the two
// keep the same shape.
//
//   import { FIXTURES, fixtureStore } from './stores.mjs'
//   fixtureStore('T01')   a new copy of the standard store
//
// No template may lean on these names or numbers: they are only for the checks.
// Every amount is in hundredths of the store's currency, as the server gives it.

const PICS = ['popcorn-chicken', 'beef-noodle-soup', 'bento', 'bubble-milk-tea', 'chicken-cutlet', 'fried-combo', 'iced-lemon-tea',
  'braised-pork-rice', 'sweet-potato-fries', 'bottled-water'].map(p => `/demo/${p}.jpg`)
const pic = n => PICS[n % PICS.length]
const TODAY = '2026-12-20T09:00:00Z'

// The goods' names: Chinese and English, and in the languages of T07–T09
const DISHES = [['盐酥鸡', 'Popcorn Chicken'], ['牛肉面', 'Beef Noodle Soup'], ['排骨便当', 'Pork Chop Bento'], ['珍珠奶茶', 'Bubble Milk Tea'],
  ['黄金鸡排', 'Golden Chicken Cutlet'], ['炸物拼盘', 'Fried Platter'], ['冻柠茶', 'Iced Lemon Tea'], ['卤肉饭', 'Braised Pork Rice'],
  ['地瓜条', 'Sweet Potato Fries'], ['矿泉水', 'Bottled Water'], ['葱油饼', 'Scallion Pancake'], ['酸辣汤', 'Hot and Sour Soup']]
const SECTIONS = [['招牌', 'Signature'], ['炸物', 'Fried'], ['面食', 'Noodles'], ['便当', 'Bento'], ['饮品', 'Drinks'], ['小吃', 'Snacks'],
  ['汤品', 'Soups'], ['甜点', 'Desserts'], ['套餐', 'Sets'], ['素食', 'Vegetarian'], ['早餐', 'Breakfast'], ['宵夜', 'Late night']]
const MY = ['ကြက်ကြော်', 'အမဲသားခေါက်ဆွဲ', 'ပုလဲနို့လက်ဖက်ရည်', 'ဝက်သားထမင်း']
const KM = ['មាន់បំពង', 'គុយទាវសាច់គោ', 'តែទឹកដោះគោគុជ', 'បាយសាច់ជ្រូក']
const AR = ['دجاج مقرمش', 'شوربة نودلز باللحم', 'شاي بالحليب واللؤلؤ', 'أرز بلحم الخنزير المطهو']
// sixty characters, with no space to break at
const LONG = '超长名字测试商品台式盐酥鸡配九层塔和椒盐粉每天现腌下单后现炸外酥里嫩一人份约三百克含麸质大豆过敏原请留意谢谢光临欢迎再来'
const LONG_EN = 'Extraordinarily-long-name-test-item-popcorn-chicken-with-basil'

function item(id, cat, name, nameEn, price, o = {}) {
  return {
    id, category_id: cat, code: o.code ?? `A${id}`, name, name_en: nameEn, description: o.description ?? '',
    image_url: o.image ?? '', photos: o.photos ?? [], details: o.details ?? '', price, published: true, sold_out: !!o.soldOut,
    needs_prep: true, delivery_available: o.delivery ?? true, pickup_available: o.pickup ?? true, dine_in_available: o.dineIn ?? true,
    sort: o.sort ?? id, station_id: null, groups: o.groups ?? [], template_ids: [], notes: [itemNote(id)], sold: o.sold ?? 0,
    kind: o.kind ?? 'goods', ...(o.service ? { service: o.service } : {}),
  }
}
// the note every good has (Q64)
const itemNote = id => ({ id: 1000 + id, name: '备注', name_en: 'Note', multi: true, tags: [], template_purpose: 'item_note', free: true, max_chars: 50,
  placeholder: '其他要求，如：分开装', pos: 1048576 })

function promo(id, kind, name, nameEn, o = {}) {
  return {
    id, name, name_en: nameEn, kind, threshold: o.threshold ?? 0, value: o.value ?? 0, max_discount: null,
    applies_delivery: true, applies_pickup: kind !== 'free_delivery', starts_at: null, ends_at: null, daily_start: '00:00', daily_end: '00:00',
    total_quota: null, per_phone_limit: null, used_count: 0, status: 'active', scope: 'delivery', parcel_lines: [], live_now: true,
    item_ids: o.items ?? [], brand_ids: [1], gift_item_id: o.gift ?? null, hq_funded: false,
  }
}

function media(id, n) {
  return { id, kind: 'image', url: pic(n), poster_url: '', title: `宣传图 ${id}`, crop: { x: 0, y: 0, w: 1, h: 1 }, trim_start: 0, trim_end: 0,
    active: true, size: 120000, created_at: TODAY }
}

function branch(slug, o = {}) {
  return {
    address: '123 Ayala Ave, Makati', baskets_enabled: true, booking_settings: null, business_type: '', city: 'Makati', close_time: '00:00',
    contact_fields: ['wechat', 'whatsapp'], country: 'Philippines', country_code: 'PH', cover_url: pic(1), currency: 'PHP',
    delivery_enabled: true, district: 'Bel-Air', id: 9000 + Number(slug.replace(/\D/g, '') || 0), intro: '测试店：现点现做的台式小吃和饮品。',
    lat: 14.5547, lng: 121.0244, logo_url: '/demo/logo.svg', meet_spot: false, menu_lang: 'zh', min_order_amount: 0,
    name: '测试小馆', name_en: 'Test Kitchen', notice: '满 ₱500 免配送费，欢迎下单评价！', open_now: true, open_time: '00:00', opened_at: TODAY,
    packaging_fee: 1000, paused: false, phone: '+63281234567', phone_ext: '', pickup_enabled: true, postal_code: '1209', preparing: false,
    province: 'Metro Manila', scheduling_enabled: true, service_charge_bp: 0, service_fee_on_service: false, service_modes: [], slug,
    store_no: 90000 + Number(slug.replace(/\D/g, '') || 0), tax_inclusive: true, tax_rate_bp: 1200, timezone: 'Asia/Manila', zone_mode: 'map',
    zone_tolerance_m: 200, ...o,
  }
}

// a store nobody reviewed yet: the platform's default score (docs/RATING_DESIGN.md)
const noReviews = { count: 0, average: 5, taste: 5, packaging: 5, delivery: 5, goods: 0, speed: 5, service: 5, parcel: 0,
  recent: 0, default: true, months: 2 }

// a store: its branch, goods and the rest of what the page reads
function store(slug, o = {}) {
  const b = branch(slug, o.branch)
  return {
    brand: o.brand ?? { id: 1, name: b.name, code: '', color: '#a02c20', is_main: true, dine_in: true, delivery: true, active: true },
    zones: [], categories: o.categories ?? [], promotions: o.promotions ?? [], dine_promotions: [], item_limits: o.itemLimits ?? [],
    dine_item_limits: [], item_gifts: o.itemGifts ?? [], dine_item_gifts: [], slots: o.slots ?? [],
    logo: 'logo' in o ? o.logo : b.logo_url, cover: 'cover' in o ? o.cover : b.cover_url,
    // the look is the one being checked: the lab puts it in (scripts/theme-lab.mjs)
    theme: { key: 'classic', version: '1.0.0', preset: '', tokens: {}, settings: {}, sections: [] },
    sales: o.sales ?? 0, rating: o.rating ?? noReviews,
    media: o.media ?? [], feed: o.feed ?? { count: 0 }, order_notes: o.orderNotes ?? [], machine_translated: !!o.machineTranslated,
    try_mode: !!o.tryMode, canonical: `http://localhost/mall/s/${slug}`, branch: b, ...(o.chain ? { chain: o.chain } : {}),
  }
}

// n goods in c categories, a share with pictures
function menu(n, c, o = {}) {
  const cats = []
  let id = 1
  for (let k = 0; k < c; k++) {
    const [zh, en] = SECTIONS[k % SECTIONS.length]
    const suffix = k >= SECTIONS.length ? ` ${Math.floor(k / SECTIONS.length) + 1}` : ''
    const cat = { id: k + 1, name: zh + suffix, name_en: en + suffix, sort: k, required: false, items: [] }
    const per = Math.floor(n / c) + (k < n % c ? 1 : 0)
    for (let j = 0; j < per; j++, id++) {
      const [dz, de] = DISHES[(id - 1) % DISHES.length]
      const nth = Math.floor((id - 1) / DISHES.length)
      const name = o.name ? o.name(id) : nth ? `${dz} ${nth + 1}` : dz
      const nameEn = o.nameEn ? o.nameEn(id) : nth ? `${de} ${nth + 1}` : de
      const withPic = o.pics === undefined ? id % 5 !== 0 : o.pics
      cat.items.push(item(id, cat.id, name, nameEn, 3000 + ((id * 37) % 40) * 500, {
        image: withPic ? (o.broken ? `/demo/missing-${id}.jpg` : pic((id - 1) % DISHES.length)) : '',
        photos: withPic && id % 3 === 0 ? [o.broken ? `/demo/missing-${id}b.jpg` : pic(id)] : [],
        description: id % 2 ? '每天现做，下单后现炸。' : '', sold: (id * 13) % 90,
      }))
    }
    cats.push(cat)
  }
  return cats
}

const tiers = () => [promo(1, 'amount_off', '满200减20', 'Save 20 over 200', { threshold: 20000, value: 2000 }),
  promo(2, 'amount_off', '满300减40', 'Save 40 over 300', { threshold: 30000, value: 4000 }),
  promo(3, 'amount_off', '满500减80', 'Save 80 over 500', { threshold: 50000, value: 8000 })]
const reviewed = { count: 128, average: 4.7, taste: 4.8, packaging: 4.6, delivery: 4.5, goods: 120, speed: 0, service: 0, parcel: 0,
  recent: 46, default: false, months: 2 }

// The standard store's goods the checks add (T01): no choices, ₱45.00, in the first category
export const T01_ADD = { id: 1, price: 4500 }

export const FIXTURES = [
  {
    id: 'T01', what: { zh: '标准店：120 件商品、12 个分类、八成有图、3 档满减、2 个商品活动、5 张物料、有评价有动态', en: 'The standard store' },
    build: () => {
      const cats = menu(120, 12)
      const first = cats[0].items[0]
      first.price = T01_ADD.price; first.groups = []
      // a good with choices, in the first category
      cats[0].items[1].groups = [specGroup(1)]
      return store('t01', {
        categories: cats,
        promotions: [...tiers(), promo(4, 'dish_percent', '招牌 8 折', '20% off signature', { value: 2000, items: [cats[0].items[2].id] }),
          promo(5, 'dish_second', '第二件半价', 'Second at half price', { value: 5000, items: [cats[4].items[0].id] })],
        media: [1, 2, 3, 4, 5].map(i => media(i, i)), rating: reviewed, sales: 2310, feed: { count: 6, latest: TODAY },
        orderNotes: [{ id: 6, name: '备注', name_en: 'Notes', multi: true, tags: [{ id: 16, name: '不要吸管', name_en: 'No straw', active: true }],
          template_purpose: 'order_note', pos: 0, modes: ['delivery', 'pickup', 'dine_in', 'manual'] }],
      })
    },
  },
  { id: 'T02', what: { zh: '空店：筹备中、0 件商品', en: 'An empty store getting ready' },
    build: () => store('t02', { branch: { preparing: true, open_now: false }, media: [] }) },
  { id: 'T03', what: { zh: '只有 1 件商品', en: 'One good' }, build: () => store('t03', { categories: menu(1, 1) }) },
  { id: 'T04', what: { zh: '大店：1500 件商品、60 个分类', en: 'A big store: 1,500 goods in 60 categories' },
    build: () => store('t04', { categories: menu(1500, 60), promotions: tiers(), rating: reviewed }) },
  { id: 'T05', what: { zh: '一张图都没有', en: 'No pictures at all' },
    build: () => store('t05', { categories: menu(24, 4, { pics: false }), logo: '', cover: '', branch: { logo_url: '', cover_url: '' } }) },
  { id: 'T06', what: { zh: '图片链接全坏', en: 'Every picture broken' },
    build: () => store('t06', { categories: menu(24, 4, { pics: true, broken: true }), logo: '/demo/missing-logo.svg', cover: '/demo/missing-cover.jpg',
      media: [{ ...media(1, 0), url: '/demo/missing-media.jpg' }] }) },
  { id: 'T07', what: { zh: '超长名字（60 字）+ 伪本地化', en: 'Names of 60 characters, pseudo-localised' }, query: 'pseudo=1',
    build: () => {
      const cats = menu(12, 2, { name: () => LONG, nameEn: () => LONG_EN })
      for (const c of cats) { c.name = LONG.slice(0, 30); c.name_en = LONG_EN.slice(0, 30) }
      return store('t07', { categories: cats, branch: { name: LONG, name_en: LONG_EN, notice: LONG + LONG, intro: LONG }, promotions: tiers() })
    } },
  { id: 'T08', what: { zh: '缅文、高棉文', en: 'Burmese and Khmer' }, lang: 'my',
    build: () => store('t08', { categories: menu(16, 2, { name: id => id % 2 ? MY[id % MY.length] : KM[id % KM.length], nameEn: id => (id % 2 ? MY : KM)[id % 4] }),
      branch: { name: 'ရန်ကုန် စားသောက်ဆိုင်', name_en: 'ភោជនីយដ្ឋានភ្នំពេញ', menu_lang: 'my', notice: 'ကြိုဆိုပါတယ်' } }) },
  { id: 'T09', what: { zh: '阿拉伯文（从右到左）', en: 'Arabic, right to left' }, lang: 'ar',
    build: () => store('t09', { categories: menu(16, 2, { name: id => AR[id % AR.length], nameEn: id => AR[id % AR.length] }),
      branch: { name: 'مطبخ الاختبار', name_en: 'مطبخ الاختبار', notice: 'أهلاً وسهلاً' }, promotions: tiers() }) },
  { id: 'T10', what: { zh: '越南盾（大数字、没有小数）', en: 'Vietnamese dong: big numbers, no decimals' },
    build: () => {
      const cats = menu(24, 4)
      for (const c of cats) for (const it of c.items) it.price = (125000 + it.id * 7500) * 100
      return store('t10', { categories: cats, branch: { currency: 'VND', country: 'Vietnam', country_code: 'VN', timezone: 'Asia/Ho_Chi_Minh', packaging_fee: 500000 },
        promotions: [promo(1, 'amount_off', '满 2,000,000₫ 减 200,000₫', 'Save 200,000₫', { threshold: 200000000, value: 20000000 })] })
    } },
  { id: 'T10b', what: { zh: '美元（两位小数）', en: 'US dollars: two decimals' },
    build: () => {
      const cats = menu(24, 4)
      for (const c of cats) for (const it of c.items) it.price = 199 + it.id * 125
      return store('t10b', { categories: cats, branch: { currency: 'USD', country: 'United States', country_code: 'US', timezone: 'America/Los_Angeles', packaging_fee: 50 } })
    } },
  { id: 'T11', what: { zh: '休息中（不能预约）', en: 'Closed' },
    build: () => store('t11', { categories: menu(12, 2), branch: { open_now: false, scheduling_enabled: false }, slots: [] }) },
  { id: 'T11b', what: { zh: '暂停接单', en: 'Paused' }, build: () => store('t11b', { categories: menu(12, 2), branch: { paused: true } }) },
  { id: 'T11c', what: { zh: '筹备中', en: 'Getting ready' }, build: () => store('t11c', { categories: menu(12, 2), branch: { preparing: true, open_now: false } }) },
  { id: 'T11d', what: { zh: '试单模式', en: 'Ordering to try' }, build: () => store('t11d', { categories: menu(12, 2), branch: { preparing: true }, tryMode: true }) },
  { id: 'T11e', what: { zh: '休息中、可以预约', en: 'Closed, taking orders for later' },
    build: () => store('t11e', { categories: menu(12, 2), branch: { open_now: false }, slots: ['2026-12-21T01:00:00Z', '2026-12-21T01:15:00Z'] }) },
  {
    id: 'T12', what: { zh: '一个分类全部售罄、必选分类、每单限购、买赠、第二件半价', en: 'Sold out, a required category, limits, gifts, second at half price' },
    build: () => {
      const cats = menu(24, 4)
      for (const it of cats[1].items) it.sold_out = true
      cats[3].required = true
      const [a, b, c] = cats[0].items
      return store('t12', {
        categories: cats, itemLimits: [{ item_id: a.id, per_order: 2 }, { item_id: b.id, per_day: 1 }],
        itemGifts: [{ item_id: c.id, gift_item_id: cats[2].items[0].id, qty: 1, promotion_id: 7 }],
        // limits and gifts come as itemLimits and itemGifts only: the store
        // page never lists them among the offers (review 21f1e0c F15-11)
        promotions: [...tiers(), promo(5, 'dish_second', '第二件半价', 'Second at half price', { value: 5000, items: [cats[0].items[3].id] })],
      })
    },
  },
  {
    id: 'T13', what: { zh: '一件商品 4 组规格加料口味', en: 'A good with four groups of choices' },
    build: () => {
      const cats = menu(6, 1)
      cats[0].items[0].groups = [specGroup(1), addGroup(2), flavorGroup(3), flavorGroup(4, true)]
      return store('t13', { categories: cats })
    },
  },
  {
    id: 'T14', what: { zh: '多品牌店的品牌页、连锁分店', en: 'A brand of a store with several, an outlet of a chain' },
    build: () => store('t14', { categories: menu(24, 4), branch: { name: '好吃党 · 马卡蒂店', name_en: 'Yum Party · Makati' },
      brand: { id: 2, name: '好吃党', code: 'HC', color: '#1d6b52', is_main: false, dine_in: false, delivery: true, active: true },
      chain: { id: 3, slug: 'yum-party', name: '好吃党', name_en: 'Yum Party', outlets: 4, more: 3, store: '马卡蒂店' } }) },
  // the table's menu: the classic qr page and any template made for qr
  { id: 'T15', channel: 'qr', what: { zh: '扫码点单：桌号、已经下过一轮', en: 'A table by QR, one round sent' },
    build: () => store('t15', { categories: menu(24, 4) }) },
  // a store that sells services: only templates made for them
  {
    id: 'T16', kind: 'service', what: { zh: '服务店', en: 'A store selling services' },
    build: () => {
      const svc = (id, name, nameEn, price, min, o = {}) => item(id, 1, name, nameEn, price, { ...o, kind: 'service', delivery: false, pickup: false, dineIn: false,
        service: { dur_do: min, dur_wait: 0, dur_do2: 0, buffer_min: 5, online_bookable: true, price_from: false, staff_need: 1, chosen_fee: null,
          level_prices: [], staff_ids: [], room_kinds: [], book_shape: 'slot', where: 'visit' } })
      return store('t16', {
        branch: { service_modes: ['visit'], business_type: 'hair', name: '测试发型屋', name_en: 'Test Salon',
          booking_settings: { confirm: false, slot_min: 15, lead_min: 30, ahead_days: 30, change_min: 120, max_future: 3, no_shows: 2, staff_word: '', staff_word_en: '',
            chosen_fee: 5000, gender_pick: false, room_pick: false, notice: '迟到 15 分钟以上算爽约。', remind_off: false, rotation: 'fewest_any', chosen_counts: false,
            minors_parent: false, expired_card: '', comeback_weeks: 0, timed_late: '', home_trip: 30, home_lead_min: 120, class_wait_min: 120, class_late_min: 240, class_deduct: false } },
        categories: [{ id: 1, name: '剪发', name_en: 'Haircuts', sort: 0, required: false, items: [
          svc(1, '男士剪发 45 分钟', "Men's haircut 45 min", 30000, 45), svc(4, '男士剪发 60 分钟', "Men's haircut 60 min", 38000, 60),
          svc(2, '女士剪发', "Women's haircut", 50000, 60, { details: '洗、剪、吹，走之前教你在家怎么打理。' }), svc(3, '染发', 'Colour', 150000, 100)] }],
      })
    },
  },
]

function specGroup(id) {
  return { id, name: '份量', name_en: 'Size', min_select: 1, max_select: 1, pos: 0,
    options: [{ id: id * 10 + 1, name: '小份', name_en: 'Small', price_delta: 0, sold_out: false }, { id: id * 10 + 2, name: '大份', name_en: 'Large', price_delta: 1500, sold_out: false }] }
}
function addGroup(id) {
  return { id, name: '加料', name_en: 'Add-ons', min_select: 0, max_select: 3, pos: 1, qty: true,
    options: [{ id: id * 10 + 1, name: '加九层塔', name_en: 'Extra basil', price_delta: 1000, sold_out: false },
      { id: id * 10 + 2, name: '加蒜', name_en: 'Extra garlic', price_delta: 500, sold_out: false }, { id: id * 10 + 3, name: '加蛋', name_en: 'Egg', price_delta: 1500, sold_out: true }] }
}
function flavorGroup(id, many = false) {
  return { id, name: many ? '口味' : '辣度', name_en: many ? 'Flavour' : 'Spice', min_select: many ? 0 : 1, max_select: many ? 3 : 1, pos: id,
    options: (many ? [['少糖', 'Less sugar'], ['少冰', 'Less ice'], ['去冰', 'No ice']] : [['不辣', 'Not spicy'], ['微辣', 'Mild'], ['大辣', 'Hot']])
      .map(([n, e], k) => ({ id: id * 10 + k + 1, name: n, name_en: e, price_delta: 0, sold_out: false })) }
}

export const FIXTURE_IDS = FIXTURES.map(f => f.id)
// the store's address on the lab: its id in lower case
export const fixtureSlug = id => id.toLowerCase()
export function fixtureOf(id) { return FIXTURES.find(f => f.id === id || fixtureSlug(f.id) === id) ?? null }
export function fixtureStore(id) {
  const f = fixtureOf(id)
  if (!f) throw new Error(`no test store ${id}`)
  return f.build()
}
// what a store people book says of itself, its people and its first free times
// (GET /stores/:slug/booking and /booking/soon; docs/SERVICE_STORE_STYLE_DESIGN.md)
export function fixtureBooking(s) {
  const person = (id, name, o) => ({ id, name, photo: '', level_id: 0, level_name: '', bio: '', tags: [], certified: false, stars: 0, reviews: 0, ...o })
  return { staff_word: '', timezone: s.branch.timezone, levels: [], room_kinds: [], card_for: '', licensed: [], promotions: [], venues: [],
    staff: [person(1, 'Amy', { level_name: '总监', tags: ['短发', '染发'], stars: 4.9, reviews: 14, bio: '做了十年，擅长短发。' }), person(2, 'Ben', { tags: ['男士'] }), person(3, '一个名字特别特别长的发型师', {})],
    settings: { ...(s.branch.booking_settings ?? {}), visit: true, home: false, home_fee: [0, 0] } }
}
export function fixtureSoon(s, now = new Date()) {
  const first = s.categories.flatMap(c => c.items).find(i => i.kind === 'service')
  if (!first) return { item_id: 0, days: [], staff: [] }
  const day = n => new Date(now.getTime() + n * 86400e3).toLocaleDateString('en-CA', { timeZone: s.branch.timezone })
  return { item_id: first.id, days: Array.from({ length: 7 }, (_, n) => ({ day: day(n), first: n === 2 ? '' : n ? '10:00' : '17:30', full: n === 2 })),
    staff: [{ id: 1, next: day(0) + ' 17:30' }, { id: 2, next: day(1) + ' 10:00' }, { id: 3, next: '' }] }
}
// the table of T15: two guests, one round sent to the kitchen (a sitting the
// shell reads from GET /table-sessions/current)
export function fixtureTable(slug, s) {
  const [a, b] = s.categories[0].items
  const line = (it, qty, n) => ({ id: n, item_id: it.id, name: it.name, name_en: it.name_en, unit_price: it.price, qty, line_total: it.price * qty, options: [],
    note: '', batch_seq: 1, batch_source: 'table', prep_status: n === 1 ? 'preparing' : 'queued', served_at: null, gift: false })
  const items = [line(a, 2, 1), line(b, 1, 2)]
  const subtotal = items.reduce((n, l) => n + l.line_total, 0)
  // tax included at 12%, as the store's
  const tax = Math.round(subtotal * 1200 / 11200)
  return {
    access: { slug, store_name: s.branch.name, table_name: 'A3', mode: 'qr' },
    bill: { session_id: 1, table_id: 3, table_name: 'A3', status: 'open', guests: 2, opened_at: TODAY, closed_at: null, tags: [], moved_from: '', area: '', seats: 4,
      order: { id: 1, version: 1, currency: s.branch.currency, status: 'accepted', service_type: 'dine_in', items,
        totals: { subtotal, packaging_fee: 0, delivery_fee: 0, service_charge: 0, tax_amount: tax, tax_inclusive: true, tax_rate_bp: 1200, discount: 0,
          total: subtotal, promotion_id: 0, promotion_name: '', promotion_name_en: '', merchant_discount: 0, platform_subsidy: 0 } } },
  }
}
