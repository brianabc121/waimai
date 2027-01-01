package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// The platform's alerts to a webhook (WALLET_ALERT_WEBHOOK,
// AI_ALERT_WEBHOOK, FX_ALERT_WEBHOOK): all of them go out here. The robots
// of 企业微信, 钉钉 and 飞书 want a shape of their own, and answer 200 to
// what they refuse, with why in the body (review 1184f67 B52b-1: every alert
// was refused and kept as told). Anything else, Slack, Discord, Telegram or
// a program of the platform's, gets {"text", "content"} and what it is about.

// alertMark is in every alert: a robot of 钉钉 or 飞书 that only takes what
// holds a word of its settings is given this one (docs/DEPLOY.md §8).
const alertMark = "河马点餐"

// alertMax: 企业微信 takes 2,048 bytes of text at most, Discord 2,000 characters
const alertMax = 1900

// alertRobot is whose robot an address is: known by its path, so that one
// behind a proxy of the platform's is known too.
func alertRobot(hook string) string {
	u, err := url.Parse(hook)
	if err != nil {
		return ""
	}
	switch {
	case strings.HasSuffix(u.Path, "/cgi-bin/webhook/send"):
		return "wecom"
	case strings.HasSuffix(u.Path, "/robot/send"):
		return "dingtalk"
	case strings.Contains(u.Path, "/open-apis/bot/"):
		return "feishu"
	}
	return ""
}

// alertBody is an alert as the address reads it.
func alertBody(robot, text string, about map[string]any) map[string]any {
	switch robot {
	case "wecom", "dingtalk":
		return map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
	case "feishu":
		return map[string]any{"msg_type": "text", "content": map[string]string{"text": text}}
	}
	body := map[string]any{"text": text, "content": text}
	maps.Copy(body, about)
	return body
}

// alertRefused is why a robot did not take what it answered 200 to.
func alertRefused(robot string, answer []byte) error {
	if robot == "" {
		return nil
	}
	var a struct {
		ErrCode *int   `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
		Code    *int   `json:"code"`
		Status  *int   `json:"StatusCode"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(answer, &a); err != nil || a.ErrCode == nil && a.Code == nil && a.Status == nil {
		return errors.New("webhook answered something a robot does not")
	}
	for _, c := range []*int{a.ErrCode, a.Code, a.Status} {
		if c != nil && *c != 0 {
			return fmt.Errorf("webhook refused it: %d %s", *c, clipRunes(a.ErrMsg+a.Msg, 200))
		}
	}
	return nil
}

// sendAlert posts an alert, and says what went wrong when the address did
// not take it. The address is in no error: it carries the robot's key, and
// the log is read by more than those who set it (review bea0966 B53-6).
func sendAlert(ctx context.Context, hook, text string, about map[string]any) error {
	if !strings.Contains(text, alertMark) {
		text = alertMark + " " + text
	}
	robot := alertRobot(hook)
	b, err := json.Marshal(alertBody(robot, cutBytes(text, alertMax), about))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook, bytes.NewReader(b))
	if err != nil {
		return alertErr(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return alertErr(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("webhook answered %d", res.StatusCode)
	}
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	return alertRefused(robot, answer)
}

// alertErr is what went wrong without the address.
func alertErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// cutBytes is a text of at most n bytes, cut between two characters.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}
