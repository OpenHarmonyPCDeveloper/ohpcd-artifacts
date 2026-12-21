package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestRegisterIgnoresShortValues(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	Register("A", "")
	Register("B", "abc")
	Register("C", "1234567")
	for _, s := range []string{"abc", "1234567", "x abc y 1234567"} {
		if got := String(s); got != s {
			t.Errorf("少于 8 个字符的值不应当被换掉：%q -> %q", s, got)
		}
	}
	Register("D", "12345678")
	if got, want := String("a 12345678 b 12345678"), "a [已遮盖:D] b [已遮盖:D]"; got != want {
		t.Errorf("String：%q，要是 %q", got, want)
	}
}

func TestStringAlsoMatchesJSONForms(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	const token = `p&ss<w>ord"q\`
	Register("K", token)
	for _, in := range []string{
		`{"error":"denied for p&ss<w>ord\"q\\"}`,
		`{"error":"denied for p\u0026ss\u003cw\u003eord\"q\\"}`,
	} {
		got := String(in)
		if strings.Contains(got, "p&ss") || strings.Contains(got, "p\\u0026ss") {
			t.Errorf("JSON 文本里的凭据值没有换掉：%s", got)
		}
		if !strings.Contains(got, `[已遮盖:K]`) {
			t.Errorf("没有写出占位符：%s", got)
		}
	}
}

func TestJSONKeepsKeyOrderAndShape(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	Register("TOKEN", "tok-0123456789")
	v := struct {
		Z  string            `json:"z"`
		A  int               `json:"a"`
		M  map[string]string `json:"m"`
		Ls []string          `json:"ls"`
	}{Z: "x tok-0123456789 y", A: 3, M: map[string]string{"k": "tok-0123456789"}, Ls: []string{"p", "tok-0123456789"}}
	raw, err := JSON(v)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	wantPrefix := `{"z":"x [已遮盖:TOKEN] y","a":3,`
	if !strings.HasPrefix(got, wantPrefix) {
		t.Errorf("JSON：%s", got)
	}
	if strings.Contains(got, "tok-0123456789") || !strings.Contains(got, `"ls":["p","[已遮盖:TOKEN]"]`) {
		t.Errorf("JSON：%s", got)
	}
	var back map[string]any
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Errorf("遮盖以后应当还是合法的 JSON：%v", err)
	}
}

func TestHandlerRedactsMessageAndAttrs(t *testing.T) {
	Reset()
	t.Cleanup(Reset)
	Register("CNB_REGISTRY_TOKEN", "tok-abcdefghij")
	var buf bytes.Buffer
	log := slog.New(&Handler{Inner: slog.NewTextHandler(&buf, nil)}).With(slog.String("bound", "tok-abcdefghij"))
	log.Error("conan list 没有成功：remote said tok-abcdefghij", "err", errors.New("401 for tok-abcdefghij"),
		"count", 7, "g", slog.Group("g", "k", "tok-abcdefghij"), "plain", "nothing here")
	out := buf.String()
	if strings.Contains(out, "tok-abcdefghij") {
		t.Errorf("日志里还有凭据的值：%s", out)
	}
	if n := strings.Count(out, "[已遮盖:CNB_REGISTRY_TOKEN]"); n != 4 {
		t.Errorf("占位符的个数：%d（消息、err、组里的值、With 带的属性，共 4 个），日志：%s", n, out)
	}
	for _, want := range []string{`count=7`, `plain="nothing here"`, `k=[已遮盖:CNB_REGISTRY_TOKEN]`, `bound=[已遮盖:CNB_REGISTRY_TOKEN]`} {
		if !strings.Contains(out, want) {
			t.Errorf("日志里缺少 %q：%s", want, out)
		}
	}
}
