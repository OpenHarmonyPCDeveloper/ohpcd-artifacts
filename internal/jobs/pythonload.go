package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/pyload"
)

// PythonLoadOptions 是 python-load 与 python-reload 两件事的选项。
type PythonLoadOptions struct {
	OutDir string // 输出目录
}

// RunPythonLoad 从组件自己的库生成把 Python 两张表装进平台数据库用的文件（internal/pyload：装载、核对、撤回
// 三个脚本，清单，wheel 文件的清单）。只读自己的库，不连平台的数据库，不记运行（《制品采集独立化 设计》第 8.7 节）。
// 返回的结果就是清单的内容，另加 out_dir 一项。
func RunPythonLoad(ctx context.Context, p Paths, opts PythonLoadOptions, log *slog.Logger) (map[string]any, error) {
	return runPythonLoad(ctx, p, opts, false, log)
}

// RunPythonReload 是 python-reload：用在平台的表里已经有数据的时候。生成的文件名与 python-load 相同，内容不同：
// 装载脚本只插入平台里没有的行，并更新已有的 wheel 文件行的 uploaded_at 与 size；三个脚本都要带 -v expect_db=<库名>
// （架构会话第 54 条、第 56 条）。
func RunPythonReload(ctx context.Context, p Paths, opts PythonLoadOptions, log *slog.Logger) (map[string]any, error) {
	return runPythonLoad(ctx, p, opts, true, log)
}

func runPythonLoad(ctx context.Context, p Paths, opts PythonLoadOptions, reload bool, log *slog.Logger) (map[string]any, error) {
	st, err := OpenStore(p)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	m, err := pyload.Generate(ctx, st, pyload.Options{OutDir: opts.OutDir, Reload: reload})
	if err != nil {
		return nil, fmt.Errorf("生成装载数据: %w", err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	report["out_dir"] = opts.OutDir
	log.Info("生成了装载 Python 两张表的文件", "out_dir", opts.OutDir, "python_packages_rows", m.PackageRows,
		"python_wheels_rows", m.WheelRows, "python_wheels_without_push_time", m.WheelsWithoutPushTime,
		"python_wheels_without_size", m.WheelsWithoutSize, "units", m.Units)
	return report, nil
}
