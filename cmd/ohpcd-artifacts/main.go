// Command ohpcd-artifacts 是制品采集组件：采集语言运行时制品与三方库的数据，生成发布集。
//
//	ohpcd-artifacts registry [--only pypi,conan,pypi/numpy] [--skip-files] [--refetch-files]
//	    同步制品仓的各个仓库，并取 pypi 包的文件列表页。只写组件自己的库。
//	    --only 里的一项是仓库名时同步整个仓库；是「仓库名/包名」时只采集这一个包，不删除任何行。
//	    版本标签没有变的包每天第一次运行时也重新取一次文件列表页（维护者可以给已有的版本补传文件）。
//	ohpcd-artifacts support [--only python|npm]
//	    上游适配清单、npm 清单、每日快照与热门制品统计。只写组件自己的库。
//	ohpcd-artifacts conan
//	    在本机用 conan 命令行列出 Conan 制品仓里的包。只写组件自己的库。
//	ohpcd-artifacts brew
//	    更新 brew 配方仓库，生成配方清单，写入官方配方清单的条数。
//	ohpcd-artifacts collect [--due]
//	    一条命令依次做完 registry、conan、support、brew 四件事（给在本机单独运行组件的设备用）。
//	    一件事没有成功不影响后面的几件事；最后有事情没有成功时退出码不是 0，标准输出的报告里记着每一件事的情况。
//	    --due 只运行今天（世界时）还没有成功运行的几件事（与流水线的定时运行相同的判断）。
//	ohpcd-artifacts version
//	    打印这个程序的版本与提交号。版本是编译时写进来的标签（发布程序的工作流编译时写入），提交号没有写入时取编译信息里的。
//	    不读设置文件。
//	ohpcd-artifacts export [--no-push]
//	    生成发布集：数据有变化的文件才换，有文件换了才推送 data 分支，指纹变了才重写指纹文件。
//	    --no-push 只生成、比较，不推送。
//	ohpcd-artifacts compare
//	    并行运行期间，把组件将要写进平台表的内容与旧采集写进平台表的内容逐表比较。只读平台的表。
//	    退出码 0 是没有需要解释的差别，1 是有；输出里每张表一行。
//	ohpcd-artifacts seed-adapted
//	    切换的时候运行一次：把平台的表 npm_packages 里现有的适配包行（@ohos-ports/ 下、类型是 adapted）
//	    抄进组件自己的库，只抄组件的库里没有的行。只读平台的表。
//	ohpcd-artifacts serve
//	    在本机的控制套接字上接收平台的调用：请组件做一次 registry，按运行编号查结果，读状态文件。
//	    平时没有常驻进程：没有连接、也没有自己启动的运行在进行时，120 秒后退出。
//	    鉴权用环境变量 OHPCD_ARTIFACTS_CONTROL_TOKEN 里的令牌；没有配置时拒绝一切请求。
//	ohpcd-artifacts package --out-dir <目录> --repository <组织/仓库> [--tag <标签>] [--registry-report <文件>] [--cold-start] [--state <文件>]
//	    从组件自己的库生成流水线发布的数据包（《制品数据发布格式 约定》第 3.6、3.7 节）：平台各表的 13 个附件、
//	    说明文件 release.json 与校验文件 SHA256SUMS，写进 --out-dir（还不存在，或者是空目录）。
//	    只读组件自己的库，不连数据库，不加锁、不记运行。--tag 不给时是 catalog-<世界时的日期与时分>。
//	    --registry-report 是这一次运行里 registry 写到标准输出的 JSON 存成的文件：说明文件里两张表允不允许删除按它判断，
//	    不给时都不允许删除。--cold-start 表示这一次运行是冷启动（数据目录是新的）。
//	    --state 是这一次运行里 state save 写出的状态包：给了时数据包里带上它，说明文件里另记一项 state（约定第 3.7 节第 4 版）。
//	ohpcd-artifacts state save --out <文件> [--tag <标签>] [--run-id <编号>]
//	    把数据目录里的状态（库、配方清单、指纹文件等最上一层的文件）存成一个状态包，给下一次运行取回。
//	    这一次运行拿到的凭据的值出现在这些文件里时不存。
//	ohpcd-artifacts state restore --in <文件> [--expect-tag <标签>]
//	    把状态包取回数据目录（要是空的）。逐个核对包里的文件与包里的说明文件，核对不过不取；
//	    包里的表结构版本比这个程序的新时也不取，按冷启动处理（退出码仍是 0，输出里 cold_start 是真）。
//	ohpcd-artifacts state info --in <文件>
//	    读一个状态包的说明文件：表结构版本号、存状态的时刻、标签、运行编号、各个文件的名字与摘要。
//	ohpcd-artifacts state schema-version
//	    打印这个程序认识的表结构版本号（流水线用它组成状态缓存的键）。
//	ohpcd-artifacts due [--jobs registry,conan,support,brew | --all] [--write <文件>]
//	    按天判断这一次运行要运行哪几件事（给流水线用）：每一件事今天（世界时）还没有成功运行过才运行；
//	    手动运行给出了 --jobs 时只运行这几件事、给出了 --all 时全部运行，都不做判断；组件的库里还没有成功的记录时全部运行。
//	    --write 把要运行的几件事写进文件，一行一个。只读组件自己的库，不加锁、不记运行。
//	ohpcd-artifacts python-load --out-dir <目录>
//	    从组件自己的库生成把 Python 两张表装进一个平台数据库用的文件：装载、核对、撤回三个脚本，清单，
//	    wheel 文件的清单。只读组件自己的库，不连数据库。装载与撤回脚本用 psql 执行时要带 -v target=production（或演练用的
//	    rehearsal）与 -v ledger_dir=<台账目录> 两个参数，有一处不带或不对时不做任何事。
//	ohpcd-artifacts python-reload --out-dir <目录>
//	    用在平台的表里已经有数据的时候：生成同名的五个文件，内容不同。装载脚本只插入平台里没有的行，并在同一次操作里
//	    把已有的 wheel 文件行的 uploaded_at 与 size 改成这次数据里的值；撤回脚本删掉这次插入的行，并把更新过的行改回
//	    台账里记的值。三个脚本用 psql 执行时都要带 -v expect_db=<库名>（连到的库不是它时不做任何事）；装载脚本还要带
//	    -v target=…、-v ledger_dir=… 与 -v expect_wheels=<装载以前 python_wheels 的行数>。
//
// 每个子命令都接受：
//
//	--config   设置文件（默认 /etc/ohpcd-artifacts/config.yaml）
//	--data-dir 数据目录（默认 /var/lib/ohpcd-artifacts）
//	--run-dir  运行时文件的目录（默认 /run/ohpcd-artifacts）
//
// 凭据只从环境变量读，见 internal/config 的 Secrets。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/buildinfo"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jobs"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/redact"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/state"
)

func main() {
	// 日志里的凭据的值换成占位符（见 internal/redact）。
	log := slog.New(&redact.Handler{Inner: slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})})
	slog.SetDefault(log)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	job := os.Args[1]
	// state save|restore|info|schema-version [选项]：子命令后面还有一层「动作」。
	args := os.Args[2:]
	stateAction := ""
	if job == "state" {
		if len(os.Args) < 3 {
			usage()
			os.Exit(2)
		}
		stateAction, args = os.Args[2], os.Args[3:]
	}
	fs := flag.NewFlagSet(job, flag.ContinueOnError)
	configPath := fs.String("config", "/etc/ohpcd-artifacts/config.yaml", "设置文件")
	dataDir := fs.String("data-dir", "/var/lib/ohpcd-artifacts", "数据目录")
	runDir := fs.String("run-dir", "/run/ohpcd-artifacts", "运行时文件的目录（状态文件、控制套接字）")
	var only string
	var skipFiles, refetchFiles, noPush bool
	var examples int
	var outDir, tag, repository, registryReport string
	var coldStart bool
	var stateOut, stateIn, stateRunID, expectTag string
	var dueWrite string
	var dueAll bool
	var collectDue bool
	switch job {
	case "package":
		fs.StringVar(&outDir, "out-dir", "", "数据包写到的目录（还不存在，或者是空目录）")
		fs.StringVar(&repository, "repository", "", "发布数据包的仓库在 GitHub 上的名字（组织加仓库名）")
		fs.StringVar(&tag, "tag", "", "这一期的标签（不给时是 catalog-<世界时的日期与时分>）")
		fs.StringVar(&registryReport, "registry-report", "", "这一次运行里 registry 写到标准输出的 JSON 存成的文件；不给时不允许删除")
		fs.BoolVar(&coldStart, "cold-start", false, "这一次运行是冷启动：数据目录是新的，没有沿用以前的数据")
		fs.StringVar(&stateIn, "state", "", "这一次运行里 state save 写出的状态包；给了时数据包里带上它")
	case "state":
		switch stateAction {
		case "save":
			fs.StringVar(&stateOut, "out", "", "状态包写到的文件")
			fs.StringVar(&tag, "tag", "", "这一次运行给这一期定的标签；不给时是空")
			fs.StringVar(&stateRunID, "run-id", "", "这一次运行的编号；不给时是空")
		case "restore":
			fs.StringVar(&stateIn, "in", "", "要取回的状态包")
			fs.StringVar(&expectTag, "expect-tag", "", "要取的那一期的标签；给了时状态包的说明文件里的 tag 要与它相同")
		case "info":
			fs.StringVar(&stateIn, "in", "", "状态包")
		case "schema-version":
			// 没有自己的选项。
		default:
			fmt.Fprintf(os.Stderr, "不认识的子命令：state %s\n\n", stateAction)
			usage()
			os.Exit(2)
		}
	case "due":
		fs.StringVar(&only, "jobs", "", "只运行这几件事，逗号分隔（registry、conan、support、brew）；不给时按天判断")
		fs.BoolVar(&dueAll, "all", false, "全部运行，不做判断（手动运行没有指定要运行哪几件时用）")
		fs.StringVar(&dueWrite, "write", "", "把这一次要运行的几件事写进这个文件，一行一个")
	case "collect":
		fs.BoolVar(&collectDue, "due", false, "只运行今天（世界时）还没有成功运行的几件事")
	case "registry":
		fs.StringVar(&only, "only", "", "只处理这些项，逗号分隔：仓库名（如 pypi）或「仓库名/包名」（如 pypi/numpy）")
		fs.BoolVar(&skipFiles, "skip-files", false, "不取文件列表页")
		fs.BoolVar(&refetchFiles, "refetch-files", false, "全部的包都重新取文件列表页（平时版本标签没有变的包每天第一次运行时取一次）")
	case "support":
		fs.StringVar(&only, "only", "", "只做其中一个源：python 或 npm")
	case "export":
		fs.BoolVar(&noPush, "no-push", false, "只生成、比较，不推送")
	case "compare":
		fs.IntVar(&examples, "examples", 20, "每类差别最多列出几条例子；核对时可以调大，把全部差别列出来")
	case "python-load", "python-reload":
		fs.StringVar(&outDir, "out-dir", "", "输出目录：装载、核对、撤回三个脚本，清单，wheel 文件的清单写在这里（里面已经有这些文件时不覆盖）")
	case "conan", "brew", "serve", "seed-adapted", "version", "help", "-h", "--help":
		// 这几个子命令现在没有自己的选项。
	default:
		fmt.Fprintf(os.Stderr, "不认识的子命令：%s\n\n", job)
		usage()
		os.Exit(2)
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if job == "help" || job == "-h" || job == "--help" {
		usage()
		return
	}

	// state 的几件事只看数据目录，不读设置文件（流水线里恢复状态在准备环境以前，那时还没有设置文件）；version 也不读。
	var cfg config.Config
	if job != "state" && job != "version" {
		var err error
		if cfg, err = config.Load(*configPath); err != nil {
			fmt.Fprintln(os.Stderr, "读设置文件出错:", redact.String(err.Error()))
			os.Exit(1)
		}
	}
	paths := jobs.Paths{DataDir: *dataDir, RunDir: *runDir}
	// 命令行在数据目录里运行：不依赖启动程序时的当前目录（见 jobs.SetCommandWorkDir）。
	jobs.SetCommandWorkDir(paths.DataDir)
	sec := config.SecretsFromEnv()
	for _, kv := range sec.Credentials() {
		redact.Register(kv[0], kv[1])
	}
	ctx := context.Background()

	switch job {
	case "collect":
		started := time.Now()
		report, err := jobs.RunCollect(ctx, cfg, sec, paths, jobs.CollectOptions{Due: collectDue}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("collect", err)
			os.Exit(1)
		}
		// 没有成功的事记在报告里；退出码与单独运行没有成功的那件事时相同（几件都没有成功时取最要紧的一个）。
		os.Exit(report.ExitCode)
	case "version":
		version, commit := buildinfo.Current()
		printJSON(map[string]any{"version": version, "commit": commit})
	case "registry":
		opts := jobs.RegistryOptions{SkipFiles: skipFiles, RefetchFiles: refetchFiles}
		for _, s := range strings.Split(only, ",") {
			if s = strings.TrimSpace(s); s != "" {
				opts.Only = append(opts.Only, s)
			}
		}
		started := time.Now()
		report, details, err := jobs.RunRegistry(ctx, cfg, sec, paths, opts, log)
		out := map[string]any{"result": report, "details": details, "elapsed_seconds": roundSeconds(time.Since(started))}
		if len(opts.Only) > 0 {
			// package 子命令靠这一项知道这一次只采集了给出的几项、不允许删除（internal/release 的 decideDelete）。
			out["only"] = opts.Only
		}
		printJSON(out)
		if err != nil {
			printErr("registry", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "due":
		chosen := []string{}
		if dueAll {
			// 手动运行没有指定要运行哪几件：全部运行。
			chosen = append(chosen, jobs.DueJobs...)
		}
		for _, s := range strings.Split(only, ",") {
			if s = strings.TrimSpace(s); s != "" {
				chosen = append(chosen, s)
			}
		}
		started := time.Now()
		report, err := jobs.RunDue(paths, jobs.DueOptions{Jobs: chosen, Write: dueWrite})
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("due", err)
			os.Exit(1)
		}
	case "support":
		only = strings.TrimSpace(strings.ToLower(only))
		if only != "" && only != "python" && only != "npm" {
			fmt.Fprintln(os.Stderr, "support 的 --only 只能是 python 或 npm")
			os.Exit(2)
		}
		started := time.Now()
		report, err := jobs.RunSupport(ctx, cfg, sec, paths, jobs.SupportOptions{Only: only}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("support", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "conan":
		started := time.Now()
		report, err := jobs.RunConan(ctx, cfg, sec, paths, jobs.ConanOptions{}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("conan", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "brew":
		started := time.Now()
		report, err := jobs.RunBrew(ctx, cfg, sec, paths, jobs.BrewOptions{}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("brew", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "export":
		started := time.Now()
		report, err := jobs.RunExport(ctx, cfg, sec, paths, jobs.ExportOptions{NoPush: noPush}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("export", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "compare":
		started := time.Now()
		report, err := jobs.RunCompareWith(ctx, cfg, sec, paths, jobs.CompareOptions{MaxExamples: examples}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("compare", err)
			os.Exit(1)
		}
		fmt.Fprint(os.Stderr, redact.String(jobs.CompareSummary(report)))
		// 有差别不是出错：退出码 1 表示有需要解释的差别。
		os.Exit(jobs.CompareExitCode(report))
	case "seed-adapted":
		started := time.Now()
		report, err := jobs.RunSeedAdapted(ctx, sec, paths, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("seed-adapted", err)
		}
		os.Exit(jobs.ExitCode(err))
	case "package":
		started := time.Now()
		report, err := jobs.RunPackage(ctx, cfg, sec, paths, jobs.PackageOptions{OutDir: outDir, Tag: tag, Repository: repository,
			RegistryReport: registryReport, ColdStart: coldStart, StateFile: stateIn}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr("package", err)
			os.Exit(1)
		}
	case "state":
		switch stateAction {
		case "save":
			started := time.Now()
			report, err := jobs.RunStateSave(sec, paths, jobs.StateSaveOptions{Out: stateOut, Tag: tag, RunID: stateRunID}, log)
			printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
			if err != nil {
				printErr("state save", err)
				os.Exit(1)
			}
		case "restore":
			started := time.Now()
			report, err := jobs.RunStateRestore(paths, jobs.StateRestoreOptions{In: stateIn, ExpectTag: expectTag}, log)
			printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
			if err != nil {
				printErr("state restore", err)
				os.Exit(1)
			}
		case "info":
			report, err := jobs.RunStateInfo(stateIn)
			printJSON(map[string]any{"result": report})
			if err != nil {
				printErr("state info", err)
				os.Exit(1)
			}
		case "schema-version":
			fmt.Println(state.SchemaVersion())
		}
	case "python-load", "python-reload":
		started := time.Now()
		run := jobs.RunPythonLoad
		if job == "python-reload" {
			run = jobs.RunPythonReload
		}
		report, err := run(ctx, paths, jobs.PythonLoadOptions{OutDir: outDir}, log)
		printJSON(map[string]any{"result": report, "elapsed_seconds": roundSeconds(time.Since(started))})
		if err != nil {
			printErr(job, err)
			os.Exit(1)
		}
	case "serve":
		// 收到停止的请求（systemctl stop）时结束：自己启动的运行记成中断。
		serveCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := jobs.RunServe(serveCtx, cfg, sec, paths, jobs.ServeOptions{}, log); err != nil {
			printErr("serve", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "%s 这件事还没有做\n", job)
		os.Exit(2)
	}
}

// printJSON 把结果写在标准输出：先遮盖凭据的值。
func printJSON(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	fmt.Println(redact.String(string(b)))
}

// printErr 把一件事的出错写在标准错误：先遮盖凭据的值。
func printErr(job string, err error) {
	fmt.Fprintln(os.Stderr, job+" 出错:", redact.String(err.Error()))
}

func roundSeconds(d time.Duration) float64 { return float64(int(d.Seconds()*10)) / 10 }

func usage() {
	fmt.Fprint(os.Stderr, `用法：ohpcd-artifacts <子命令> [选项]

子命令：
  registry   同步制品仓的各个仓库，并取 pypi 包的文件列表页（--only pypi 或 pypi/numpy）
  support    上游适配清单、npm 清单、每日快照、热门制品（--only python 或 npm）
  conan      Conan 采集
  brew       brew 配方同步
  collect    一条命令依次做完 registry、conan、support、brew 四件事（--due 只运行今天还没有成功运行的几件事）
  version    打印这个程序的版本与提交号
  export     生成发布集，有变化才推送，写指纹文件
  serve      在本机套接字上接收平台的调用
  compare    并行运行期间比对组件与旧采集写出的内容（--examples N 调大例子的条数）
  seed-adapted 切换时运行一次：把平台表里现有的适配包行抄进组件的库，只抄没有的行
  package    从自己的库生成流水线发布的数据包：平台各表的 13 个附件、release.json、SHA256SUMS
             （--out-dir <目录> --repository <组织/仓库>；不连平台的数据库；--state <文件> 时另带状态附件）
  state      save --out <文件>：把数据目录里的状态存成状态包；restore --in <文件>：把状态包取回空的数据目录；
             info --in <文件>：读状态包的说明文件；schema-version：打印这个程序认识的表结构版本号
  due        按天判断这一次运行要运行哪几件事（--jobs 只运行这几件事、--all 全部运行，都不做判断；
             --write <文件> 把结果写进文件，一行一个）
  python-load 从自己的库生成把 Python 两张表装进平台数据库用的文件：装载、核对、撤回三个脚本与清单
             （--out-dir <目录>；不连平台的数据库）
  python-reload 平台的表里已经有数据时用：生成同名的五个文件，装载脚本只插入平台里没有的行，并更新已有的行的
             uploaded_at 与 size（--out-dir <目录>；脚本要带 -v expect_db=<库名>）

选项（每个子命令都接受）：
  --config <文件>     设置文件（默认 /etc/ohpcd-artifacts/config.yaml）
  --data-dir <目录>   数据目录（默认 /var/lib/ohpcd-artifacts）
  --run-dir <目录>    运行时文件的目录（默认 /run/ohpcd-artifacts）

退出码：0 成功；1 出错；2 用法不对；3 这件事已有运行在进行；4 制品仓的认证失败（registry：令牌没有配置，或者已过期、不正确）。
collect 有事情没有成功时，退出码是没有成功的那几件事里最要紧的一个（先是 1，其次 3，最后 4）。
`)
}
