// Run with: node --test tests/unitsplit.test.mjs
// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md section 4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { buildingIn, buildingKey, inStreet, keptUnit, splitUnit, unechoed, unitMarks, withBuilding, withoutBuilding } from '../src/unitSplit.ts'

const at = { places: ['Makati', 'Metro Manila'] }
const split = (s, o = at) => { const r = splitUnit(s, o); return r && [r.address, r.unit] }

test('brian\'s two ways of writing it', () => {
  assert.deepEqual(split('4001 trump tower makati'), ['trump tower makati', '4001'])
  assert.deepEqual(split('makati Trump tower 4001'), ['makati Trump tower', '4001'])
})

test('where the unit is, for the mark over the box', () => {
  const r = splitUnit('makati Trump tower 4001', at)
  assert.equal(r.from, 19); assert.equal(r.to, 23)
  assert.equal(splitUnit('4001 trump tower makati', at).from, 0)
})

test('the units of section 4', () => {
  assert.deepEqual(split('trump tower 4001 makati'), ['trump tower makati', '4001'])
  assert.deepEqual(split('4001A Trump Tower'), ['Trump Tower', '4001A'])
  assert.deepEqual(split('40-01 Trump Tower'), ['Trump Tower', '40-01'])
  assert.deepEqual(split('#4001 trump tower'), ['trump tower', '#4001'])
  assert.deepEqual(split('Unit 4001 Trump Tower'), ['Trump Tower', 'Unit 4001'])
  assert.deepEqual(split('40F trump tower'), ['trump tower', '40F'])
  assert.deepEqual(split('trump tower 40/F'), ['trump tower', '40/F'])
  assert.deepEqual(split('川普大厦 40楼4001室'), ['川普大厦', '40楼4001室'])
  assert.deepEqual(split('Avida Tower 2 2905'), ['Avida Tower 2', '2905'])
  assert.deepEqual(split('Asten Residences Tower 2, 12楼1203室'), ['Asten Residences Tower 2', '12楼1203室'])
  assert.deepEqual(split('40F 4001 trump tower'), ['trump tower', '40F 4001'], 'pieces side by side are one unit')
})

test('what stays in the address', () => {
  for (const s of ['Avida Tower 2', 'Tower B', 'Phase 3', '6750 Ayala Ave', '#12 Jupiter St', '88 Kalayaan Avenue',
    'Salcedo Village Makati 1227', 'Brgy 123', 'Purok 4', 'Zone 5', 'Sitio 2', 'Blk 5 Lot 12', 'Km 21', '4001', '0917 555 0123',
    'near 7-11 Kalayaan', 'Yakal Garden Suites, 45 Yakal St',
    'Century City, Kalayaan Ave, Poblacion, Makati, 1210 Metro Manila, Philippines']) {
    assert.equal(splitUnit(s, at), null, s)
  }
})

// brian 2026-12-22: "6789 tower" is a building's name. Taking 6789 for the unit left only "tower" to
// look up, which finds nothing.
test('a building named by its number is not a unit', () => {
  const ph = { places: ['Makati City', 'Metro Manila'], country: 'PH' }
  for (const s of ['6789 tower', '6789 Tower', '6789 TOWER', '6789 tower makati', '6789 Tower, Makati City', '6789 Tower, Makati, Metro Manila',
    'makati 6789 tower', '6789 tower philippines', '6789 condo', '6789 Residences']) {
    assert.equal(splitUnit(s, ph), null, s)
    assert.equal(splitUnit(s, { ...ph, country: 'US' }), null, s)
  }
  // with a unit after it, the unit is that one
  assert.deepEqual(split('6789 tower 12F', ph), ['6789 tower', '12F'])
  assert.deepEqual(split('6789 Tower 1203', ph), ['6789 Tower', '1203'])
  assert.deepEqual(split('6789 tower unit 1203 makati', ph), ['6789 tower makati', 'unit 1203'])
  // a name besides the building's word: the number in front is the unit, as before
  assert.deepEqual(split('4001 trump tower makati', ph), ['trump tower makati', '4001'])
  assert.deepEqual(split('4001 tower one', ph), ['tower one', '4001'])
  assert.deepEqual(split('4001 Trump Tower', ph), ['Trump Tower', '4001'])
  // marked as a unit, or after the building's word: a unit
  assert.deepEqual(split('#6789 tower', ph), ['tower', '#6789'])
  assert.deepEqual(split('Unit 6789 tower one', ph), ['tower one', 'Unit 6789'])
})

// Google is asked for all that was typed, the unit too (section 22): a name it gives back saying
// the typed words (the geocoder's typed name) is the place without the unit, which stays the unit.
test('a place named by what was typed, unit and all, is the place without the unit', () => {
  const typed = '4001 trump tower makati', span = splitUnit(typed, at)
  assert.equal(unechoed('4001 trump tower makati', typed, span), 'trump tower makati')
  assert.equal(unechoed('4001 Trump Tower Makati Mall', typed, span), 'trump tower makati Mall')
  assert.equal(keptUnit(typed, span, unechoed('4001 trump tower makati', typed, span) + ' Makati Ave, Makati City'), '4001')
  // Google's own names stay as they are
  assert.equal(unechoed('Trump Tower Manila', typed, span), 'Trump Tower Manila')
  assert.equal(unechoed('4001 Kalayaan Ave', typed, span), '4001 Kalayaan Ave')
  // nothing taken for a unit: nothing to take out
  assert.equal(unechoed('6789 tower', '6789 tower', splitUnit('6789 tower', at)), '6789 tower')
})

test('one only, the first; Chinese, capitals, spaces, full-width digits', () => {
  assert.deepEqual(split('4001 trump tower 4002'), ['trump tower 4002', '4001'])
  assert.deepEqual(split('  4001   TRUMP   tower  '), ['TRUMP tower', '4001'])
  assert.deepEqual(split('４００１ trump tower'), ['trump tower', '4001'])
  assert.deepEqual(split('5栋2单元801室 阳光花园'), ['阳光花园5栋', '2单元801室'])
})

test('a unit said not to be one; a unit kept in front of a place chosen', () => {
  assert.equal(splitUnit('4001 trump tower', { skip: ['4001'] }), null)
  assert.deepEqual(split('40F trump tower 4002', { skip: ['40f'] }), ['40F trump tower', '4002'])
  const r = splitUnit('12 Jupiter St, Bel-Air', { keep: '12' })
  assert.deepEqual([r.address, r.unit, r.from, r.to], ['Jupiter St, Bel-Air', '12', 0, 2])
  assert.equal(splitUnit('12 Jupiter St', { keep: '12', skip: ['12'] }), null)
})

test('the street\'s own number is not a unit', () => {
  assert.equal(inStreet('6750', '6750 Ayala Avenue, Makati'), true)
  assert.equal(inStreet('4001', 'Trump Tower Manila, Century City, Kalayaan Ave, Makati'), false)
  assert.equal(inStreet('#12', '12 Jupiter St'), true)
})

// Section 14: Chinese floors and rooms, taken whole; the street's house number stays.
test('brian\'s Chinese address: the basement floor is one unit, 65号 stays', () => {
  assert.deepEqual(split('福原街65号地下室3楼'), ['福原街65号', '地下室3楼'])
  assert.deepEqual(split('福原街65号 地下室3楼'), ['福原街65号', '地下室3楼'])
  const r = splitUnit('福原街65号地下室3楼', at)
  assert.equal(r.from, 6); assert.equal(r.to, 11)
})

test('Chinese floors and rooms, whole', () => {
  const cases = [
    ['人民路12号3楼301', '人民路12号', '3楼301'],
    ['福原街65号3楼301室', '福原街65号', '3楼301室'],
    ['福原街65号3楼301号', '福原街65号', '3楼301号'],
    ['国贸大厦B1层', '国贸大厦', 'B1层'],
    ['国贸大厦B1楼', '国贸大厦', 'B1楼'],
    ['国贸大厦B1', '国贸大厦', 'B1'],
    ['福原街65号B3', '福原街65号', 'B3'],
    ['国贸大厦5F-2', '国贸大厦', '5F-2'],
    ['忠孝东路四段100号5F-2', '忠孝东路四段100号', '5F-2'],
    ['忠孝东路四段100号5楼之2', '忠孝东路四段100号', '5楼之2'],
    ['中山路88号A座1201', '中山路88号A座', '1201'],
    ['万达广场3号楼1205', '万达广场3号楼', '1205'],
    ['中山路88号5栋2单元801', '中山路88号5栋', '2单元801'],
    ['阳光小区65号楼3单元502', '阳光小区65号楼', '3单元502'],
    ['福原街65号地下3层', '福原街65号', '地下3层'],
    ['福原街65号地下室', '福原街65号', '地下室'],
    ['福原街65号-1楼', '福原街65号', '-1楼'],
    // Chinese numerals, traditional characters
    ['福原街65号负一楼', '福原街65号', '负一楼'],
    ['福原街65号地下室三楼', '福原街65号', '地下室三楼'],
    ['福原街65号地下一层', '福原街65号', '地下一层'],
    ['福原街65號地下室3樓', '福原街65號', '地下室3樓'],
    ['忠孝东路四段100巷5弄3号2樓', '忠孝东路四段100巷5弄3号', '2樓'],
  ]
  for (const [s, address, unit] of cases) assert.deepEqual(split(s), [address, unit], s)
})

test('a Chinese street\'s house number is not a unit', () => {
  for (const s of ['福原街65号', '福原街 65号', '福原街 65', '人民路 128', '忠孝东路四段 100', '福原街 1065号', '65号 福原街',
    '福原街65号楼下', '鼓楼大街12号', 'Suites Garden']) {
    assert.equal(splitUnit(s, at), null, s)
  }
})

test('marks found twice are one', () => {
  assert.deepEqual(unitMarks('国贸大厦5F-2'), [{ at: 4, s: '5F-2' }])
  assert.deepEqual(unitMarks('40F trump tower'), [{ at: 0, s: '40F' }])
})

test('what stays in front of the place chosen', () => {
  const kept = (s, place) => keptUnit(s, splitUnit(s, at), place)
  assert.equal(kept('福原街65号地下室3楼', '福原街65号, 中正区'), '地下室3楼')
  // not known as a unit, typed after the house number, not said by the place: kept all the same
  assert.equal(kept('福原街65号后门二楼', '福原街65号, 中正区'), '后门二楼')
  assert.equal(kept('人民路12号国贸大厦', '人民路12号, 黄浦区'), '国贸大厦')
  assert.equal(kept('3楼 福原街65号后门', '福原街65号'), '3楼 后门')
  // what the place says is not kept twice
  assert.equal(kept('人民路12号国贸大厦3楼', '国贸大厦, 人民路12号'), '3楼')
  assert.equal(kept('福原街65号3楼, 中正区', '福原街65号, 中正区'), '3楼')
  assert.equal(kept('福原街65号', '福原街65号, 中正区'), '')
  // as before: the unit, unless it is the place's own number
  assert.equal(kept('4001 trump tower makati', 'Trump Tower Manila, Century City, Kalayaan Ave, Makati'), '4001')
  assert.equal(kept('6750 Ayala Ave', '6750 Ayala Avenue, Makati'), '')
})

// Section 15: ways of writing an address from the places our stores are in.
const wide = { places: ['Makati', 'Metro Manila', 'Kuala Lumpur', 'Bangkok', 'Singapore', 'Quezon City'] }

test('addresses as they are written in each place: the unit found', () => {
  // [typed, the unit ('' none), where]
  const cases = [
  // 大陆
  ['北京市朝阳区建国路88号SOHO现代城A座1201', '1201', '大陆'],
  ['上海市浦东新区世纪大道100号环球金融中心58楼', '58楼', '大陆'],
  ['广州市天河区天河路208号天河城3楼301铺', '3楼301铺', '大陆'],
  ['深圳市南山区高新南一道8号创维大厦A栋12层1201室', '12层1201室', '大陆'],
  ['杭州市西湖区文三路90号东部软件园1号楼5楼', '5楼', '大陆'],
  ['成都市锦江区春熙路1号负一层', '负一层', '大陆'],
  ['阳光小区3栋2单元502', '2单元502', '大陆'],
  ['金色花园12幢301', '301', '大陆'],
  ['上海市黄浦区南京东路100弄5号301室', '301室', '大陆'],
  ['北京市海淀区中关村大街123号院2号楼3单元401', '3单元401', '大陆'],
  ['某某大厦18F', '18F', '大陆'],
  ['某某大厦十八楼', '十八楼', '大陆'],
  ['万科城5-1-302', '5-1-302', '大陆'],
  ['万科城 5-1-302', '5-1-302', '大陆'],
  ['人民路12号1-302', '1-302', '大陆'],
  ['某某商场B2层', 'B2层', '大陆'],
  ['某某商场地下二层', '地下二层', '大陆'],
  ['某某公寓1203号房', '1203号房', '大陆'],
  ['某某大学3号宿舍楼502', '', '大陆'],
  ['人民医院住院部5楼12床', '5楼12床', '大陆'],
  ['人民路12号二楼之一', '二楼之一', '大陆'],
  ['人民路12号3楼东侧', '3楼', '大陆'],
  ['人民路12-14号', '', '大陆'],
  ['人民路12号之3', '', '大陆'],
  ['人民路12号楼前', '', '大陆'],
  ['人民路12号门口', '门口', '大陆'],
  ['福原街65号，地下室3楼', '地下室3楼', '大陆'],
  ['福原街六十五号三楼', '三楼', '大陆'],
  ['3楼 福原街65号', '3楼', '大陆'],
  ['福原街６５号３楼', '3楼', '大陆'],
  ['某某大厦 3楼 309室', '3楼 309室', '大陆'],
  ['某某大厦3楼309室，近地铁站', '3楼309室', '大陆'],
  ['房号1203 某某公寓', '房号1203', '大陆'],
  ['八一路12号', '', '大陆'],
  ['鼓楼东大街12号', '', '大陆'],
  ['三元里大道12号', '', '大陆'],
  // 台湾
  ['台北市中正區忠孝西路一段49號5樓之3', '5樓之3', '台湾'],
  ['台北市信義區信義路五段7號89樓', '89樓', '台湾'],
  ['新北市板橋區文化路一段188巷44號B1', 'B1', '台湾'],
  ['台中市西屯區台灣大道三段99號12F-1', '12F-1', '台湾'],
  ['高雄市前鎮區中山二路5號地下1樓', '地下1樓', '台湾'],
  ['台北市大安區敦化南路二段76巷3弄5號2樓', '2樓', '台湾'],
  ['新北市中和區中山路三段120號13樓之5', '13樓之5', '台湾'],
  ['台北市中山區南京東路二段100號10樓1001室', '10樓1001室', '台湾'],
  ['台北市大安區和平東路一段 162 號', '', '台湾'],
  // 香港
  ['香港中環皇后大道中99號中環中心30樓3001室', '30樓3001室', '香港'],
  ['九龍旺角彌敦道688號旺角中心1期12樓1205室', '12樓1205室', '香港'],
  ['沙田正街18號新城市廣場1期3樓301號舖', '3樓301號舖', '香港'],
  ['觀塘道388號創紀之城1期12樓A室', '12樓A室', '香港'],
  ['銅鑼灣軒尼詩道500號希慎廣場18/F', '18/F', '香港'],
  ['Flat A, 12/F, Block 3, Taikoo Shing', '12/F', '香港'],
  ['Shop 12, G/F, Times Square, 1 Matheson Street', 'Shop 12, G/F', '香港'],
  ['Unit 1203, 12/F, Tower 2, Times Square, Causeway Bay', 'Unit 1203, 12/F', '香港'],
  ['中環德輔道中12號地下', '', '香港'],
  // 新加坡 马来西亚
  ['Blk 123 Ang Mo Kio Ave 3 #05-123 Singapore 560123', '#05-123', '新马'],
  ['No. 12, Jalan Bukit Bintang, 55100 Kuala Lumpur', '', '新马'],
  ['12 Jalan Ampang, Kuala Lumpur', '', '新马'],
  ['Unit 12-05, Menara Prestige, No. 1 Jalan Pinang', 'Unit 12-05', '新马'],
  ['12-05 Menara Prestige', '12-05', '新马'],
  ['Level 3, Menara Prestige', 'Level 3', '新马'],
  ['L3-12 Pavilion KL', 'L3-12', '新马'],
  ['吉隆坡金河广场L3-12', 'L3-12', '新马'],
  ['Soi 12, Sukhumvit Road, Bangkok 10110', '', '泰国'],
  // 菲律宾英文
  ['Unit 2301 The Grand Midori Tower 1, Bolanos St, Legaspi Village, Makati', 'Unit 2301', '菲律宾'],
  ['Rm 305 3/F Allied Bank Center, 6754 Ayala Ave', 'Rm 305 3/F', '菲律宾'],
  ['Lot 3 Blk 5 Phase 2 Camella Homes', '', '菲律宾'],
  ['123 Kalayaan Ave cor Salamanca St', '', '菲律宾'],
  ['Tower 3 Unit 1508 SMDC Light Residences', 'Unit 1508', '菲律宾'],
  ['1508 Light Residences Tower 3', '1508', '菲律宾'],
  ['20th floor Trump Tower', '20th floor', '菲律宾'],
  ['Trump Tower 20th flr', '20th flr', '菲律宾'],
  ['Bldg 5 Rm 203 UP Diliman', 'Rm 203', '菲律宾'],
  ['Trump Tower 40楼4001', '40楼4001', '混写'],
  ['4001室 Trump Tower', '4001室', '混写'],
  ['Makati Trump tower 40楼', '40楼', '混写'],
  ['福原街65号3楼 13800138000', '3楼', '混写'],
  ]
  for (const [s, unit] of cases) {
    const r = splitUnit(s, wide)
    assert.equal(r ? r.unit : '', unit, s)
  }
})

test('addresses as they are written in each place: nothing taken for a unit', () => {
  for (const s of [
  '6750 Ayala Ave, Makati', '12 Jupiter St, Bel-Air, Makati', 'Century City, Kalayaan Ave, Poblacion, Makati, 1210 Metro Manila, Philippines',
  'Salcedo Village Makati 1227', 'Blk 5 Lot 12 Phase 3', 'Brgy 123 Zone 5', 'Km 21 Aguinaldo Hwy', 'near 7-11 Kalayaan', '0917 555 0123',
  'SM Megamall, EDSA cor Julia Vargas Ave', 'Greenbelt 5', 'Tower 2 Avida', 'BGC 5th Ave cor 26th St', '26th Street BGC', '32nd St, Taguig',
  'Fort Bonifacio', 'Floralis Residences', 'Level Up Gym', 'Shopwise Makati', 'Unit A Trump Tower',
  '人民路12号', '人民路 12 号', '福原街 65 号', '中山北路二段 45 号', '南京西路1266号恒隆广场', '八一路100号', '十里堡', '三里屯', '五道口',
  '天河路208号天河城', '鼓楼大街', '一号线地铁站', '2号线A出口', '万达广场', '3月5号', '电话 555-0123', '電話555-0123',
  '人民路12-14号', '南京西路100-12弄', '中正路120-1號', '台北101', '信義路五段7號', '中山二路5號', 'No. 12, Jalan Bukit Bintang, 55100 Kuala Lumpur',
  // "门牌281号" and "149F號" are the street's house numbers (brian's test set, 2026-12-07)
  '杭州市拱墅区松枕路门牌120号', '臺北市中山區銅鈴巷門牌81B號', '臺中市西區白鷺橋路149F號',
  'Lot 5, Jalan Ampang', 'Jalan 12/3, Petaling Jaya', 'Soi Sukhumvit 11', 'Calle 5, Makati',
  ]) assert.equal(splitUnit(s, wide), null, s)
})

test('a place chosen: what stays in front of it, in each place', () => {
  // [typed, the place chosen, what stays in front]
  const cases = [
  ['福原街65号地下室3楼', '福原街65号, 中正区', '地下室3楼'],
  ['广州市天河区天河路208号天河城3楼301铺', '天河城, 天河路208号', '3楼301铺'],
  ['深圳市南山区高新南一道8号创维大厦A栋12层1201室', '创维大厦, 高新南一道8号', '12层1201室'],
  ['阳光小区3栋2单元502', '阳光小区, 某某路1号', '2单元502'],
  ['万科城5-1-302', '万科城, 某某大道88号', '5-1-302'],
  ['人民路12号1-302', '人民路12号, 黄浦区', '1-302'],
  ['人民路12号3楼东侧', '人民路12号, 黄浦区', '3楼东侧'],
  ['人民路12号门口', '人民路12号, 黄浦区', '门口'],
  ['人民路12号后门二楼', '人民路12号', '后门二楼'],
  ['人民路12号国贸大厦3楼', '国贸大厦, 人民路12号', '3楼'],
  ['某某大学3号宿舍楼502', '某某大学', '3号宿舍楼502'],
  ['台北市中正區忠孝西路一段49號5樓之3', '忠孝西路一段49號, 中正區, 台北市', '5樓之3'],
  ['新北市板橋區文化路一段188巷44號B1', '文化路一段188巷44號', 'B1'],
  ['觀塘道388號創紀之城1期12樓A室', '創紀之城1期, 觀塘道388號', '12樓A室'],
  ['中環德輔道中12號地下', '德輔道中12號, 中環', '地下'],
  ['吉隆坡金河广场L3-12', '金河广场, Jalan Bukit Bintang', 'L3-12'],
  ['福原街65号', '福原街65号, 中正区', ''],
  ['福原街', '福原街65号, 中正区', ''],
  ['4001 trump tower makati', 'Trump Tower Manila, Century City, Kalayaan Ave, Makati', '4001'],
  ['Shop 12, G/F, Times Square', 'Times Square, 1 Matheson St', 'Shop 12, G/F'],
  ['20th floor Trump Tower', 'Trump Tower Manila, Kalayaan Ave', '20th floor'],
  ['6750 Ayala Ave', '6750 Ayala Avenue, Makati', ''],
  ['Rm 305 3/F Allied Bank Center', 'Allied Bank Center, 6754 Ayala Ave', 'Rm 305 3/F'],
  ]
  for (const [s, place, kept] of cases) assert.equal(keptUnit(s, splitUnit(s, wide), place), kept, s)
})

test('the house number after "门牌" stays; the unit after it is found', () => {
  assert.deepEqual(split('臺北市中山區松枕路門牌154號3棟1304室'), ['臺北市中山區松枕路門牌154號3棟', '1304室'])
  assert.deepEqual(split('深圳市南山区松枕路门牌228号（1梯22层2222室）')[0].startsWith('深圳市南山区松枕路门牌228号'), true)
  assert.deepEqual(split('臺中市西區白鷺橋路149F號，1406室'), ['臺中市西區白鷺橋路149F號', '1406室'])
})

// Section 16: the other languages of brian's test set (2026-12-07): the words for a
// unit, a street's house number said as one, a number in front by the store's country.
const in_ = (country) => (s) => { const r = splitUnit(s, { country }); return r ? r.unit : '' }

test('a number in front: a unit in the Philippines, the house number elsewhere', () => {
  assert.deepEqual(split('4001 trump tower makati'), ['trump tower makati', '4001'])
  assert.equal(in_('PH')('4001 trump tower makati'), '4001')
  assert.equal(in_('ph')('makati Trump tower 4001'), '4001')
  for (const [country, s] of [['US', '297 Harbor Willow Way, Seattle, WA'], ['GB', '12 Oak Close, Manchester'],
    ['FR', '165 place des Tilleuls Rouges, Nantes'], ['TH', '๒๗๒ ซอยร่มสน ๕ ต.สุเทพ อ.เมืองเชียงใหม่'],
    ['US', '20-24 Orchard Bank Road, Portland, OR'], ['KH', '#256 ផ្លូវស្ពានចន្ទ ក្រុងកំពត'], ['US', 'Avida Tower 2 2905']]) {
    assert.equal(in_(country)(s), '', s)
  }
  // a tower after it: a unit all the same
  assert.equal(in_('US')('4001 Trump Tower, New York'), '4001')
  assert.equal(in_('MY')('Trump Tower 4001, Kuala Lumpur'), '4001')
})

test('the units of the seven languages', () => {
  // a building stays where and as it is written, glued or with its punctuation ("ManchesterBuilding C",
  // "门牌281/5号，B座"), as the fourth round of brian's set has it (section 21)
  const cases = [
    // [country, typed, unit, address]
    ['US', 'Flat 716, Block G ４６６ Foxglove Lane, Seattle, WA', 'Flat 716', 'Block G 466 Foxglove Lane, Seattle, WA'],
    ['US', 'No. 211/4 Lantern Bridge Road, Chicago, IL, Unit 2015/8, Level 20', 'Unit 2015/8, Level 20', 'No. 211/4 Lantern Bridge Road, Chicago, IL'],
    ['US', '311 Millstone Crescent, Austin, TX (Tower D, 16F, # 1610)', '16F, # 1610', '311 Millstone Crescent, Austin, TX, Tower D'],
    ['GB', '124 Alder Finch Lane, ManchesterBuilding C Room 1721', 'Room 1721', '124 Alder Finch Lane, ManchesterBuilding C'],
    ['US', '62 Elm Lantern Avenue, Austin, TXBuilding E Room 2502', 'Room 2502', '62 Elm Lantern Avenue, Austin, TXBuilding E'],
    ['GB', '459 Blue Heron Court, FL 12 STE 1203, Bristol', 'FL 12 STE 1203', '459 Blue Heron Court, Bristol'],
    ['GB', '302 Red Kite Avenue, Bristol；Dock 8 / Bay 28', 'Dock 8 / Bay 28', '302 Red Kite Avenue, Bristol'],
    ['US', 'APT F１１ / 214 Red Kite Avenue, Portland, OR', 'APT F11', '214 Red Kite Avenue, Portland, OR'],
    ['US', '４０１ Juniper Mill Road, Chicago, IL ６０６０１, B９, parking space ９２０', 'B9, parking space 920', '401 Juniper Mill Road, Chicago, IL 60601'],
    ['US', 'Alder Court, Office 806, Seattle, WA', 'Office 806', 'Alder Court, Seattle, WA'],
    ['US', 'Apt 2125, 188 Silver Birch Close, Seattle, WA', 'Apt 2125', '188 Silver Birch Close, Seattle, WA'],
    ['FR', 'rue du Pont d’Argile, nº 38, 4e étage, porte 422, Lyon', '4e étage, porte 422', 'rue du Pont d’Argile, nº 38, Lyon'],
    ['FR', 'bloc H, étage 27, appt 2720 ３６１ bd des Érables Noirs, Grenoble', 'étage 27, appt 2720', 'bloc H, 361 bd des Érables Noirs, Grenoble'],
    ['FR', '164 bd du Verger Haut, Bordeauxbâtiment F appartement 114', 'appartement 114', '164 bd du Verger Haut, Bordeauxbâtiment F'],
    ['FR', 'n° ２８５, avenue du Merle Blanc, ６３０００ Clermont-Ferrand, sous-sol ９, place １５１１', 'sous-sol 9, place 1511', 'n° 285, avenue du Merle Blanc, 63000 Clermont-Ferrand'],
    ['FR', '375 allée des Vignes Claires, Lille, sous-sol −2', 'sous-sol −2', '375 allée des Vignes Claires, Lille'],
    ['FR', 'appt E１０ / n° 173, avenue du Clos des Brumes, Strasbourg', 'appt E10', 'n° 173, avenue du Clos des Brumes, Strasbourg'],
    ['TH', 'ถนนต้นโมก เลขที่ 369 ต.บางกระสอ อ.เมืองนนทบุรี จ.นนทบุรีตึก C ห้อง 1929', 'ห้อง 1929', 'ถนนต้นโมก เลขที่ 369 ต.บางกระสอ อ.เมืองนนทบุรี จ.นนทบุรีตึก C'],
    ['TH', 'ห้อง 410 486 ซ.ไทรคู่ แยก 17 ต.ช้างเผือก', 'ห้อง 410', '486 ซ.ไทรคู่ แยก 17 ต.ช้างเผือก'],
    ['TH', '๔๗๙ ถนนธารคราม ช. ๑๙ ห้อง ๑๙๒๖ ต.วิชิต', 'ช. ๑๙ ห้อง ๑๙๒๖', '๔๗๙ ถนนธารคราม ต.วิชิต'],
    ['TH', 'ถนนสายลมเหนือ เลขที่ 21 ศูนย์การค้ารวงทอง แขวงห้วยขวาง ร้านเลขที่ 222', 'ร้านเลขที่ 222', 'ถนนสายลมเหนือ เลขที่ 21 ศูนย์การค้ารวงทอง แขวงห้วยขวาง'],
    ['TH', 'อาคาร G ชั้น 26 ห้อง 2609 ๑๒/๑๒ ซอยร่มสน ๗ ต.ปากเกร็ด', 'ชั้น 26 ห้อง 2609', 'อาคาร G ๑๒/๑๒ ซอยร่มสน ๗ ต.ปากเกร็ด'],
    ['AE', 'رقم 13، شارع عين الورد، المعادي، القاهرة\nمبنى B، غرفة 1602', 'غرفة 1602', 'رقم 13، شارع عين الورد، المعادي، القاهرة مبنى B'],
    ['AE', 'شارع وادي التين، زقاق ٣، منزل ٢٤٢، حي السلامة، جدة، القبو ٢، موقف ٢٧٢١', 'القبو ٢، موقف ٢٧٢١', 'شارع وادي التين، زقاق ٣، منزل ٢٤٢، حي السلامة، جدة'],
    ['AE', 'طريق زهرة الليل رقم ٤٠٧، البرشاء، دبيمبنى F غرفة ١٥١٥', 'غرفة ١٥١٥', 'طريق زهرة الليل رقم ٤٠٧، البرشاء، دبيمبنى F'],
    ['AE', 'شقة E١٦ / البرشاء، دبي، 219 شارع جسر الفجر', 'شقة E١٦', 'البرشاء، دبي، 219 شارع جسر الفجر'],
    ['MM', 'ငွေစမ်းလမ်း၊ လမ်းသွယ် 17 အမှတ် 195/17၊ တောင်ကြီးမြို့၊ 8 ထပ်၊ အခန်း 827/18', '8 ထပ်၊ အခန်း 827/18', 'ငွေစမ်းလမ်း၊ လမ်းသွယ် 17 အမှတ် 195/17၊ တောင်ကြီးမြို့'],
    ['MM', 'အမှတ်(302E) ထန်းရိပ်လမ်း၊ ရန်ကုန်၊ အခန်း 509-E', 'အခန်း 509-E', 'အမှတ်(302E) ထန်းရိပ်လမ်း၊ ရန်ကုန်'],
    ['MM', 'မြသီတာလမ်း အိမ်အမှတ် ၃၂၅၊ ၁၅ လွှာ အခန်း ၁၅၀၈၊ ရန်ကုန်', '၁၅ လွှာ အခန်း ၁၅၀၈', 'မြသီတာလမ်း အိမ်အမှတ် ၃၂၅၊ ရန်ကုန်'],
    ['KH', 'បន្ទប់លេខ 2815 #467 ផ្លូវស្ពានចន្ទ ក្រុងកំពត ខេត្តកំពត', 'បន្ទប់លេខ 2815', '#467 ផ្លូវស្ពានចន្ទ ក្រុងកំពត ខេត្តកំពត'],
    ['KH', '#429-434 ផ្លូវស្ពានចន្ទ សង្កាត់ស្លក្រាម ក្រុងសៀមរាប ជាន់ 23 ទ្វារលេខ 2323', 'ជាន់ 23 ទ្វារលេខ 2323', '#429-434 ផ្លូវស្ពានចន្ទ សង្កាត់ស្លក្រាម ក្រុងសៀមរាប'],
    ['KH', 'ផ្ទះលេខ ២៤៩ ផ្លូវលេខ ១៣B ក្រុមទី ១៣ ខណ្ឌចំការមន ជាន់ក្រោមដីទី ៣ ចំណតលេខ ២៥១៩', 'ជាន់ក្រោមដីទី ៣ ចំណតលេខ ២៥១៩', 'ផ្ទះលេខ ២៤៩ ផ្លូវលេខ ១៣B ក្រុមទី ១៣ ខណ្ឌចំការមន'],
    ['CN', '成都市武侯区松枕路门牌281/5号，B座10楼1012/6号房', '10楼1012/6号房', '成都市武侯区松枕路门牌281/5号，B座'],
    ['TW', '臺中市西區雲岬街5巷255號（A梯11層1117室）', 'A梯11層1117室', '臺中市西區雲岬街5巷255號'],
    ['TW', '臺北市中山區 １０４槐津路１６巷４８９號，地下９層２３０９號車位', '地下9層2309號車位', '臺北市中山區 104槐津路16巷489號'],
    ['TW', '臺北市中山區，221號辦公室，棲風产業園', '221號辦公室', '臺北市中山區棲風产業園'],
    ['CN', '成都市武侯区青檐路348E号，2402室-E', '2402室-E', '成都市武侯区青檐路348E号'],
    ['TW', '臺中市西區榆溪東路6段209號；卸貨區7號月臺', '卸貨區7號月臺', '臺中市西區榆溪東路6段209號'],
    ['CN', '北京市朝阳区清杉街 0401号灯桥大厦，820号商铺', '820号商铺', '北京市朝阳区清杉街 0401号灯桥大厦'],
    ['TW', '新北市板橋區榆溪東路12段249號映竹公馆，1916號店面', '1916號店面', '新北市板橋區榆溪東路12段249號映竹公馆'],
    ['TW', '新北市板橋區溪槐路429號 | 3號門', '3號門', '新北市板橋區溪槐路429號'],
  ]
  for (const [country, s, unit, address] of cases) {
    const r = splitUnit(s, { country })
    assert.deepEqual(r && [r.unit, r.address], [unit, address], s)
  }
})

test('the street\'s house number said as one, a building\'s name: not a unit', () => {
  for (const [country, s] of [
    ['US', 'West Fen Street No. 484, Denver, CO'], ['US', 'No. 311-315 Lantern Bridge Road, Bristol'],
    ['FR', 'rue de l’Étang Vert, nº 458, Montpellier'], ['FR', 'n° 476-481, avenue du Clos des Brumes, Rennes'],
    ['TH', 'ถนนสายลมเหนือ เลขที่ ๔๕๕ ต.สุเทพ อ.เมืองเชียงใหม่'], ['TH', 'อาคารลานโมก แขวงบางนาเหนือ เขตบางนา'],
    ['TH', 'เลขที่ 94 หมู่ 18 ถนนศิลาเงิน ต.วิชิต'],
    ['AE', 'شارع نجمة الوادي منزل رقم ٤٣٨، القصيص، دبي'], ['AE', 'شارع الشباب 5، دبي'], ['AE', 'مركز بوابة الرمل، صويلح، عمّان'],
    ['MM', 'အမှတ်(၅၁) ထန်းရိပ်လမ်း၊ တောင်ကြီးမြို့'], ['MM', 'နေဝန်းအဆောက်အအုံ၊ တာမွေမြို့နယ်၊ ရန်ကုန်'],
    ['KH', 'ផ្ទះលេខ 175 ផ្លូវលេខ 13A សង្កាត់ទួលទំពូងទី១'], ['KH', 'អគារកែវព្រឹក សង្កាត់ស្វាយដង្គំ ក្រុងសៀមរាប'],
    ['KH', 'ផ្លូវវាលត្នោត លេខ 3 សង្កាត់បឹងកេងកងទី១'],
    ['CN', '人民医院12号门诊楼'], ['CN', '杭州市拱墅区松枕路门牌120号'],
    // the Philippines as before
    ['PH', 'Ayala Place 2, Makati'], ['PH', 'Post Office 12, Makati'], ['PH', 'B2 L3 Phase 1, Camella Homes'], ['PH', 'Blk 5 Lot 12 Phase 3'],
  ]) assert.equal(splitUnit(s, { country, places: ['Makati'] }), null, s)
})

test('digits of other scripts are read, and kept as typed', () => {
  assert.deepEqual(unitMarks('ห้อง ๑๙๒๖'), [{ at: 0, s: 'ห้อง ๑๙๒๖' }])
  assert.deepEqual(unitMarks('غرفة ١٥١٥'), [{ at: 0, s: 'غرفة ١٥١٥' }])
  assert.deepEqual(unitMarks('အခန်း ၉၂၀/၁၅'), [{ at: 0, s: 'အခန်း ၉၂၀/၁၅' }])
  assert.deepEqual(unitMarks('បន្ទប់ ៧១២'), [{ at: 0, s: 'បន្ទប់ ៧១២' }])
  assert.equal(inStreet('๔๐๑', '401 Sukhumvit Road'), true)
})

// Section 16.4: what the rider is told goes with the unit (highlighted, into the unit box).
test('notes for the rider, after the unit or by themselves', () => {
  const cases = [
    ['CN', '杭州市拱墅区映竹公馆，北侧服务台', '北侧服务台'],
    ['CN', '北京市朝阳区松砚路259号地下室2楼东侧外卖柜', '地下室2楼东侧外卖柜'],
    ['TW', '新北市板橋區溪槐路429號 | 3號門，東側外送櫃', '3號門，東側外送櫃'],
    ['CN', '上海市浦东新区枫塘东街312号 — 右手边传达室', '右手边传达室'],
    ['CN', '人民路12号门口', '门口'],
    ['US', 'No. 143 Copper Fern Drive, Leeds, B2 left of the service lift', 'B2 left of the service lift'],
    ['US', '436 Orchard Bank Road, Seattle, WA | Gate 17, locker beside the lift', 'Gate 17, locker beside the lift'],
    ['US', 'Orchard Gate, Edinburgh, door marked Deliveries', 'door marked Deliveries'],
    ['PH', '12 Jupiter St, Bel-Air, Makati, beside the guardhouse', 'beside the guardhouse'],
    ['FR', '12 impasse des Aulnes Gris, Montpellier — à gauche du monte-charge', 'à gauche du monte-charge'],
    ['FR', '63 impasse des Aulnes Gris, Nantes, sous-sol −2, entrée côté parking', 'sous-sol −2, entrée côté parking'],
    ['TH', '๒๗๒ ซอยร่มสน ๕ ต.สุเทพ อ.เมืองเชียงใหม่ จ.เชียงใหม่ ชั้นใต้ดิน B๒ ประตูข้างป้ายสีน้ำเงิน', 'ชั้นใต้ดิน B๒ ประตูข้างป้ายสีน้ำเงิน'],
    ['TH', 'หมู่บ้านริมบัว แขวงสามเสนใน เขตพญาไท กรุงเทพฯ ประตูข้างทางลาด', 'ประตูข้างทางลาด'],
    ['AE', 'صويلح، عمّان، رقم 122، شارع عين القمر | بوابة 3، المدخل المطل على المواقف', 'بوابة 3، المدخل المطل على المواقف'],
    ['AE', 'مجمع روضة الزهر، الجبيهة، عمّان، باب التسليم', 'باب التسليم'],
    ['MM', 'ပန်းလင်းရွာ၊ ပုသိမ်မြို့၊ ဧရာဝတီတိုင်း၊ အရှေ့ဘက် ပါဆယ်ပုံး', 'အရှေ့ဘက် ပါဆယ်ပုံး'],
    ['KH', 'អគារកែវព្រឹក សង្កាត់ស្វាយដង្គំ ក្រុងសៀមរាប ខេត្តសៀមរាប ប៉ុស្តិ៍សន្តិសុខខាងជើង', 'ប៉ុស្តិ៍សន្តិសុខខាងជើង'],
  ]
  for (const [country, s, unit] of cases) assert.equal(in_(country)(s), unit, s)
})

test('a place\'s name that looks like a note stays in the address', () => {
  for (const [country, s] of [
    ['CN', '深圳市罗湖区东门'], ['CN', '深圳市罗湖区，东门'], ['CN', '北京市丰台区北京西站北出口'], ['CN', '国贸地铁站A出口，建外SOHO'],
    ['CN', '中山公园北门，长宁区'], ['CN', '上海火车站南广场'],
    ['PH', 'North Gate, Ayala Alabang Village'], ['PH', 'Back Gate, UP Diliman, Quezon City'], ['PH', 'West Gate Mall, Alabang'],
    ['PH', 'Back Door Bar, Poblacion, Makati'], ['PH', '123 Rizal St, Brgy Poblacion, near the church'],
    ['FR', 'Porte de Versailles, Paris'], ['FR', 'Quai de la Tournelle, Paris'], ['FR', 'Gare du Nord, Paris'], ['FR', '12 rue de la Porte, Lyon'],
    ['AE', 'شارع بوابة الرمل، صويلح'], ['AE', 'بوابة الرمل، عمّان'], ['AE', 'باب الشمس، دبي'],
    ['TH', 'ตลาดประตูน้ำ แขวงมักกะสัน'], ['TH', 'ประตูชัย อยุธยา'],
    ['MM', 'ကုန်တင်ကားဂိတ် ရန်ကုန်'], ['KH', 'ផ្សារទួលទំពូង ភ្នំពេញ'],
  ]) assert.equal(in_(country)(s), '', s)
  // Pratunam stays when a room is before it
  assert.equal(in_('TH')('ห้อง 12 ประตูน้ำ'), 'ห้อง 12')
})

test('a place chosen: the note stays in front of it', () => {
  assert.equal(keptUnit('杭州市拱墅区映竹公馆，北侧服务台', splitUnit('杭州市拱墅区映竹公馆，北侧服务台', { country: 'CN' }), '映竹公馆, 拱墅区'), '北侧服务台')
  const s = '436 Orchard Bank Road, Seattle, WA | Gate 17, locker beside the lift'
  assert.equal(keptUnit(s, splitUnit(s, { country: 'US' }), '436 Orchard Bank Road, Seattle'), 'Gate 17, locker beside the lift')
})

// 17. Staff correct it (docs/ADDRESS_UNIT_DESIGN.md section 17): what they write in the unit
// box is marked where the address has it word for word; a mark taken as one is said not to be one as one.
const typed = (country, s, t) => { const r = splitUnit(s, { country, typed: t }); return r && [r.address, r.unit] }

test('what staff wrote in the unit box is the unit where the address has it', () => {
  for (const [country, s, t, address, unit] of [
    ['PH', 'Greenbelt Residences 33-B Makati', '33-B', 'Greenbelt Residences Makati', '33-B'],
    ['PH', 'Greenbelt Residences 33-B Makati', 'Unit 33-B', 'Greenbelt Residences Makati', '33-B'],
    ['PH', 'Salcedo Park Twin Tower penthouse A, Makati', 'Penthouse  a', 'Salcedo Park Twin Tower, Makati', 'penthouse A'],
    ['ID', 'Jl. Sudirman Kav 52, lantai 8', 'lantai 8', 'Jl. Sudirman Kav 52', 'lantai 8'],
    ['ES', 'Calle Mayor 5, 3º izda', '3º izda', 'Calle Mayor 5', '3º izda'],
    // with the rules' piece right before it
    ['CN', '人民路88号三楼尽头那间', '尽头那间', '人民路88号', '三楼尽头那间'],
    ['CN', '人民路88号三楼尽头那间', '三楼 尽头那间', '人民路88号', '三楼尽头那间'],
    // theirs first: "ave 1563" stays in the address when "4001" was written
    ['PH', '4001 trump tower makati ave 1563', '4001', 'trump tower makati ave 1563', '4001'],
  ]) assert.deepEqual(typed(country, s, t), [address, unit], `${s} / ${t}`)
  // the rules missed nothing: as before
  assert.deepEqual(typed('PH', '4001 trump tower makati', ''), ['trump tower makati', '4001'])
})

test('what staff wrote is not taken from a street\'s house number or the middle of a word', () => {
  for (const [country, s, t] of [
    ['CN', '福原街65号', '65'], ['US', 'No. 12 Oak Street', '12'], ['GB', '12 Oak Close, London', '12'],
    ['PH', 'Tower 3 Rockwell', '3'], ['PH', 'Greenbelt Residences 33-B Makati', '33'],
    ['PH', 'Greenbelt Residences 33-B Makati', '3-B'], ['PH', 'Greenbelt Residences 12/3 Makati', '12'],
    ['PH', 'Penthouse Lane, Makati', 'pent'], ['PH', '2nd Ave, BGC, Taguig', '2nd floor'], ['PH', '2nd Ave, BGC, Taguig', '2nd'],
  ]) assert.equal(typed(country, s, t), null, `${s} / ${t}`)
})

test('a mark said not to be a unit goes as a whole', () => {
  assert.equal(splitUnit('40F 4001 trump tower makati', { ...at, skip: ['40f 4001'] }), null)
  const r = splitUnit('40F 4001 trump tower makati', at)
  assert.deepEqual(r.parts, ['40F', '4001'])
  // what staff wrote, said not to be one: the rules' unit is still found
  assert.deepEqual(splitUnit('4001 trump tower makati, penthouse A', { ...at, typed: 'penthouse A', skip: ['penthouse a'] }).unit, '4001')
})

// 18. brian's second round (7000 addresses, docs/ADDRESS_UNIT_DESIGN.md section 18): one of each new way
const pair = (country, s) => { const r = splitUnit(s, { country }); return r ? [r.unit, r.address] : null }

test('second round: the ways of writing a unit added', () => {
  for (const [country, s, unit] of [
    ['US', '0011 Norwood Crescent, ManchesterFloor 6, Room 0011', 'Floor 6, Room 0011'],
    ['US', 'Bracken Quay No. 887\nFloor 28, door 2802\nDenver, CO', 'Floor 28, door 2802'],
    ['US', '832 West Ember Street, Leeds, B−11, parking space 416', 'B−11, parking space 416'],
    ['CN', '深圳市南山区第14大街416号，23楼，2306-E室', '23楼，2306-E室'],
    ['TW', '臺北市中山區石楸路門牌７７/１５號，3325/19單元', '3325/19單元'],
    ['CN', '杭州市拱墅区丹芦街６０９／１６號；１楼，１１０／６室', '1楼，110/6室'],
    ['CN', '北京市朝阳区枕河路18段670号，地下−5层2720号车位', '地下−5层2720号车位'],
    ['TW', '新北市板橋區疊桂街0211號 1714號商鋪', '1714號商鋪'],
    ['FR', 'rue des Bruyères Hautes, nº 0041, Rennes21e étage, porte 0041', '21e étage, porte 0041'],
    ['FR', '0198 passage du Moulin Perdu, Strasbourg boutique 2528', 'boutique 2528'],
    ['TH', 'เลขที่ ๖๗๖/๑๗ ซอยทับปูน ต.ปากเกร็ด อ.ปากเกร็ด จ.นนทบุรี ยูนิต 2201/8', 'ยูนิต 2201/8'],
    ['AE', '0268 شارع نهر النرجس، حي المروة، جدةالطابق 33، غرفة 0268', 'الطابق 33، غرفة 0268'],
    ['MM', 'အမှတ် ၈၇၃/၁၂၊ ဝါးရိပ်လမ်း၊ ပုသိမ်မြို့၊ ဧရာဝတီတိုင်း၊ အခန်းတွဲ 806/9', 'အခန်းတွဲ 806/9'],
    ['MM', 'အမှတ်(၀၄၅၀) ရွှေအုန်းလမ်း၊ တာမွေမြို့နယ်၊ ရန်ကုန်၁၁ အထပ်၊ အခန်း ၀၄၅၀', '၁၁ အထပ်၊ အခန်း ၀၄၅၀'],
    ['KH', 'ផ្ទះលេខ ៦១៥/១៦ ផ្លូវលេខ ១៦A សង្កាត់បឹងកេងកងទី១ ខណ្ឌបឹងកេងកង រាជធានីភ្នំពេញ យូនីត 2922/17', 'យូនីត 2922/17'],
  ]) assert.equal(in_(country)(s), unit, s)
  // the entrance in brackets after the room, and the brackets around both go
  assert.deepEqual(pair('US', '720 Red Robin Road, Edinburgh [Room 1427 (Entrance 7)]'), ['Room 1427 (Entrance 7)', '720 Red Robin Road, Edinburgh'])
  assert.deepEqual(pair('CN', '北京市朝阳区南汀街10段833号 [1722室 (入口9)]'), ['1722室 (入口9)', '北京市朝阳区南汀街10段833号'])
})

test('second round: a street\'s house number with a letter or # is not a unit', () => {
  for (const [country, s, unit] of [
    ['US', 'Flat 2814, Block T — #172 Sable Oak Way, Austin, TX', 'Flat 2814'],
    ['US', 'Flat 3107, Block L — #97 Morning Mill Court, Denver, CO', 'Flat 3107'],
    ['US', '214F Willow Glass Lane, Denver, CO, Suite 1624-F', 'Suite 1624-F'],
    ['TH', 'อาคาร S ชั้น 22 ห้อง 2201 | 660 F ถ.ทุ่งธารา แขวงสามเสนใน เขตพญาไท กรุงเทพฯ', 'ชั้น 22 ห้อง 2201'],
    ['FR', 'bloc T, étage 24, appt 2416 | 759 F place du Passage Vert, Lille', 'étage 24, appt 2416'],
    ['KH', 'ប្លុក M ជាន់ទី ១៤ បន្ទប់ ១៤០៧ | #២៥៤ B ផ្លូវទួលផ្កាឈូក សង្កាត់ស្វាយប៉ោ ក្រុងបាត់ដំបង', 'ជាន់ទី ១៤ បន្ទប់ ១៤០៧'],
  ]) assert.equal(in_(country)(s), unit, s)
  // still floors and units: before a building, after a comma, in the Philippines' way
  assert.equal(in_('HK')('5F Wing On House, 71 Des Voeux Road'), '5F')
  assert.equal(in_('HK')('12F, 88 Queen\'s Road Central'), '12F')
  assert.equal(in_('PH')('#4001 trump tower makati'), '#4001')
  assert.equal(in_('CN')('地铁站入口4，人民路'), '')
})

test('second round: a unit and a note written apart are both marked', () => {
  const r = splitUnit('Room 2306 | 419 Red Robin Road, Chicago, IL | rear loading bay', { country: 'US' })
  assert.deepEqual([r.unit, r.address], ['Room 2306, rear loading bay', '419 Red Robin Road, Chicago, IL'])
  assert.equal(r.spans.length, 2)
  assert.deepEqual(r.spans.map(x => 'Room 2306 | 419 Red Robin Road, Chicago, IL | rear loading bay'.slice(x.from, x.to)), ['Room 2306', 'rear loading bay'])
  // a click on either mark says both are not a unit (the box skips the unit and its parts)
  assert.equal(splitUnit('Room 2306 | 419 Red Robin Road, Chicago, IL | rear loading bay', { country: 'US', skip: [r.unit, ...r.parts].map(x => x.toLowerCase()) }), null)
  assert.deepEqual(pair('TW', '臺中市西區，615室，南汀街4段380號 | 東側外送櫃'), ['615室，東側外送櫃', '臺中市西區南汀街4段380號'])
  // next to each other: one
  assert.equal(splitUnit('人民路12号3楼 | 门口', { country: 'CN' }).spans.length, 1)
  // a place chosen: both stay in front of it
  const s = 'Room 2306 | 419 Red Robin Road, Chicago | rear loading bay'
  assert.equal(keptUnit(s, splitUnit(s, { country: 'US' }), '419 Red Robin Road, Chicago'), 'Room 2306, rear loading bay')
})

// 19. brian's third round (14000 addresses, docs/ADDRESS_UNIT_DESIGN.md section 19)
test('third round: a unit taken from between two parts leaves no separator behind', () => {
  // what went into the address book as "杭州市拱墅区:: 松雪街41号"
  assert.deepEqual(pair('CN', '杭州市拱墅区 : 3314号办公室 : 松雪街41号'), ['3314号办公室', '杭州市拱墅区松雪街41号'])
  assert.deepEqual(pair('TW', '新北市 | 1780室 | 板橋區 / 西門快遞櫃 / 露梅西街458號'), ['1780室，西門快遞櫃', '新北市板橋區露梅西街458號'])
  assert.deepEqual(pair('US', '123 Main St | Room 5 | Springfield'), ['Room 5', '123 Main St, Springfield'])
  assert.deepEqual(pair('FR', '256 place du Clos des Genévriers | porte 730 | Strasbourg / loge côté nord / secteur 11'),
    ['porte 730, loge côté nord', '256 place du Clos des Genévriers, Strasbourg, secteur 11'])
  assert.deepEqual(pair('AE', 'شارع فناء الريحان، ممر 19، رقم 500 | غرفة 1154 | حي السلامة / مكتب الحارس عند المدخل الشمالي / جدة'),
    ['غرفة 1154، مكتب الحارس عند المدخل الشمالي', 'شارع فناء الريحان، ممر 19، رقم 500، حي السلامة، جدة'])
  // a separator on one side only stays; spaces only, one space
  assert.deepEqual(pair('CN', '人民路12号3楼，靠近地铁'), ['3楼', '人民路12号，靠近地铁'])
  assert.deepEqual(pair('PH', 'Salcedo Park 3F Makati'), ['3F', 'Salcedo Park Makati'])
  // nothing left at the ends: "…", "#"
  assert.deepEqual(pair('TW', '1786室 … 臺北市中山區青鳶路 689號'), ['1786室', '臺北市中山區青鳶路 689號'])
  assert.deepEqual(pair('TW', '臺北市中山區雲舟南路（606號） | #1944室'), ['#1944室', '臺北市中山區雲舟南路（606號）'])
  assert.deepEqual(pair('KH', '#៦១៨ ផ្លូវទួលស្វាយ ក្រុងបាត់ដំបង | បន្ទប់ 12'), ['បន្ទប់ 12', '#៦១៨ ផ្លូវទួលស្វាយ ក្រុងបាត់ដំបង'])
})

test('third round: the ways of writing a unit added', () => {
  for (const [country, s, unit] of [
    ['US', '764C Willow Furnace Road, Chicago, IL / Floor VII, Room 1439', 'Floor VII, Room 1439'],
    ['TW', '新北市板橋區桐泉東路55F號 / VIII樓，1929室', 'VIII樓，1929室'],
    ['TH', '56E ถ.ลานมะขาม ต.วิชิต อ.เมืองภูเก็ต จ.ภูเก็ต / ชั้น V ห้อง 2001', 'ชั้น V ห้อง 2001'],
    ['AE', 'شارع زقاق العقيق رقم 739C، المعادي، القاهرة / الطابق II، غرفة 1551', 'الطابق II، غرفة 1551'],
    ['MM', '638A မြရောင်လမ်း၊ စမ်းချောင်းမြို့နယ်၊ ရန်ကုန် / II ထပ်၊ အခန်း 1231', 'II ထပ်၊ အခန်း 1231'],
    ['CN', '深圳市南山区云舟南路112号 | 地面层，014室', '地面层，014室'],
    ['TH', '719 ถ.โค้งใบสน แขวงห้วยขวาง เขตห้วยขวาง กรุงเทพฯ | ชั้นล่าง ห้อง 094', 'ชั้นล่าง ห้อง 094'],
    ['FR', '814 place du Pré des Grives, Clermont-Ferrand | rez-de-chaussée, porte 049', 'rez-de-chaussée, porte 049'],
    ['US', '520 Crane Marsh Road, Edinburgh | Building 520, Room 520', 'Room 520'],
    ['KH', 'ផ្ទះលេខ ២៨៣ ផ្លូវដើមក្រឡាញ់ រាជធានីភ្នំពេញ | អគារ ２８３ បន្ទប់ 283', 'បន្ទប់ 283'],
    ['TW', '臺北市中山區青鳶路510號 | 2棟，入口2，右手邊傳達室', '入口2，右手邊傳達室'],
    ['CN', '北京市朝阳区映竹公馆75期 | 入口13，坡道旁小门', '入口13，坡道旁小门'],
    ['FR', '631 montée des Grands Cyprès, Nantes porte 1891', 'porte 1891'],
    ['US', '329 West Sedge Drive, Seattle, WA / piso 10, unidad 1152', 'piso 10, unidad 1152'],
    // what the rider is told, with the number of a gate or a door and a code in brackets
    ['TW', '臺中市西區榆林東街549號，Leave at the parcel locker by Gate 19 (D-550)', 'Leave at the parcel locker by Gate 19 (D-550)'],
    ['US', '473 Crane Marsh Road, Seattle, WA, dejar junto a la puerta 13 (A-1671)', 'dejar junto a la puerta 13 (A-1671)'],
    ['TH', 'เลขที่ 258 ซอยปลายทุ่ง ต.ปากเกร็ด อ.ปากเกร็ด จ.นนทบุรี Leave at Gate 5, next to the guard desk (C-1161)', 'Leave at Gate 5, next to the guard desk (C-1161)'],
    ['FR', '416 bd du Vieux Tisserand, Toulouse, Parcel locker by Entrance 4 (F-1801)', 'Parcel locker by Entrance 4 (F-1801)'],
    ['AE', 'Leave at the side entrance, Gate 19 ; حارة طريق الروابي، منزل 360، حي النرجس، الرياض | غرفة 2089', 'Leave at the side entrance, Gate 19، غرفة 2089'],
  ]) assert.equal(in_(country)(s), unit, s)
})

test('third round: what is not a unit, still', () => {
  for (const [country, s] of [
    ['US', 'Henry VIII Road, London'], ['FR', '12 rue Louis XIV, Paris'],
    // a house number with a letter: no building has 546 floors
    ['US', '546F Osprey Bend, Seattle'],
    ['FR', '12 rue de la porte 5, Lyon'], ['FR', 'Post Office 2, Lyon'], ['US', '123 Main St, Springfield Post Office 2'],
    ['US', '12 Oak Lane, Gate 5 Road'], ['US', 'Gate 15 Plaza, Leeds'], ['US', 'Call 0917 123 4567, 12 Oak Lane'], ['US', 'Drop Lane 12, Leeds'],
    ['CN', '地铁站入口4，人民路'], ['CN', '人民路12号，入口4'], ['CN', '地面层停车场，人民路12号'],
    ['US', '12 Oak Lane | Building 5'], ['US', 'Salcedo Park, Building 5, Makati'], ['US', 'Piso Street 12, Leeds'],
  ]) assert.equal(in_(country)(s), '', s)
  // a building's number first in the address, a tower's or a block's anywhere: the place's
  assert.equal(in_('PH')('Bldg 5 Rm 203 UP Diliman'), 'Rm 203')
  assert.equal(in_('HK')('Flat A, 12/F, Block 3, Taikoo Shing'), '12/F')
})

// Section 20: a building of a compound is part of the address, not the unit (brian, 2026-12-07:
// "高雄市左营區雨杉路111號5棟" can be 300 m from "高雄市左营區雨杉路111號").
test('a building is the address\'s, not the unit\'s', () => {
  const r = splitUnit('高雄市左营區雨杉路111號​5棟，1525室', { country: 'TW' })
  assert.deepEqual([r.address, r.unit, r.building.s], ['高雄市左营區雨杉路111號\u200b5棟', '1525室', '5棟'])
  // the mark is over the room only
  assert.equal('高雄市左营區雨杉路111號​5棟，1525室'.slice(r.from, r.to), '1525室')
  assert.deepEqual(r.spans, [{ from: r.from, to: r.to }])
  // in front of the address: Chinese after the house number, the others where it is written
  assert.deepEqual(split('B栋9单元904室，深圳市南山区白鹭桥路423号'), ['深圳市南山区白鹭桥路423号B栋', '9单元904室'])
  assert.deepEqual(split('Flat 716, Block G 466 Foxglove Lane, Seattle'), ['Block G 466 Foxglove Lane, Seattle', 'Flat 716'])
  assert.deepEqual(split('245 Slatewater Close, Tower R, 7F, # 707, Denver'), ['245 Slatewater Close, Tower R, Denver', '7F, # 707'])
  // a building by itself: no unit, the address as typed
  assert.equal(splitUnit('高雄市左营區雨杉路111號5棟', { country: 'TW' }), null)
  assert.equal(splitUnit('Tower D, 311 Millstone Crescent', { country: 'US' }), null)
  // a stairway, a unit of a building, an entrance stay with the unit (Q2); "5-1-302" is a unit (Q3)
  assert.deepEqual(split('阳光小区5栋2单元801'), ['阳光小区5栋', '2单元801'])
  assert.deepEqual(split('太古城A梯12楼'), ['太古城', 'A梯12楼'])
  assert.deepEqual(split('万科城5-1-302'), ['万科城', '5-1-302'])
  // a building's name stays as it was
  assert.deepEqual(split('Avida Tower 2 2905'), ['Avida Tower 2', '2905'])
})

test('the building said in an address', () => {
  for (const [s, b] of [
    ['高雄市左营區雨杉路111號5棟', '5棟'], ['中山路88号A座1201', 'A座'], ['万达广场3号楼1205', '3号楼'], ['阳光小区五栋', '五栋'],
    ['Building E, 324 Cinder Brook Ct', 'Building E'], ['bât. F, 12 rue des Saules', 'bât. F'], ['อาคาร G ๑๒/๑๒ ซอยร่มสน', 'อาคาร G'],
    ['شارع عين الورد، مبنى B', 'مبنى B'], ['ManchesterBuilding C Room 1721', 'Building C'],
  ]) assert.equal(buildingIn(s)?.s, b, s)
  for (const s of ['Henry Tower Road', 'Block Party Hall', 'Clock Tower 5th Ave', '人民路65号楼下', '12号楼前', '星座广场', 'Trump Tower Makati', '人民路12号'])
    assert.equal(buildingIn(s), null, s)
  // one building, however written
  for (const [a, b] of [['5棟', '5栋'], ['五栋', '5号楼'], ['Building 5', 'อาคาร ๕'], ['B座', 'Tower B'], ['十二幢', '12栋'], ['二十栋', '20座']])
    assert.equal(buildingKey(a), buildingKey(b), `${a} ${b}`)
  assert.notEqual(buildingKey('5栋'), buildingKey('6栋'))
})

test('a place chosen for an address with its building keeps the building', () => {
  const typed = '高雄市左营區雨杉路111號​5棟，1525室', span = splitUnit(typed, { country: 'TW' })
  const line = withBuilding('高雄市左營區雨杉路111號', span.building.s)
  assert.equal(line, '高雄市左營區雨杉路111號5棟')
  assert.equal(keptUnit(typed, span, line), '1525室')
  // not when the place says it already; in front in the other languages
  assert.equal(withBuilding('Avida Tower 2, Makati', 'Tower 2'), 'Avida Tower 2, Makati')
  assert.equal(withBuilding('324 Cinder Brook Ct, Denver', 'Building E'), 'Building E, 324 Cinder Brook Ct, Denver')
  assert.equal(withBuilding('شارع عين الورد، القاهرة', 'مبنى B'), 'مبنى B، شارع عين الورد، القاهرة')
  // a building by itself: nothing in front of the place
  assert.equal(keptUnit('高雄市左营區雨杉路111號5棟', null, '高雄市左營區雨杉路111號5棟'), '')
  // what Google is asked again when nothing was found with the building
  assert.equal(withoutBuilding('高雄市左营區雨杉路111號5棟'), '高雄市左营區雨杉路111號')
  assert.equal(withoutBuilding('Building E, 324 Cinder Brook Ct'), '324 Cinder Brook Ct')
})

// Section 21: the fourth round of brian's set (buildings).
test('fourth round: the building as written; stairs, entrances, parking; a unit in many places', () => {
  const cases = [
    // [country, typed, unit, address, building]
    ['CN', '北京市朝阳区桐岸街483号白露产业园3栋，11号楼梯，5楼，1862室', '11号楼梯，5楼，1862室', '北京市朝阳区桐岸街483号白露产业园3栋', '3栋'],
    ['TW', '臺北市中山區松徑街273號\t9棟，688室', '688室', '臺北市中山區松徑街273號 9棟', '9棟'],
    ['CN', '杭州市拱墅区；赤榆南路14弄450号；11栋；2226室', '2226室', '杭州市拱墅区；赤榆南路14弄450号；11栋', '11栋'],
    ['TW', '臺中市西區赤榆南路789號桐溪公馆2棟（1943室）', '1943室', '臺中市西區赤榆南路789號桐溪公馆2棟', '2棟'],
    ['CN', '7单元，2145室 | 上海市浦东新区丹槿路14段925号榆岸住宅区12栋 | 5楼', '7单元，2145室，5楼', '上海市浦东新区丹槿路14段925号榆岸住宅区12栋', '12栋'],
    ['CN', '27楼 | 上海市浦东新区桐岸街14弄568号青禾小区 | 1825室 | 16栋 | 电梯左侧前台', '27楼，1825室，电梯左侧前台', '上海市浦东新区桐岸街14弄568号青禾小区16栋', '16栋'],
    ['CN', '广州市番禺区晚枫路门牌704号22号塔楼1203室', '1203室', '广州市番禺区晚枫路门牌704号22号塔楼', '22号塔楼'],
    ['US', '552 Pink Rowan Court, Copper Fern Estates, Building 10, Bristol, Basement level B2, Parking bay 1002', 'Basement level B2, Parking bay 1002', '552 Pink Rowan Court, Copper Fern Estates, Building 10, Bristol', 'Building 10'],
    ['US', '426 Golden Shrub DriveBuilding 25Apt 186, Austin, TX', 'Apt 186', '426 Golden Shrub DriveBuilding 25, Austin, TX', undefined],
    ['FR', '970 rue des Troènesbâtiment 1appartement 2791, Grenoble', 'appartement 2791', '970 rue des Troènesbâtiment 1, Grenoble', undefined],
    ['FR', '292 montée du Champ des Sorbiers, Résidence du Canal, bâtiment 7, Bordeaux, niveau −2, place de parking 1778', 'niveau −2, place de parking 1778', '292 montée du Champ des Sorbiers, Résidence du Canal, bâtiment 7, Bordeaux', undefined],
    ['FR', 'n° 794, avenue des Chardons Bleus, bâtiment 8, Strasbourg, escalier 1, 19e étage, appartement 2137', 'escalier 1, 19e étage, appartement 2137', 'n° 794, avenue des Chardons Bleus, bâtiment 8, Strasbourg', undefined],
    ['TH', '411 ถนนสะพานไทรงาม อาคาร 24 ต.ช้างเผือก จ.เชียงใหม่ บันได 7 ชั้น 2 ห้อง 1703', 'บันได 7 ชั้น 2 ห้อง 1703', '411 ถนนสะพานไทรงาม อาคาร 24 ต.ช้างเผือก จ.เชียงใหม่', undefined],
    ['AE', 'رقم 237، شارع ساحة الأقحوان، مبنى 27، دبي، درج 12، الطابق 26، شقة 1281', 'درج 12، الطابق 26، شقة 1281', 'رقم 237، شارع ساحة الأقحوان، مبنى 27، دبي', undefined],
    ['MM', '92 စိန်ကြယ်လမ်း၊ တိုက် 10၊ မော်လမြိုင်မြို့၊ လှေကား 11၊ 5 ထပ်၊ အခန်း 246', 'လှေကား 11၊ 5 ထပ်၊ အခန်း 246', '92 စိန်ကြယ်လမ်း၊ တိုက် 10၊ မော်လမြိုင်မြို့', undefined],
    ['KH', 'ផ្ទះលេខ 915 អគារ 13 សង្កាត់ផ្សារដើមគរ ជណ្តើរលេខ 5 ជាន់ទី 30 បន្ទប់ 2769', 'ជណ្តើរលេខ 5 ជាន់ទី 30 បន្ទប់ 2769', 'ផ្ទះលេខ 915 អគារ 13 សង្កាត់ផ្សារដើមគរ', undefined],
  ]
  for (const [country, s, unit, address, building] of cases) {
    const r = splitUnit(s, { country })
    assert.deepEqual(r && [r.unit, r.address], [unit, address], s)
    // in the unit's place, or in the address already
    if (building) assert.equal((r.building ?? buildingIn(r.address))?.s, building, s)
  }
})

test('fourth round: where not to go is the rider\'s note, its building too', () => {
  const cases = [
    ['CN', '成都市武侯区丹槿路12段186号玉兰花园1栋，331室，放前台，请勿送到31栋', '331室，放前台，请勿送到31栋', '成都市武侯区丹槿路12段186号玉兰花园1栋'],
    ['US', '565 Bramble Forge Way, Building 2, Manchester, Apt 1567, Leave at reception. Do not deliver to Building 32.', 'Apt 1567, Leave at reception. Do not deliver to Building 32.', '565 Bramble Forge Way, Building 2, Manchester'],
    ['FR', '715 bd du Petit Étang Noir, bâtiment 28, Clermont-Ferrand, appartement 638, Laisser à l’accueil. Ne pas déposer au bâtiment 58.', 'appartement 638, Laisser à l’accueil. Ne pas déposer au bâtiment 58.', '715 bd du Petit Étang Noir, bâtiment 28, Clermont-Ferrand'],
    ['TH', '430 ถนนคลองชมพู อาคาร 9 จ.นนทบุรี ห้อง 745 ฝากที่ประชาสัมพันธ์ อย่าส่งไปที่อาคาร 39', 'ห้อง 745 ฝากที่ประชาสัมพันธ์ อย่าส่งไปที่อาคาร 39', '430 ถนนคลองชมพู อาคาร 9 จ.นนทบุรี'],
    ['AE', '788 شارع عين الزيزفون، مبنى 23، جدة، شقة 1123، يُترك عند الاستقبال. لا تسلّم إلى مبنى 53.', 'شقة 1123، يُترك عند الاستقبال. لا تسلّم إلى مبنى 53.', '788 شارع عين الزيزفون، مبنى 23، جدة'],
    ['MM', 'သဇင်ဝါလမ်း အိမ်အမှတ် 838၊ တိုက် 27၊ ရန်ကုန်၊ အခန်း 682၊ ဧည့်ကြိုကောင်တာမှာထားပါ။ တိုက် 57ကို မပို့ပါနဲ့။', 'အခန်း 682၊ ဧည့်ကြိုကောင်တာမှာထားပါ။ တိုက် 57ကို မပို့ပါနဲ့။', 'သဇင်ဝါလမ်း အိမ်အမှတ် 838၊ တိုက် 27၊ ရန်ကုန်'],
    ['KH', 'ផ្ទះលេខ 708 អគារ 14 ខេត្តបាត់ដំបង បន្ទប់ 2629 ទុកនៅតុទទួលភ្ញៀវ។ សូមកុំយកទៅអគារ 44។', 'បន្ទប់ 2629 ទុកនៅតុទទួលភ្ញៀវ។ សូមកុំយកទៅអគារ 44។', 'ផ្ទះលេខ 708 អគារ 14 ខេត្តបាត់ដំបង'],
  ]
  for (const [country, s, unit, address] of cases) {
    const r = splitUnit(s, { country })
    assert.deepEqual(r && [r.unit, r.address], [unit, address], s)
    // the building of the address is the one before, never the one to avoid
    if (r.building) assert.equal(r.building.s, buildingIn(r.address).s, s)
    assert.equal(buildingIn(s).s, buildingIn(r.address).s, s)
    assert.equal(buildingIn(r.unit), null, s)
  }
  // "4001 trump tower 4002": a number alone is one unit only, the first
  assert.deepEqual(split('4001 trump tower 4002'), ['trump tower 4002', '4001'])
})

test('fourth round: the buildings found, by their numbers', () => {
  for (const [s, b, key] of [
    ['广州市番禺区晚枫路门牌704号22号塔楼', '22号塔楼', '22'], ['高雄市左營區松徑街60號23號塔樓', '23號塔樓', '23'],
    ['新北市板橋區青硯東路766/3號26/5棟', '26/5棟', '26/5'], ['高雄市左營區松徑街12巷815-4號A-13棟', 'A-13棟', 'a-13'],
    ['759-1 Long Alder Walk, Building E-23, Manchester', 'Building E-23', 'e-23'], ['186/7 Silver Reed Crescent, Building 12/6, Boston', 'Building 12/6', '12/6'],
    ['12 Elm St, Building 016, Leeds', 'Building 016', '16'], ['426 Golden Shrub DriveBuilding 25, Austin, TX', 'Building 25', '25'],
    ['970 rue des Troènesbâtiment 1, Grenoble', 'bâtiment 1', '1'], ['12 Ash Way, Portland, ORBuilding P', 'Building P', 'p'],
    ['682 ถ.ร่มพุดซ้อน ทาวเวอร์ 28 แขวงห้วยขวาง', 'ทาวเวอร์ 28', '28'], ['หมู่บ้านแก้วอินทร์ บล็อก C-20 ต.วิชิต', 'บล็อก C-20', 'c-20'],
    ['حارة تلة الياقوت، منزل 840، عمارة رقم 2، دبي', 'عمارة رقم 2', '2'], ['အမှတ်(410) သဇင်ဝါလမ်း၊ တိုက်အမှတ် 5၊ မန္တလေး', 'တိုက်အမှတ် 5', '5'],
    ['မိုးစက်အိမ်ရာ၊ ဘလောက် C-20၊ ရန်ကုန်', 'ဘလောက် C-20', 'c-20'], ['ရပ်ကွက် 11၊ တာဝါ 24၊ ရန်ကုန်', 'တာဝါ 24', '24'],
    ['ផ្ទះលេខ 806 អគារខ្ពស់ 6 សង្កាត់ស្លក្រាម', 'អគារខ្ពស់ 6', '6'], ['ផ្លូវលេខ 3A អគារលេខ 24 សង្កាត់ទួលទំពូងទី១', 'អគារលេខ 24', '24'],
  ]) {
    assert.equal(buildingIn(s)?.s, b, s)
    assert.equal(buildingKey(b), key, b)
  }
  // a name is not a building's number; "tour", "bloc" end words; a stairway is not a building
  for (const s of ['185 North Otterbank Street, Aster House, Edinburgh', '901 allée des Troènes, immeuble des Saules, Toulouse', 'detour 5 road', '上海市浦东新区桐岸街155號，6号楼梯'])
    assert.equal(buildingIn(s), null, s)
})
