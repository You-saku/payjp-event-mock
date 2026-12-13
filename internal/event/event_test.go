package event

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 全テンプレが Fill だけで送信可能になること (templates.json に placeholder を足して dummy を忘れると落ちる)。
func TestFillMakesEveryTemplateSendable(t *testing.T) {
	if len(Templates) == 0 {
		t.Fatal("no templates")
	}
	for _, tpl := range Templates {
		s := Fill(tpl.Render())
		if err := Validate(s); err != nil {
			t.Errorf("%s: %v", tpl.Type, err)
		}
		var ev struct{ Type string }
		if json.Unmarshal([]byte(s), &ev); ev.Type != tpl.Type {
			t.Errorf("type = %q, want %q", ev.Type, tpl.Type)
		}
	}
}

func TestRenderKeepsPlaceholdersAndValidateRejectsThem(t *testing.T) {
	tpl, _ := Find("charge.succeeded")
	s := tpl.Render()
	if !strings.Contains(s, `"id": "<ch_ID>"`) || !strings.Contains(s, `"amount": <AMOUNT>,`) {
		t.Fatalf("placeholder が期待した形で出ていない:\n%s", s)
	}
	if err := Validate(s); err == nil || !strings.Contains(err.Error(), "<ch_ID>") {
		t.Errorf("Validate = %v, want 未置換エラー", err)
	}
}

func TestSet(t *testing.T) {
	tpl, _ := Find("charge.succeeded")
	s, err := Set(tpl.Render(), "AMOUNT", "500")
	if err != nil || !strings.Contains(s, `"amount": 500,`) {
		t.Errorf("Set AMOUNT: err=%v", err)
	}
	if _, err := Set(s, "ch_id", "x"); err == nil {
		t.Error("存在しない placeholder でエラーにならない")
	}
}

func TestSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusTeapot)
		io.WriteString(w, r.Method+" "+r.Header.Get("X-Payjp-Webhook-Token")+" "+r.Header.Get("Content-Type")+" "+string(b))
	}))
	defer srv.Close()
	status, body, err := Send(context.Background(), srv.URL, "whook_x", `{"a":1}`)
	if err != nil || status != http.StatusTeapot || body != `POST whook_x application/json {"a":1}` {
		t.Errorf("status=%d body=%q err=%v", status, body, err)
	}
}
