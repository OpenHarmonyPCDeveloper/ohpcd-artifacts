package jobs

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/buildinfo"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/state"
)

// state 这三件事：存状态、取回状态、读状态包的说明文件（《制品采集-流水线运行与发布 设计》第 4.2 节第 2 步）。
// 只动组件自己的数据目录，不加锁、不记运行：流水线在各个采集的子命令都结束以后调用它们。

// StateSaveOptions 是 state save 的选项。
type StateSaveOptions struct {
	Out   string // 状态包写到的文件；还不存在，或者会被覆盖
	Tag   string // 这一次运行给这一期定的标签；没有给时是空
	RunID string // 这一次运行的编号；没有给时是空
}

// RunStateSave 是 state save：把数据目录里的状态存成一个状态包（internal/state 的 Save）。
// 这一次运行拿到的凭据的值（环境变量里的）出现在数据目录的任何文件里时不存。
func RunStateSave(sec config.Secrets, p Paths, opts StateSaveOptions, log *slog.Logger) (map[string]any, error) {
	out := strings.TrimSpace(opts.Out)
	if out == "" {
		return nil, errors.New("没有给 --out（状态包写到的文件）")
	}
	_, commit := buildinfo.Current()
	var secrets []string
	for _, kv := range sec.Credentials() {
		secrets = append(secrets, kv[1])
	}
	desc, err := state.Save(p.DataDir, out, state.SaveOptions{
		Tag: strings.TrimSpace(opts.Tag), RunID: strings.TrimSpace(opts.RunID), ComponentCommit: commit, Secrets: secrets,
	})
	if err != nil {
		return nil, err
	}
	report := descriptorReport(desc)
	report["out"] = out
	var total int64
	for _, f := range desc.Files {
		total += f.Bytes
	}
	report["total_bytes"] = total
	log.Info("存了状态", "out", out, "files", len(desc.Files), "bytes", total, "schema_version", desc.SchemaVersion, "tag", desc.Tag)
	return report, nil
}

// StateRestoreOptions 是 state restore 的选项。
type StateRestoreOptions struct {
	In        string // 状态包（state save 写出的文件，或者从缓存、上一期 Release 取回的 state.tar.gz）
	ExpectTag string // 要取的那一期的标签；给了时状态包的说明文件里的 tag 要与它相同
}

// RunStateRestore 是 state restore：把状态包取回数据目录（internal/state 的 Restore）。
// 状态包里的表结构版本比这个程序的新时不取、也不算出错：结果里 cold_start 是真，调用方按冷启动处理。
// 其余核对不过（文件与说明文件不一致、不是要取的那一期、数据目录里已经有东西）时返回错误。
func RunStateRestore(p Paths, opts StateRestoreOptions, log *slog.Logger) (map[string]any, error) {
	in := strings.TrimSpace(opts.In)
	if in == "" {
		return nil, errors.New("没有给 --in（要取回的状态包）")
	}
	desc, err := state.Restore(in, p.DataDir, state.RestoreOptions{ExpectTag: strings.TrimSpace(opts.ExpectTag)})
	if errors.Is(err, state.ErrNewerSchema) {
		log.Warn("状态包里的表结构版本比这个程序的新，按冷启动处理", "in", in, "schema_version", desc.SchemaVersion)
		report := descriptorReport(desc)
		report["restored"], report["cold_start"] = false, true
		report["reason"] = "状态包里的表结构版本比这个程序的新"
		return report, nil
	}
	if err != nil {
		return nil, err
	}
	report := descriptorReport(desc)
	report["restored"], report["cold_start"] = true, false
	report["data_dir"] = p.DataDir
	log.Info("取回了状态", "in", in, "files", len(desc.Files), "schema_version", desc.SchemaVersion, "saved_at", desc.SavedAt)
	return report, nil
}

// RunStateInfo 是 state info：读一个状态包的说明文件，不读各个文件的内容，也不核对它们。
func RunStateInfo(in string) (map[string]any, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return nil, errors.New("没有给 --in（状态包）")
	}
	desc, err := state.Info(in)
	if err != nil {
		return nil, err
	}
	report := descriptorReport(desc)
	report["in"] = in
	report["program_schema_version"] = state.SchemaVersion()
	return report, nil
}

// descriptorReport 把状态包的说明文件写成输出里的几项。
func descriptorReport(d *state.Descriptor) map[string]any {
	files := make([]map[string]any, 0, len(d.Files))
	for _, f := range d.Files {
		files = append(files, map[string]any{"name": f.Name, "bytes": f.Bytes, "sha256": f.SHA256})
	}
	return map[string]any{
		"schema_version": d.SchemaVersion, "saved_at": d.SavedAt, "tag": d.Tag, "run_id": d.RunID,
		"component_commit": d.ComponentCommit, "files": files,
	}
}

// StateCacheKey 给出流水线存状态用的缓存键的前缀：带上表结构的版本号，表结构升了以后旧的状态不再命中。
func StateCacheKey() string { return fmt.Sprintf("artifacts-state-linux-%d-", state.SchemaVersion()) }
