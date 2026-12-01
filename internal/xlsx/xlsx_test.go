package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestWrite(t *testing.T) {
	var buf bytes.Buffer
	err := Write(&buf,
		Sheet{Name: "汇总", Rows: [][]any{{"员工", "份数", "小时"}, {"小张 <A&B>", 86, 4.25}, {"后厨\x01大屏", int64(72), nil}}},
		Sheet{Name: "a/b:c", Rows: [][]any{{"x"}}},
		Sheet{Name: "A/B:C"})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		files[f.Name] = string(b)
		// every part is well-formed XML
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", f.Name, err)
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml",
		"xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml", "xl/worksheets/sheet3.xml"} {
		if files[name] == "" {
			t.Fatalf("%s is missing", name)
		}
	}
	wb := files["xl/workbook.xml"]
	if !strings.Contains(wb, `name="汇总"`) || !strings.Contains(wb, `name="a b c"`) || !strings.Contains(wb, `name="A B C 3"`) {
		t.Fatalf("sheet names: %s", wb)
	}
	s1 := files["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" s="1" t="inlineStr"><is><t xml:space="preserve">员工</t></is></c>`,
		`<c r="A2" t="inlineStr"><is><t xml:space="preserve">小张 &lt;A&amp;B&gt;</t></is></c>`,
		`<c r="B2"><v>86</v></c>`, `<c r="C2"><v>4.25</v></c>`, `<c r="B3"><v>72</v></c>`, `后厨大屏`,
	} {
		if !strings.Contains(s1, want) {
			t.Fatalf("sheet 1 lacks %s:\n%s", want, s1)
		}
	}
	if strings.Contains(s1, `r="C3"`) {
		t.Fatal("an empty cell was written")
	}
	if col(0) != "A" || col(25) != "Z" || col(26) != "AA" || col(27) != "AB" || col(701) != "ZZ" || col(702) != "AAA" {
		t.Fatal("column letters")
	}
}

// review 58fcf7d M41: two sheets with the same name of more than 31
// characters get different names, at most 31 characters, and Write ends.
func TestWriteLongSameNames(t *testing.T) {
	long := strings.Repeat("门店月度汇总报表", 5) // 40 characters
	done := make(chan error, 1)
	var buf bytes.Buffer
	go func() { done <- Write(&buf, Sheet{Name: long}, Sheet{Name: long}, Sheet{Name: long}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Write did not end")
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var wb string
	for _, f := range z.File {
		if f.Name == "xl/workbook.xml" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			wb = string(b)
		}
	}
	names := regexp.MustCompile(`name="([^"]*)"`).FindAllStringSubmatch(wb, -1)
	seen := map[string]bool{}
	for _, m := range names {
		if len([]rune(m[1])) > 31 || seen[m[1]] {
			t.Fatalf("sheet names: %v", names)
		}
		seen[m[1]] = true
	}
	if len(seen) != 3 {
		t.Fatalf("sheet names: %v", names)
	}
}

// L62: NaN and infinity leave the cell empty; a number is still a number.
func TestReviewNoNaN(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, Sheet{Rows: [][]any{{"率"}, {math.NaN()}, {math.Inf(1)}, {math.Inf(-1)}, {0.5}}}); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		if f.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		s := string(b)
		if strings.Contains(s, "NaN") || strings.Contains(s, "Inf") || strings.Contains(s, `r="A2"`) || !strings.Contains(s, `<c r="A5"><v>0.5</v></c>`) {
			t.Fatalf("%s", s)
		}
		return
	}
	t.Fatal("no sheet")
}
