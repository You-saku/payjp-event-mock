// Package event は PAY.JP の Webhook イベントのテンプレ展開・placeholder 置換・送信を扱う。
// CLI と GUI はどちらもこのパッケージだけを通してイベントを組み立てる。
package event

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed templates.json
var templatesJSON []byte

// Template は templates.json の 1 要素。Data は docs.pay.jp のキー順を保つため生のまま持つ。
type Template struct {
	Type        string          `json:"type"`
	Description string          `json:"description"`
	Data        json.RawMessage `json:"data"`
}

// Templates は同梱している全イベントテンプレ。
var Templates = func() []Template {
	var ts []Template
	if err := json.Unmarshal(templatesJSON, &ts); err != nil {
		panic("templates.json: " + err.Error())
	}
	return ts
}()

// Find は種別名 (例: charge.succeeded) からテンプレを探す。
func Find(typ string) (Template, bool) {
	for _, t := range Templates {
		if t.Type == typ {
			return t, true
		}
	}
	return Template{}, false
}

var (
	numericRe  = regexp.MustCompile(`"<(UNIXTIME|AMOUNT|EXP_YEAR|EXP_MONTH)>"`)
	idRe       = regexp.MustCompile(`<(\w+)_ID>`)
	dummyRe    = regexp.MustCompile(`<([A-Z0-9_]+)>`)
	leftoverRe = regexp.MustCompile(`<[\w-]+>`)
)

var dummy = map[string]string{
	"AMOUNT": "1000", "RATE": "3.30", "EXP_YEAR": "2099", "EXP_MONTH": "12", "LAST4": "4242",
	"NAME": "PAY TARO", "EMAIL": "test@example.com", "PHONE": "+81301234567",
	"BANK_CODE": "0000", "BANK_BRANCH_CODE": "000", "BANK_ACCOUNT_NUMBER": "0000001", "BANK_ACCOUNT_HOLDER_NAME": "ヤマダ タロウ",
}

func randHex(n int) string {
	b := make([]byte, (n+1)/2)
	rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

// JSON はテンプレを event オブジェクトで包んだ JSON 文字列を返す。placeholder は残ったまま。
// 数値の placeholder も "<AMOUNT>" のように文字列なので、そのまま jq などに渡せる。
func (t Template) JSON() string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // <placeholder> を \u003c にしない
	enc.SetIndent("", "  ")
	err := enc.Encode(struct {
		Livemode        bool            `json:"livemode"`
		Object          string          `json:"object"`
		ID              string          `json:"id"`
		Data            json.RawMessage `json:"data"`
		PendingWebhooks int             `json:"pending_webhooks"`
		Created         int64           `json:"created"`
		Type            string          `json:"type"`
		Description     string          `json:"description"`
	}{false, "event", "evnt_" + randHex(27), t.Data, 1, time.Now().Unix(), t.Type, t.Description})
	if err != nil {
		panic(err) // Data は起動時に検証済みの JSON なので起きない
	}
	return strings.TrimSpace(buf.String())
}

// Render は JSON と同じ内容を、手で編集する用に数値の placeholder だけ引用符なしで返す (GUI のエディタ用)。
// 数字に書き換えるだけで正しい JSON になる代わりに、placeholder が残っている間は JSON として不正。
func (t Template) Render() string {
	return numericRe.ReplaceAllString(t.JSON(), "<$1>")
}

// Placeholders は text に残っている placeholder 名を、重複なしで出現順に返す。
func Placeholders(text string) []string {
	var names []string
	for _, p := range leftoverRe.FindAllString(text, -1) {
		if n := p[1 : len(p)-1]; !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

// Set は placeholder <name> をすべて value に置換する。数値の placeholder は引用符付きでも引用符ごと置換する。
// name が text に無ければ、使える名前を添えてエラーにする (typo 検出)。
func Set(text, name, value string) (string, error) {
	p := "<" + name + ">"
	if !strings.Contains(text, p) {
		if names := Placeholders(text); len(names) > 0 {
			return "", fmt.Errorf("placeholder %s はこのイベントにありません (使える名前: %s)", p, strings.Join(names, " "))
		}
		return "", fmt.Errorf("placeholder %s はこのイベントにありません (placeholder は残っていません)", p)
	}
	if q := `"` + p + `"`; numericRe.MatchString(q) {
		text = strings.ReplaceAll(text, q, p)
	}
	return strings.ReplaceAll(text, p, value), nil
}

// Fill は残っている placeholder をダミー値で埋める。
func Fill(text string) string {
	text = numericRe.ReplaceAllString(text, "<$1>") // 数値は引用符付きでも数値として埋める
	ids := map[string]string{}                      // 同名の placeholder は同じ値にする (customer.id と cards.url など)
	text = idRe.ReplaceAllStringFunc(text, func(m string) string {
		p := m[1 : len(m)-len("_ID>")]
		if ids[p] == "" {
			ids[p] = p + "_" + randHex(28)
		}
		return ids[p]
	})
	now := time.Now()
	text = strings.ReplaceAll(text, "<UNIXTIME>", strconv.FormatInt(now.Unix(), 10))
	text = strings.ReplaceAll(text, "<YYYY-MM-DD>", now.Format(time.DateOnly))
	text = strings.ReplaceAll(text, "<FINGERPRINT>", randHex(32))
	return dummyRe.ReplaceAllStringFunc(text, func(m string) string {
		if v, ok := dummy[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
}

// Validate は text が送信可能か (placeholder が残っておらず、正しい JSON か) を確認する。
func Validate(text string) error {
	var left []string
	for i, l := range strings.Split(text, "\n") {
		for _, p := range leftoverRe.FindAllString(l, -1) {
			left = append(left, fmt.Sprintf("  L%d: %s", i+1, p))
		}
	}
	if len(left) > 0 {
		return fmt.Errorf("未置換の placeholder が %d 箇所あります (%s):\n%s", len(left), strings.Join(Placeholders(text), " "), strings.Join(left, "\n"))
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return fmt.Errorf("JSON として不正です: %w", err)
	}
	return nil
}

var client = &http.Client{Timeout: 30 * time.Second}

// Send は PAY.JP と同じ形 (POST / JSON / X-Payjp-Webhook-Token) で body を送り、相手の status と body を返す。
func Send(ctx context.Context, url, token, body string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Payjp-Webhook-Token", token)
	res, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	return res.StatusCode, string(b), err
}
