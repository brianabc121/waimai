package app

import "testing"

// docs/ADDRESS_UNIT_DESIGN.md section 7: the unit never goes into the book.
func TestDropUnit(t *testing.T) {
	for _, c := range []struct{ line, unit, want string }{
		{"4001 Trump Tower", "4001", "Trump Tower"},
		{"4001, Trump Tower Manila", "4001", "Trump Tower Manila"},
		{"Unit 4001 Trump Tower", "Unit 4001", "Trump Tower"},
		{"40F 4001 Trump Tower", "40F 4001", "Trump Tower"},
		{"4001 Trump Tower", "40F 4001", "Trump Tower"},
		{"makati Trump tower 4001", "4001", "makati Trump tower"},
		{"#4001 trump tower", "#4001", "trump tower"},
		// a building's own number, a street's, nothing else left: as it was
		{"Avida Tower 2", "2", "Avida Tower 2"},
		{"Trump Tower 40", "40", "Trump Tower 40"},
		{"6750 Ayala Ave", "12F", "6750 Ayala Ave"},
		{"4001", "4001", "4001"},
		{"Trump Tower", "", "Trump Tower"},
		{"Trump Tower 4001 Makati", "4001", "Trump Tower 4001 Makati"},
		// Chinese units (section 14): with their mark, and written onto the address
		{"福原街65号地下室3楼", "地下室3楼", "福原街65号"},
		{"地下室3楼 福原街65号, 中正区", "地下室3楼", "福原街65号, 中正区"},
		{"福原街65号 地下室3楼", "地下室3楼", "福原街65号"},
		{"3楼 福原街65号", "3楼", "福原街65号"},
		{"人民路12号3楼301", "3楼 301", "人民路12号"},
		{"中山路88号A座1201", "A座1201", "中山路88号"},
		{"国贸大厦B1", "B1", "国贸大厦"},
		{"福原街65號地下室3樓", "地下室3樓", "福原街65號"},
		{"天河路208号天河城3楼301铺", "3楼301铺", "天河路208号天河城"},
		{"万科城5-1-302", "5-1-302", "万科城"},
		{"吉隆坡金河广场L3-12", "L3-12", "吉隆坡金河广场"},
		{"人民路12-14号", "12-14", "人民路12-14号"},
		// a street's house number, a word cut in two, the unit alone: as they were
		{"人民路12号", "12号", "人民路12号"},
		{"福原街65号", "5号", "福原街65号"},
		{"Avida Tower 2905", "905", "Avida Tower 2905"},
		{"地下室3楼", "地下室3楼", "地下室3楼"},
	} {
		if got := dropUnit(c.line, c.unit); got != c.want {
			t.Errorf("dropUnit(%q, %q) = %q, want %q", c.line, c.unit, got, c.want)
		}
	}
}

// docs/ADDRESS_UNIT_DESIGN.md section 19: separators left over where a unit was taken out do not go into the book.
func TestCleanLine(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"杭州市拱墅区 : : 松雪街41号", "杭州市拱墅区: 松雪街41号"},
		{"越杉大道15巷202號 / / 臺中市西區", "越杉大道15巷202號 / 臺中市西區"},
		{"臺中市西區，，南汀街4段380號", "臺中市西區，南汀街4段380號"},
		{"123 Main St, , Springfield", "123 Main St, Springfield"},
		{"… 臺北市中山區青鳶路 689號", "臺北市中山區青鳶路 689號"},
		{"臺北市中山區雲舟南路（606號） |", "臺北市中山區雲舟南路（606號）"},
		// one separator each: as they were
		{"人民路12/3号", "人民路12/3号"},
		{"万科城5-1-302", "万科城5-1-302"},
		{"#172 Sable Oak Way, Austin, TX", "#172 Sable Oak Way, Austin, TX"},
		{"Trump Tower, Kalayaan Ave", "Trump Tower, Kalayaan Ave"},
	} {
		if got := cleanLine(c.line); got != c.want {
			t.Errorf("cleanLine(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}
