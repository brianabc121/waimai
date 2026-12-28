package httpapi

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// A store's homes in Excel (docs/HOMES_DESIGN.md FY53, §23.11): the empty
// sheet, a sheet read (apply=0) and listed (apply=1), the store's homes out.

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (s *Server) homesImportRoutes(auth *gin.RouterGroup) {
	b := "/merchant/branches/:bid/homes"
	auth.GET(b+"/import/template", s.withBranch(pHouse, func(c *gin.Context, bid int64) {
		out, err := app.HouseImportTemplate(sheetZH(c))
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="homes-template.xlsx"`)
		c.Data(200, xlsxType, out)
	}))
	auth.POST(b+"/import", s.withBranch(pHouse, func(c *gin.Context, bid int64) {
		body, ok := readImportFile(c)
		if !ok {
			return
		}
		in := app.HouseImportIn{Apply: c.Query("apply") == "1", Lang: reqLang(c)}
		// the rows a listing before this one answered
		for _, r := range strings.Split(c.Query("skip"), ",") {
			if n, err := strconv.Atoi(r); err == nil {
				in.Skip = append(in.Skip, n)
			}
		}
		out, err := s.App.ImportStoreHouses(c, bid, currentUser(c).ID, body, in)
		reply(c, out, err)
	}))
	auth.GET(b+"/export", s.withBranch(pHouse, func(c *gin.Context, bid int64) {
		out, err := s.App.ExportStoreHouses(c, bid, sheetZH(c))
		if err != nil {
			fail(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="homes-`+time.Now().Format("20060102")+`.xlsx"`)
		c.Header("Cache-Control", "private, no-store")
		c.Data(200, xlsxType, out)
	}))
}

// sheetZH: the sheet's words in Chinese, unless the page is in another language.
func sheetZH(c *gin.Context) bool {
	l := c.Query("lang")
	return l == "" || strings.HasPrefix(l, "zh")
}
