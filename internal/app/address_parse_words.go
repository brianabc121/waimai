package app

import (
	"strings"

	"github.com/brianabc121/waimai/internal/addrtext"
)

// The words of a pasted message (docs/ADDRESS_PASTE_DESIGN.md section 4,
// steps 2 and 4), in the seven languages of the stores: the labels that say
// what follows them, people's titles, and the words that tell a place or a
// note for the rider from a name.

func alt(s string) string { return strings.Join(strings.Fields(s), "|") }

// Labels, longest first within each, and what they label. A label is
// followed by a colon; it starts a line or follows a separator.
var pasteLabels = []struct {
	kind  pasteKind
	words string
}{
	{kName, `收货人姓名 联系人姓名 收件人姓名 收货人 收件人 联系人 收貨人 聯絡人 聯繫人 姓名 名字 称呼 稱呼
		full\s*name contact\s*name recipient(?:'s)?\s*name receiver(?:'s)?\s*name customer\s*name recipient receiver contact name
		nom\s+complet nom\s+du\s+destinataire destinataire nom
		ชื่อ-นามสกุล ชื่อ\s*นามสกุล ชื่อผู้รับ ผู้รับ ชื่อ
		الاسم\s+الكامل اسم\s+المستلم المستلم الاسم
		လက်ခံသူအမည် လက်ခံသူ အမည် နာမည်
		ឈ្មោះអ្នកទទួល អ្នកទទួល ឈ្មោះ`},
	{kPhone, `手机号码 手機號碼 联系电话 聯絡電話 联系方式 電話號碼 电话号码 手机号 手機號 手机 手機 电话 電話
		phone\s*number mobile\s*number contact\s*number cell\s*phone telephone mobile phone cell tel\.? whatsapp viber
		numéro\s+de\s+téléphone téléphone portable tél\.?
		เบอร์โทรศัพท์ เบอร์ติดต่อ เบอร์โทร เบอร์มือถือ โทรศัพท์ มือถือ เบอร์ โทร
		رقم\s+الهاتف رقم\s+الجوال رقم\s+الموبايل الهاتف الجوال الموبايل المحمول هاتف جوال موبايل
		ဖုန်းနံပါတ် ဖုန်း ဆက်သွယ်ရန်
		លេខទំនាក់ទំនង លេខទូរស័ព្ទ លេខទូរសព្ទ ទូរស័ព្ទ ទូរសព្ទ`},
	{kRegion, `所在地区 所在地區 收货地区 省市区 所在地 地区 地區
		region province city district area
		région ville
		จังหวัด เขต/อำเภอ เขต อำเภอ
		المنطقة المدينة الإمارة
		မြို့နယ် တိုင်း/ပြည်နယ် မြို့ တိုင်း ပြည်နယ်
		ខេត្ត/ក្រុង ខណ្ឌ/ស្រុក ខេត្ត ខណ្ឌ ក្រុង ស្រុក`},
	{kAddress, `详细地址 詳細地址 收货地址 收貨地址 送货地址 配送地址 收件地址 地址
		delivery\s*address shipping\s*address full\s*address address addr\.? location
		adresse\s+de\s+livraison adresse
		ที่อยู่จัดส่ง ที่อยู่
		عنوان\s+التوصيل العنوان\s+بالتفصيل العنوان
		ပို့ရမည့်လိပ်စာ လိပ်စာ
		អាសយដ្ឋានដឹកជញ្ជូន អាសយដ្ឋាន អាស័យដ្ឋាន`},
	{kUnit, `门牌号 門牌號 门牌 門牌 房间号 房號 房号
		unit\s*no\.? unit room\s*no\.? room apt\.? apartment flat suite
		appartement appt\.?
		เลขห้อง ห้อง
		رقم\s+الشقة الشقة
		အခန်းနံပါတ် အခန်း
		លេខបន្ទប់ បន្ទប់`},
	{kNote, `骑手备注 配送备注 买家留言 備註 备注 留言
		delivery\s*instructions delivery\s*notes? instructions notes? remarks? comments?
		remarque commentaire
		หมายเหตุ โน้ต โน๊ต
		ملاحظات ملاحظة تعليمات
		မှတ်ချက်
		កំណត់សម្គាល់ ចំណាំ`},
	{kPostcode, `邮政编码 郵遞區號 邮编 郵編
		postal\s*code post\s*code postcode zip\s*code zip
		code\s+postal
		รหัสไปรษณีย์
		الرمز\s+البريدي
		စာတိုက်သင်္ကေတ
		លេខកូដប្រៃសណីយ៍`},
}

// Emojis that start a line as its label ("👤 陈女士", "📱 +86…", "🏠 成都市…")
var emojiLabels = map[rune]pasteKind{
	'👤': kName, '👥': kName, '🙋': kName, '👩': kName, '👨': kName, '🧑': kName, '🙍': kName, '💁': kName, '🧍': kName,
	'📞': kPhone, '📱': kPhone, '☎': kPhone, '📲': kPhone, '☏': kPhone, '📳': kPhone,
	'📍': kAddress, '🏠': kAddress, '🏡': kAddress, '🏢': kAddress, '🏘': kAddress, '🏬': kAddress, '🏨': kAddress,
	'📌': kAddress, '🗺': kAddress, '🚩': kAddress, '🏙': kAddress,
	'📝': kNote, '💬': kNote, '🗒': kNote, '✏': kNote, '✍': kNote, '📋': kNote,
}

// labelRe finds a label with its colon; group 1 is the word
var labelRe = func() addrtext.Re {
	var all []string
	for _, l := range pasteLabels {
		all = append(all, alt(l.words))
	}
	return addrtext.JS(`(?<![\p{L}\p{M}\p{N}])(`+strings.Join(all, "|")+`)\s*[:：﹕៖]\s*`, "i")
}()

var labelKinds = func() []addrtext.Re {
	out := make([]addrtext.Re, len(pasteLabels))
	for i, l := range pasteLabels {
		out[i] = addrtext.JS(`^(?:`+alt(l.words)+`)$`, "i")
	}
	return out
}()

// labelKind: what a label found by labelRe says follows it
func labelKind(w string) pasteKind {
	for i, re := range labelKinds {
		if re.Test(w) {
			return pasteLabels[i].kind
		}
	}
	return kNone
}

// Titles before a name, and what they say ("" for one that says neither)
var titleFront = []struct {
	re    addrtext.Re
	title string
}{
	{addrtext.JS(`^(?:mrs|ms|miss|madam|ma'am|mme|mlle|madame|mademoiselle)\.?(?:\s+|$)`, "i"), "ms"},
	{addrtext.JS(`^(?:mr|mister|sir|monsieur)\.?(?:\s+|$)`, "i"), "mr"},
	{addrtext.JS(`^M\.\s*(?=\p{Lu})`, ""), "mr"},
	{addrtext.JS(`^(?:นางสาว|น\.ส\.|นาง)\s*`, ""), "ms"},
	{addrtext.JS(`^นาย\s*`, ""), "mr"},
	{addrtext.JS(`^คุณ\s*`, ""), ""},
	{addrtext.JS(`^(?:السيدة|السيده|الآنسة|الانسة|سيدة|الأستاذة|الاستاذة|أستاذة)\s+`, ""), "ms"},
	{addrtext.JS(`^(?:السيد|سيد|الأستاذ|الاستاذ|أستاذ)\s+`, ""), "mr"},
	{addrtext.JS(`^ဒေါ်\s*`, ""), "ms"},
	{addrtext.JS(`^ဦး\s*`, ""), "mr"},
	{addrtext.JS(`^(?:លោកស្រី|អ្នកស្រី|កញ្ញា)\s*`, ""), "ms"},
	{addrtext.JS(`^លោក\s*`, ""), "mr"},
}

// Titles after a name ("陈先生", "Lisa Wong (Ms)")
var titleBack = []struct {
	re    addrtext.Re
	title string
}{
	{addrtext.JS(`\s*先生$`, ""), "mr"},
	{addrtext.JS(`\s*(?:女士|小姐|太太)$`, ""), "ms"},
	{addrtext.JS(`\s*[(（](?:mr|sir)\.?[)）]$`, "i"), "mr"},
	{addrtext.JS(`\s*[(（](?:ms|mrs|miss)\.?[)）]$`, "i"), "ms"},
}

// Places, not people: words of buildings, streets and areas. A Latin one is a
// whole word; the others anywhere in the text.
var placeWordRe = addrtext.JS(`(?<![\p{L}])(?:`+alt(`
	towers? residences? residencia st\.? street ave\.? avenue road rd\.? blvd\.? boulevard building bldg\.? mall plaza
	condo condominium village subdivision subd\.? center centre hall park gardens? suites? place square hotel school
	hospital market city barangay brgy\.? purok sitio phase blk\.? block lot compound apartments? apt\.? unit floor flr\.?
	room rm\.? lane ln\.? drive way highway hwy\.? court terrace heights homes estates? district province office bank
	church station terminal airport university college campus cafe restaurant store shop house mansions? manor lodge
	wing annex metro soi moo thanon jalan jl\.? zone ext\.? extension
	rue chemin allée allee impasse quai cours résidence residence bâtiment batiment immeuble bât\.? bat\.? appartement
	appt\.? étage etage cedex escalier lieu-dit route bd\.? av\.? sentier villa hameau zac zi quartier`)+`)(?![\p{L}])`, "i")

// placeStrongRe: the words of placeWordRe that are never a surname too (not
// hall, park, lane, court, house, church, place, way, garden, manor, lodge, wing)
var placeStrongRe = addrtext.JS(`(?<![\p{L}])(?:`+alt(`
	towers? residences? residencia st\.? street ave\.? avenue road rd\.? blvd\.? boulevard building bldg\.? mall plaza
	condo condominium village subdivision subd\.? center centre suites? square hotel school hospital market city barangay
	brgy\.? purok sitio phase blk\.? block lot compound apartments? apt\.? unit floor flr\.? room rm\.? drive highway hwy\.?
	terrace heights homes estates? district province office bank station terminal airport university college campus cafe
	restaurant store shop mansions? annex metro soi moo thanon jalan jl\.? zone ext\.? extension
	rue chemin allée allee impasse quai cours résidence residence bâtiment batiment immeuble bât\.? bat\.? appartement
	appt\.? étage etage cedex escalier lieu-dit route bd\.? av\.? sentier hameau zac zi quartier`)+`)(?![\p{L}])`, "i")

var placeWordOther = addrtext.JS(alt(`
	[省市区區县縣镇鎮乡鄉村街路巷弄号號楼樓栋棟幢座室层層]|小区|小區|花园|花園|大厦|大廈|广场|廣場|中心|公寓|大学|大學|医院|醫院|酒店|宾馆|賓館|商场|商場|单元|單元|门口|門口|楼下|樓下
	ถนน ถ\. ซอย ซ\. หมู่ ม\. ตำบล ต\. แขวง เขต อำเภอ อ\. จังหวัด จ\. อาคาร ตึก คอนโด หมู่บ้าน ทาวเวอร์ ชั้น ห้อง บ้านเลขที่ เลขที่ กรุงเทพ กทม
	လမ်း ရပ်ကွက် မြို့နယ် မြို့ ပြည်နယ် တိုင်း တိုက် အခန်း အထပ် ထပ် ရန်ကုန် မန္တလေး နေပြည်တော် ကွန်ဒို အဆောက်အအုံ ဘလောက် တာဝါ ဟိုတယ် ဈေး အမှတ်
	ផ្លូវ ផ្ទះ សង្កាត់ ខណ្ឌ ភូមិ ក្រុង ខេត្ត រាជធានី ភ្នំពេញ អគារ ជាន់ បន្ទប់ ឃុំ ស្រុក បុរី`)+
	// Arabic words of places, as whole words (حي is in يحيى)
	`|(?<![\p{Arabic}])(?:[وب]?(?:ال)?)(?:`+alt(`شارع طريق مبنى برج عمارة بناية شقة منزل حارة غرفة الطابق طابق فيلا حي منطقة مجمع
	دبي أبوظبي ابوظبي الشارقة مدينة ميدان مركز فندق مستشفى مدرسة بوابة مدخل`)+`)(?![\p{Arabic}])`, "")

// Words said to the rider, or to the shop: never a name, and a line that
// starts with one (and is not an address) is a note.
// (the words of letters as whole words: "Justin" is a name, "Calle Luna"
// a street; review 5b80f72 B27-2)
var noteStartRe = addrtext.JS(`^(?:(?:`+alt(`
	please pls\.? plz kindly call text ring knock leave drop deliver hand bring don['’]?t do\s+not dont thanks thank no\s+need just wait meet
	merci svp s'il appeler appelez appelle sonner sonnez frapper frappez laisser laissez déposer deposer déposez livrer ne\s+pas`)+`)(?![\p{L}])|`+alt(`
	请 請 麻烦 麻煩 到了 到楼下 到樓下 送到 送上 放在 放到 放门口 放門口 放 别 別 不要 勿 谢谢 謝謝 敲门 敲門 按门铃 按門鈴 打电话 打電話 电话联系 電話聯繫 尽快 盡快 帮忙 幫忙 等我 下楼 下樓
	กรุณา รบกวน โทร ฝาก วาง ถึงแล้ว มาถึง ขอบคุณ ไม่ต้อง อย่า ห้าม
	يرجى الرجاء رجاء من\s+فضلك اتصل اترك ضع سلم شكرا شكراً لا\s+ت
	ကျေးဇူး ဖုန်းဆက် ရောက်ရင် ရောက်လျှင် ထားခဲ့ ထားပေး မပို့
	សូម ទុក ដាក់ កុំ អរគុណ តេមក`)+`)`, "i")

// phrases that make a line a note wherever they are
var notePhraseRe = addrtext.JS(alt(`
	到了 打电话 打電話 电话联系 放门口 放門口 外卖柜 外賣櫃 快递柜 快遞櫃 驿站 驛站 门卫 門衛 前台 前臺 保安
	upon\s+arrival when\s+you\s+(?:arrive|get\s+here) at\s+the\s+(?:door|gate|lobby|reception|guard) front\s+desk doorbell
	à\s+l'arrivée en\s+arrivant interphone digicode
	โทรหา หน้าประตู หน้าบ้าน ป้อมยาม รปภ
	عند\s+الوصول الحارس الاستقبال البواب
	ဖုန်းဆက်ပါ လုံခြုံရေး
	ទូរស័ព្ទមក សន្តិសុខ`), "i")

// avoidHead: a sentence of where not to go ("请勿送到31栋")
var avoidHead = addrtext.JS(`^(?:`+alt(`请勿 請勿 不要 勿 别 別 don['’]?t do\s+not never ne\s+(?:pas|jamais) อย่า ห้าม لا\s+ت မပို့ កុំ សូមកុំ`)+`)`, "i")

// notePhraseHead: a part that starts with one of them
var notePhraseHead = addrtext.JS(`^(?:`+alt(`
	到了 打电话 打電話 电话联系 放门口 放門口 外卖柜 外賣櫃 快递柜 快遞櫃 驿站 驛站
	upon\s+arrival when\s+you\s+(?:arrive|get\s+here) front\s+desk
	à\s+l'arrivée en\s+arrivant digicode code\s+(?:porte|d'entrée|portail) interphone
	โทรหา ป้อมยาม
	عند\s+الوصول
	ဖုန်းဆက်ပါ
	ទូរស័ព្ទមក`)+`)`, "i")

// words that are said, never a name ("Hi", "Order", "谢谢")
var notNameRe = addrtext.JS(`^(?:`+alt(`
	hi hello hey dear good\s+(?:morning|afternoon|evening|day) thanks thank\s+you order delivery address phone name contact info
	details location pin here map link gcash cod cash paid payment total ok okay yes no
	bonjour salut merci commande livraison
	你好 您好 谢谢 謝謝 麻烦 麻煩 订单 訂單 外卖 外賣 地址 电话 電話
	สวัสดี สวัสดีค่ะ สวัสดีครับ ขอบคุณ
	مرحبا السلام\s+عليكم شكرا
	မင်္ဂလာပါ ကျေးဇူးတင်ပါတယ်
	សួស្តី ជម្រាបសួរ អរគុណ
	辛苦了 辛苦 多谢 多謝 感谢 感謝 salamat bonsoir merci\s+beaucoup`)+`)`+
	// and what goes with them ("谢谢老板！", "Thank you so much", "Hi po", "ขอบคุณครับ", "شكرا جزيلا")
	`(?:\s*(?:`+alt(`老板 老闆 师傅 師傅 啦 了 呀 啊 哦 喔 哈 po so\s+much very\s+much a\s+lot beaucoup bien ครับ ค่ะ คะ นะ จ้า
	جزيلا لك لكم ច្រើន ណាស់ ពេក ပါ နော် ရှင် ခင်ဗျာ`)+`))*[\s!！.。,，~]*$`, "i")

// Latin words of a name that are written small ("Juan dela Cruz", "Ludwig van Beethoven")
var nameSmall = map[string]bool{"de": true, "del": true, "dela": true, "della": true, "da": true, "das": true, "dos": true,
	"di": true, "du": true, "van": true, "von": true, "der": true, "den": true, "le": true, "la": true, "bin": true, "binti": true,
	"al": true, "el": true, "y": true, "e": true, "ibn": true, "ben": true, "d'": true}

var (
	reHanName   = addrtext.JS(`^[\p{Han}·•]{1,5}$`, "")
	reLatinWord = addrtext.JS(`^[\p{Latin}][\p{Latin}\p{M}'’.\-]*$`, "")
	reThaiName  = addrtext.JS(`^[\p{Thai}]+(?:\s[\p{Thai}]+){0,2}$`, "")
	reArabName  = addrtext.JS(`^[\p{Arabic}]+(?:\s[\p{Arabic}]+){0,3}$`, "")
	reMyName    = addrtext.JS(`^[\p{Myanmar}]+(?:\s[\p{Myanmar}]+){0,3}$`, "")
	reKmName    = addrtext.JS(`^[\p{Khmer}]+(?:\s[\p{Khmer}]+){0,2}$`, "")
	reHasDigit  = addrtext.JS(`[\p{N}]`, "")
	reHasLetter = addrtext.JS(`[\p{L}]`, "")
	reUpper     = addrtext.JS(`^\p{Lu}`, "")
	reFacility  = addrtext.JS(`(?<![\p{L}])(?:`+alt(`gate door lobby guard reception doorbell intercom porte portail gardien`)+`)(?![\p{L}])`, "i")
)
