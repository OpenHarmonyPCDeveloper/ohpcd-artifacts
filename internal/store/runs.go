package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 运行的结果。
const (
	StatusRunning     = "running"     // 还没有结束
	StatusOK          = "ok"          // 成功结束
	StatusFailed      = "failed"      // 出错结束
	StatusInterrupted = "interrupted" // 进程退出时没有写结束时间（被杀掉、机器断电），事后按中断记录
)

// InterruptStale 把某一件事里还没有结束的运行记成中断：进程退出时没有写结束时间的运行在下一次运行开始时处理。
// 返回记成中断的运行有几个。
func (s *Store) InterruptStale(job string) (int, error) {
	res, err := s.db.Exec(`UPDATE runs SET ended_at = ?, status = ?, error = ? WHERE job = ? AND status = ?`,
		UTC(time.Now()), StatusInterrupted, "进程退出时没有写结束时间，按中断记录", job, StatusRunning)
	if err != nil {
		return 0, fmt.Errorf("把没有结束的运行记成中断: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// 导出那件事另外记一个结论：这一批数据有没有变。
const (
	OutcomeUnchanged = "unchanged"
	OutcomeChanged   = "changed"
)

// Run 是一次运行在库里的记录。
type Run struct {
	ID        string    `json:"run_id"`
	Job       string    `json:"job"`
	StartedAt time.Time `json:"-"`
	Status    string    `json:"status"`
}

// NewRunID 生成运行编号：20261221T013705Z-<事>-<4 位十六进制>。
func NewRunID(job string, now time.Time) string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s-%s-%s", now.UTC().Format("20060102T150405Z"), job, hex.EncodeToString(b[:]))
}

// StartRun 记下一次运行的开始。inputs 是各项输入的指纹（名字到十六进制摘要）。
func (s *Store) StartRun(job string, inputs map[string]string) (*Run, error) {
	now := time.Now().UTC()
	r := &Run{ID: NewRunID(job, now), Job: job, StartedAt: now, Status: StatusRunning}
	in, err := json.Marshal(orEmpty(inputs))
	if err != nil {
		return nil, err
	}
	_, err = s.db.Exec(`INSERT INTO runs (run_id, job, started_at, status, inputs) VALUES (?, ?, ?, ?, ?)`,
		r.ID, job, UTC(now), StatusRunning, string(in))
	if err != nil {
		return nil, fmt.Errorf("记运行开始: %w", err)
	}
	return r, nil
}

// Interrupt 把一次还没有结束的运行记成中断：运行所在的进程要退出了，运行没有做完。
// errMsg 是原因。已经结束的运行不改。
func (s *Store) Interrupt(r *Run, errMsg string) error {
	_, err := s.db.Exec(`UPDATE runs SET ended_at = ?, status = ?, error = ? WHERE run_id = ? AND status = ?`,
		UTC(time.Now()), StatusInterrupted, errMsg, r.ID, StatusRunning)
	if err != nil {
		return fmt.Errorf("记运行中断: %w", err)
	}
	r.Status = StatusInterrupted
	return nil
}

// RunningRun 取某一件事里记成「运行中」的最近一次运行；没有时返回 ErrNotFound。
// 这个记录只说明有一次运行开始了、还没有写下结束，不说明它现在是不是还在进行。
func (s *Store) RunningRun(job string) (*Run, error) {
	row := s.db.QueryRow(`SELECT run_id, started_at FROM runs WHERE job = ? AND status = ?
	                      ORDER BY started_at DESC, rowid DESC LIMIT 1`, job, StatusRunning)
	var r Run
	var started string
	if err := row.Scan(&r.ID, &started); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r.Job, r.Status = job, StatusRunning
	r.StartedAt, _ = ParseUTC(started)
	return &r, nil
}

// SetRunInputs 补记一次运行的输入指纹：有的输入要到运行过程中才算得出来。
func (s *Store) SetRunInputs(r *Run, inputs map[string]string) error {
	in, err := json.Marshal(orEmpty(inputs))
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE runs SET inputs = ? WHERE run_id = ?`, string(in), r.ID); err != nil {
		return fmt.Errorf("记运行的输入: %w", err)
	}
	return nil
}

// Finish 记一次运行的结束。outputs 是各项输出的指纹；result 是这次运行的结果（会写成 JSON），
// details 是细节（也写成 JSON）；errMsg 不为空表示这次运行失败。
func (s *Store) Finish(r *Run, outputs map[string]string, result, details any, errMsg string) error {
	status := StatusOK
	if errMsg != "" {
		status = StatusFailed
	}
	return s.finish(r, status, "", outputs, result, details, errMsg)
}

// FinishExport 记导出那一次运行的结束，多记一个结论（数据没有变，或有变化）。
func (s *Store) FinishExport(r *Run, outcome string, outputs map[string]string, result, details any, errMsg string) error {
	status := StatusOK
	if errMsg != "" {
		status = StatusFailed
	}
	return s.finish(r, status, outcome, outputs, result, details, errMsg)
}

func (s *Store) finish(r *Run, status, outcome string, outputs map[string]string, result, details any, errMsg string) error {
	out, err := json.Marshal(orEmpty(outputs))
	if err != nil {
		return err
	}
	res, det, err := marshalPair(result, details)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE runs SET ended_at = ?, status = ?, outcome = ?, outputs = ?, result = ?, details = ?, error = ?
	                    WHERE run_id = ?`,
		UTC(time.Now()), status, outcome, string(out), res, det, errMsg, r.ID)
	if err != nil {
		return fmt.Errorf("记运行结束: %w", err)
	}
	r.Status = status
	return nil
}

// marshalPair 把结果与细节写成 JSON 文本；空值写成 SQL 的空值。
func marshalPair(result, details any) (res, det any, err error) {
	if result != nil {
		b, err := json.Marshal(result)
		if err != nil {
			return nil, nil, err
		}
		res = string(b)
	}
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return nil, nil, err
		}
		det = string(b)
	}
	return res, det, nil
}

func orEmpty(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// RunRecord 是库里一次运行的完整记录。
type RunRecord struct {
	Run
	EndedAt string            `json:"ended_at,omitempty"`
	Outcome string            `json:"outcome,omitempty"`
	Inputs  map[string]string `json:"inputs"`
	Outputs map[string]string `json:"outputs"`
	Result  json.RawMessage   `json:"result,omitempty"`
	Details json.RawMessage   `json:"details,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// GetRun 按编号取一次运行的记录。
func (s *Store) GetRun(id string) (*RunRecord, error) {
	row := s.db.QueryRow(`SELECT run_id, job, started_at, ended_at, status, outcome, inputs, outputs, result, details, error
	                      FROM runs WHERE run_id = ?`, id)
	var rec RunRecord
	var inputs, outputs, started string
	var ended, outcome, result, details, errText sql.NullString
	if err := row.Scan(&rec.ID, &rec.Job, &started, &ended, &rec.Status, &outcome,
		&inputs, &outputs, &result, &details, &errText); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec.StartedAt, _ = ParseUTC(started)
	rec.EndedAt = ended.String
	rec.Outcome = outcome.String
	if err := json.Unmarshal([]byte(inputs), &rec.Inputs); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(outputs), &rec.Outputs); err != nil {
		return nil, err
	}
	if result.Valid && result.String != "" {
		rec.Result = json.RawMessage(result.String)
	}
	if details.Valid && details.String != "" {
		rec.Details = json.RawMessage(details.String)
	}
	rec.Error = errText.String
	return &rec, nil
}

// LastRun 取某一件事最近的一次运行；没有运行过时返回 ErrNotFound。
func (s *Store) LastRun(job string) (*RunRecord, error) {
	row := s.db.QueryRow(`SELECT run_id FROM runs WHERE job = ? ORDER BY started_at DESC, rowid DESC LIMIT 1`, job)
	var id string
	if err := row.Scan(&id); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.GetRun(id)
}

// LastOKEndedAt 取某一件事最近一次成功的运行结束的时刻（世界时，写法与 runs 表里相同）；没有成功的运行时返回空串。
func (s *Store) LastOKEndedAt(job string) (string, error) {
	var ended sql.NullString
	err := s.db.QueryRow(`SELECT ended_at FROM runs WHERE job = ? AND status = ? ORDER BY ended_at DESC, rowid DESC LIMIT 1`,
		job, StatusOK).Scan(&ended)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("取最近一次成功运行的时刻: %w", err)
	}
	return ended.String, nil
}

// ConsecutiveFailures 数某一件事最近连续有几次运行是以同一种错误失败的：从最近的一次运行往前数，
// 失败而且错误以 errorPrefix 开头的算一次，遇到别的运行（成功的、因为别的原因失败的、中断的）就停。
// 还没有结束的运行（正在进行的这一次）跳过不计。流水线用它写出「同一个原因连续出现了几次」。
func (s *Store) ConsecutiveFailures(job, errorPrefix string) (int, error) {
	rows, err := s.db.Query(`SELECT status, error FROM runs WHERE job = ? ORDER BY started_at DESC, rowid DESC LIMIT 1000`, job)
	if err != nil {
		return 0, fmt.Errorf("数连续失败的运行: %w", err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var status string
		var errText sql.NullString
		if err := rows.Scan(&status, &errText); err != nil {
			return 0, fmt.Errorf("数连续失败的运行: %w", err)
		}
		if status == StatusRunning {
			continue
		}
		if status == StatusFailed && strings.HasPrefix(errText.String, errorPrefix) {
			n++
			continue
		}
		break
	}
	return n, rows.Err()
}
