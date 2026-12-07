// The pasted-message test set (docs/ADDRESS_PASTE_DESIGN.md section 10, Q9):
// 1400 messages, 200 in each of seven languages, as customers send them in
// WeChat, WhatsApp, LINE and Telegram, each with what it is to give.
//
// Each message is made of hand-written parts: a name (with a title or not), a
// number of the store's country written as people write it, an address of
// brian's first test set (web/tests/fixtures/address-units-7lang.json, with its
// Location and Details already marked by hand), a note for the rider, labels,
// a map link, a second number; put together in the ten ways of writing below.
// So the answer of each is known from how it was made, not from the rules.
//
// Write the set again (internal/app/testdata/paste-7lang.json.gz):
//   node internal/app/testdata/paste-7lang.mjs
import { readFileSync, writeFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const here = new URL('.', import.meta.url)
const rows = JSON.parse(readFileSync(new URL('../../../web/tests/fixtures/address-units-7lang.json', here), 'utf8'))

// the store's country for each language (as the address sets)
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const DIAL = { CN: '86', US: '1', TH: '66', FR: '33', AE: '971', MM: '95', KH: '855' }
// where the stores are (a map link puts the pin near them)
const NEAR = { CN: [31.2304, 121.4737], US: [37.7749, -122.4194], TH: [13.7563, 100.5018], FR: [48.8566, 2.3522],
  AE: [25.2048, 55.2708], MM: [16.8409, 96.1735], KH: [11.5564, 104.9282] }

// names: [as written, the name, the title]
const NAMES = {
  zh: [['张伟', '张伟', ''], ['王芳', '王芳', ''], ['李娜', '李娜', ''], ['刘洋', '刘洋', ''], ['陈静', '陈静', ''], ['杨帆', '杨帆', ''],
    ['林美玲', '林美玲', ''], ['欧阳娜娜', '欧阳娜娜', ''], ['陈志明', '陈志明', ''], ['黄晓明', '黄晓明', ''],
    ['王小姐', '王', 'ms'], ['李先生', '李', 'mr'], ['陈女士', '陈', 'ms'], ['张太太', '张', 'ms'], ['周先生', '周', 'mr'], ['吴小姐', '吴', 'ms']],
  en: [['John Smith', 'John Smith', ''], ['Emily Johnson', 'Emily Johnson', ''], ['Michael Brown', 'Michael Brown', ''],
    ['Sarah Davis', 'Sarah Davis', ''], ['Juan dela Cruz', 'Juan dela Cruz', ''], ['Maria Santos', 'Maria Santos', ''],
    ['Lisa Wong', 'Lisa Wong', ''], ["Robert O'Neil", "Robert O'Neil", ''], ['Mary-Ann Lee', 'Mary-Ann Lee', ''], ['Kevin', 'Kevin', ''],
    ['Mr. James Miller', 'James Miller', 'mr'], ['Ms Anna White', 'Anna White', 'ms'], ['Mrs. Karen Clark', 'Karen Clark', 'ms'],
    ['Miss Olivia Hall', 'Olivia Hall', 'ms'], ['Mr Tom Baker', 'Tom Baker', 'mr'], ['Ms. Grace Kim', 'Grace Kim', 'ms']],
  th: [['สมชาย ใจดี', 'สมชาย ใจดี', ''], ['สมหญิง รักดี', 'สมหญิง รักดี', ''], ['วิชัย ศรีสุข', 'วิชัย ศรีสุข', ''],
    ['มาลี บุญมา', 'มาลี บุญมา', ''], ['ประเสริฐ ทองคำ', 'ประเสริฐ ทองคำ', ''], ['นภา แสงทอง', 'นภา แสงทอง', ''], ['อนันต์', 'อนันต์', ''],
    ['กมล', 'กมล', ''], ['คุณสมชาย', 'สมชาย', ''], ['คุณนภา', 'นภา', ''], ['คุณ วิไล', 'วิไล', ''], ['นายวิชัย ศรีสุข', 'วิชัย ศรีสุข', 'mr'],
    ['นางสาวมาลี บุญมา', 'มาลี บุญมา', 'ms'], ['นางพรทิพย์ แก้วใส', 'พรทิพย์ แก้วใส', 'ms'], ['นาย ธนา มั่นคง', 'ธนา มั่นคง', 'mr'], ['คุณปิยะ', 'ปิยะ', '']],
  fr: [['Jean Dupont', 'Jean Dupont', ''], ['Marie Martin', 'Marie Martin', ''], ['Pierre Bernard', 'Pierre Bernard', ''],
    ['Sophie Petit', 'Sophie Petit', ''], ['Luc Moreau', 'Luc Moreau', ''], ['Camille Laurent', 'Camille Laurent', ''],
    ['Jean-Pierre Lefèvre', 'Jean-Pierre Lefèvre', ''], ['Élodie Roux', 'Élodie Roux', ''], ['Hélène', 'Hélène', ''], ['Théo Faure', 'Théo Faure', ''],
    ['M. Jean Dupont', 'Jean Dupont', 'mr'], ['Mme Claire Dubois', 'Claire Dubois', 'ms'], ['Mlle Chloé Garnier', 'Chloé Garnier', 'ms'],
    ['Monsieur Paul Girard', 'Paul Girard', 'mr'], ['Madame Anne Fournier', 'Anne Fournier', 'ms'], ['M. Hugo Blanc', 'Hugo Blanc', 'mr']],
  ar: [['أحمد علي', 'أحمد علي', ''], ['محمد حسن', 'محمد حسن', ''], ['فاطمة الزهراء', 'فاطمة الزهراء', ''], ['خالد عبدالله', 'خالد عبدالله', ''],
    ['مريم يوسف', 'مريم يوسف', ''], ['عمر سعيد', 'عمر سعيد', ''], ['نور الهدى', 'نور الهدى', ''], ['سارة محمود', 'سارة محمود', ''],
    ['يحيى إبراهيم', 'يحيى إبراهيم', ''], ['ليلى', 'ليلى', ''], ['السيد أحمد علي', 'أحمد علي', 'mr'], ['السيدة فاطمة حسن', 'فاطمة حسن', 'ms'],
    ['الآنسة مريم', 'مريم', 'ms'], ['السيد خالد', 'خالد', 'mr'], ['السيدة هدى سالم', 'هدى سالم', 'ms'], ['السيد يوسف عمر', 'يوسف عمر', 'mr']],
  my: [['အောင်ကျော်', 'အောင်ကျော်', ''], ['မောင်မောင်', 'မောင်မောင်', ''], ['ခင်မာဝင်း', 'ခင်မာဝင်း', ''], ['သန္တာ', 'သန္တာ', ''],
    ['ကျော်ဇင်', 'ကျော်ဇင်', ''], ['နီလာ', 'နီလာ', ''], ['ဇော်မင်း', 'ဇော်မင်း', ''], ['မြင့်မြင့်', 'မြင့်မြင့်', ''],
    ['သီတာ', 'သီတာ', ''], ['ဝင်းနိုင်', 'ဝင်းနိုင်', ''], ['ဦးအောင်ကျော်', 'အောင်ကျော်', 'mr'], ['ဒေါ်ခင်မာဝင်း', 'ခင်မာဝင်း', 'ms'],
    ['ဦး ဇော်မင်း', 'ဇော်မင်း', 'mr'], ['ဒေါ် နီလာ', 'နီလာ', 'ms'], ['ဦးဝင်းနိုင်', 'ဝင်းနိုင်', 'mr'], ['ဒေါ်သီတာ', 'သီတာ', 'ms']],
  km: [['សុខា', 'សុខា', ''], ['ដារ៉ា', 'ដារ៉ា', ''], ['ចាន់ធី', 'ចាន់ធី', ''], ['សុភា', 'សុភា', ''], ['វិចិត្រ', 'វិចិត្រ', ''],
    ['បុប្ផា', 'បុប្ផា', ''], ['សំណាង', 'សំណាង', ''], ['រតនា', 'រតនា', ''], ['សុខ ដារ៉ា', 'សុខ ដារ៉ា', ''], ['ចាន់ សុភា', 'ចាន់ សុភា', ''],
    ['លោក សុខា', 'សុខា', 'mr'], ['លោកស្រី ចាន់ធី', 'ចាន់ធី', 'ms'], ['អ្នកស្រី សុភា', 'សុភា', 'ms'], ['កញ្ញា បុប្ផា', 'បុប្ផា', 'ms'],
    ['លោកវិចិត្រ', 'វិចិត្រ', 'mr'], ['លោកស្រីរតនា', 'រតនា', 'ms']],
}

// mobile numbers: the digits after the trunk 0, written in four ways
const MOBILE = {
  CN: i => `1${'3589'[i % 4]}${'0123456789'[i % 10]}${String(10000000 + (i * 7919) % 89999999).padStart(8, '0')}`,
  US: i => `${415 + (i % 5) * 101}${555 + (i % 3)}${String(1000 + (i * 37) % 8999)}`,
  TH: i => `${'689'[i % 3]}${String(10000000 + (i * 7919) % 89999999)}`,
  FR: i => `${'67'[i % 2]}${String(10000000 + (i * 7919) % 89999999)}`,
  AE: i => `5${'0256'[i % 4]}${String(1000000 + (i * 7919) % 8999999)}`,
  MM: i => `9${'4572'[i % 4]}${String(10000000 + (i * 7919) % 89999999)}`,
  KH: i => `${['12', '92', '97', '17', '89'][i % 5]}${String(100000 + (i * 7919) % 899999)}`,
}
const group = (d, sizes) => { const out = []; let k = 0; for (const n of sizes) { out.push(d.slice(k, k + n)); k += n } if (k < d.length) out.push(d.slice(k)); return out.filter(Boolean) }
// how each country groups its numbers: at home (with the trunk 0), and after the code
const HOME = { CN: [3, 4, 4], US: [3, 3, 4], TH: [3, 3, 4], FR: [2, 2, 2, 2, 2], AE: [3, 3, 4], MM: [2, 3, 3, 3], KH: [3, 3, 3] }
const ABROAD = { CN: [3, 4, 4], US: [3, 3, 4], TH: [2, 3, 4], FR: [1, 2, 2, 2, 2], AE: [2, 3, 4], MM: [1, 3, 3, 3], KH: [2, 3, 3] }
function written(cc, local, way) {
  const home = (cc === 'US' || cc === 'CN' ? '' : '0') + local
  switch (way % 4) {
    case 0: return home
    case 1: return cc === 'US' ? `(${local.slice(0, 3)}) ${local.slice(3, 6)}-${local.slice(6)}` : group(home, HOME[cc]).join(' ')
    case 2: return `+${DIAL[cc]} ` + group(local, ABROAD[cc]).join(' ')
    case 3: return group(home, HOME[cc]).join(cc === 'FR' ? '.' : '-')
  }
}
const e164 = (cc, local) => `+${DIAL[cc]}${local}`

// notes for the rider, on a line of their own
const NOTES = {
  zh: ['到了打电话', '放门口就行，谢谢', '麻烦送上楼', '请不要按门铃', '到楼下打电话', '请尽快送达', '放外卖柜就好', '麻烦打电话给我'],
  en: ['Please call when you arrive', 'Leave it at the door', 'Call me upon arrival', 'Please ring the bell twice', "Don't knock, baby sleeping",
    'Text me when you are downstairs', 'Kindly leave it with the guard', 'Please hand it to reception'],
  th: ['กรุณาโทรก่อนส่ง', 'ฝากไว้ที่ป้อมยามได้เลย', 'ถึงแล้วโทรหาด้วยค่ะ', 'รบกวนวางหน้าประตู', 'อย่ากดกริ่งนะคะ', 'โทรหาก่อนนะคะ', 'กรุณาส่งที่ล็อบบี้'],
  fr: ["Merci d'appeler en arrivant", 'Laissez le colis devant la porte', "Sonnez à l'interphone svp", "Appelez-moi à l'arrivée",
    'Ne pas sonner, bébé dort', 'Déposer chez le gardien', 'Merci de laisser à l\'accueil'],
  ar: ['يرجى الاتصال عند الوصول', 'اترك الطلب عند الباب', 'الرجاء عدم رن الجرس', 'اتصل بي عند الوصول', 'من فضلك سلم الطلب للحارس', 'ضع الطلب عند الاستقبال'],
  my: ['ရောက်ရင် ဖုန်းဆက်ပါ', 'ဖုန်းဆက်ပြီးမှ ပို့ပေးပါ', 'ထားခဲ့ပေးပါ', 'ကျေးဇူးပြု၍ ဖုန်းဆက်ပါ', 'ရောက်လျှင် ဆက်သွယ်ပါ'],
  km: ['សូមទូរស័ព្ទមកពេលមកដល់', 'ទុកនៅមុខទ្វារ', 'សូមកុំចុចកណ្ដឹង', 'ដាក់នៅសន្តិសុខ', 'តេមកពេលដល់'],
}

// labels as each language writes them: name, phone, address
const LABELS = {
  zh: ['收货人：', '手机号码：', '详细地址：'], en: ['Name: ', 'Phone: ', 'Address: '], th: ['ชื่อ: ', 'เบอร์โทร: ', 'ที่อยู่: '],
  fr: ['Nom : ', 'Téléphone : ', 'Adresse : '], ar: ['الاسم: ', 'الهاتف: ', 'العنوان: '], my: ['အမည်: ', 'ဖုန်း: ', 'လိပ်စာ: '],
  km: ['ឈ្មោះ: ', 'ទូរស័ព្ទ: ', 'អាសយដ្ឋាន: '],
}
const COMMA = { zh: '，', ar: '، ', my: '၊ ' }

// a map link near the store, four ways
function link(cc, i) {
  const [lat0, lng0] = NEAR[cc]
  const lat = +(lat0 + ((i * 37) % 200 - 100) / 10000).toFixed(6), lng = +(lng0 + ((i * 53) % 200 - 100) / 10000).toFixed(6)
  const text = [`https://maps.google.com/?q=${lat},${lng}`, `https://www.google.com/maps/place/Home/@${lat},${lng},17z`,
    `${lat.toFixed(5)}, ${lng.toFixed(5)}`, `https://maps.apple.com/?ll=${lat},${lng}&q=Home`][i % 4]
  return { text, at: i % 4 === 2 ? [+lat.toFixed(5), +lng.toFixed(5)] : [lat, lng] }
}

const out = []
for (const lang of Object.keys(COUNTRY)) {
  const cc = COUNTRY[lang]
  rows.filter(r => r[0] === lang).forEach(([, address, location, details], i) => {
    const [nameText, name, title] = NAMES[lang][(i * 7) % NAMES[lang].length]
    const local = MOBILE[cc](i + lang.length * 1000), local2 = MOBILE[cc](i + 5000 + lang.length * 1000)
    const ph = written(cc, local, i), ph2 = written(cc, local2, i + 1)
    const notes = NOTES[lang], note = notes[i % notes.length]
    const [ln, lp, la] = LABELS[lang]
    const comma = COMMA[lang] ?? ', '
    const want = { name, title, phone: e164(cc, local), alt: [], address: location, details, note: '', point: null }
    let text
    switch (i % 10) {
      case 0: // labels, one a line (淘宝、京东 copy)
        text = `${ln}${nameText}\n${lp}${ph}\n${la}${address}`; break
      case 1: // one line, spaces (WeChat)
        text = `${nameText} ${ph} ${address}`; break
      case 2: // one line, commas
        text = `${nameText}${comma}${ph}${comma}${address}`; break
      case 3: // the number first, the name after it
        text = `${ph} ${nameText}\n${address}`; break
      case 4: // a line each, a note at the end
        text = `${nameText}\n${ph}\n${address}\n${note}`; want.note = note; break
      case 5: // the address first
        text = `${address}\n${nameText} ${ph}`; break
      case 6: // two numbers (Q10)
        text = `${nameText} ${ph} / ${ph2}\n${address}`; want.alt = [e164(cc, local2)]; break
      case 7: { // a map link
        const l = link(cc, i)
        text = `${nameText} ${ph}\n${address}\n${l.text}`; want.point = l.at; break
      }
      case 8: // no name
        text = `${ph}\n${address}`; want.name = ''; want.title = ''; break
      case 9: // English labels, a note
        text = `Name: ${nameText}\nPhone: ${ph}\nAddress: ${address}\nNote: ${note}`; want.note = note; break
    }
    out.push({ lang, country: cc, text, want })
  })
}
writeFileSync(new URL('paste-7lang.json.gz', here), gzipSync(JSON.stringify(out), { level: 9 }))
console.log(out.length, 'messages')
