package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/pyload"
)

// PythonLoadOptions 是 python-load 这件事的选项。
type PythonLoadOptions struct {
	OutDir string // 输出目录
}

// RunPythonLoad 从组件自己的库生成把 Python 两张表装进平台数据库用的文件（internal/pyload：装载、核对、撤回
// 三个脚本，清单，wheel 文件的清单）。只读自己的库，不连平台的数据库，不记运行（《制品采集独立化 设计》第 8.7 节）。
// 返回的结果就是清单的内容，另加 out_dir 一项。
func RunPythonLoad(ctx context.Context, p Paths, opts PythonLoadOptions, log *slog.Logger) (map[string]any, error) {
	st, err := OpenStore(p)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	m, err := pyload.Generate(ctx, st, pyload.Options{OutDir: opts.OutDir})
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
