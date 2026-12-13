package main

import (
	"os"
	"testing"
)

// 設定値の優先順: フラグ > 環境変数 > ./.env
func TestSettingPrecedence(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(envToken, "")

	if _, err := setting("", "token", envToken); err == nil {
		t.Error("どこにも無いのにエラーにならない")
	}
	os.WriteFile(".env", []byte(envToken+`="from_dotenv" # comment`+"\n"), 0o600)
	if v, _ := setting("", "token", envToken); v != "from_dotenv" {
		t.Errorf(".env: got %q", v)
	}
	t.Setenv(envToken, "from_env")
	if v, _ := setting("", "token", envToken); v != "from_env" {
		t.Errorf("env: got %q", v)
	}
	if v, _ := setting("from_flag", "token", envToken); v != "from_flag" {
		t.Errorf("flag: got %q", v)
	}
}
