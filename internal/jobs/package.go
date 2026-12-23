package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/buildinfo"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/release"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/state"
)

// PackageOptions 是 package 这件事的选项。
type PackageOptions struct {
	OutDir         string // 数据包写到的目录：还不存在，或者是空目录
	Tag            string // 这一期的标签；不给时按生成的时刻取（catalog-<世界时的日期与时分>）
	Repository     string // 发布数据包的仓库在 GitHub 上的名字（组织加仓库名）
	RegistryReport string // 这一次运行里 registry 写到标准输出的 JSON 存成的文件；不给时说明文件里两张表都不允许删除
	ColdStart      bool   // 这一次运行是冷启动：数据目录是新的，没有沿用以前的数据
	StateFile      string // 这一次运行里 state save 写出的状态包（state.tar.gz）；给了时数据包里带上它，说明文件里记一项 state
}

// RunPackage 是 package：从组件自己的库生成流水线发布的数据包（《制品数据发布格式 约定》第 3.6、3.7 节）：
// 平台各表的 13 个附件、说明文件 release.json 与校验文件 SHA256SUMS，写进 OutDir。
// 只读组件自己的库，不连平台的数据库；不加锁、不记运行（与 python-load 相同）。
//
// 删不删平台的表里的旧行（说明文件里的 delete_allowed）按这一次运行里 registry 的输出判断，规则与组件直接写平台的表时相同
// （internal/release 的 decideDelete）。registry 的输出由调用方用 --registry-report 给出：registry 子命令写到标准输出的 JSON。
// 没有时两张表都不允许删除。
func RunPackage(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts PackageOptions, log *slog.Logger) (map[string]any, error) {
	outDir := strings.TrimSpace(opts.OutDir)
	if outDir == "" {
		return nil, errors.New("没有给 --out-dir（数据包写到的目录）")
	}
	repository := strings.TrimSpace(opts.Repository)
	if repository == "" {
		return nil, errors.New("没有给 --repository（发布数据包的仓库，组织加仓库名）")
	}
	var reg *release.RegistrySync
	if opts.RegistryReport != "" {
		data, err := os.ReadFile(opts.RegistryReport)
		if err != nil {
			return nil, fmt.Errorf("读 registry 的输出: %w", err)
		}
		if reg, err = release.ParseRegistryReport(data); err != nil {
			return nil, fmt.Errorf("读 registry 的输出 %s: %w", opts.RegistryReport, err)
		}
	}
	version, commit := buildinfo.Current()
	program, err := buildinfo.ProgramSHA256()
	if err != nil {
		return nil, err
	}
	// 状态附件：先核对状态包里各个文件与它自带的说明文件一致（存好以后没有损坏），核对不过就不生成数据包。
	var stateData []byte
	if opts.StateFile != "" {
		if stateData, err = os.ReadFile(opts.StateFile); err != nil {
			return nil, fmt.Errorf("读状态包 %s: %w", opts.StateFile, err)
		}
		if _, err = state.Verify(opts.StateFile); err != nil {
			return nil, fmt.Errorf("状态包 %s 核对不过，不带进数据包: %w", opts.StateFile, err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	tag := strings.TrimSpace(opts.Tag)
	if tag == "" {
		tag = release.DefaultTag(now)
	}
	st, err := OpenStore(p)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	pk, err := release.Build(ctx, st.DB(), release.Options{
		Tag: tag, Repository: repository, GeneratedAt: now, ColdStart: opts.ColdStart,
		Component:  release.Component{Version: version, Commit: commit, ProgramSHA256: program},
		Registries: cfg.Registry.Registries,
		Purge:      cfg.PurgeRegistries(sec),
		Registry:   reg,
		State:      stateData,
	})
	if err != nil {
		return nil, err
	}
	if err := pk.Write(outDir); err != nil {
		return nil, err
	}
	var rows, total int
	files := make([]map[string]any, 0, len(pk.Attachments))
	for _, f := range pk.Attachments {
		rows += f.Rows
		total += len(f.Data)
		files = append(files, map[string]any{"name": f.Name, "bytes": len(f.Data), "sha256": f.SHA256(), "rows": f.Rows})
	}
	log.Info("生成了数据包", "out_dir", outDir, "tag", tag, "files", len(files), "rows", rows, "bytes", total,
		"delete_python_packages", pk.Delete["python_packages"], "delete_reg_packages", pk.Delete["reg_packages"],
		"state_bytes", len(pk.State))
	var stateReport any
	if pk.State != nil {
		stateReport = map[string]any{"name": release.StateName, "bytes": len(pk.State),
			"sha256": release.File{Name: release.StateName, Data: pk.State}.SHA256()}
	}
	return map[string]any{
		"tag": tag, "out_dir": outDir, "cold_start": opts.ColdStart, "generated_at": pk.GeneratedAt,
		"files": files, "delete_allowed": map[string]bool{"python_packages": pk.Delete["python_packages"],
			"reg_packages": pk.Delete["reg_packages"]},
		"url_pattern": pk.URLPattern, "notes": pk.Notes, "state": stateReport,
	}, nil
}
