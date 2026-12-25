// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md):
// "4001 trump tower makati" and "makati Trump tower 4001" are the place
// "trump tower makati" and the unit 4001. Plain rules, no model (section 4):
// units with a mark first (Unit 1203, 12F, #12-03, 12楼1203室, and in the
// other languages of section 16: ห้อง 1203, شقة 12, အခန်း 12, បន្ទប់ 12,
// appartement 12), then a bare number where a unit is written; a street's
// house number ("No. 12", "เลขที่ 12", "رقم 12"), a building's own number, a
// postcode or a lot stay in the address. Only one unit, the first, with the
// pieces next to it; what is not sure is left alone. Tested by itself
// (tests/unitsplit.test.mjs) and on brian's test set (tests/unitset.test.mjs).

import { behind, seesBehind } from './lookbehind.ts'

// from: where the unit starts in the text given, to: where it ends (for the mark
// over the address box); address: the text without it.
// parts: the pieces taken together into it ("40F", "4001"), to say each is not a unit.
// spans: where each part of it is, when it is written in two places ("Room 2306 | … | rear
// loading bay", section 18); from and to are the first.
// building: a building of a compound found with the unit ("5棟" in "111號5棟，1525室"), which is part of
// the address, not the unit (section 20): left out of from, to and spans, and in address.
export interface UnitSpan {
  unit: string; address: string; from: number; to: number; parts?: string[]; spans?: { from: number; to: number }[]
  building?: { s: string; from: number; to: number }
}

export interface UnitOpts {
  // places: the store's city, province and district, to tell a postcode ("Makati 1227")
  places?: (string | undefined | null)[]
  // skip: units said not to be one (lower case)
  skip?: string[]
  // keep: a unit put in front of a place chosen for it, taken as a unit whatever follows
  keep?: string
  // country: the store's (ISO code). A number by itself before a building's name is
  // a unit in the Philippines ("4001 trump tower"); elsewhere it is the house number
  // ("12 Oak Close", "๒๗๒ ซอยร่มสน") unless a tower or the like follows it (section 16).
  // Not known: as in the Philippines.
  country?: string | null
  // typed: what staff wrote in the unit box themselves. Where the address has it word
  // for word, the rules missed it: it is the unit there too (section 17).
  typed?: string
}

// Units with a mark: floors, rooms, blocks ("12楼1203室", "5栋2单元801", "Unit 1203",
// "12F", "#12-03"). Chinese ones are taken whole, the floor with the room after
// it (section 14): "地下室3楼", "B1层", "负一楼", "3楼301", "5F-2", "5楼之2",
// "A座1201", "3号楼1205", "5栋2单元801"; Chinese numerals and traditional
// characters too ("三樓"). A street's house number ("65号") is never one.
const HAN_N = '一二三四五六七八九十两兩〇零'
const NUM = `[\\d${HAN_N}]{1,3}`
// a building, a block or a stairway: "A座", "5栋", "3号楼", "A梯" (not "65号楼下" or "12号楼前", by No. 65 or 12)
// ("A-13棟", "26/5棟", "22号塔楼", round 4)
const BLD = `(?:[A-Za-z]-\\d{1,4}|\\d{1,4}\\/\\d{1,3}|[A-Za-z\\d]{1,4}|[${HAN_N}]{1,3})\\s*(?:栋|棟|幢|座|梯|[号號]?塔[楼樓]|[号號][楼樓](?![下上顶頂底前后後旁对對门門口边邊梯]))`
const UNI = `(?:\\d{1,5}\\/\\d{1,3}|${NUM})\\s*(?:单元|單元)`
// a floor: "3楼", "三樓", "12层", "5F"; below the ground "地下室3楼", "地下一层", "负一楼", "-1楼", "B1层"
// ("149F号" is a house number with a letter, not the 149th floor)
const FLR = `(?:(?:地下室?|负|負)\\s*[-－]?|[-－Bb])?${NUM}(?:\\s*(?:楼|层|樓|層)|[Ff](?![A-Za-z号號]))`
// what a room, a shop, an office, a bed, a parking space or a gate is called after its number:
// "301室", "101号室", "1203号房", "301铺", "301號舖", "12床", "221號辦公室", "820号商铺", "1916號店面",
// "2309號車位", "3号门" (not "12号门口", "12号门市", "12号门诊": by No. 12)
const ROOM_END = '(?:[号號]?室|[号號]房|房|[号號]?[铺舖鋪]|床位?|[号號]?(?:[办辦]公室|商[铺舖鋪]|店[铺舖面]|[车車]位|[门門](?![市口牌诊診店面])))'
// a room's letter after it: "2402室-E"
const ROOM = `(?:[A-Za-z]?\\d{1,5}(?:\\/\\d{1,3})?(?:-?[A-Za-z])?|[A-Za-z])\\s*${ROOM_END}(?:-[A-Za-z](?![A-Za-z]))?`
// the room right after a floor or a block: "301", "-2", "之2", "之一", "1201号", "A室", "1012/6号房"
const AFTER = `(?:\\s*${ROOM}|之[${HAN_N}]{1,3}|(?:[-－之]\\s*)?[A-Za-z]?\\d{1,5}[A-Za-z]?(?:\\/\\d{1,3})?(?:\\s*(?:${ROOM_END}|[号號]))?)`
// a floor in Roman numerals, I to XXX: "Floor VIII", "VIII樓", "ชั้น V", "ជាន់ IV", "VII ထပ်", "الطابق II"
const ROMAN = '(?=[IVX])X{0,3}(?:IX|IV|V?I{0,3})(?![A-Za-z\\d])'
// not inside a number or a word ("12345楼" is no floor), but right after one when the unit starts in Chinese ("Park 12地下室")
export const CN_UNIT = behind('(?:(?=[^\\dA-Za-z\\-－])|(?<![\\dA-Za-z]))(?:' + [
  `(?:${BLD}\\s*)?(?:${UNI}\\s*)?${FLR}${AFTER}?`,
  `(?:${BLD}\\s*)?${UNI}${AFTER}?`,
  `${BLD}${AFTER}?`,
  ROOM,
  // said what it is: "房号1203", "单位 12" ("门牌281号" is the street's house number, not one)
  '(?:房[号號]|房[间間][号號]?|[单單]位)\\s*[:：]?\\s*[A-Za-z]?\\d{1,5}[A-Za-z]?(?:-\\d{1,5})?',
  // an entrance or a stairway with its number before it: "5号入口", "11号楼梯", "4號樓梯" (round 4)
  `${NUM}\\s*[号號]\\s*(?:入口|[楼樓]梯)`,
  // an entrance in brackets after the room: "2304室 (入口4)"
  '(?<=[(（]\\s*)入口\\s*\\d{1,3}',
  // a loading bay: "卸货区7号月台"
  '卸[货貨][区區]\\s*\\d{1,3}\\s*[号號]?\\s*(?:月[台臺])?',
  // the basement itself, the ground floor; "B3", "L3-12", "B1-05" written by a Chinese address (a basement, a mall's level)
  '地下室',
  // (the ground floor by itself, or before its room: "地面层，014室"; not "地面层停车场", a car park)
  '地面[层層楼樓](?=\\s*(?:$|[,，;；|/／、]|[A-Za-z]?\\d))',
  // a floor in Roman numerals: "VIII樓", "III楼"
  `(?<![A-Za-z])${ROMAN}\\s*[楼樓层層]`,
  '(?<=\\p{Script=Han}\\s*)[BbLl]\\d{1,2}(?:-\\d{1,4})?(?![\\dA-Za-z])',
  // building, unit and room with dashes by a Chinese address: "万科城5-1-302", "12号1-302"
  // (not "12-14号", house numbers; not a phone number)
  '(?<=\\p{Script=Han}\\s*)(?<!(?:电话|電話|手机|手機|[Tt][Ee][Ll])[:：]?\\s*)\\d{1,3}(?:-\\d{1,3})?-\\d{2,5}(?![\\d-]|\\s*[号號弄巷])',
].join('|') + ')', 'gu')
export const EN_UNIT = behind([
  '\\b(?:unit|rm|room|flat|apt|apartment|suite|shop|stall|kiosk)\\.?\\s*#?\\s*[A-Za-z\\d-]{1,8}(?:\\/\\d{1,4})?\\b',
  // floors: "12F", "12/F", "G/F", "UG/F", "20th floor", "3rd flr", "Level 3", "Fl. 12", "ground floor"
  '\\b\\d{1,3}\\s*\\/?\\s*F\\b(?![号號])',
  '\\b(?:G|UG|LG|M|B\\d{0,2})\\s*\\/\\s*F\\b',
  '\\b\\d{1,3}(?:st|nd|rd|th)?\\s*(?:floor|flr|fl)\\b\\.?(?!\\s*\\.?\\s*\\d)',
  '\\b(?:level|lvl|floor|flr|fl)\\.?\\s*\\d{1,3}\\b',
  '\\bground\\s*(?:floor|flr|fl)\\b',
  // "Basement level B2", "basement 1"
  '\\bbasement\\s*(?:level\\s*)?B?\\d{1,2}\\b',
  // "#12-03", "#B1-05"; a mall's "L3-12", "B1-05"
  '#\\s*[A-Za-z]?\\d{1,3}-\\d{1,5}\\b',
  '\\b[LB]\\d{1,2}-\\d{1,4}\\b',
].map(x => `(?:${x})`).join('|'), 'gi')

// Section 16: the words for a unit in the other languages of brian's test set
// (English and French beyond the above, Thai, Arabic, Burmese, Khmer), each with
// its number or letter after it ("ห้อง 1203", "شقة C12", "အခန်း 827/18",
// "បន្ទប់លេខ 2815", "appartement 708"), or before it ("8 ထပ်", "9e étage").
const L = (s: string) => s.trim().split(/\s+/).join('|')
// a unit's number: "1203", "C12", "2015/8", "2619-C", "# 1610", "-2" (not "B10 / 279": a house number after it)
const ID = '#?\\s*(?:-(?=\\d))?[A-Za-z]?\\d{1,5}[A-Za-z]?(?:[/-](?:\\d{1,5}[A-Za-z]?|[A-Za-z]\\d{0,5}))?(?![\\p{L}\\p{N}])'
// a building's letter: "Building E", "ตึก C", "مبنى B", "တိုက် D", "អគារ F" ("Tower 2" is a name)
const LETTER = '[A-Za-z](?![\\p{L}\\p{N}])'
// where a part of the address starts: the start, after a comma or the like, after two spaces
const PART = '(?<=(?:^|[,，;；|/／(（[［\\n:：—–、،؛၊])\\s*|\\s{2})'
// English and French words that are a unit only where a part starts ("…, Office 806", not "Post Office 2";
// "…, place 1511" a parking space, not "Ayala Place 2")
const LAT_PART = L(`office door gate dock bay bureau local porte quai poste place chambre entrance entry entrée entree
  parking\\s+(?:space|slot|bay|lot) place\\s+de\\s+parking parking car\\s*park piso planta unidad depto departamento apto oficina puerta`)
// … and anywhere
const LAT_ANY = L('ste appt appartement logt logement niveau étage etage sous-sol boutique escalier stairwell staircase')
const LAT_BLD = L('tower building bldg block bloc wing bâtiment bât bat tour')
// what follows a building's letter when it is glued to the town before it ("Bordeauxbâtiment F appartement 114")
const LAT_NEXT = L('room rm unit flat apt appt appartement suite ste office bureau floor level niveau étage fl porte door')
export const INTL_UNIT = behind([
  `${PART}(?:${LAT_PART})\\.?\\s*${ID}`,
  `(?<![\\p{L}\\p{N}])(?:${LAT_ANY})\\.?\\s*${ID}`,
  `${PART}(?:${LAT_BLD})(?:\\.\\s*|\\s+)${LETTER}`,
  `(?:${LAT_BLD})(?:\\.\\s*|\\s+)${LETTER}(?=\\s*,?\\s*(?:${LAT_NEXT})(?![\\p{L}]))`,
  // "9e étage", "1er étage"
  `(?<!\\p{N})\\d{1,3}\\s*(?:e|è|ème|eme|er|re)\\s+étage`,
  // Thai: room, floor, basement, door, parking, shop, office, loading bay; "ช. 19" a floor
  `(?:${L('ห้อง ชั้นใต้ดิน ชั้น ประตูห้อง ประตู ที่จอดรถ ร้านเลขที่ สำนักงาน ช่องขนถ่าย ล็อก ล็อค แผง บูธ ยูนิต ทางเข้า บันได')})\\s*${ID}`,
  `(?<![\\p{L}\\p{M}])ช\\.\\s*${ID}`,
  `(?:ตึก|อาคาร)\\s*${LETTER}`,
  // the ground floor: "ชั้นล่าง", "မြေညီထပ်", "ជាន់ផ្ទាល់ដី", "rez-de-chaussée"
  `(?:ชั้นล่าง|မြေညီထပ်|ជាន់ផ្ទាល់ដី)(?![\\p{L}\\p{M}])`,
  `${PART}(?:rez-de-chaussée|rez-de-chaussee|rdc)(?![\\p{L}])`,
  // Arabic: flat, room, floor, door, gate, basement, parking, unit, office, shop, loading dock
  `(?<![\\p{L}\\p{M}])(?:ال)?(?:${L('شقة غرفة طابق دور باب بوابة قبو موقف وحدة مكتب محل معرض مدخل درج')})\\s*${ID}`,
  `(?<=\\p{Script=Arabic})ال(?:طابق|دور)\\s*${ID}`,
  `(?<![\\p{L}\\p{M}])رصيف(?:\\s+تحميل)?\\s*${ID}`,
  `(?<![\\p{L}\\p{M}])(?:ال)?(?:قبو|طابق|دور)\\s+(?:ال)?(?:${L('أول اول ثاني ثالث رابع خامس أرضي ارضي')})(?![\\p{L}])`,
  `(?:${L('مبنى عمارة برج البرج بلوك جناح')})\\s*${LETTER}`,
  // Burmese: room, office, shop, door, parking, unloading place, gate; "8 ထပ်", "26 လွှာ", "မြေအောက် ၅ ထပ်" floors
  `(?:${L('အခန်းတွဲ အခန်း ရုံးခန်း ဆိုင်ခန်း တံခါး ကားရပ်ရန်အကွက် ကားရပ်နေရာ ကုန်ချနေရာ ဂိတ် ဝင်ပေါက် ယူနစ် လှေကား')})\\s*${ID}`,
  `(?<!\\p{N})(?:မြေအောက်\\s*)?-?\\d{1,3}\\s*(?:အ?ထပ်|လွှာ)`,
  `(?:တိုက်|အဆောက်အအုံ)\\s*${LETTER}`,
  // Khmer: room, basement, floor, office, stall, parking, door, entrance, loading place, shop
  `(?:${L('បន្ទប់ ជាន់ក្រោមដី ជាន់ ការិយាល័យ តូប ចំណត ទ្វារ ច្រកចូល កន្លែងដាក់ទំនិញ ហាង យូនីត ជណ្តើរ ជណ្ដើរ')})(?:ទី|លេខ)?\\s*${ID}`,
  `(?:អគារ|ប្លុក)\\s*${LETTER}`,
].map(x => `(?:${x})`).join('|'), 'giu')
// Kept apart for their capitals: a basement standing by itself ("…, B2, parking space 9", "…, B2 door marked
// Deliveries"; not "B2 L3", block 2 lot 3); a building glued to the town before it ("ManchesterBuilding C")
const CASED = behind([
  `${PART}B-?\\d{1,2}(?=\\s*(?:$|[,;|)]|\\s+(?![Ll](?:ot)?\\.?\\s*\\d)\\p{Ll}))`,
  `(?<=\\p{Ll})(?:Tower|Building|Bldg|Block|Bloc|Wing)\\.?\\s*[A-Z](?![\\p{L}\\p{N}])`,
  // … or to a building's number ("DriveBuilding 25Apt 186", "Troènesbâtiment 1appartement 2791", round 4)
  `(?<=[\\p{L}\\d])(?:Floor|Level|Room|Unit|Flat|Suite|Apt)\\.?\\s*\\d{1,5}(?![\\p{L}\\p{N}])`,
  `(?<=\\d)(?:appartement|appt|apt|étage|chambre|bureau|porte)\\.?\\s*\\d{1,5}(?![\\p{L}\\p{N}])`,
  // a door written last, after the town ("…, Nantes porte 1891"; not "Post Office 2": a name in capitals)
  `(?<=\\p{Lu}\\p{Ll}+\\s+)(?:porte|door|appt|bureau|chambre)\\.?\\s*\\d{1,5}[A-Za-z]?(?=\\s*$)`,
  // a floor in Roman numerals: "Floor VIII", "ชั้น V", "ជាន់ IV", "VII ထပ်", "الطابق II", "étage IV"
  `(?<![\\p{L}])(?:Floor|FLOOR|floor|Level|LEVEL|level|Flr\\.?|Fl\\.|étage|niveau|ชั้น|ជាន់(?:ទី)?|(?:ال)?(?:طابق|دور))\\s*${ROMAN}`,
  `(?<![\\p{L}\\p{N}])${ROMAN}\\s*(?:အ?ထပ်|လွှာ|(?:e|è|ème|er)\\s+étage)`,
].map(x => `(?:${x})`).join('|'), 'gu')
// pieces that go with a unit next to them, never alone: "(Tower D, 16F, # 1610)", "quai 12 / poste 25",
// "ช่องขนถ่าย 7 / จุด 26", "رصيف تحميل 14 / موقع 8", "ကုန်ချနေရာ 2 / အကွက် 28", "… / ច្រក 18"
// … and, starting a part after another (not the first: "Bldg 5 Rm 203 UP Diliman"), a building with its number before the room ("| Building 520, Room 520", "| อาคาร 773
// ห้อง 773", "| တိုက် 564၊ အခန်း 564"; not a tower or a block, "Tower 2", "12/F, Block 3" are names) or an entrance ("| 2棟，入口2，右手邊傳達室")
const WEAK = behind([
  `(?:#\\s*\\d{1,5}[A-Za-z]?|(?:จุด|موقع|အကွက်|ច្រក)\\s*\\d{1,5})(?![\\p{L}\\p{N}])`,
  `(?<=[,，;；|/／\\n、،؛၊]\\s*)(?:Building|Bldg\\.?|bâtiment|bât\\.|อาคาร|ตึก|တိုက်|အဆောက်အအုံ|مبنى|عمارة|برج|អគារ|ប្លុក)\\s*\\d{1,4}[A-Za-z]?(?![\\p{L}\\p{N}])`,
  `(?<=(?:^|[,，;；|/／\\n、])\\s*)入口\\s*\\d{1,3}(?!\\d)`,
].join('|'), 'gu')
// A street's house number said as one: never a unit ("No. 390", "nº 38", "เลขที่ 345", "رقم 122",
// "منزل رقم 14", "အမှတ်(302E)", "ផ្ទះលេខ 175", "门牌281号", and "#467 ផ្លូវ…" before a street)
const NUMP = '\\d{1,5}[A-Za-z]?(?:\\s*[/-]\\s*\\d{1,5}[A-Za-z]?)?'
const STREET_AHEAD = 'ផ្លូវ|មហាវិថី|ถนน|ถ\\.|ซอย|ซ\\.|شارع|ش\\.|طريق|\\S*လမ်း'
export const HOUSE_MARK = behind([
  `(?<![\\p{L}\\p{N}])(?:no|nr|n°|nº)\\.?\\s*${NUMP}`,
  `(?<!ร้าน)(?:บ้าน)?เลขที่\\s*${NUMP}`,
  `(?<![\\p{L}\\p{M}])(?:منزل\\s*)?(?:رقم|منزل)\\s*${NUMP}`,
  `(?:အိမ်)?အမှတ်\\s*\\(?\\s*${NUMP}\\s*\\)?`,
  `ផ្ទះលេខ\\s*${NUMP}`,
  `[门門]牌\\s*${NUMP}`,
  `(?<![\\p{L}\\p{N}])#\\s*${NUMP}(?=\\s*(?:${STREET_AHEAD}))`,
].map(x => `(?:${x})`).join('|'), 'giu')

// Digits of other scripts as plain ones, one for one, so that places in the text stay
// (Arabic, Persian, Devanagari, Bengali, Thai, Lao, Burmese, Khmer); "−2" a minus.
const ZEROS = [0x0660, 0x06F0, 0x0966, 0x09E6, 0x0E50, 0x0ED0, 0x1040, 0x17E0]
const NATIVE = /[٠-٩۰-۹०-९০-৯๐-๙໐-໙၀-၉០-៩−]/g
const ascii = (s: string) => s.replace(NATIVE, c => {
  const n = c.charCodeAt(0)
  return n === 0x2212 ? '-' : String(n - ZEROS.find(z => n >= z && n <= z + 9)!)
})

// Section 20: a building of a compound, its word with a number or a letter ("5棟", "B座", "3号楼", "五栋",
// "Building E", "Tower D", "Block G", "bât. F", "tour C", "อาคาร G", "ตึก C", "مبنى B", "البرج R", "بلوك G",
// "တိုက် B", "အဆောက်အအုံ N", "អគារ F", "ប្លុក E"). Buildings of one compound can be hundreds of metres
// apart: the building is where the order goes, part of the address; it is found, searched, kept with it
// (in the address book one entry a building). A stairway (梯), a unit (单元), an entrance stay with the unit.
// Its number may be a letter and a number, or two numbers ("Building E-23", "อาคาร 15/6", "A-13棟", "26/5棟", round 4)
const BID = '(?:[A-Za-z]-?\\d{1,4}|\\d{1,4}(?:/\\d{1,3})?|[A-Za-z])(?![\\p{L}\\p{N}])'
const BLDG_WORD = `栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓](?![下上顶頂底前后後旁对對门門口边邊梯])`
const BLDG = behind([
  `(?:[A-Za-z]-\\d{1,4}|\\d{1,4}/\\d{1,3}|[A-Za-z]?\\d{1,4}[A-Za-z]?|[A-Za-z]{1,2}|[${HAN_N}]{1,3})\\s*(?:${BLDG_WORD})`,
  `(?<![\\p{L}])(?:building|block|tower|bâtiment|bloc|tour)\\s+${BID}`,
  `(?<![\\p{L}])(?:bldg|blk|bât)(?:\\.\\s*|\\s+)${BID}`,
  // "ทาวเวอร์ 28", "บล็อก C-20", "عمارة رقم 2", "ဘလောက် C-20", "တိုက်အမှတ် 5", "တာဝါ 24", "អគារលេខ 6", "អគារខ្ពស់ 6"
  `(?:อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة(?:\\s*رقم)?|တိုက်(?:အမှတ်)?|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ(?:លេខ|ខ្ពស់)?|ប្លុក)\\s*${BID}`,
].map(x => `(?:${x})`).join('|'), 'giu')
// … glued to the word before it: "ManchesterBuilding P", "Strasbourgbâtiment S", "Portland, ORBuilding P" (the
// unit's rules find these); with a number, "DriveBuilding 25Apt 186", "Troènesbâtiment 1appartement 2791" (not
// "detour 5": "tour" and "bloc" end words)
const BLDG_GLUED = behind([
  `(?<=\\p{Ll})(?:Tower|Building|Bldg|Block|Bloc|bâtiment|bloc|tour)\\.?\\s*[A-Z](?![\\p{L}\\p{N}])`,
  `(?<=\\p{Lu}{2})(?:Tower|Building|Bldg|Block)\\.?\\s*[A-Z](?![\\p{L}\\p{N}])`,
  `(?<=\\p{Ll})(?:Tower|Building|Bldg|Block|bâtiment)\\.?\\s*\\d{1,4}(?!\\p{N})(?=[^\\p{L}]|$|${L('Room Unit Flat Suite Apt Floor Level appartement appt étage chambre bureau porte')})`,
].join('|'), 'gu')

// the first building in m from `from` to `to`
function buildingAt(m: string, from = 0, to = m.length): { from: number; to: number } | null {
  const t = m.slice(from, to)
  const hit = [...t.matchAll(BLDG), ...t.matchAll(BLDG_GLUED)].sort((a, b) => a.index! - b.index!)[0]
  return hit ? { from: from + hit.index!, to: from + hit.index! + hit[0].trimEnd().length } : null
}

// buildingIn: the building said in an address (section 20), not one in a street's house number; null when none.
export function buildingIn(text: string): { s: string; from: number; to: number } | null {
  const s = plain(text), m = ascii(s)
  // a house number in its own words is its number ("عمارة رقم 2", "တိုက်အမှတ် 5"); one in where not to go is not the address's
  const house = hits(HOUSE_MARK, m), not = avoided(m)
  for (let k = 0; k < m.length;) {
    const b = buildingAt(m, k)
    if (!b) return null
    if (!house.some(h => meets(b, h) && !(b.from < h.from && h.to <= b.to)) && !not.some(n => n.from <= b.from && b.to <= n.to)) return { s: s.slice(b.from, b.to), from: b.from, to: b.to }
    k = b.to
  }
  return null
}

const HAN_NUM: Record<string, number> = { 一: 1, 二: 2, 两: 2, 兩: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9, 〇: 0, 零: 0 }
// buildingKey: a building as its number or letter alone, the way the address book tells two apart:
// "5棟", "5栋", "五栋", "5号楼", "Building 5", "อาคาร ๕" are all "5"; "B座", "Tower B" "b".
export function buildingKey(b: string): string {
  const t = ascii(plain(b)).normalize('NFKC').toLowerCase()
    .replace(/栋|棟|幢|座|[号號]?塔[楼樓]|[号號][楼樓]|building|bldg\.?|block|blk\.?|tower|bâtiment|bât\.?|bloc|tour|อาคาร|ตึก|ทาวเวอร์|บล็อก|مبنى|بلوك|البرج|برج|عمارة|رقم|တိုက်|အမှတ်|ဘလောက်|တာဝါ|အဆောက်အအုံ|អគារ|លេខ|ខ្ពស់|ប្លុក|[\s.]/gu, '')
    // "Building 016" is 16
    .replace(/^0+(?=\d)/, '')
  // Chinese numerals: "五" 5, "十二" 12, "二十" 20
  if (/^[一二两兩三四五六七八九十〇零]+$/.test(t)) {
    if (!t.includes('十')) return [...t].map(c => HAN_NUM[c]).join('')
    const [a, b2] = t.split('十')
    return String((a ? HAN_NUM[a] : 1) * 10 + (b2 ? HAN_NUM[b2] : 0))
  }
  return t
}

// withBuilding: a place chosen for an address typed with its building, with the building (section 20):
// after it in Chinese ("…雨杉路111號5棟"), in front of it in the other languages ("Building E, 324 …").
// The place says it already ("Avida Tower 2"): as it is.
export function withBuilding(line: string, b: string | undefined | null): string {
  if (!b) return line
  const has = buildingIn(line)
  if (has && buildingKey(has.s) === buildingKey(b)) return line
  const l = line.trim()
  if (/\p{Script=Han}/u.test(l)) return /[\p{Script=Han}\p{N}]$/u.test(l) ? l + b : `${l} ${b}`
  return `${b}${joiner(l).replace('，', ', ')}${l}`
}

// withoutBuilding: the address without its building, to ask again when nothing was found with it.
export function withoutBuilding(text: string): string {
  const b = buildingIn(text)
  return b ? tidy(joinCuts(plain(text).slice(0, b.from) + '\u0000' + plain(text).slice(b.to))) : text
}

// weak: never a unit alone; note: what the rider is told; bare: a number without a mark ("4001")
interface Piece { from: number; to: number; weak?: boolean; note?: boolean; bare?: boolean }
const hits = (re: RegExp, m: string): Piece[] => [...m.matchAll(re)].map(x => ({ from: x.index!, to: x.index! + x[0].trimEnd().length }))
const meets = (a: Piece, b: Piece) => a.from < b.to && b.from < a.to

// marksOf: the unit pieces with a mark in m (digits made plain), overlapping ones as one,
// none on a street's house number.
function marksOf(m: string): Piece[] {
  const house = hits(HOUSE_MARK, m)
  const all: Piece[] = []
  for (const re of [CN_UNIT, EN_UNIT]) {
    for (const x of m.matchAll(re)) {
      const u = x[0].trimEnd()
      // a digit, a Chinese mark with Chinese numerals ("负一楼"), or a floor said in words ("G/F",
      // "ground floor"); "Suites" is a name
      if (/\d/.test(u) || (re === CN_UNIT ? /[楼层室房元栋棟幢座樓層铺舖床]/.test(u) : /\/\s*F$|ground/i.test(u))) all.push({ from: x.index!, to: x.index! + u.length })
    }
  }
  all.push(...hits(INTL_UNIT, m), ...hits(CASED, m), ...hits(WEAK, m).map(p => ({ ...p, weak: true })))
  for (const p of all) {
    // a "#" written right before it is its own: "| #1514室"
    if (p.from > 0 && m[p.from - 1] === '#' && !/[\p{L}\p{N}]/u.test(m[p.from - 2] ?? '')) p.from--
    // a building by itself goes with a unit next to it, never alone: it is part of the address (section 20)
    const b = buildingAt(m, p.from, p.to)
    if (b && b.from === p.from && b.to === p.to) p.weak = true
  }
  // "546F Osprey Bend": a house number with a letter; no building has 200 floors
  const tall = (p: Piece) => { const t = m.slice(p.from, p.to); return /^\d{3}\s*\/?\s*F$/i.test(t) && parseInt(t) >= 200 }
  const ok = all.filter(p => p.to > p.from && !house.some(h => meets(p, h)) && !tall(p))
  ok.sort((a, b) => a.from - b.from || b.to - a.to)
  const out: Piece[] = []
  for (const p of ok) {
    const last = out[out.length - 1]
    if (last && p.from < last.to) { last.to = Math.max(last.to, p.to); last.weak = last.weak && p.weak }
    else out.push({ ...p })
  }
  return out
}

// unitMarks: every unit with a mark in s, in order; pieces found by both kinds
// of mark ("5F" in "5F-2") are one.
export function unitMarks(s: string): { at: number; s: string }[] {
  return marksOf(ascii(s)).filter(p => !p.weak).map(p => ({ at: p.from, s: s.slice(p.from, p.to) }))
}

const words = (s: string) => new Set(s.trim().split(/\s+/))
// a street's house number comes before these ("6750 Ayala Ave", "12 Oak Close", "165 rue des Saules")
// (and in Malay, Indonesian, Thai, Spanish: "12 Jalan Ampang", "Soi 12", "Calle 5")
const STREET = words(`st street ave avenue av road rd blvd boulevard drive dr lane ln highway hwy ext extension
  close crescent mews way grove terrace
  jalan jln jl lorong lrg persiaran lebuh lebuhraya soi thanon calle kalye
  rue chemin allée allee impasse passage montée montee route cours quai bd
  row wharf quay`)
// … or these, in their scripts ("๒๗๒ ซอยร่มสน", "#256 ផ្លូវ…", "١٨١ شارع…", "403 ကြာနီလမ်း")
const STREET_RE = new RegExp(`^(?:${STREET_AHEAD})`)
// a building's own number comes after these ("Tower 2", "Phase 3"): a unit there has three digits or more
const BUILDING = words('tower towers residences residence condo condominium building bldg place plaza suites center centre mall hotel court heights manor mansion gardens garden square park city phase wing menara wisma')
// outside the Philippines, a bare number is a unit only by these: "4001 Trump Tower", "Menara Prestige 1205"
const TOWER = words('tower towers residences residence condo condominium building bldg mansion menara wisma')
// numbers of a village, an area, a lot or a road's kilometre: never a unit
const AREA = words('brgy barangay purok zone sitio blk block lot km sector district village subd subdivision')
// names a postcode can sit by, beside the store's own
const PLACES = ['metro manila', 'manila', 'ncr', 'philippines']
// a bare number written as a unit: 4001, 4001A, #4001, 40-01, L-1
const BARE = /^#?(?:\d{2,5}[a-z]?|\d{1,3}-[a-z\d]{1,4}|[a-z]-\d{1,4})$/i
// a Chinese street's name ends with these; a number after it is the house number
const CN_STREET = /(?:[路街道巷弄段里鄰邻村]|大道)$/
// 7-Eleven is where people meet, not a unit
const SHOP = /^#?7-?11$/

interface Tok { s: string; w: string; from: number; to: number; cut: boolean }
const word = (s: string) => s.toLowerCase().replace(/^[("'[]+|[)"'\].:]+$/g, '')
const digits = (s: string) => (s.match(/\d/g) ?? []).length
// (a minus before a number stays: "-1楼" is below the ground; brackets left empty go)
const tidy = (s: string) => s.replace(/\s+/g, ' ').replace(/[(（[［]\s*[)）\]］]/g, ' ').replace(/\s+([,，;；、،؛၊])/g, '$1')
  .replace(/([,，;；、،؛၊|])(?:\s*[,，;；、،؛၊|—–/／])+/g, '$1')
  .replace(/^(?:[\s,，;；、.。|/／—–،؛၊:：·•…\u200b]|-(?!\d)|#(?!\s*\p{N}))+|[\s,，;；、\-|/／—–،؛၊(（:：·•…#\u200b]+$/gu, '')
// full-width letters and digits (and # - /) as plain ones, one for one, so places in the text stay;
// Chinese punctuation stays as typed ("3號門，東側外送櫃")
// a zero-width space or a line separator between parts is a new line; a narrow no-break space a space
// shown: what is given back, the text as typed with full-width letters and digits made plain the same
// way; a zero-width space stays where it was ("…111號\u200b5棟"), one for one with plain()
const shown = (s: string) => s.replace(/[０-９Ａ-Ｚａ-ｚ＃－／]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xFEE0)).replace(/\u202f/g, ' ')
const plain = (s: string) => s.replace(/[０-９Ａ-Ｚａ-ｚ＃－／]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xFEE0))
  .replace(/[\u200b\u2028\u2029]/g, '\n').replace(/\u202f/g, ' ')

function tokens(s: string): Tok[] {
  const out: Tok[] = []
  for (const m of s.matchAll(/[^\s,，;；、،؛၊|]+/g)) {
    const from = m.index!, to = from + m[0].length
    out.push({ s: m[0], w: word(m[0]), from, to, cut: false })
  }
  // cut: a comma (or the like) between this word and the next
  for (let i = 0; i < out.length - 1; i++) out[i].cut = /[,，;；、،؛၊|]/.test(s.slice(out[i].to, out[i + 1].from))
  return out
}

// placeBy: a place's name right before ts[i] (side -1) or right after it (side 1)
function placeBy(ts: Tok[], i: number, side: -1 | 1, places: string[]): boolean {
  const one = ts[i + side]?.w, two = side < 0 ? [ts[i - 2]?.w, one].join(' ') : [one, ts[i + 2]?.w].join(' ')
  return [one, two].some(x => !!x && (places.includes(x) || places.includes(x.replace(/\s+city$/, ''))))
}

// numberName: a building named by its number ("6789 Tower", brian 2026-12-22): a number right before a
// building's word, where the rest of the address names nothing but that word, the town, and a unit
// ("6789 Tower Makati", "6789 Tower 12F", "6789 Tower 1203"). Without the number the address is
// only "tower", which finds nothing: the number is the building's name, not the unit.
// "4001 trump tower" still has a name ("trump"): 4001 is its unit. marked: the pieces with a mark.
function numberName(ts: Tok[], i: number, places: string[], marked: Piece[]): boolean {
  if (!/^\d{2,5}$/.test(ts[i].w) || ts[i].cut || !BUILDING.has(ts[i + 1]?.w ?? '')) return false
  const rest = ts.filter((t, j) => j !== i && !marked.some(p => meets(t, p))).map(t => t.w)
  const towns = [...places, ...places.map(p => p.replace(/\s+city$/, ''))].map(p => p.split(/\s+/)).sort((a, b) => b.length - a.length)
  for (let k = 0; k < rest.length;) {
    const w = rest[k]
    if (BUILDING.has(w) || BARE.test(w) || /^\d{1,5}$/.test(w) || !/[\p{L}\p{N}]/u.test(w)) { k++; continue }
    const town = towns.find(p => p.every((x, n) => rest[k + n] === x))
    if (!town) return false
    k += town.length
  }
  return true
}

// bare: a number standing by itself at ts[i] reads as a unit; ph: the Philippines' way (or not known).
function bare(ts: Tok[], i: number, places: string[], ph: boolean): boolean {
  const t = ts[i]
  if (!BARE.test(t.w) || SHOP.test(t.w)) return false
  // part of a phone number: numbers next to each other, seven digits or more
  let a = i, b = i
  while (a > 0 && /^\d+$/.test(ts[a - 1].w) && !ts[a - 1].cut) a--
  while (b < ts.length - 1 && /^\d+$/.test(ts[b + 1].w) && !ts[b].cut) b++
  if (b > a && ts.slice(a, b + 1).reduce((n, x) => n + digits(x.w), 0) >= 7) return false
  // a house number: a street word comes before any building word, up to three words on
  let tower = false
  for (let j = i + 1; j <= i + 3 && j < ts.length; j++) {
    if (BUILDING.has(ts[j].w)) { tower = TOWER.has(ts[j].w); break }
    if (STREET.has(ts[j].w) || STREET_RE.test(ts[j].w) || /^[路街道巷弄号號]/.test(ts[j].w)) return false
    if (ts[j].cut) break
  }
  // five digits after a place's name or a comma: a postcode ("…, 55100 Kuala Lumpur", "Bangkok 10110");
  // a unit has five only at the start or after a building's name
  if (/^\d{5}$/.test(t.w) && i > 0 && !BUILDING.has(ts[i - 1].w)) return false
  const lead = i === 0 || ts[i - 1].cut
  // a postcode: four digits after the city ("Makati 1227"), or starting a part before it ("…, 1210 Metro Manila")
  if (/^\d{4}$/.test(t.w) && (placeBy(ts, i, -1, places) || (lead && placeBy(ts, i, 1, places)))) return false
  // elsewhere a number in front is the house number, unless a tower or the like follows it
  if (lead) return ph || tower
  const prev = ts[i - 1].w
  // after a street, also a Chinese one ("人民路 128", "忠孝东路四段 100"): its house number
  if (AREA.has(prev) || STREET.has(prev) || CN_STREET.test(prev)) return false
  // after "电话", "Tel": a phone number ("电话 555-0123")
  if (/(?:电话|電話|手机|手機|tel|phone|mobile|cp|cell)[:：]?$/i.test(prev)) return false
  // after a building's name or any other word: three digits or more ("Tower 2" is a name)
  return digits(t.w) >= 3 && (ph || TOWER.has(prev))
}

// What the rider is told after the unit (section 16.4): "北侧服务台", "电梯旁置物架", "left of the
// service lift", "porte marquée Livraisons", "ประตูข้างทางลาด", "المدخل المطل على المواقف",
// "အနောက်ဘက် ကုန်ချနေရာ", "ទ្វារជិតផ្លាកពណ៌ខៀវ". It goes with the unit: highlighted, and into the unit
// box. Only a whole part of the address, at the end of its part (after a comma, a dash, the unit or a
// Chinese street's house number), that starts with a word for such a place and names no street or town.
const CN_FAC = new RegExp(`(?:${L(`前[台臺] 服[务務][台臺] 收[货貨][台臺] [传傳][达達]室 [门門][卫衛]室? 保安(?:室|亭)? [岗崗]亭
  (?:快[递遞]|外[卖賣]|外送|包裹|[储儲]物|寄存)[柜櫃] 置物架 [货貨]架 [门門]口 入口 出口 月[台臺] [电電]梯[口旁边邊]
  [楼樓]梯口 大[堂厅廳] 信箱 [邮郵]箱 [驿驛]站 [东西南北后後侧側正小大边邊偏][门門]`)})$`, 'u')
// a town, a street, a house number or a landmark: not a note ("深圳市罗湖区东门", "国贸地铁站A出口" are places)
const CN_NOT = /[省市区區县縣镇鎮乡鄉路街巷弄号號]|站(?!$)|地[铁鐵]|[车車]站|[机機][场場]|[医醫]院|[学學]校|大[学學]|公[园園]|[广廣][场場]|大[厦廈]|中心|商[场場]|小[区區]|花[园園]/u
const LAT_FAC = L(`doors? gate gatehouse lift elevator lobby reception concierge desk counter lockers? mailroom mailbox
  bay dock ramp entrance entry exit car\\s*park carpark parking garage guard guardhouse security porch stairs?
  staircase stairwell sign booth intercom porte portail entrée accueil loge consigne casier boîte quai ascenseur
  monte-charge escalier rampe gardien conciergerie interphone digicode guichet comptoir réception hall shelf shelves
  puerta portería porteria recepción recepcion conserjería conserjeria buzón buzon casilleros? entrada ascensor`)
const LAT_REL = L(`left right beside behind next near by facing opposite front back rear side marked north south east west
  inside outside across under upstairs downstairs main service loading parcel delivery deliveries
  côté près gauche droite derrière devant marquée marqué latérale latéral arrière face fond nord sud est ouest
  livraisons livraison principale principal junto lado frente detrás detras izquierda derecha`)
const word_ = (x: string) => behind(`(?<![\\p{L}])(?:${x})(?![\\p{L}])`, 'iu')
const LAT_HAS = word_(LAT_FAC), LAT_HOW = word_(LAT_REL)
const LAT_HEAD = new RegExp(`^(?:${LAT_FAC}|${LAT_REL}|the|at|use|à|au)(?![\\p{L}])`, 'iu')
// what the rider is told to do: "Leave at the parcel locker by Gate 15", "dejar junto a la puerta 11"
const LAT_DO = new RegExp(`^(?:${L(`leave drop deliver hand put bring call ring knock text dejar entregar llamar tocar
  déposer deposer laisser livrer sonner appeler frapper`)})(?![\\p{L}])`, 'iu')
// the number of a gate, a door or an entrance in it ("by Gate 15", "puerta 11"), and a code in brackets
// after it ("(D-550)"), are the note's own
const FAC_NO = behind(`((?<![\\p{L}])(?:${LAT_FAC}))\\s+#?\\d{1,4}[A-Za-z]?(?![\\p{L}\\p{N}])`, 'giu')
const CODE = /^\s*[(（]\s*[A-Za-z]{1,3}-?\d{1,5}\s*[)）]/
const TH_HEAD = new RegExp(`^(?:${L('ประตู ทางเข้า ทางออก เคาน์เตอร์ ป้อมยาม ตู้ โต๊ะ จุดรับ จุดส่ง ล็อบบี้ ลิฟต์ ลานจอด ฝาก รปภ นิติ แผนกต้อนรับ')})`, 'u')
const TH_NOT = /(?:^|\s)(?:ต\.|อ\.|จ\.|แขวง|เขต|ถ\.|ถนน|ซ\.|ซอย|หมู่|กรุงเทพ)/u
// … and says where or what for ("ประตูน้ำ", Pratunam, is a place)
const TH_HOW = /ข้าง|หน้า|หลัง|ติด|ฝั่ง|ด้าน|ใกล้|ตรงข้าม|ซ้าย|ขวา|รับ|ส่ง|ประชาสัมพันธ์/u
const KM_HEAD = new RegExp(`^(?:${L('ទុក ច្រកចូល ច្រកចេញ ប៉ុស្តិ៍ ទ្វារ តុ ទូ ខាងឆ្វេង ខាងស្តាំ ខាងមុខ ខាងក្រោយ ជណ្តើរ កន្លែងទទួល កន្លែងដាក់ សន្តិសុខ បញ្ជរ')})`, 'u')
const KM_NOT = /សង្កាត់|ខណ្ឌ|ក្រុង|ខេត្ត|រាជធានី|ស្រុក|ឃុំ|ភូមិ|បុរី|ផ្ទះលេខ/u
const KM_HOW = /ក្បែរ|ជិត|ខាង|ទទួល|មុខ|ក្រោយ|ចំហៀង|សន្តិសុខ/u
const MY_HEAD = new RegExp(`^(?:(?:အရှေ့|အနောက်|တောင်|မြောက်)ဘက်|${L('ကုန်တင် ကုန်ချ ဓာတ်လှေကား လျှောလမ်း ဆိုင်းဘုတ် ပစ္စည်းလက်ခံ ကားရပ်ကွင်း ပါဆယ် ဧည့်ကြို ကောင်တာ တံခါး ဂိတ် ဝင်ပေါက် လုံခြုံရေး')})`, 'u')
const MY_NOT = /မြို့|ပြည်နယ်|တိုင်း|ရပ်ကွက်|လမ်းသွယ်|အမှတ်|ရွာ/u
const MY_HOW = /ထား|ဘက်|ဘေး|လက်ခံ|ရှေ့|နောက်|စောင့်|အနီး/u
const AR_HEAD = /^(?:ي\u064F?ترك|اتركه?|ضعه?|على\s+(?:ال)?(?:يسار|يمين)|(?:ال)?(?:مدخل|باب|بوابة|استقبال|خزانة|منصة|مصعد|حارس|صندوق|درج)|مكتب\s+(?:ال)?(?:استقبال|حارس|أمن))(?![\p{L}])/u
const AR_HOW = /بجوار|جهة|عند|يسار|يمين|المطل|خلف|أمام|قرب|بجانب|الخلفي|الأمامي|الجانبي|التسليم|الاستقبال|الحارس|الطرود|الخدمة|الشمالي|الجنوبي|الشرقي|الغربي|الرئيسي/u

// a sentence that tells the rider where not to go, with the building it names ("请勿送到31栋", "Do not
// deliver to Building 32.", "Ne pas déposer au bâtiment 58.", "อย่าส่งไปที่อาคาร 46", "لا تسلّم إلى مبنى 53.",
// "တိုက် 48ကို မပို့ပါနဲ့။", "សូមកុំយកទៅអគារ 44។", round 4): a note, number and all; that building is not the address's
const AVOID = behind([
  '(?:请勿|請勿|不要|勿|别|別)(?:送|放|投)',
  `(?<![\\p{L}])(?:do\\s+not|don['’]t|never|please\\s+do\\s+not)\\s+(?:deliver|leave|drop|bring|go)(?![\\p{L}])`,
  `(?<![\\p{L}])(?:ne\\s+(?:pas|jamais)\\s+(?:déposer|deposer|livrer|laisser|apporter)|no\\s+(?:dejar|entregar))(?![\\p{L}])`,
  'อย่า(?:ส่ง|วาง|ฝาก|ไป)', 'ห้าม(?:ส่ง|วาง|ฝาก)',
  '(?<![\\p{L}\\p{M}])لا\\s+(?:تسل\\u0651?م|توص\\u0651?ل|تترك|تضع)',
  'မပို့', 'សូមកុំ', 'កុំ(?:យក|ដឹក|ផ្ញើ|ទុក|ដាក់)',
].join('|'), 'iu')
const SAID = /[.!。！။។]/u
// avoidAt: where the sentence of such a note starts in t, -1 when t has none. Burmese says "do not" last:
// its sentence starts after the one before ("ဧည့်ကြိုကောင်တာမှာထားပါ။ တိုက် 48ကို မပို့ပါနဲ့။")
function avoidAt(t: string): number {
  const a = t.match(AVOID)
  if (!a) return -1
  if (/\p{Script=Myanmar}/u.test(a[0])) {
    const before = [...t.slice(0, a.index!).matchAll(new RegExp(SAID, 'gu'))].pop()
    return before ? before.index! + before[0].length : 0
  }
  return a.index!
}

// avoided: where m says where not to go, each to the end of its part
function avoided(m: string): Piece[] {
  const out: Piece[] = []
  let a = 0
  for (const [e, next] of [...[...m.matchAll(SEG)].map(x => [x.index!, x.index! + x[0].length]), [m.length, m.length]]) {
    const v = avoidAt(m.slice(a, e))
    if (v >= 0) out.push({ from: a + v, to: e, note: true })
    a = next
  }
  return out
}

// isNote: t, a part's end, is said for the rider (no number in it: that is a unit)
function isNote(t: string): boolean {
  if (!t) return false
  // a note and then where not to go ("Leave at reception. Do not deliver to Building 32."), or that alone
  const v = avoidAt(t)
  if (v >= 0) {
    const head = t.slice(0, v).replace(/[\s.!。！။។]+$/u, ''), tail = t.slice(v).trim()
    return [...tail].length <= 60 && (!head || isNote(head))
  }
  if ([...t].length > 60) return false
  const c = t[0], n = [...t].length
  if (/\p{Script=Latin}/u.test(c)) {
    const u = t.replace(FAC_NO, '$1')
    if (/\d/.test(u)) return false
    if (LAT_DO.test(u)) return LAT_HAS.test(u)
    t = u
  } else if (/\d/.test(t)) return false
  // "东门" alone is a place; "西门快递柜", "坡道旁小门", "门口" are not
  if (/\p{Script=Han}/u.test(c)) return n <= 16 && CN_FAC.test(t) && !CN_NOT.test(t) && !(n < 3 && /[东西南北后後侧側正小大边邊偏][门門]$/.test(t))
  if (/\p{Script=Thai}/u.test(c)) return TH_HEAD.test(t) && TH_HOW.test(t) && !TH_NOT.test(t)
  if (/\p{Script=Khmer}/u.test(c)) return KM_HEAD.test(t) && KM_HOW.test(t) && !KM_NOT.test(t)
  if (/\p{Script=Myanmar}/u.test(c)) return MY_HEAD.test(t) && MY_HOW.test(t) && !MY_NOT.test(t)
  if (/\p{Script=Arabic}/u.test(c)) return AR_HEAD.test(t) && AR_HOW.test(t)
  if (!/\p{Script=Latin}/u.test(c)) return false
  // a name in capitals ("North Gate") is a place; a note says where and what ("north gate by the ramp")
  const ws = t.split(/\s+/).filter(w => /\p{L}/u.test(w))
  if (ws.length > 1 && ws.every(w => /^\p{Lu}/u.test(w))) return false
  return LAT_HEAD.test(t) && LAT_HAS.test(t) && LAT_HOW.test(t)
}

// where parts of an address end: a comma or the like, a bar, a dash, brackets, a new line, two spaces, " / "
const SEG = /[,，;；、|\n،؛၊()（）—–]|\s\/\s|\s{2,}/g
// these write the words of one part with spaces between them
const SPACED = /[\p{Script=Thai}\p{Script=Khmer}\p{Script=Myanmar}]/u
const SCRIPTS = ['Latin', 'Han', 'Thai', 'Khmer', 'Myanmar', 'Arabic'].map(x => [x, new RegExp(`\\p{Script=${x}}`, 'u')] as const)
const script = (c: string | undefined) => (c && SCRIPTS.find(([, re]) => re.test(c))?.[0]) ?? ''

// notesOf: the notes for the rider in m, by the unit pieces found
function notesOf(m: string, pieces: Piece[]): Piece[] {
  const out: Piece[] = []
  const ends = [...[...m.matchAll(SEG)].map(x => [x.index!, x.index! + x[0].length]), [m.length, m.length]]
  let a = 0
  for (const [e, next] of ends) {
    let x = a, y = e
    a = next
    while (x < y && /\s/.test(m[x])) x++
    while (y > x && /\s/.test(m[y - 1])) y--
    if (x >= y) continue
    // a note starts the part, or follows a unit in it, or a word in the scripts written with
    // spaces, or a Chinese street's house number ("人民路12号门口")
    const starts = new Set([x])
    for (const p of pieces) if (p.to > x && p.to <= y) starts.add(p.to)
    for (const w of m.slice(x, y).matchAll(/\s+/g)) {
      const at = x + w.index! + w[0].length
      // and where the words change script ("… จ.นนทบุรี Leave at Gate 5")
      const was = script(m[at - w[0].length - 1]), now = script(m[at])
      if (SPACED.test(m[at]) || (was && now && was !== now)) starts.add(at)
    }
    for (const h of m.slice(x, y).matchAll(/\d{1,5}[A-Za-z]?(?:[-之/]\d{1,5}[A-Za-z]?)?[号號]/g)) {
      const at = x + h.index!
      if (/[路街道巷弄]|[门門]牌/.test(m.slice(Math.max(x, at - 8), at))) starts.add(at + h[0].length)
    }
    for (const st of [...starts].sort((p, q) => p - q)) {
      let b = st
      while (b < y && /\s/.test(m[b])) b++
      // a building in where not to go is the note's ("Do not deliver to Building 32")
      const avoid = avoidAt(m.slice(b, y)) >= 0
      if (b >= y || pieces.some(p => p.from < y && b < p.to && !(avoid && p.weak && p.from >= b && isBuilding(m, p)))) continue
      if (isNote(m.slice(b, y))) { out.push({ from: b, to: y, note: true }); break }
    }
  }
  return out
}

// isBuilding: the piece p of m is a building and nothing else
function isBuilding(m: string, p: Piece): boolean {
  const b = buildingAt(m, p.from, p.to)
  return !!b && b.from === p.from && b.to === p.to
}

// what may stand between two pieces of one unit
const GAP = /^[\s,，;；、|/／\-–—()（）:：،؛၊]*$/

// splitUnit finds the unit in an address typed as one line; null when there is
// none, or nothing would be left of the address.
export function splitUnit(text: string, o: UnitOpts = {}): UnitSpan | null {
  if (!seesBehind()) return null // the patterns find nothing here: half of them would find the wrong part
  if (!text) return null
  const s = plain(text), m = ascii(s), out = shown(text)
  // the notes found (a building said in one is the note's)
  let notes: Piece[] = []
  const skip = new Set((o.skip ?? []).map(x => x.toLowerCase()))
  const places = [...PLACES, ...(o.places ?? []).filter((x): x is string => !!x).map(x => x.toLowerCase().trim())]
  const ph = !o.country || o.country.toUpperCase() === 'PH'
  const done = (at: { from: number; to: number }[], parts: string[] = []): UnitSpan | null => {
    // a building in the unit is the address's (section 20): it stays where it is written, with what
    // is around it as typed (a tab, a new line, "；", its brackets "（18栋）"), and only the rest is the
    // unit. A Chinese one written first, before all of the address, goes after it (Q7: "5栋2单元801室
    // 阳光花园" is "阳光花园5栋"); a building in a note ("请勿送到31栋") is the note's.
    let bld: { from: number; to: number } | null = null
    for (const x of at) {
      for (let k = x.from; k < x.to && !bld;) {
        const b = buildingAt(m, k, x.to)
        if (!b) break
        if (!notes.some(n => n.from <= b.from && b.to <= n.to)) bld = b
        k = b.to
      }
      if (bld) break
    }
    let first = false, around: { from: number; to: number } | null = null
    // brackets around the unit with the building in it ("TX (Tower D, 16F, # 1610)"): they go, and the
    // building is joined to the address as its parts are ("TX, Tower D")
    let opened = -1, closed: [number, number] | null = null
    if (bld) {
      // its own brackets go with it
      around = /[(（]/.test(s[bld.from - 1] ?? '') && /[)）]/.test(s[bld.to] ?? '') ? { from: bld.from - 1, to: bld.to + 1 } : bld
      const b = around
      const wrap = at.find(x => x.from <= b.from && b.to <= x.to)
      const ob = wrap && s.slice(0, wrap.from).match(/[([（［]\s*$/), cb = wrap && s.slice(wrap.to).match(/^\s*[)\]）］]/)
      if (wrap && ob && cb && b === bld) { opened = wrap.from - ob[0].length; closed = [wrap.to, wrap.to + cb[0].length] }
      at = at.flatMap(x => x.from < b.to && b.from < x.to ? [{ from: x.from, to: b.from }, { from: b.to, to: x.to }] : [x])
        .map(x => unwrapped(s, trimmed(s, x))).filter(x => /[\p{L}\p{N}]/u.test(s.slice(x.from, x.to)))
      if (!at.length) return null
      const before = s.slice(0, b.from).split('').filter((_, i) => !at.some(x => i >= x.from && i < x.to)).join('')
      first = /\p{Script=Han}/u.test(s) && !loose(before)
    }
    const cut: [number, number][] = []
    const spans = at.map(({ from, to }) => {
      // a bracket opened in it is closed after it: "Room 1427 (Entrance 7)"
      const open = (s.slice(from, to).match(/[(（]/g) ?? []).length - (s.slice(from, to).match(/[)）]/g) ?? []).length
      const close = open > 0 && s.slice(to).match(/^\s*[)）]/)
      if (close) to += close[0].length
      // a code in brackets after it: "Gate 17 (D-454)"
      const code = s.slice(to).match(CODE)
      if (code) to += code[0].length
      // the brackets around all of it go with it: "… [Room 1427 (Entrance 7)]"
      const before = s.slice(0, from).match(/[([（［]\s*$/), after = s.slice(to).match(/^\s*[)\]）］]/)
      cut.push(before && after ? [from - before[0].length, to + after[0].length] : [from, to])
      return { from, to }
    })
    // the building written first in Chinese is cut too, and put after the address
    if (bld && first) cut.push([around!.from, around!.to])
    if (closed) cut.push(closed)
    cut.sort((a, b) => a[0] - b[0])
    let address = '', k = 0
    // the opening bracket is where the building is joined to the address (\u0001)
    const piece = (a: number, b: number) => opened >= a && opened < b ? out.slice(a, opened) + '\u0001' + out.slice(opened + 1, b) : out.slice(a, b)
    for (const [a, b] of cut) { address += piece(k, a) + '\u0000'; k = b }
    address = tidy(joinCuts(address + piece(k, out.length)).replace(/\s*\u0001\s*/gu, joinerOf(s)))
    if (bld && first) address = address.replace(SEP_ENDS, '') + tidy(out.slice(bld.from, bld.to))
    if (!/\p{L}/u.test(address)) return null
    const unit = spans.map(x => tidy(out.slice(x.from, x.to))).join(joiner(s))
    if (!unit) return null
    if (!bld) return { unit, address, from: spans[0].from, to: spans[0].to, parts, spans }
    const name = tidy(out.slice(bld.from, bld.to))
    parts = parts.filter(p => buildingKey(p) !== buildingKey(name) || !buildingAt(ascii(plain(p))))
    return { unit, address, from: spans[0].from, to: spans[0].to, parts, spans, building: { s: name, from: bld.from, to: bld.to } }
  }
  const keep = o.keep?.trim()
  if (keep && !skip.has(keep.toLowerCase()) && s.toLowerCase().startsWith(keep.toLowerCase()) && /^[\s,，]/.test(s.slice(keep.length))) {
    return done([{ from: 0, to: keep.length }])
  }
  // every piece that reads as a unit, in order
  const found = marksOf(m)
  const house = hits(HOUSE_MARK, m)
  const ts = tokens(m)
  const marked = [...found]
  ts.forEach((t, i) => {
    const p = { from: t.from, to: t.to }
    if (!bare(ts, i, places, ph) || numberName(ts, i, places, marked) || house.some(h => meets(p, h))) return
    // a bare number taken for a unit counts in full ("#4001 trump tower")
    const near = found.filter(f => meets(p, f))
    if (!near.length) found.push({ ...p, bare: true })
    else for (const f of near) f.weak = false
  })
  // a number with a letter or # before a street's name is the street's house number
  // ("214F Willow Glass Lane", "#172 Sable Oak Way", "660 F ถ.ทุ่งธารา"), not a floor or a unit;
  // so is a "#97" read by no rule as a unit, before a name ("— #97 Morning Mill Court")
  for (let i = found.length - 1; i >= 0; i--) {
    const p = found[i], t = m.slice(p.from, p.to)
    if ((HOUSE_NO.test(t) && streetNext(ts, p)) || (p.weak && t.startsWith('#') && /^\s*\p{L}/u.test(m.slice(p.to)))) found.splice(i, 1)
    // a gate, a door or an office with its number that names a street or a building ("Gate 5 Road", "Gate 15 Plaza")
    else if (NAMED.test(t) && nameNext(ts, p)) found.splice(i, 1)
  }
  notes = notesOf(m, found)
  // what is in a note is the note's
  for (let i = found.length - 1; i >= 0; i--) if (notes.some(n => n.from <= found[i].from && found[i].to <= n.to)) found.splice(i, 1)
  found.push(...notes)
  const said = (p: Piece) => skip.has(tidy(s.slice(p.from, p.to)).toLowerCase())
  let left = found.filter(p => !said(p)).sort((a, b) => a.from - b.from)
  let own = typedAt(m, ts, o.typed, house).filter(p => !said(p))
  for (;;) {
    // the unit: what staff wrote, else the first sure piece; and a note written apart
    // from it ("Room 2306 | 419 Red Robin Road | rear loading bay", section 18)
    const one = own[0] ?? left.find(p => !p.weak && !p.note)
    let a = one ? joined(s, left, own, one) : null
    const note = left.find(p => p.note && !(a && meets(p, a)))
    const b = note ? joined(s, left, [], note) : null
    // the first sure piece is the note's own ("Leave at the side entrance, Gate 19 ; … | غرفة 2089"): the unit is the next one
    if (a && b && !own.length && meets(a, b)) {
      const two = left.find(p => !p.weak && !p.note && !meets(p, b) && p.from > b.to)
      a = two ? joined(s, left, [], two) : null
    }
    // said not to be a unit as a whole ("40F 4001"): none of its pieces is
    const no = [a, b].find(g => g && said(g))
    if (no) { left = left.filter(p => !meets(p, no)); own = own.filter(p => !meets(p, no)); continue }
    const gs = [a, b].filter((g): g is NonNullable<typeof g> => !!g)
    if (!gs.length) return null
    // the unit written in more places still ("27楼 | 地址 | 1825室 | 16栋 | 前台", "Unit 9, Apt 13 | … | Floor 8",
    // round 4): every other sure piece with a mark too, with the pieces next to it (a number alone is
    // one only, the first: "4001 trump tower 4002")
    for (const p of left) {
      if (p.weak || p.note || p.bare || gs.some(g => meets(p, g) || (p.from >= g.from && p.to <= g.to))) continue
      gs.push(joined(s, left, [], p))
    }
    gs.sort((x, y) => x.from - y.from)
    // one when they touch
    const at: { from: number; to: number }[] = []
    for (const g of gs) {
      const last = at[at.length - 1]
      if (last && (g.from <= last.to || GAP.test(s.slice(last.to, g.from)))) last.to = Math.max(last.to, g.to)
      else at.push({ from: g.from, to: g.to })
    }
    return done(at, gs.flatMap(g => g.parts).map(p => tidy(s.slice(p.from, p.to))))
  }
}

// joinCuts: the address once the unit is out of it (each cut a \0). A unit taken from between two parts
// of the address leaves their two separators: one goes ("杭州市拱墅区 : 3314号办公室 : 松雪街41号" is
// "杭州市拱墅区松雪街41号", not "杭州市拱墅区 : : 松雪街41号", which went into the address book). Chinese
// parts are put together as they are, other ones as their language does (", ", "، ", "၊ ", a space);
// a separator on one side only stays ("人民路12号3楼，靠近地铁" is "人民路12号，靠近地铁"); spaces only, one space.
const SEPS = '[\\s,，;；、|/／:：·•…—–\\-،؛၊\\u200b]|\\.{3}'
const CUT_RUN = new RegExp(`(?:${SEPS})*\\u0000(?:${SEPS}|\\u0000)*`, 'gu')
function joinCuts(t: string): string {
  return t.replace(CUT_RUN, (run, at: number) => {
    const left = t.slice(0, at).replace(/\u0000/g, ''), right = t.slice(at + run.length).replace(/\u0000/g, '')
    if (!left.trim() || !right.trim()) return ' '
    // a separator: not a space, but a new line is one
    const sep = (x: string) => /[^\s\u200b]|[\n\r\u2028\u2029\u200b]/u.test(x)
    const bits = run.split('\u0000'), l = bits[0], r = bits[bits.length - 1]
    if (!sep(l) && !sep(r)) return ' '
    if (!sep(l)) return ' ' + r.replace(/^[\s\u200b]+/u, '')
    if (!sep(r)) return l.replace(/[\s\u200b]+$/u, '') + ' '
    const a = [...left.trimEnd()].pop() ?? '', b = [...right.trimStart()][0] ?? ''
    if (/\p{Script=Arabic}/u.test(t)) return '، '
    if (/\p{Script=Myanmar}/u.test(t)) return '၊ '
    if (/[\p{Script=Thai}\p{Script=Khmer}]/u.test(t)) return ' '
    const hanOrN = /[\p{Script=Han}\p{N}]/u, han = /\p{Script=Han}/u
    if (han.test(t)) return hanOrN.test(a) && hanOrN.test(b) && (han.test(a) || han.test(b)) ? '' : ' '
    return ', '
  })
}

// how the parts of a unit written in two places are put together, as the address writes them
function joiner(s: string): string {
  if (/\p{Script=Han}/u.test(s)) return '，'
  if (/\p{Script=Arabic}/u.test(s)) return '، '
  if (/\p{Script=Myanmar}/u.test(s)) return '၊ '
  if (/[\p{Script=Thai}\p{Script=Khmer}]/u.test(s)) return ' '
  return ', '
}

// what a building is put into the address with, as the address writes its parts: Chinese ones together,
// the others as joinCuts does
const SEP_ENDS = /^[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]+|[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]+$/gu
const loose = (t: string) => t.normalize('NFKC').toLowerCase().replace(/[\s\p{P}\p{S}\u200b]+/gu, '')
function joinerOf(s: string): string {
  return /\p{Script=Arabic}/u.test(s) ? '، ' : /\p{Script=Myanmar}/u.test(s) ? '၊ '
    : /[\p{Script=Thai}\p{Script=Khmer}]/u.test(s) ? ' ' : /\p{Script=Han}/u.test(s) ? '' : ', '
}
// a span without separators and spaces at its ends
function trimmed(s: string, x: { from: number; to: number }): { from: number; to: number } {
  let { from, to } = x
  while (from < to && /[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]/u.test(s[from])) from++
  while (to > from && /[\s,，;；、|/／:：·•…—–\-،؛၊\u200b]/u.test(s[to - 1])) to--
  return { from, to }
}

// what is left of a unit in brackets after its building ("2棟（1943室）"): the brackets go with it
function unwrapped(s: string, x: { from: number; to: number }): { from: number; to: number } {
  const t = s.slice(x.from, x.to)
  if (!/^[(（[［]/.test(t) || /[()（）[\]［］]/.test(t.slice(1, -1))) return x
  // closed in it, or right after it
  if (/[)）\]］]$/.test(t)) return trimmed(s, { from: x.from + 1, to: x.to - 1 })
  return /^\s*[)）\]］]/.test(s.slice(x.to)) ? trimmed(s, { from: x.from + 1, to: x.to }) : x
}

// joined: the piece to start from (what staff wrote, else the first sure piece), with the pieces right
// next to it ("40F 4001", "Unit 4001", "Flat 716, Block G"; "三楼" before "尽头那间" written by staff)
function joined(s: string, left: Piece[], own: Piece[], start: Piece): Piece & { parts: Piece[] } {
  const all = [...left, ...own].filter(p => p !== start).sort((a, b) => a.from - b.from)
  let { from, to } = start
  const parts = [start]
  for (const p of all.filter(p => p.from >= start.from)) {
    if (p.from < to) { to = Math.max(to, p.to); parts.push(p); continue }
    if (GAP.test(s.slice(to, p.from))) { to = p.to; parts.push(p) } else break
  }
  // before it: for what staff wrote, anything; for the rules, which start at the first sure piece, only
  // pieces that never stand alone ("Building 520, Room 520", "入口13，坡道旁小门")
  for (const p of all.filter(p => p.from < start.from).reverse()) {
    if (!own.length && !p.weak) break
    if (p.to > from) { from = Math.min(from, p.from); parts.push(p); continue }
    if (GAP.test(s.slice(p.to, from))) { from = p.from; parts.push(p) } else break
  }
  return { from, to, parts }
}

// Letters and digits that run on into a word (Han, Thai, Khmer and Myanmar are written without spaces)
const RUNS = /[\p{Script=Latin}\p{Script=Greek}\p{Script=Cyrillic}\p{Script=Arabic}\p{N}]/u
const esc = (w: string) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
// the word goes on past the edge: a letter or digit there, or one after - / . ("33" in "33-B", "12" in "12/3")
const runs = (t: string, side: -1 | 1) => side < 0
  ? RUNS.test(t.slice(-1)) || (/[-/.]/.test(t.slice(-1)) && RUNS.test(t.slice(-2, -1)))
  : RUNS.test(t[0] ?? '') || (/[-/.]/.test(t[0] ?? '') && RUNS.test(t[1] ?? ''))

// typedAt: where m has, word for word, what staff wrote in the unit box (section 17):
// the whole of it, else its parts with a number ("Unit 33-B" for "Greenbelt Residences 33-B").
// One word is not taken from a street's house number or name ("No. 12", "福原街65号", "12 Oak Close", "2nd Ave").
function typedAt(m: string, ts: Tok[], typed: string | undefined, house: Piece[]): Piece[] {
  const t = tidy(ascii(plain(typed ?? '')).trim())
  if ([...t].length < 2) return []
  const cn = hits(HOUSE, m)
  const at = (w: string): Piece | null => {
    const one = !/\s/.test(w)
    const ok = [...m.matchAll(new RegExp(esc(w).replace(/\s+/g, '\\s*'), 'giu'))]
      .map(x => ({ from: x.index!, to: x.index! + x[0].length }))
      .filter(p => !(RUNS.test(m[p.from]) && runs(m.slice(Math.max(0, p.from - 2), p.from), -1)) && !(RUNS.test(m[p.to - 1]) && runs(m.slice(p.to, p.to + 2), 1)))
      .filter(p => !one || (![...house, ...cn].some(h => meets(p, h)) && !ts.some((x, i) => x.from === p.from && streetNo(ts, i))))
    // written twice ("12 Oak Close, flat 12"): the last
    return ok.pop() ?? null
  }
  const whole = at(t)
  if (whole) return [whole]
  return t.split(/[\s,，;；、|]+/).filter(w => /\d/.test(w) && [...w].length >= 2).map(at).filter((p): p is Piece => !!p)
}

const HOUSE_NO = /^#?\s*\d{1,5}\s?[A-Za-z]?$/
const NAMED = /^(?:gate|door|office|bay|dock|local|place|porte|entrance|entry)\.?\s*#?\d{1,5}$/i
// nameNext: a street's or a building's word right after p, in its part
function nameNext(ts: Tok[], p: Piece): boolean {
  const i = ts.findIndex(t => t.from >= p.to)
  if (i < 1 || ts[i - 1].cut) return false
  return STREET.has(ts[i].w) || BUILDING.has(ts[i].w)
}
// streetNext: a street's name follows p, before any building's name ("place du …" is a square, a street)
function streetNext(ts: Tok[], p: Piece): boolean {
  let last = -1
  ts.forEach((t, i) => { if (t.from < p.to) last = i })
  if (last < 0 || ts[last].cut) return false
  for (let j = last + 1; j <= last + 3 && j < ts.length; j++) {
    const w = ts[j].w
    if (STREET.has(w) || STREET_RE.test(w) || (w === 'place' && /^d/.test(ts[j + 1]?.w ?? ''))) return true
    if (BUILDING.has(w) || ts[j].cut) return false
  }
  return false
}

// streetNo: ts[i] is a street's house number: a street word follows it before any
// building's name, or one is right before it ("Oak Close 12", "人民路 128")
function streetNo(ts: Tok[], i: number): boolean {
  for (let j = i + 1; j <= i + 3 && j < ts.length; j++) {
    if (BUILDING.has(ts[j].w)) break
    if (STREET.has(ts[j].w) || STREET_RE.test(ts[j].w) || /^[路街道巷弄号號]/.test(ts[j].w)) return true
    if (ts[j].cut) break
  }
  const prev = i > 0 && !ts[i - 1].cut ? ts[i - 1].w : ''
  return !!prev && (AREA.has(prev) || STREET.has(prev) || CN_STREET.test(prev))
}

// inStreet: the unit's number is in a place's own address ("6750 Ayala Avenue"):
// it was the street's house number, not a unit.
export function inStreet(unit: string, place: string): boolean {
  const n = ascii(plain(unit)).replace(/^#/, '').toLowerCase()
  return !!n && tokens(ascii(plain(place))).some(t => t.w.replace(/^#/, '') === n)
}

// A Chinese house number: "65号", "100號", "5之1号" (not "3号楼", a building, or "12号房", a room)
const HOUSE = /\d+[A-Za-z]?(?:之\d+)?\s*[号號](?![楼樓房])/g
// the letters and digits of s, to tell whether a place says it
const bare_ = (s: string) => ascii(plain(s)).toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, '')

// unechoed: a place's name as Google gives it back, now that it is asked for all that was typed,
// the unit too (section 22). Where the name says the typed words, unit and all (the geocoder names
// a place by what was typed: "4001 trump tower makati"), it is the same without the unit
// ("trump tower makati"), which goes to the unit box as before; any other name stays as it is.
export function unechoed(name: string, typed: string, span: UnitSpan | null): string {
  const t = typed.trim()
  if (!span || !t) return name
  const same = name.toLowerCase().length === name.length && t.toLowerCase().length === t.length
  const i = same ? name.toLowerCase().indexOf(t.toLowerCase()) : name.indexOf(t)
  return i < 0 ? name : `${name.slice(0, i)}${span.address}${name.slice(i + t.length)}`.trim()
}

// keptUnit: what of an address typed with its unit stays in front of the place
// chosen for it (sections 5 and 14). The unit found, unless it is the place's
// own house number ("6750 Ayala Avenue"). And what was typed after a Chinese
// house number ("福原街65号后门二楼" → "后门二楼") that the place does not say:
// rules miss some ways of writing it, and nothing typed is to be lost.
export function keptUnit(text: string, span: UnitSpan | null, place: string): string {
  const unit = span && !inStreet(span.unit, place) ? span.unit : ''
  const s = plain(text), m = ascii(s)
  const house = [...m.matchAll(HOUSE)].pop()
  if (!house) return unit
  const at = house.index! + house[0].length
  // the words after the house number, without the unit found there (all its parts) and the building,
  // which is put with the place (withBuilding, section 20)
  const inTail = !!span && span.from >= at
  const b = span ? span.building : buildingIn(text)
  let rest = '', k = at
  for (const x of [...(span?.spans ?? (span ? [span] : [])), ...(b ? [b] : [])].sort((p, q) => p.from - q.from)) {
    if (x.to <= at) continue
    rest += s.slice(k, Math.max(k, x.from)) + ' '
    k = Math.max(k, x.to)
  }
  rest = tidy(rest + s.slice(k))
  const said = bare_(place)
  if (!rest || rest.split(/[\s,，;；、]+/).every(w => !bare_(w) || said.includes(bare_(w)))) return unit
  // the house number goes too when the place does not have it ("某某大学3号宿舍楼502" picked as "某某大学")
  const num = house[0].match(/\d+/)![0]
  const from = behind(`(?<!\\d)${num}(?!\\d)`, '').test(ascii(plain(place))) ? at : house.index!
  const tail = tidy(b && b.from >= from ? joinCuts(s.slice(from, b.from) + '\u0000' + s.slice(b.to)) : s.slice(from))
  return (inTail || !unit ? tail : `${unit} ${tail}`).slice(0, 100)
}
