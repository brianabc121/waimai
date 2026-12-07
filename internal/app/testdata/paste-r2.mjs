// The second pasted-message test set (docs/ADDRESS_PASTE_DESIGN.md section
// 19): brian 2026-12-08 asked for more messages, testing the reading from
// every side, in all seven languages. 7000 messages, 1000 a language, in 35
// ways of writing them (W01–W35 below), each way 28 or 29 messages.
//
// As in the first set (paste-7lang.mjs), every message is put together from
// parts whose answer is known: names, numbers of the store's country, the
// addresses of brian's four test sets (Location and Details marked by hand),
// notes, labels; so the answer comes from how it was made, not from the
// rules. What is new: the labels' other words, emoji for labels, a label on
// one line and its value on the next, everything on one line; separators
// (| ; tabs, several spaces, full-width commas, CRLF and blank lines); numbers
// written with 00, full-width or the language's own digits, two numbers with
// "or", a number stuck to the name or to the address, a number of another
// country; names after the address or on the last line, names in another
// script than the store's; a region and a street on two labelled lines, the
// address on two lines; Waze, Plus Codes, degrees-minutes-seconds, a link
// with no address; greetings and thanks; a message over 1000 letters; a
// part the customer says is something else (kinds).
//
//   node internal/app/testdata/paste-r2.mjs                 writes paste-r2.json.gz
//   node internal/app/testdata/paste-r2.mjs 777 x.json.gz   another set (seed 777)
import { readFileSync, writeFileSync } from 'node:fs'
import { gunzipSync, gzipSync } from 'node:zlib'

const here = new URL('.', import.meta.url)
const fix = (f) => new URL('../../../web/tests/fixtures/' + f, here)
const sets = [JSON.parse(readFileSync(fix('address-units-7lang.json'), 'utf8'))]
for (const f of ['address-units-7lang-r2.json.gz', 'address-units-7lang-r3.json.gz', 'address-units-7lang-r4.json.gz']) sets.push(JSON.parse(gunzipSync(readFileSync(fix(f)))))

const LANGS = ['zh', 'en', 'th', 'fr', 'ar', 'my', 'km']
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const DIAL = { CN: '86', US: '1', TH: '66', FR: '33', AE: '971', MM: '95', KH: '855', PH: '63', SG: '65' }
const NEAR = { CN: [31.2304, 121.4737], US: [37.7749, -122.4194], TH: [13.7563, 100.5018], FR: [48.8566, 2.3522],
  AE: [25.2048, 55.2708], MM: [16.8409, 96.1735], KH: [11.5564, 104.9282] }

// a small steady random, so the set is the same each time it is written
// node paste-r2.mjs [seed out.json.gz]: another set of the same ways, to check rules on messages they were not made for
let seed = +(process.argv[2] || 20261208)
const rnd = () => { seed = (seed * 1103515245 + 12345) % 2147483648; return seed / 2147483648 }
const pick = (a) => a[Math.floor(rnd() * a.length)]

// ---- names: [as written, the name, the title] ----
const NAMES = {
  zh: [['张伟', '张伟', ''], ['王芳', '王芳', ''], ['李娜', '李娜', ''], ['刘洋', '刘洋', ''], ['陈静', '陈静', ''], ['杨帆', '杨帆', ''],
    ['林美玲', '林美玲', ''], ['欧阳娜娜', '欧阳娜娜', ''], ['司马光明', '司马光明', ''], ['黄晓明', '黄晓明', ''], ['赵子龙', '赵子龙', ''],
    ['王小姐', '王', 'ms'], ['李先生', '李', 'mr'], ['陈女士', '陈', 'ms'], ['周先生', '周', 'mr'], ['吴小姐', '吴', 'ms'],
    ['陈志明先生', '陈志明', 'mr'], ['林美玲女士', '林美玲', 'ms'], ['郑小姐', '郑', 'ms'], ['孙先生', '孙', 'mr']],
  en: [['John Smith', 'John Smith', ''], ['Emily Johnson', 'Emily Johnson', ''], ['Michael Brown', 'Michael Brown', ''],
    ['Sarah Davis', 'Sarah Davis', ''], ['Juan dela Cruz', 'Juan dela Cruz', ''], ['Maria Santos', 'Maria Santos', ''],
    ['Lisa Wong', 'Lisa Wong', ''], ["Robert O'Neil", "Robert O'Neil", ''], ['Mary-Ann Lee', 'Mary-Ann Lee', ''], ['Kevin', 'Kevin', ''],
    ['David Nguyen', 'David Nguyen', ''], ['Priya Sharma', 'Priya Sharma', ''], ['Carlos Mendoza', 'Carlos Mendoza', ''],
    ['Mr. James Miller', 'James Miller', 'mr'], ['Ms Anna White', 'Anna White', 'ms'], ['Mrs. Karen Clark', 'Karen Clark', 'ms'],
    ['Miss Olivia Hall', 'Olivia Hall', 'ms'], ['Mr Tom Baker', 'Tom Baker', 'mr'], ['Ms. Grace Kim', 'Grace Kim', 'ms'], ['Mr. Daniel Park', 'Daniel Park', 'mr']],
  th: [['สมชาย ใจดี', 'สมชาย ใจดี', ''], ['สมหญิง รักดี', 'สมหญิง รักดี', ''], ['วิชัย ศรีสุข', 'วิชัย ศรีสุข', ''],
    ['มาลี บุญมา', 'มาลี บุญมา', ''], ['ประเสริฐ ทองคำ', 'ประเสริฐ ทองคำ', ''], ['นภา แสงทอง', 'นภา แสงทอง', ''], ['อนันต์', 'อนันต์', ''],
    ['กมล', 'กมล', ''], ['คุณสมชาย', 'สมชาย', ''], ['คุณนภา', 'นภา', ''], ['คุณ วิไล', 'วิไล', ''], ['นายวิชัย ศรีสุข', 'วิชัย ศรีสุข', 'mr'],
    ['นางสาวมาลี บุญมา', 'มาลี บุญมา', 'ms'], ['นางพรทิพย์ แก้วใส', 'พรทิพย์ แก้วใส', 'ms'], ['นาย ธนา มั่นคง', 'ธนา มั่นคง', 'mr'], ['คุณปิยะ', 'ปิยะ', ''],
    ['ศิริพร วงศ์ใหญ่', 'ศิริพร วงศ์ใหญ่', ''], ['ธนพล', 'ธนพล', ''], ['นางสาว อรุณี', 'อรุณี', 'ms'], ['คุณ ก้อย', 'ก้อย', '']],
  fr: [['Jean Dupont', 'Jean Dupont', ''], ['Marie Martin', 'Marie Martin', ''], ['Pierre Bernard', 'Pierre Bernard', ''],
    ['Sophie Petit', 'Sophie Petit', ''], ['Luc Moreau', 'Luc Moreau', ''], ['Camille Laurent', 'Camille Laurent', ''],
    ['Jean-Pierre Lefèvre', 'Jean-Pierre Lefèvre', ''], ['Élodie Roux', 'Élodie Roux', ''], ['Hélène', 'Hélène', ''], ['Théo Faure', 'Théo Faure', ''],
    ['Nicolas Mercier', 'Nicolas Mercier', ''], ['Léa Bonnet', 'Léa Bonnet', ''],
    ['M. Jean Dupont', 'Jean Dupont', 'mr'], ['Mme Claire Dubois', 'Claire Dubois', 'ms'], ['Mlle Chloé Garnier', 'Chloé Garnier', 'ms'],
    ['Monsieur Paul Girard', 'Paul Girard', 'mr'], ['Madame Anne Fournier', 'Anne Fournier', 'ms'], ['M. Hugo Blanc', 'Hugo Blanc', 'mr'],
    ['Mme Inès Lambert', 'Inès Lambert', 'ms'], ['Monsieur Karim Haddad', 'Karim Haddad', 'mr']],
  ar: [['أحمد علي', 'أحمد علي', ''], ['محمد حسن', 'محمد حسن', ''], ['فاطمة الزهراء', 'فاطمة الزهراء', ''], ['خالد عبدالله', 'خالد عبدالله', ''],
    ['مريم يوسف', 'مريم يوسف', ''], ['عمر سعيد', 'عمر سعيد', ''], ['نور الهدى', 'نور الهدى', ''], ['سارة محمود', 'سارة محمود', ''],
    ['يحيى إبراهيم', 'يحيى إبراهيم', ''], ['ليلى', 'ليلى', ''], ['عبدالرحمن الشامي', 'عبدالرحمن الشامي', ''], ['هند', 'هند', ''],
    ['السيد أحمد علي', 'أحمد علي', 'mr'], ['السيدة فاطمة حسن', 'فاطمة حسن', 'ms'], ['الآنسة مريم', 'مريم', 'ms'], ['السيد خالد', 'خالد', 'mr'],
    ['السيدة هدى سالم', 'هدى سالم', 'ms'], ['السيد يوسف عمر', 'يوسف عمر', 'mr'], ['الأستاذ سامي', 'سامي', 'mr'], ['السيدة رنا', 'رنا', 'ms']],
  my: [['အောင်ကျော်', 'အောင်ကျော်', ''], ['မောင်မောင်', 'မောင်မောင်', ''], ['ခင်မာဝင်း', 'ခင်မာဝင်း', ''], ['သန္တာ', 'သန္တာ', ''],
    ['ကျော်ဇင်', 'ကျော်ဇင်', ''], ['နီလာ', 'နီလာ', ''], ['ဇော်မင်း', 'ဇော်မင်း', ''], ['မြင့်မြင့်', 'မြင့်မြင့်', ''],
    ['သီတာ', 'သီတာ', ''], ['ဝင်းနိုင်', 'ဝင်းနိုင်', ''], ['ထက်ထက်', 'ထက်ထက်', ''], ['ဖြိုးဝေ', 'ဖြိုးဝေ', ''],
    ['ဦးအောင်ကျော်', 'အောင်ကျော်', 'mr'], ['ဒေါ်ခင်မာဝင်း', 'ခင်မာဝင်း', 'ms'], ['ဦး ဇော်မင်း', 'ဇော်မင်း', 'mr'], ['ဒေါ် နီလာ', 'နီလာ', 'ms'],
    ['ဦးဝင်းနိုင်', 'ဝင်းနိုင်', 'mr'], ['ဒေါ်သီတာ', 'သီတာ', 'ms'], ['ဦးထွန်းထွန်း', 'ထွန်းထွန်း', 'mr'], ['ဒေါ်မြင့်မြင့်', 'မြင့်မြင့်', 'ms']],
  km: [['សុខា', 'សុខា', ''], ['ដារ៉ា', 'ដារ៉ា', ''], ['ចាន់ធី', 'ចាន់ធី', ''], ['សុភា', 'សុភា', ''], ['វិចិត្រ', 'វិចិត្រ', ''],
    ['បុប្ផា', 'បុប្ផា', ''], ['សំណាង', 'សំណាង', ''], ['រតនា', 'រតនា', ''], ['សុខ ដារ៉ា', 'សុខ ដារ៉ា', ''], ['ចាន់ សុភា', 'ចាន់ សុភា', ''],
    ['ហេង សំណាង', 'ហេង សំណាង', ''], ['ស្រីនាង', 'ស្រីនាង', ''],
    ['លោក សុខា', 'សុខា', 'mr'], ['លោកស្រី ចាន់ធី', 'ចាន់ធី', 'ms'], ['អ្នកស្រី សុភា', 'សុភា', 'ms'], ['កញ្ញា បុប្ផា', 'បុប្ផា', 'ms'],
    ['លោកវិចិត្រ', 'វិចិត្រ', 'mr'], ['លោកស្រីរតនា', 'រតនា', 'ms'], ['លោក ហេង ដារ៉ា', 'ហេង ដារ៉ា', 'mr'], ['កញ្ញា ស្រីនាង', 'ស្រីនាង', 'ms']],
}
// a name of another script, as overseas customers write it: a Chinese name at a store abroad, an English one elsewhere
const FOREIGN = { zh: NAMES.en, en: NAMES.zh, th: NAMES.en, fr: NAMES.zh, ar: NAMES.en, my: NAMES.zh, km: NAMES.zh }

// ---- numbers ----
const MOBILE = {
  CN: i => `1${'3589'[i % 4]}${'0123456789'[i % 10]}${String(10000000 + (i * 7919) % 89999999).padStart(8, '0')}`,
  US: i => `${415 + (i % 5) * 101}${555 + (i % 3)}${String(1000 + (i * 37) % 8999)}`,
  TH: i => `${'689'[i % 3]}${String(10000000 + (i * 7919) % 89999999)}`,
  FR: i => `${'67'[i % 2]}${String(10000000 + (i * 7919) % 89999999)}`,
  AE: i => `5${'0256'[i % 4]}${String(1000000 + (i * 7919) % 8999999)}`,
  MM: i => `9${'4572'[i % 4]}${String(10000000 + (i * 7919) % 89999999)}`,
  KH: i => `${['12', '92', '97', '17', '89'][i % 5]}${String(100000 + (i * 7919) % 899999)}`,
  PH: i => `9${'1279'[i % 4]}${String(10000000 + (i * 7919) % 89999999)}`,
  SG: i => `${'89'[i % 2]}${String(1000000 + (i * 7919) % 8999999)}`,
}
const group = (d, sizes) => { const out = []; let k = 0; for (const n of sizes) { out.push(d.slice(k, k + n)); k += n } if (k < d.length) out.push(d.slice(k)); return out.filter(Boolean) }
const HOME = { CN: [3, 4, 4], US: [3, 3, 4], TH: [3, 3, 4], FR: [2, 2, 2, 2, 2], AE: [3, 3, 4], MM: [2, 3, 3, 3], KH: [3, 3, 3], PH: [4, 3, 4], SG: [4, 4] }
const ABROAD = { CN: [3, 4, 4], US: [3, 3, 4], TH: [2, 3, 4], FR: [1, 2, 2, 2, 2], AE: [2, 3, 4], MM: [1, 3, 3, 3], KH: [2, 3, 3], PH: [3, 3, 4], SG: [4, 4] }
const trunk = (cc) => (cc === 'US' || cc === 'CN' || cc === 'SG' ? '' : '0')
// written as at home, grouped at home, with +code, with 00code
function written(cc, local, way) {
  const home = trunk(cc) + local
  switch (way % 5) {
    case 0: return home
    case 1: return cc === 'US' ? `(${local.slice(0, 3)}) ${local.slice(3, 6)}-${local.slice(6)}` : group(home, HOME[cc]).join(' ')
    case 2: return `+${DIAL[cc]} ` + group(local, ABROAD[cc]).join(' ')
    case 3: return group(home, HOME[cc]).join(cc === 'FR' ? '.' : '-')
    case 4: return `+${DIAL[cc]}${local}`
  }
}
const e164 = (cc, local) => `+${DIAL[cc]}${local}`
// digits of the language (Thai, Arabic-Indic, Burmese, Khmer), else full-width
const DIGITS = { th: '๐๑๒๓๔๕๖๗๘๙', ar: '٠١٢٣٤٥٦٧٨٩', my: '၀၁၂၃၄၅၆၇၈၉', km: '០១២៣៤៥៦៧៨៩', zh: '０１２３４５６７８９', en: '０１２３４５６７８９', fr: '０１２３４５６７８９' }
const ownDigits = (lang, s) => s.replace(/[0-9]/g, d => DIGITS[lang][+d]).replace(/\+/g, lang === 'zh' || lang === 'en' || lang === 'fr' ? '＋' : '+')

// ---- words ----
const LABELS = {
  zh: { name: ['收货人', '收件人', '联系人', '姓名', '收货人姓名'], phone: ['手机号码', '电话', '联系电话', '手机', '联系方式'],
    region: ['所在地区', '地区', '省市区'], address: ['详细地址', '收货地址', '地址', '送货地址'], note: ['备注', '留言', '配送备注'] },
  en: { name: ['Name', 'Recipient', 'Contact', 'Full name', 'Receiver'], phone: ['Phone', 'Mobile', 'Tel', 'Contact number', 'Phone number'],
    region: ['City', 'Area', 'Region'], address: ['Address', 'Delivery address', 'Addr', 'Shipping address'], note: ['Note', 'Notes', 'Remarks', 'Instructions', 'Delivery instructions'] },
  th: { name: ['ชื่อ', 'ผู้รับ', 'ชื่อผู้รับ'], phone: ['เบอร์โทร', 'โทร', 'เบอร์', 'มือถือ', 'เบอร์ติดต่อ'],
    region: ['จังหวัด', 'เขต'], address: ['ที่อยู่', 'ที่อยู่จัดส่ง'], note: ['หมายเหตุ', 'โน้ต'] },
  fr: { name: ['Nom', 'Destinataire', 'Contact', 'Nom complet'], phone: ['Téléphone', 'Tél', 'Tel', 'Portable', 'Mobile'],
    region: ['Ville', 'Région'], address: ['Adresse', 'Adresse de livraison'], note: ['Note', 'Remarque', 'Instructions', 'Commentaire'] },
  ar: { name: ['الاسم', 'اسم المستلم', 'المستلم'], phone: ['الهاتف', 'رقم الهاتف', 'الجوال', 'الموبايل', 'رقم الجوال'],
    region: ['المدينة', 'المنطقة'], address: ['العنوان', 'عنوان التوصيل'], note: ['ملاحظة', 'ملاحظات'] },
  my: { name: ['အမည်', 'လက်ခံသူ', 'နာမည်'], phone: ['ဖုန်း', 'ဖုန်းနံပါတ်', 'ဆက်သွယ်ရန်'],
    region: ['မြို့နယ်', 'မြို့'], address: ['လိပ်စာ', 'ပို့ရမည့်လိပ်စာ'], note: ['မှတ်ချက်'] },
  km: { name: ['ឈ្មោះ', 'អ្នកទទួល'], phone: ['ទូរស័ព្ទ', 'លេខទូរស័ព្ទ', 'លេខទំនាក់ទំនង'],
    region: ['ខេត្ត/ក្រុង', 'ខណ្ឌ'], address: ['អាសយដ្ឋាន', 'អាសយដ្ឋានដឹកជញ្ជូន'], note: ['ចំណាំ', 'កំណត់សម្គាល់'] },
}
const COLON = { zh: ['：', ':'], en: [': ', ':', ' : '], th: [': ', ':', ' : '], fr: [' : ', ': '], ar: [': ', ':'], my: [': ', '：'], km: [': ', '៖ '] }
const EMOJI = { name: ['👤', '🙋', '👩'], phone: ['📞', '📱', '☎️'], address: ['📍', '🏠', '🏢'], note: ['📝', '💬'] }
const REGION = {
  zh: ['广东省 深圳市 南山区', '上海市 浦东新区', '北京市 朝阳区', '浙江省 杭州市 西湖区', '台湾省 台北市 大安区'],
  en: ['San Francisco, CA', 'Los Angeles, CA', 'New York, NY', 'Seattle, WA'],
  th: ['กรุงเทพมหานคร เขตวัฒนา', 'กรุงเทพมหานคร เขตบางรัก', 'เชียงใหม่ อำเภอเมือง'],
  fr: ['Paris 75011', 'Lyon 69002', 'Marseille 13001'],
  ar: ['دبي', 'أبوظبي', 'الشارقة'],
  my: ['ရန်ကုန်', 'မန္တလေး', 'နေပြည်တော်'],
  km: ['ភ្នំពេញ', 'ខណ្ឌចំការមន ភ្នំពេញ', 'សៀមរាប'],
}
const NOTES = {
  zh: ['到了打电话', '放门口就行，谢谢', '麻烦送上楼', '请不要按门铃', '到楼下打电话', '请尽快送达', '放外卖柜就好', '麻烦打电话给我', '放前台', '到了微信联系'],
  en: ['Please call when you arrive', 'Leave it at the door', 'Call me upon arrival', 'Please ring the bell twice', "Don't knock, baby sleeping",
    'Text me when you are downstairs', 'Kindly leave it with the guard', 'Please hand it to reception', 'Leave at the lobby'],
  th: ['กรุณาโทรก่อนส่ง', 'ฝากไว้ที่ป้อมยามได้เลย', 'ถึงแล้วโทรหาด้วยค่ะ', 'รบกวนวางหน้าประตู', 'อย่ากดกริ่งนะคะ', 'โทรหาก่อนนะคะ', 'กรุณาส่งที่ล็อบบี้'],
  fr: ["Merci d'appeler en arrivant", 'Laissez le colis devant la porte', "Sonnez à l'interphone svp", "Appelez-moi à l'arrivée",
    'Ne pas sonner, bébé dort', 'Déposer chez le gardien', "Merci de laisser à l'accueil"],
  ar: ['يرجى الاتصال عند الوصول', 'اترك الطلب عند الباب', 'الرجاء عدم رن الجرس', 'اتصل بي عند الوصول', 'من فضلك سلم الطلب للحارس', 'ضع الطلب عند الاستقبال'],
  my: ['ရောက်ရင် ဖုန်းဆက်ပါ', 'ဖုန်းဆက်ပြီးမှ ပို့ပေးပါ', 'ထားခဲ့ပေးပါ', 'ကျေးဇူးပြု၍ ဖုန်းဆက်ပါ', 'ရောက်လျှင် ဆက်သွယ်ပါ'],
  km: ['សូមទូរស័ព្ទមកពេលមកដល់', 'ទុកនៅមុខទ្វារ', 'សូមកុំចុចកណ្ដឹង', 'ដាក់នៅសន្តិសុខ', 'តេមកពេលដល់'],
}
const HELLO = {
  zh: ['你好', '老板你好', '您好！', '你好，麻烦送到这里'], en: ['Hi!', 'Hello', 'Hi po!', 'Good morning'], th: ['สวัสดีค่ะ', 'สวัสดีครับ'],
  fr: ['Bonjour', 'Bonsoir'], ar: ['مرحبا', 'السلام عليكم'], my: ['မင်္ဂလာပါ'], km: ['សួស្តី', 'ជម្រាបសួរ'],
}
const THANKS = {
  zh: ['谢谢', '谢谢老板！', '辛苦了'], en: ['Thanks!', 'Thank you so much', 'Salamat po'], th: ['ขอบคุณค่ะ', 'ขอบคุณครับ'],
  fr: ['Merci !', 'Merci beaucoup'], ar: ['شكرا', 'شكرا جزيلا'], my: ['ကျေးဇူးတင်ပါတယ်'], km: ['អរគុណ', 'អរគុណច្រើន'],
}
const OR = { zh: '或', en: 'or', th: 'หรือ', fr: 'ou', ar: 'أو', my: 'သို့မဟုတ်', km: 'ឬ' }
const COMMA = { zh: '，', ar: '، ', my: '၊ ', km: ' ' }
const OTHER = { CN: 'US', US: 'CN', TH: 'SG', FR: 'CN', AE: 'PH', MM: 'TH', KH: 'CN' }

// ---- places ----
function near(cc, i) {
  const [lat0, lng0] = NEAR[cc]
  return [+(lat0 + ((i * 37) % 200 - 100) / 10000).toFixed(6), +(lng0 + ((i * 53) % 200 - 100) / 10000).toFixed(6)]
}
// a Plus Code of ten digits, and the middle of its square
const OLC = '23456789CFGHJMPQRVWX'
function plus(lat, lng) {
  const a = Math.floor((lat + 90) * 8000), b = Math.floor((lng + 180) * 8000)
  let code = ''
  for (let k = 4; k >= 0; k--) code += OLC[Math.floor(a / 20 ** k) % 20] + OLC[Math.floor(b / 20 ** k) % 20]
  return { code: code.slice(0, 8) + '+' + code.slice(8), at: [(a + 0.5) / 8000 - 90, (b + 0.5) / 8000 - 180] }
}
function dms(v, pos, neg) {
  const h = v >= 0 ? pos : neg, x = Math.abs(v), d = Math.floor(x), m = Math.floor((x - d) * 60), s = +((x - d - m / 60) * 3600).toFixed(1)
  return { text: `${d}°${m}'${s}"${h}`, v: (d + m / 60 + s / 3600) * (v >= 0 ? 1 : -1) }
}

// ---- the addresses: [address as written, Location, Details], from brian's four sets ----
const ADDR = Object.fromEntries(LANGS.map(l => [l, sets.flatMap(s => s.filter(r => r[0] === l).map(r => [r[1], r[2], r[3]]))]))

const WAYS = [
  ['W01', '标签四行（淘宝）：姓名、号码、地区、详细地址分行', 'labels'],
  ['W02', '标签换说法（收件人/联系电话/送货地址…）', 'labels'],
  ['W03', '标签全在一行', 'labels'],
  ['W04', '标签顺序打乱：地址、号码、姓名', 'labels'],
  ['W05', '表情当标签（👤📞📍）', 'labels'],
  ['W06', '标签一行、内容在下一行', 'labels'],
  ['W07', '标签加备注', 'labels'],
  ['W08', '竖线分隔一行', 'separators'],
  ['W09', '分号分隔一行', 'separators'],
  ['W10', '制表符或几个空格分隔', 'separators'],
  ['W11', 'Windows 换行、空行、首尾空格', 'separators'],
  ['W12', '号码 00 国家码开头', 'phones'],
  ['W13', '号码全角数字或本地数字（泰、阿、缅、高棉）', 'phones'],
  ['W14', '两个号码用“或”连起来', 'phones'],
  ['W15', '号码紧贴姓名', 'phones'],
  ['W16', '号码紧贴地址', 'phones'],
  ['W17', '别国号码（带 +）', 'phones'],
  ['W18', '号码写成 +国家码不空格', 'phones'],
  ['W19', '姓名在最后一行', 'names'],
  ['W20', '姓名在地址后、同一行', 'names'],
  ['W21', '外文名（中文店写英文名、外国店写中文名）', 'names'],
  ['W22', '没有姓名', 'names'],
  ['W23', '地址分两行（地点一行、门牌一行）', 'address'],
  ['W24', '无标签：地区一行、地址一行', 'address'],
  ['W25', '地址后面逗号接备注', 'address'],
  ['W26', '只有地址和备注', 'address'],
  ['W27', '只有姓名和号码，没有地址', 'address'],
  ['W28', 'Waze 链接', 'location'],
  ['W29', 'Plus Code', 'location'],
  ['W30', '度分秒坐标', 'location'],
  ['W31', '只有链接，没写地址', 'location'],
  ['W32', '开头问候、结尾道谢', 'noise'],
  ['W33', '超过 1000 字（后面一长串分隔线）', 'noise'],
  ['W34', '顾客把姓名那段改成“不要”', 'kinds'],
  ['W35', '顾客把一段说成备注', 'kinds'],
]

const out = []
for (const lang of LANGS) {
  const cc = COUNTRY[lang], L = LABELS[lang], comma = COMMA[lang] ?? ', '
  const addrs = ADDR[lang]
  for (let i = 0; i < 1000; i++) {
    const [wayId, , family] = WAYS[i % WAYS.length]
    const w = i % WAYS.length
    const [address, location, details] = addrs[(i * 97 + LANGS.indexOf(lang) * 13) % addrs.length]
    const [nameText, name, title] = pick(NAMES[lang])
    const local = MOBILE[cc](i + 7 * 1000 + LANGS.indexOf(lang) * 3000), local2 = MOBILE[cc](i + 9000 + LANGS.indexOf(lang) * 3000)
    const ph = written(cc, local, i), ph2 = written(cc, local2, i + 2)
    const note = pick(NOTES[lang])
    const colon = pick(COLON[lang])
    const lab = (k) => pick(L[k]) + colon
    const want = { name, title, phone: e164(cc, local), alt: [], address: location, details, note: '', point: null, cut: false }
    let text, kinds
    switch (wayId) {
      case 'W01': { const region = pick(REGION[lang])
        text = `${lab('name')}${nameText}\n${lab('phone')}${ph}\n${lab('region')}${region}\n${lab('address')}${address}`
        want.address = region + ' ' + location; break }
      case 'W02': text = `${lab('name')}${nameText}\n${lab('phone')}${ph}\n${lab('address')}${address}`; break
      case 'W03': text = `${lab('name')}${nameText} ${lab('phone')}${ph} ${lab('address')}${address}`; break
      case 'W04': text = `${lab('address')}${address}\n${lab('phone')}${ph}\n${lab('name')}${nameText}`; break
      case 'W05': text = `${pick(EMOJI.name)} ${nameText}\n${pick(EMOJI.phone)} ${ph}\n${pick(EMOJI.address)} ${address}`; break
      case 'W06': text = `${lab('name').trim()}\n${nameText}\n${lab('phone').trim()}\n${ph}\n${lab('address').trim()}\n${address}`; break
      case 'W07': text = `${lab('name')}${nameText}\n${lab('phone')}${ph}\n${lab('address')}${address}\n${lab('note')}${note}`; want.note = note; break
      case 'W08': text = `${nameText} | ${ph} | ${address}`; break
      case 'W09': text = `${nameText}; ${ph}; ${address}`; break
      case 'W10': text = i % 2 ? `${nameText}\t${ph}\t${address}` : `${nameText}    ${ph}    ${address}`; break
      case 'W11': text = `  ${nameText}\r\n\r\n${ph}  \r\n${address}\r\n\r\n`; break
      case 'W12': text = `${nameText} 00${DIAL[cc]} ${group(local, ABROAD[cc]).join(' ')}\n${address}`; break
      case 'W13': text = `${nameText}\n${ownDigits(lang, ph)}\n${address}`; break
      case 'W14': text = `${nameText} ${ph} ${OR[lang]} ${ph2}\n${address}`; want.alt = [e164(cc, local2)]; break
      case 'W15': text = `${nameText}${trunk(cc) + local}\n${address}`; break
      // stuck to the address; an address starting with a number keeps one space (P6)
      case 'W16': text = `${nameText}\n${ph}${/^[0-9]/.test(address) ? ' ' : ''}${address}`; break
      case 'W17': { const oc = OTHER[cc], ol = MOBILE[oc](i)
        text = `${nameText} +${DIAL[oc]} ${group(ol, ABROAD[oc]).join(' ')}\n${address}`; want.phone = e164(oc, ol); break }
      case 'W18': text = `${nameText} +${DIAL[cc]}${local}\n${address}`; break
      case 'W19': text = `${address}\n${ph}\n${nameText}`; break
      case 'W20': text = `${address} ${nameText}\n${ph}`; break
      case 'W21': { const [t2, n2, ti2] = pick(FOREIGN[lang])
        text = `${t2} ${ph}\n${address}`; want.name = n2; want.title = ti2; break }
      case 'W22': text = `${ph}\n${address}`; want.name = ''; want.title = ''; break
      case 'W23': {
        // the place on a line, the unit on the next (only where the unit is apart in the address)
        if (details && address.replace(/\s+/g, '') === (location + details).replace(/\s+/g, '')) text = `${nameText} ${ph}\n${location}\n${details}`
        else text = `${nameText} ${ph}\n${address}`
        break }
      case 'W24': { const region = pick(REGION[lang])
        text = `${nameText}\n${ph}\n${region}\n${address}`; want.address = region + ' ' + location; break }
      case 'W25': text = `${nameText} ${ph}\n${address}${comma}${note}`; want.note = note; break
      case 'W26': text = `${address}\n${note}`; Object.assign(want, { name: '', title: '', phone: '', note }); break
      case 'W27': text = `${nameText} ${ph}`; Object.assign(want, { address: '', details: '' }); break
      case 'W28': { const [lat, lng] = near(cc, i)
        text = `${nameText} ${ph}\n${address}\nhttps://waze.com/ul?ll=${lat}%2C${lng}&navigate=yes`; want.point = [lat, lng]; break }
      case 'W29': { const p = plus(...near(cc, i))
        text = `${nameText} ${ph}\n${address}\n${p.code}`; want.point = p.at.map(x => +x.toFixed(6)); break }
      case 'W30': { const [lat, lng] = near(cc, i), a = dms(lat, 'N', 'S'), b = dms(lng, 'E', 'W')
        text = `${nameText} ${ph}\n${address}\n${a.text} ${b.text}`; want.point = [+a.v.toFixed(6), +b.v.toFixed(6)]; break }
      case 'W31': { const [lat, lng] = near(cc, i)
        text = `${nameText}\n${ph}\nhttps://www.google.com/maps?q=${lat},${lng}`; Object.assign(want, { address: '', details: '', point: [lat, lng] }); break }
      case 'W32': text = `${pick(HELLO[lang])}\n${nameText} ${ph}\n${address}\n${pick(THANKS[lang])}`; break
      case 'W33': text = `${nameText} ${ph}\n${address}\n` + '-'.repeat(40) + '\n' + ('—'.repeat(30) + '\n').repeat(40); want.cut = true; break
      case 'W34': {
        text = `${nameText} ${ph}\n${address}`
        kinds = [{ at: [0, nameText.length], kind: 'none' }]; want.name = ''; want.title = ''; break }
      case 'W35': {
        text = `${nameText}\n${ph}\n${address}\n${note}`
        const k = text.lastIndexOf(note)
        kinds = [{ at: [k, k + note.length], kind: 'note' }]; want.note = note; break }
    }
    out.push({ id: `${lang}-${String(i + 1).padStart(4, '0')}`, lang, country: cc, way: wayId, family, text, ...(kinds ? { kinds } : {}), want })
  }
}
writeFileSync(process.argv[3] || new URL('paste-r2.json.gz', here), gzipSync(JSON.stringify(out), { level: 9 }))
if (!process.argv[3]) writeFileSync(new URL('paste-r2-ways.json', here), JSON.stringify(WAYS.map(([id, what, family]) => ({ id, what, family })), null, 1) + '\n')
console.log(out.length, 'messages')
