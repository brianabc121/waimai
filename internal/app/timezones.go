package app

import (
	"fmt"
	"math"
)

// A new store's clock follows where it is, like its money (currency.go):
// the country gives the time zone, and in the countries that span several
// the longitude picks one (docs/MERCHANT_SIGNUP_DESIGN.md §5.4). The owner
// can change it later in the store's settings.

var timezoneByCountry = map[string]string{
	// Asia
	"PH": "Asia/Manila", "CN": "Asia/Shanghai", "HK": "Asia/Hong_Kong", "MO": "Asia/Macau", "TW": "Asia/Taipei",
	"JP": "Asia/Tokyo", "KR": "Asia/Seoul", "KP": "Asia/Pyongyang", "MN": "Asia/Ulaanbaatar", "SG": "Asia/Singapore",
	"MY": "Asia/Kuala_Lumpur", "TH": "Asia/Bangkok", "VN": "Asia/Ho_Chi_Minh", "BN": "Asia/Brunei", "KH": "Asia/Phnom_Penh",
	"LA": "Asia/Vientiane", "MM": "Asia/Yangon", "TL": "Asia/Dili", "IN": "Asia/Kolkata", "PK": "Asia/Karachi",
	"BD": "Asia/Dhaka", "LK": "Asia/Colombo", "NP": "Asia/Kathmandu", "BT": "Asia/Thimphu", "MV": "Indian/Maldives",
	"AF": "Asia/Kabul", "KZ": "Asia/Almaty", "UZ": "Asia/Tashkent", "KG": "Asia/Bishkek", "TJ": "Asia/Dushanbe",
	"TM": "Asia/Ashgabat", "AE": "Asia/Dubai", "SA": "Asia/Riyadh", "QA": "Asia/Qatar", "KW": "Asia/Kuwait",
	"BH": "Asia/Bahrain", "OM": "Asia/Muscat", "YE": "Asia/Aden", "JO": "Asia/Amman", "IL": "Asia/Jerusalem",
	"PS": "Asia/Gaza", "LB": "Asia/Beirut", "SY": "Asia/Damascus", "IQ": "Asia/Baghdad", "IR": "Asia/Tehran",
	"TR": "Europe/Istanbul", "GE": "Asia/Tbilisi", "AM": "Asia/Yerevan", "AZ": "Asia/Baku", "CY": "Asia/Nicosia",
	// Oceania
	"NZ": "Pacific/Auckland", "PG": "Pacific/Port_Moresby", "FJ": "Pacific/Fiji", "SB": "Pacific/Guadalcanal",
	"VU": "Pacific/Efate", "WS": "Pacific/Apia", "TO": "Pacific/Tongatapu", "GU": "Pacific/Guam", "MP": "Pacific/Saipan",
	"PW": "Pacific/Palau", "NC": "Pacific/Noumea", "PF": "Pacific/Tahiti", "AS": "Pacific/Pago_Pago",
	// Europe
	"GB": "Europe/London", "IE": "Europe/Dublin", "FR": "Europe/Paris", "DE": "Europe/Berlin", "NL": "Europe/Amsterdam",
	"BE": "Europe/Brussels", "LU": "Europe/Luxembourg", "AT": "Europe/Vienna", "IT": "Europe/Rome", "ES": "Europe/Madrid",
	"PT": "Europe/Lisbon", "FI": "Europe/Helsinki", "GR": "Europe/Athens", "MT": "Europe/Malta", "SK": "Europe/Bratislava",
	"SI": "Europe/Ljubljana", "EE": "Europe/Tallinn", "LV": "Europe/Riga", "LT": "Europe/Vilnius", "HR": "Europe/Zagreb",
	"MC": "Europe/Monaco", "SM": "Europe/San_Marino", "VA": "Europe/Vatican", "AD": "Europe/Andorra", "ME": "Europe/Podgorica",
	"XK": "Europe/Belgrade", "CH": "Europe/Zurich", "LI": "Europe/Vaduz", "NO": "Europe/Oslo", "SE": "Europe/Stockholm",
	"DK": "Europe/Copenhagen", "IS": "Atlantic/Reykjavik", "PL": "Europe/Warsaw", "CZ": "Europe/Prague", "HU": "Europe/Budapest",
	"RO": "Europe/Bucharest", "BG": "Europe/Sofia", "RS": "Europe/Belgrade", "BA": "Europe/Sarajevo", "MK": "Europe/Skopje",
	"AL": "Europe/Tirane", "MD": "Europe/Chisinau", "UA": "Europe/Kyiv", "BY": "Europe/Minsk", "GI": "Europe/Gibraltar",
	"FO": "Atlantic/Faroe",
	// Americas (the ones with one zone)
	"AR": "America/Argentina/Buenos_Aires", "CL": "America/Santiago", "CO": "America/Bogota", "PE": "America/Lima",
	"VE": "America/Caracas", "EC": "America/Guayaquil", "BO": "America/La_Paz", "PY": "America/Asuncion",
	"UY": "America/Montevideo", "GY": "America/Guyana", "SR": "America/Paramaribo", "GT": "America/Guatemala",
	"HN": "America/Tegucigalpa", "SV": "America/El_Salvador", "NI": "America/Managua", "CR": "America/Costa_Rica",
	"PA": "America/Panama", "CU": "America/Havana", "DO": "America/Santo_Domingo", "HT": "America/Port-au-Prince",
	"JM": "America/Jamaica", "TT": "America/Port_of_Spain", "BS": "America/Nassau", "BB": "America/Barbados",
	"BZ": "America/Belize", "PR": "America/Puerto_Rico", "AW": "America/Aruba", "CW": "America/Curacao",
	"KY": "America/Cayman", "BM": "Atlantic/Bermuda",
	// Africa
	"ZA": "Africa/Johannesburg", "NG": "Africa/Lagos", "EG": "Africa/Cairo", "KE": "Africa/Nairobi", "MA": "Africa/Casablanca",
	"DZ": "Africa/Algiers", "TN": "Africa/Tunis", "LY": "Africa/Tripoli", "GH": "Africa/Accra", "ET": "Africa/Addis_Ababa",
	"TZ": "Africa/Dar_es_Salaam", "UG": "Africa/Kampala", "RW": "Africa/Kigali", "SD": "Africa/Khartoum", "AO": "Africa/Luanda",
	"MZ": "Africa/Maputo", "ZM": "Africa/Lusaka", "ZW": "Africa/Harare", "BW": "Africa/Gaborone", "NA": "Africa/Windhoek",
	"MU": "Indian/Mauritius", "SC": "Indian/Mahe", "MG": "Indian/Antananarivo", "SN": "Africa/Dakar", "CI": "Africa/Abidjan",
	"CM": "Africa/Douala",
}

// arizonaWest is Arizona's west border at a latitude: Nevada's line in the
// north, then the Colorado River, by the towns on its two banks. (One box
// to -114.8 took Laughlin and Mesquite in Nevada, Needles and Blythe in
// California for Arizona; review 21f1e0c B22b…B27-14.)
func arizonaWest(lat float64) float64 {
	switch {
	case lat >= 36.1:
		return -114.05 // the line with Nevada: Mesquite is west of it
	case lat >= 35.3:
		return -114.70 // Lake Mohave
	case lat >= 35.1:
		return -114.57 // Bullhead City | Laughlin
	case lat >= 34.9:
		return -114.62 // Fort Mohave, Mohave Valley
	case lat >= 34.7:
		return -114.60 // Topock | Needles
	case lat >= 34.3:
		return -114.38 // Lake Havasu City | Havasu Lake
	case lat >= 34.0:
		return -114.30 // Parker | Earp
	case lat >= 33.4:
		return -114.53 // Ehrenberg | Blythe
	case lat >= 33.15:
		return -114.70 // Cibola
	case lat >= 32.73:
		return -114.52 // Martinez Lake | Bard, Winterhaven
	}
	return -114.82 // Yuma, Somerton, San Luis
}

// TimezoneOf is the time zone of a place in a country. A country with no
// known zone gets the hour of its longitude.
func TimezoneOf(cc string, lat, lng float64) string {
	switch cc {
	// (the lines by longitude with the places they get wrong taken out
	// first: Arizona, south Idaho, Texas, Alabama and its neighbours; the
	// Maritimes, Newfoundland, Saskatchewan, the Yukon; review 5b80f72
	// B27-13. The owner can still change a store's own.)
	case "US":
		switch {
		case lat < 23 && lng < -150:
			return "Pacific/Honolulu"
		case lat > 51 && lng < -130:
			return "America/Anchorage"
		case lat > 31.3 && lat < 37 && lng > arizonaWest(lat) && lng < -109.05:
			return "America/Phoenix" // standard time all year
		case lat > 32.5 && lat < 42 && lng > -115 && lng < -114.05:
			// the east edge of Nevada and California, west of Arizona and
			// Utah: Pacific, where the line by longitude below says Mountain
			// (review 21f1e0c B22b…B27-14: Laughlin and Mesquite, Nevada)
			return "America/Los_Angeles"
		case lat > 42 && lat < 45.5 && lng > -117.25 && lng < -111:
			return "America/Boise"
		case lat > 25.8 && lat < 36.5 && lng > -106.7 && lng < -93.5 && !(lat > 32 && lng < -103.05):
			// Texas: Central but for El Paso and its neighbours
			if lng < -104.9 {
				return "America/Denver"
			}
			return "America/Chicago"
		case lat > 30.2 && lat < 35 && lng > -88.5 && lng < -85.2, // Alabama
			lat > 29.5 && lat < 31 && lng > -87.7 && lng < -85,   // Florida's panhandle
			lat > 35 && lat < 36.7 && lng > -90.3 && lng < -85.4, // middle Tennessee
			lat > 36.5 && lat < 37.8 && lng > -89.6 && lng < -86: // west Kentucky
			return "America/Chicago"
		case lng > -87:
			return "America/New_York"
		case lng > -101:
			return "America/Chicago"
		case lng > -115:
			return "America/Denver"
		}
		return "America/Los_Angeles"
	case "CA":
		switch {
		case lat > 46.5 && lat < 52 && lng > -59.5:
			return "America/St_Johns"
		case lat >= 51.5 && lng > -64.5:
			return "America/Goose_Bay" // Labrador
		case lat < 48.05 && lng > -69.1 && (lng > -67.5 || lat < 47.5):
			return "America/Halifax" // the Maritimes
		case lng > -90:
			return "America/Toronto"
		case lng > -101.5:
			return "America/Winnipeg"
		case lng > -110 && lat < 60:
			return "America/Regina" // standard time all year
		case lng > -120 && (lat >= 53.8 || lng > -114.06-(lat-49)*1.23):
			// Alberta, its border with British Columbia on the Rockies
			return "America/Edmonton"
		case lat >= 60 && lng < -124:
			return "America/Whitehorse"
		}
		return "America/Vancouver"
	case "MX":
		switch {
		case lng > -89:
			return "America/Cancun"
		case lng < -114:
			return "America/Tijuana"
		case lng < -106:
			return "America/Mazatlan"
		}
		return "America/Mexico_City"
	case "BR":
		if lng < -60 {
			return "America/Manaus"
		}
		return "America/Sao_Paulo"
	case "AU":
		switch {
		case lng < 129:
			return "Australia/Perth"
		case lng < 141 && lat > -26:
			return "Australia/Darwin"
		case lng < 141:
			return "Australia/Adelaide"
		case lat > -29:
			return "Australia/Brisbane"
		case lat < -39.5:
			return "Australia/Hobart"
		}
		return "Australia/Sydney"
	case "ID":
		switch {
		case lng < 114.5:
			return "Asia/Jakarta"
		case lng < 127:
			return "Asia/Makassar"
		}
		return "Asia/Jayapura"
	case "RU":
		switch {
		case lng < 23:
			return "Europe/Kaliningrad"
		case lng < 50:
			return "Europe/Moscow"
		case lng < 66:
			return "Asia/Yekaterinburg"
		case lng < 85:
			return "Asia/Novosibirsk"
		case lng < 97:
			return "Asia/Krasnoyarsk"
		case lng < 120:
			return "Asia/Irkutsk"
		case lng < 135:
			return "Asia/Yakutsk"
		case lng < 150:
			return "Asia/Vladivostok"
		}
		return "Asia/Magadan"
	}
	if tz := timezoneByCountry[cc]; tz != "" {
		return tz
	}
	h := int(math.Round(lng / 15))
	switch {
	case h == 0:
		return "UTC"
	case h > 0: // east of Greenwich: the sign of Etc/GMT is the other way round
		return fmt.Sprintf("Etc/GMT-%d", min(h, 12))
	}
	return fmt.Sprintf("Etc/GMT+%d", min(-h, 12))
}

// TimezoneNeedsPlace says whether a country's time zone can only be told
// from where in it a place is: it spans several, or none is known for it.
func TimezoneNeedsPlace(cc string) bool {
	switch cc {
	case "US", "CA", "MX", "BR", "AU", "ID", "RU":
		return true
	}
	return timezoneByCountry[cc] == ""
}
