package app

import "github.com/brianabc121/waimai/internal/fx"

// 汇率页: what each country lists by default (HL13) and whose official
// price it shows (HL36). The platform changes both by country in the back
// office (fx_countries); these are what a country has until then.

// fxNeighbours are the currencies the page lists after the majors: the
// neighbours' and those many there use. China's are the countries of the
// mall's, put before these ("海外常用", HL12).
var fxNeighbours = map[string][]string{
	"PH": {"MYR", "THB", "VND", "TWD", "KRW"},
	"MY": {"SGD", "THB", "IDR", "BND", "TWD"},
	"TH": {"MYR", "LAK", "KHR", "MMK", "VND"},
	"VN": {"THB", "LAK", "KHR", "KRW", "TWD"},
	"KH": {"THB", "VND", "LAK", "MYR", "KRW"},
	"MM": {"THB", "MYR", "INR", "KRW", "TWD"},
	"SG": {"MYR", "IDR", "THB", "INR", "TWD"},
	"LA": {"THB", "VND", "KHR", "MYR", "KRW"},
	"ID": {"MYR", "SGD", "THB", "KRW", "TWD"},
	"CN": {"PHP", "MYR", "THB", "VND", "KHR", "MMK"},
	"HK": {"MOP", "TWD", "KRW", "THB", "MYR"},
	"TW": {"KRW", "THB", "VND", "PHP", "MYR"},
	"AE": {"INR", "PKR", "PHP", "SAR", "QAR"},
}

// fxBanks is each country's own central bank among Frankfurter's providers
// (HL36): its prices are shown as a line of their own beside the blend.
var fxBanks = map[string]string{
	"PH": "BSP", "CN": "CFETS", "MY": "BNM", "TH": "BOT", "SG": "MAS", "ID": "BI", "KH": "NBC", "LA": "BOL",
	"MM": "CBM", "TW": "CBC", "HK": "HKMA", "MO": "AMCM", "AU": "RBA", "CA": "BOC", "GB": "BOE", "AE": "CBUAE",
	"NZ": "RBNZ", "IN": "FBIL", "JP": "BOJ",
}

// fxBankNames names the banks the back office offers, in Chinese and in
// English.
var fxBankNames = map[string][2]string{
	"BSP":   {"菲律宾央行", "Bangko Sentral ng Pilipinas"},
	"CFETS": {"中国外汇交易中心", "China Foreign Exchange Trade System"},
	"BNM":   {"马来西亚央行", "Bank Negara Malaysia"},
	"BOT":   {"泰国央行", "Bank of Thailand"},
	"MAS":   {"新加坡金融管理局", "Monetary Authority of Singapore"},
	"BI":    {"印尼央行", "Bank Indonesia"},
	"NBC":   {"柬埔寨央行", "National Bank of Cambodia"},
	"BOL":   {"老挝央行", "Bank of the Lao P.D.R."},
	"CBM":   {"缅甸央行", "Central Bank of Myanmar"},
	"CBC":   {"台湾地区货币管理机构", "Central Bank of the Republic of China (Taiwan)"},
	"HKMA":  {"香港金融管理局", "Hong Kong Monetary Authority"},
	"AMCM":  {"澳门金融管理局", "Autoridade Monetária de Macau"},
	"RBA":   {"澳大利亚央行", "Reserve Bank of Australia"},
	"BOC":   {"加拿大央行", "Bank of Canada"},
	"BOE":   {"英国央行", "Bank of England"},
	"CBUAE": {"阿联酋央行", "Central Bank of the UAE"},
	"RBNZ":  {"新西兰央行", "Reserve Bank of New Zealand"},
	"FBIL":  {"印度 FBIL", "Financial Benchmarks India"},
	"BOJ":   {"日本央行", "Bank of Japan"},
}

// fxMainCountry is where a visitor whose country nothing tells is taken to
// be (HL2 ⑤): the platform's main market.
const fxMainCountry = "PH"

// fxLocalOf is the money of a country; a country the table does not know
// counts in US dollars (HL1).
func fxLocalOf(country string) string {
	if c := CurrencyOf(country); c != "" {
		return c
	}
	return "USD"
}

// fxHeroOf is the pair the big card shows: the yuan in the local money, or
// the dollar in yuan in China (HL4, HL12).
func fxHeroOf(local string) string {
	if local == "CNY" {
		return "USD"
	}
	return "CNY"
}

// fxDefaultList is what a country lists under the big card by default: the
// majors, then its neighbours (in China the mall's countries' moneys
// first); never the local money, the big card's or the same one twice.
func fxDefaultList(country, local string, mallMoneys []string) (majors, near []string) {
	hero := fxHeroOf(local)
	seen := map[string]bool{local: true, hero: true}
	for _, c := range fx.Majors {
		if !seen[c] {
			seen[c] = true
			majors = append(majors, c)
		}
	}
	var more []string
	if country == "CN" {
		more = append(more, mallMoneys...)
	}
	more = append(more, fxNeighbours[country]...)
	for _, c := range more {
		if !seen[c] && len(near) < 8 {
			seen[c] = true
			near = append(near, c)
		}
	}
	return majors, near
}
