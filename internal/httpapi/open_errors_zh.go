package httpapi

import (
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/brianabc121/waimai/internal/app"
)

// openErrorZh is the Chinese of the open API's own error codes (the table on
// the developers' page), for a caller who asks for Chinese with
// Accept-Language (docs/OPEN_API_DESIGN.md §6.4, 评估 96a6f25 第 6 批). A
// code answered for several reasons has a line for each, by "CODE/why" as
// details.why names it. The codes of what a call is about (an order's, a
// stock note's) are not here: their messages stay in English.
var openErrorZh = map[string]string{
	"UNAUTHENTICATED":           "没带 Authorization 头",
	"KEY_INVALID":               "不是我们的密钥（抄错了，或者已经换新超过 24 小时）",
	"KEY_REVOKED":               "密钥作废了：让店主建一把新的",
	"KEY_EXPIRED":               "密钥过期了：让店主换一把新的",
	"KEY_WRONG_SITE":            "测试密钥只能在沙箱用，正式密钥只能在正式站用",
	"KEY_PAUSED":                "平台暂停了这把密钥，原因店主在“开放接口”页能看到",
	"IP_NOT_ALLOWED":            "这个 IP 不在密钥的白名单里",
	"FORBIDDEN":                 "密钥没勾这项权限，或者碰不到这家店",
	"KEY_NOT_ALLOWED":           "密钥现在不能调这个接口",
	"KEY_NOT_ALLOWED/never":     "这个接口不对密钥开放：它是人、店主或顾客自己才能做的事",
	"KEY_NOT_ALLOWED/money":     "这个接口动钱，密钥不能这样动钱：请在后台操作",
	"KEY_NOT_ALLOWED/money_off": "这个接口动钱：要店主先在密钥上打开“动钱”",
	"KEY_NOT_ALLOWED/unlisted":  "后台同款的这个写接口还没有对密钥开放：用 /open/v1，或在后台操作",
	"KEY_NOT_ALLOWED/read_only": "这把密钥是只读的：只能读（GET），不能改任何东西",
	"CUSTOMER_CONTACTS_OFF":     "要看或按手机号找顾客，密钥要开“顾客联系方式”",
	"FEATURE_OFF":               "门店在“进阶功能”里关着这项功能（open_api 是“商家 API”，整家店都连不上）：店主打开后就能用",
	"FEE_LOCKED":                "商户欠平台服务费到了上限，现在只能查看：店主付清后自动恢复",
	"API_MONEY_CAP":             "超过这把密钥今天动钱的上限",
	"NOT_FOUND":                 "没有这个对象，或者不在密钥能碰的门店里",
	"VALIDATION":                "参数不对",
	"RANGE_TOO_LONG":            "时间段太长：读一次最多 31 天，更长的用导出（最多 366 天）",
	"EXPORT_NOT_READY":          "这份导出还在做：等 export.ready 事件，或过一会儿再读它",
	"EXPORT_FAILED":             "这份导出没做成：重新要一份",
	"EXPORT_EXPIRED":            "导出的文件只留 24 小时，这份已经删了：重新要一份",
	"EXPORTS_WAITING":           "这家店排着队的导出已经有 5 份：等它们做完再要",
	"IDEMPOTENCY_CONFLICT":      "同一个 Idempotency-Key 换了内容：换一个新键",
	"IDEMPOTENCY_IN_PROGRESS":   "同一个键的上一次还在办：等一下再发",
	"INVALID_STATE":             "对象现在的状态不能这么做",
	"VERSION_CONFLICT":          "你看到的版本之后有人改过：重新读一次再决定",
	"QUOTE_CHANGED":             "金额和你报价时不一样了：重新报价",
	"CHECK_REQUIRED":            "门店开了“出发前核对订单号”：外卖单交出时要带 check_digits（袋子上小票的订单编号后 3 位）",
	"CHECK_DIGITS":              "check_digits 要是 3 位数字",
	"CHECK_WRONG":               "check_digits 不是这一单小票上的号：拿错袋子了，没有交出",
	"CHECK_WAIT":                "连续 5 次 check_digits 不对：等 1 分钟再试",
	"PHONE_":                    "号码写得不对",
	"RATE_LIMITED":              "超过额度：按 Retry-After 等",
	"SERVER_BUSY":               "服务器忙：按 Retry-After 等",
	"INTERNAL":                  "我们出错了：带 request_id 找我们",
}

// openErrorZhOf is an error's message for a reader of Chinese: the Chinese
// of its code, then the English in brackets, which often says more (which
// field, how much). "" for a code that has none.
func openErrorZhOf(code string, details any, en string) string {
	zh := ""
	if d, ok := details.(map[string]any); ok {
		if why, ok := d["why"].(string); ok {
			zh = openErrorZh[code+"/"+why]
		}
	}
	if zh == "" {
		zh = openErrorZh[code]
	}
	if zh == "" && strings.HasPrefix(code, "PHONE_") {
		zh = openErrorZh["PHONE_"]
	}
	if zh == "" {
		return ""
	}
	if en == "" {
		return zh
	}
	return zh + "（" + en + "）"
}

// openMessage is the message an error is answered with: as it is, or in
// Chinese for a call of the open API (the stable API, or a key at the back
// office) that asks for Chinese first.
func openMessage(c *gin.Context, code string, details any, en string) string {
	if _, key := c.Get("open"); !key && !strings.HasPrefix(c.Request.URL.Path, "/open/v1/") {
		return en
	}
	if l := app.LangFromHeader(c.GetHeader("Accept-Language")); l != "zh" && l != "zh-Hant" {
		return en
	}
	if zh := openErrorZhOf(code, details, en); zh != "" {
		return zh
	}
	return en
}
