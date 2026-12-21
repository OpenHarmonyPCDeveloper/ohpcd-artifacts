package jobs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/redact"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 运行记录里的结果与细节、控制接口的应答：其中的凭据值换成占位符（架构会话第 18 条第五节）。
func TestRunRecordAndWriteJSONAreRedacted(t *testing.T) {
	const dsn = "postgresql://u:secret-pass-1@db.example.invalid/x"
	redact.Reset()
	t.Cleanup(redact.Reset)
	redact.Register("OHPCD_DB_URL", dsn)

	paths := Paths{DataDir: filepath.Join(t.TempDir(), "data"), RunDir: filepath.Join(t.TempDir(), "run")}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var runID string
	err := withRun(context.Background(), paths, "compare", log, func(r *store.Run) { runID = r.ID },
		func(ctx context.Context, st *store.Store) (Outcome, error) {
			return Outcome{Result: map[string]any{"platform": "connect " + dsn, "tables": 9},
				Details: map[string]any{"cause": "dial " + dsn + " failed", "tried": []string{dsn}}}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec, err := st.GetRun(runID)
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"result": string(rec.Result), "details": string(rec.Details)} {
		if strings.Contains(text, "secret-pass-1") {
			t.Errorf("运行记录的 %s 里还有凭据的值：%s", name, text)
		}
		if !strings.Contains(text, "[已遮盖:OHPCD_DB_URL]") {
			t.Errorf("运行记录的 %s 里没有占位符：%s", name, text)
		}
	}
	var shape map[string]any
	if err := json.Unmarshal(rec.Result, &shape); err != nil || shape["tables"] != float64(9) {
		t.Errorf("遮盖以后结果应当还是原来的形状：%v、%v", shape, err)
	}
	var details map[string]any
	if err := json.Unmarshal(rec.Details, &details); err != nil || len(details["tried"].([]any)) != 1 {
		t.Errorf("遮盖以后细节应当还是原来的形状：%v、%v", details, err)
	}

	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, map[string]any{"error": "connect " + dsn + " failed", "n": 1})
	body := w.Body.String()
	if strings.Contains(body, "secret-pass-1") || !strings.Contains(body, "[已遮盖:OHPCD_DB_URL]") {
		t.Errorf("控制接口的应答：%s", body)
	}
}
