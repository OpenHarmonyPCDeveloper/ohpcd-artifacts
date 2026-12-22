// Package pyload 生成把 Python 两张表装进平台数据库用的文件（《制品采集独立化 设计》第 8.7 节；
// 架构会话第 41 条第四节、第 44 条）。
//
// 数据取自组件自己的库（一次采集的结果），生成时不连平台的数据库。生成的文件放在一个目录里：
//
//	load.sql      装载脚本（用 psql 执行）：只插入——python_packages 按包名与版本、python_wheels 按文件名；
//	              平台里已有的行不改，不删任何行。装载时把实际插入的行记进当前目录里的两个台账文件，撤回时只删这些行。
//	verify.sql    核对脚本（用 psql 执行，只读）：两张表的行数，按设计稿第 8.2 节的七条规则从 python_wheels 算出的适配单元数，
//	              python_wheels 的 uploaded_at 里写装载时刻的行数。
//	rollback.sql  撤回脚本（用 psql 执行）：按台账删除装载时插入的行，先删 python_wheels、后删 python_packages。
//	              台账里的行已经不在或已经变了，或者有别的 wheel 行指向这次装入的包版本时，不撤回。
//	manifest.json 清单：行数、期望的适配单元数、没有版本标签推送时间的 wheel 行数、大小未知的 wheel 行数、各个文件的 SHA-256。
//	python-wheels.tsv.gz  这次要写进 python_wheels 的每个文件一行（包名、版本、两个标记、平台标记、编号、文件名、版本标签的推送时间、文件的大小）。
//
// 装载与撤回脚本运行时都要带两个参数：-v target=production（装进生产的库）或 target=rehearsal（演练），-v ledger_dir=<台账目录>。
// 有一个不带或不对时不做任何事。台账文件（python_packages.inserted.csv、python_wheels.inserted.csv）写在台账目录里：
// 目录要事先建好，运行 psql 的用户要能在里面写文件；撤回时用装载时的那个目录。一次装载用一个目录——目录里已经有台账的行时
// 装载脚本不装。按生产的参数运行装载脚本时，装载以前 python_wheels 必须是空的（生产上量到的是 0 行）。
//
// python_wheels 的 size 写组件库里的文件大小（字节，取自制品仓的「版本详情」接口）；没有取到时写 0，表示未知
// （《制品数据发布格式 约定》第 3.6 节），行数记在清单的 python_wheels_without_size 里。uploaded_at 写文件所属版本标签的推送时间
// （组件库 registry_versions.push_at，换成世界时；架构会话第 49 条、第 51 条）；没有推送时间的行取装载的时刻，
// 行数记在清单的 python_wheels_without_push_time 里。
//
// python-reload（再次装载；架构会话第 54 条、第 56 条、第 57 条）用在平台的表里已经有数据的时候，生成同名的五个文件（reload.go）：
// 只插入平台里没有的行，并在同一次操作里把已有的 wheel 文件行的 uploaded_at、size 与 sha256 改成这次数据里的值（这次的数据里
// 是未知的值不改），改以前的值记进第三个台账文件 python_wheels.updated.csv；撤回时删掉这次插入的行，并把更新过的行改回台账里记的值。
// 这三个脚本都要带 -v expect_db=<库名>：连到的库不是这个名字时不做任何事。装载脚本与核对脚本还要带 -v expect_wheels=<装载以前
// python_wheels 的行数>，与表里的行数不相等时不装。python-load 与它生成的五个文件不变。
package pyload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// 文件名。
const (
	LoadName     = "load.sql"
	VerifyName   = "verify.sql"
	RollbackName = "rollback.sql"
	ManifestName = "manifest.json"
	FixtureName  = "python-wheels.tsv.gz"

	// 两个台账文件：装载时记下插入的行（编号、包名、版本；编号、文件名），写在运行 psql 时的当前目录里。
	pkgLedger   = "python_packages.inserted.csv"
	wheelLedger = "python_wheels.inserted.csv"
	// 再次装载（python-reload）多一个台账文件：记下更新过的 wheel 文件行（编号、文件名、改以前的 uploaded_at、size 与 sha256、改成的值）。
	updLedger = "python_wheels.updated.csv"

	// rowsPerInsert 是装载脚本里一条 INSERT 语句带的行数。
	rowsPerInsert = 100
)

// Options 是生成时的几个选择。
type Options struct {
	OutDir string    // 输出目录（没有时建出来）；里面已经有这几个文件时拒绝覆盖
	Now    time.Time // 写在清单与脚本里的生成时间；零值用现在的时间
	// Reload 为真时生成再次装载用的文件（python-reload：对已经有数据的表装载，并更新已有的行）；为假时生成第一次装载用的文件。
	Reload bool
}

// Manifest 是清单（manifest.json）的内容。
type Manifest struct {
	GeneratedAt        string         `json:"generated_at"`
	Generator          string         `json:"generator"`
	StorePath          string         `json:"store_path"`           // 数据取自组件库的哪一个文件
	PackageRows        int            `json:"python_packages_rows"` // 将要装进 python_packages 的行数（包版本）
	WheelRows          int            `json:"python_wheels_rows"`   // 将要装进 python_wheels 的行数（wheel 文件）
	Units              int            `json:"units"`                // 这些 wheel 行按七条规则算出的适配单元数
	UnitsByRuntime     map[string]int `json:"units_by_runtime"`     // 按运行时版本分的适配单元数
	PackagesWithWheels int            `json:"packages_with_wheels"` // 有本平台 wheel 的包名数
	VersionsWithWheels int            `json:"versions_with_wheels"` // 有本平台 wheel 的包版本数
	OtherPlatformTags  int            `json:"other_platform_tags"`  // 平台标记不是 ohos_aarch64 的行数
	// WheelsWithoutPushTime 是没有版本标签推送时间的 wheel 行数（这些行的 uploaded_at 是装载的时刻）。
	WheelsWithoutPushTime int `json:"python_wheels_without_push_time"`
	// WheelsWithoutSize 是大小没有取到的 wheel 行数（这些行的 size 是 0，表示未知）。
	WheelsWithoutSize int `json:"python_wheels_without_size"`
	// Mode 是这份文件的用法：再次装载（python-reload）时是 reload；第一次装载（python-load）时不写这一项。
	Mode        string            `json:"mode,omitempty"`
	LedgerFiles []string          `json:"ledger_files"` // 装载时写在当前目录里的台账文件
	Files       map[string]string `json:"files_sha256"` // 文件名 → SHA-256
}

// Generate 从组件库生成全部文件，返回清单。
func Generate(ctx context.Context, st *store.Store, opts Options) (*Manifest, error) {
	if strings.TrimSpace(opts.OutDir) == "" {
		return nil, fmt.Errorf("没有给输出目录")
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	generatedAt := now.UTC().Format("2006-01-02T15:04:05Z")
	tb, ok := platform.TableByName("python_packages")
	if !ok {
		return nil, fmt.Errorf("约定的表里没有 python_packages")
	}
	cols := platform.InsertColumns("python_packages")
	pkgs, err := platform.LoadRows(ctx, st.DB(), tb.Mirror, cols)
	if err != nil {
		return nil, fmt.Errorf("读组件库里的映像 %s: %w", tb.Mirror, err)
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("组件库里的映像 %s 是空的，不生成", tb.Mirror)
	}
	wheels, err := platform.Wheels(ctx, st.DB())
	if err != nil {
		return nil, fmt.Errorf("读组件库里的 wheel 文件: %w", err)
	}
	if len(wheels) == 0 {
		return nil, fmt.Errorf("组件库里没有为本平台编译的 wheel 文件，不生成")
	}
	m := &Manifest{
		GeneratedAt: generatedAt, Generator: "ohpcd-artifacts python-load", StorePath: st.Path(),
		PackageRows: len(pkgs), WheelRows: len(wheels), LedgerFiles: []string{pkgLedger, wheelLedger}, Files: map[string]string{},
		UnitsByRuntime: map[string]int{},
	}
	if opts.Reload {
		m.Generator = "ohpcd-artifacts python-reload"
		m.Mode = "reload"
		m.LedgerFiles = []string{pkgLedger, wheelLedger, updLedger}
	}
	for _, rt := range wheel.DefaultRuntimes {
		m.UnitsByRuntime[rt] = 0
	}
	names, versions := map[string]bool{}, map[string]bool{}
	// 每个文件的 uploaded_at：版本标签的推送时间（世界时）；没有推送时间时是空值，装载时取装载的时刻。
	uploaded := make([]any, len(wheels))
	for i, w := range wheels {
		names[w.Name] = true
		versions[w.Name+"\x00"+w.Version] = true
		if w.PlatformTag != wheel.OhosPlatform {
			m.OtherPlatformTags++
		}
		tm, ok, err := w.UploadedAt()
		if err != nil {
			return nil, fmt.Errorf("读组件库里的 wheel 文件: %w", err)
		}
		if ok {
			uploaded[i] = tm
		} else {
			m.WheelsWithoutPushTime++
		}
		if !w.Known || w.Size <= 0 {
			m.WheelsWithoutSize++
		}
	}
	for _, u := range unitRows(wheels) {
		m.UnitsByRuntime[u.runtime]++
		m.Units++
	}
	m.PackagesWithWheels, m.VersionsWithWheels = len(names), len(versions)

	files := map[string][]byte{}
	var load, verify, rollback string
	var fixture []byte
	if opts.Reload {
		if load, err = reloadLoadSQL(generatedAt, pkgs, cols, wheels, uploaded); err != nil {
			return nil, err
		}
		if verify, err = reloadVerifySQL(generatedAt, m); err != nil {
			return nil, err
		}
		if rollback, err = reloadRollbackSQL(generatedAt); err != nil {
			return nil, err
		}
		if fixture, err = fixtureTSV(wheels, uploaded, true); err != nil {
			return nil, err
		}
	} else {
		if load, err = loadSQL(generatedAt, pkgs, cols, wheels, uploaded); err != nil {
			return nil, err
		}
		if verify, err = verifySQL(generatedAt, m); err != nil {
			return nil, err
		}
		if rollback, err = rollbackSQL(generatedAt); err != nil {
			return nil, err
		}
		if fixture, err = fixtureTSV(wheels, uploaded, false); err != nil {
			return nil, err
		}
	}
	files[LoadName] = []byte(load)
	files[VerifyName] = []byte(verify)
	files[RollbackName] = []byte(rollback)
	files[FixtureName] = fixture
	for _, name := range FileNames() {
		if _, err := os.Stat(filepath.Join(opts.OutDir, name)); err == nil {
			return nil, fmt.Errorf("输出目录里已经有 %s，不覆盖", name)
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, err
	}
	for _, name := range []string{LoadName, VerifyName, RollbackName, FixtureName} {
		sum := sha256.Sum256(files[name])
		m.Files[name] = hex.EncodeToString(sum[:])
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	files[ManifestName] = append(data, '\n')
	for _, name := range FileNames() {
		if err := os.WriteFile(filepath.Join(opts.OutDir, name), files[name], 0o644); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// FileNames 是生成的全部文件名，按固定的顺序。
func FileNames() []string {
	return []string{LoadName, VerifyName, RollbackName, FixtureName, ManifestName}
}

// unit 是一个包版本在一个运行时版本上的一个适配单元。
type unit struct{ name, version, runtime string }

// unitRows 按设计稿第 8.2 节的七条规则算出适配单元：每个 wheel 文件覆盖的运行时版本见 wheel.File 的 Runtimes；
// 同一个包版本在同一个运行时版本上有两个文件时只算一个。结果按包名、版本、运行时版本排序。
func unitRows(wheels []platform.WheelRow) []unit {
	type key struct{ name, version string }
	covered := map[key]map[string]bool{}
	for _, w := range wheels {
		f := wheel.File{Filename: w.Filename, Version: w.Version, Python: w.PythonTag, ABI: w.ABITag, Platform: w.PlatformTag, Kind: wheel.KindWheel}
		k := key{w.Name, w.Version}
		for _, rt := range f.Runtimes(wheel.DefaultRuntimes) {
			if covered[k] == nil {
				covered[k] = map[string]bool{}
			}
			covered[k][rt] = true
		}
	}
	var out []unit
	for k, rts := range covered {
		for _, rt := range wheel.DefaultRuntimes {
			if rts[rt] {
				out = append(out, unit{k.name, k.version, rt})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		if out[i].version != out[j].version {
			return out[i].version < out[j].version
		}
		return out[i].runtime < out[j].runtime
	})
	return out
}

// pkgTempDDL 是装载脚本里放这次包版本的临时表（列与 python_packages 要写的 20 列相同；不能为空的列照平台的表）。
const pkgTempDDL = `CREATE TEMP TABLE ld_packages (
    name text NOT NULL, version text NOT NULL, summary text NOT NULL, author text, license text, home_page text, project_url text,
    category text NOT NULL, status text NOT NULL, requires_python text, requires_dist text NOT NULL, tested smallint NOT NULL,
    ci_status text NOT NULL, uploaded_at timestamptz, blockers text NOT NULL, pull_count integer NOT NULL, web_url text, pusher text,
    registry_address text, synced_at timestamptz) ON COMMIT DROP;
`

// pkgInsert 是把临时表里的包版本插进 python_packages 的语句：列与 internal/platform 里 python_packages 的写法相同
// （specs 的 insert）；平台里不能为空的列没有给值时用平台的默认值；按唯一键（包名、版本）冲突的行什么都不做。
const pkgInsert = `INSERT INTO python_packages
    (name, version, summary, author, license, home_page, project_url, category, status, requires_python, requires_dist,
     tested, ci_status, uploaded_at, blockers, pull_count, web_url, pusher, registry_address, synced_at)
  SELECT d.name, d.version, COALESCE(d.summary, ''), d.author, d.license, d.home_page, d.project_url, d.category,
         COALESCE(d.status, 'planned'), d.requires_python, COALESCE(d.requires_dist, '[]'), COALESCE(d.tested, 0),
         COALESCE(d.ci_status, 'none'), d.uploaded_at, COALESCE(d.blockers, '[]'), COALESCE(d.pull_count, 0), d.web_url,
         d.pusher, d.registry_address, d.synced_at
  FROM ld_packages d
  ON CONFLICT (name, version) DO NOTHING
`

// ledgerCommand 是装载脚本里读一个台账文件的本机命令（psql 的 \copy … FROM PROGRAM 用本机的 shell 运行它）：
// 文件存在时输出文件的内容；不存在时只输出一行表头，所以第一次装载时没有出错的信息。
func ledgerCommand(file, header string) string {
	return `f=` + file + `; if [ -f "$f" ]; then cat -- "$f"; else printf "%s\n" "` + header + `"; fi`
}

// paramsBlock 是装载与撤回脚本开头检查运行参数的一段。-v target 与 -v ledger_dir 两个参数都要带，不带时什么都不做；
// target 只能是 production 或 rehearsal；台账目录要已经存在（随后转到这里，台账文件按相对的文件名读写；元命令的参数里
// 变量按原样代入，所以台账目录的路径里不能有空格或引号）。requireEmptyWheels 为真时（装载脚本），按生产的参数运行
// 还要求装载以前 python_wheels 是空的——生产的库上 2026-12-22 只读量到的是 0 行（平台门户会话第 4 条）；
// 不是空的说明情况变了（或者不是生产的库），不装。
// 这一段放在事务以前，只读。变量在 dollar 引起来的字符串里不代入，所以值先用 SELECT … \gset 取成 psql 的变量，再用 \if 判断。
func paramsBlock(requireEmptyWheels bool) string {
	checks := `
SELECT (:'target' IN ('production', 'rehearsal')) AS ld_target_ok,
       (:'target' = 'production') AS ld_is_production,
       ((SELECT count(*) FROM python_wheels) = 0) AS ld_wheels_empty,
       (SELECT count(*) FROM python_wheels) AS ld_wheel_rows
\gset
\if :ld_target_ok
\else
  \echo 收到的 -v target 是：
  \echo :target
  DO $params$ BEGIN RAISE EXCEPTION '-v target 只能是 production 或 rehearsal。不做任何事。'; END $params$;
\endif
`
	if requireEmptyWheels {
		checks += `
\if :ld_is_production
  \if :ld_wheels_empty
  \else
    \echo 装载以前 python_wheels 的行数：
    \echo :ld_wheel_rows
    DO $params$ BEGIN RAISE EXCEPTION '按生产的参数运行时装载以前 python_wheels 应当是空的（生产上量到的是 0 行）。不做任何事。'; END $params$;
  \endif
\endif
`
	}
	return `
-- 检查运行参数：-v target（production 或 rehearsal）与 -v ledger_dir（台账目录）都要带，有一处不对就不做任何事。
\if :{?target}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v target=…（production 或 rehearsal）。不做任何事。'; END $params$;
\endif
\if :{?ledger_dir}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v ledger_dir=<台账目录>。不做任何事。'; END $params$;
\endif
` + checks + `\cd :ledger_dir
`
}

// loadSQL 生成装载脚本。uploaded 与 wheels 一一对应：每个文件的 uploaded_at（时间；没有版本标签的推送时间时是空值）。
func loadSQL(generatedAt string, pkgs []platform.Row, cols []string, wheels []platform.WheelRow, uploaded []any) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 装载脚本：把 Python 两张表装进平台的数据库。由 ohpcd-artifacts python-load 生成（%s）。\n", generatedAt)
	fmt.Fprintf(&b, `-- 用法（两个参数都要带；有一个不带或不对时不做任何事）：
--     psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<台账目录> -f <这个脚本所在的目录>/load.sql
--   连接参数由执行的一方给出。
--   target=production 是装进生产的库：装载以前 python_wheels 必须是空的（2026-12-22 在生产上量到的是 0 行），不是空的就不装。
--   target=rehearsal 是演练（装进一个演练用的库）。
--   台账目录要事先建好，运行 psql 的用户要能在里面写文件：装载时把实际插入的行记进两个台账文件，撤回时只删这些行。
--   一次装载用一个台账目录：目录里已经有台账的行时不装；上一次装载撤回以后换一个目录。
-- 做什么：只插入。python_packages 按包名与版本、python_wheels 按文件名，平台里已经有同一键的行时不插入、不改它，不删任何行。
--   一个事务；任何一步出错就整体撤回，平台的表不变。python_wheels 的 size 写文件的大小（字节），没有取到时写 0，表示未知。
--   python_wheels 的 uploaded_at 写文件所属版本标签的推送时间；没有推送时间的行写装载的时刻（结果里给出这样的行数）。
--   包版本不在 python_packages 里的 wheel 文件不写（装载以后它也不在），行数在结果里。
-- 做完：把实际插入的行记进当前目录里的两个台账文件（撤回脚本 rollback.sql 只删这些行），并打印「这一次的结果」。
--   需要本机的 shell（读台账文件用）：Linux 上都有。
-- 这次的数据：python_packages %d 行，python_wheels %d 行。
`, len(pkgs), len(wheels))
	b.WriteString("\\set ON_ERROR_STOP on\nSET client_encoding = 'UTF8';\nSET standard_conforming_strings = on;\nSET lock_timeout = '30s';\n")
	b.WriteString(paramsBlock(true))
	fmt.Fprintf(&b, `
BEGIN;

-- 检查台账目录：两个台账文件里有行（上一次装载记下的）就不装——否则这一次会把台账换成它自己插入的行，
-- 上一次装载就撤不回了。
CREATE TEMP TABLE ld_seen_pkg (id bigint, name text, version text) ON COMMIT DROP;
\copy ld_seen_pkg FROM PROGRAM '%s' CSV HEADER
CREATE TEMP TABLE ld_seen_wheel (id bigint, filename text) ON COMMIT DROP;
\copy ld_seen_wheel FROM PROGRAM '%s' CSV HEADER
DO $guard$
BEGIN
  IF (SELECT count(*) FROM ld_seen_pkg) > 0 OR (SELECT count(*) FROM ld_seen_wheel) > 0 THEN
    RAISE EXCEPTION '台账目录里已经有一次装载记下的行。一次装载用一个目录：换一个目录，或者先用 rollback.sql 撤回上一次装载';
  END IF;
END
$guard$;
DROP TABLE ld_seen_pkg;
DROP TABLE ld_seen_wheel;
`, ledgerCommand(pkgLedger, "id,name,version"), ledgerCommand(wheelLedger, "id,filename"))
	b.WriteString(pkgTempDDL)
	if err := packageDataSQL(&b, pkgs, cols); err != nil {
		return "", err
	}
	b.WriteString(wheelTempDDL)
	if err := wheelDataSQL(&b, wheels, uploaded); err != nil {
		return "", err
	}
	fmt.Fprintf(&b, `
-- 1. python_packages：只插入平台里没有的包版本。
CREATE TEMP TABLE ld_pkg_ids ON COMMIT DROP AS
WITH ins AS (
  %s
  RETURNING id, name, version)
SELECT id, name, version FROM ins;

-- 2. python_wheels：只插入平台里没有的文件名；package_id 按包名与版本在 python_packages 里找；
--    size 写文件的大小（字节），没有取到时是 0（表示未知）；uploaded_at 没有版本标签的推送时间时取装载的时刻（now()）。
CREATE TEMP TABLE ld_wheel_ids ON COMMIT DROP AS
WITH ins AS (
  INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256, uploaded_at)
    SELECT p.id, 'aarch64', w.python_tag, w.abi_tag, w.platform_tag, w.filename, w.size, w.sha256, COALESCE(w.uploaded_at, now())
    FROM ld_wheels w JOIN python_packages p ON p.name = w.name AND p.version = w.version
    ON CONFLICT (filename) DO NOTHING
  RETURNING id, filename)
SELECT id, filename FROM ins;

-- 3. 这一次的结果（行数）。
SELECT * FROM (
  SELECT 'python_packages：这次给的行' AS 项目, (SELECT count(*) FROM ld_packages)::text AS 行数
  UNION ALL SELECT 'python_packages：插入', (SELECT count(*) FROM ld_pkg_ids)::text
  UNION ALL SELECT 'python_packages：平台里已经有、没有动',
                   ((SELECT count(*) FROM ld_packages) - (SELECT count(*) FROM ld_pkg_ids))::text
  UNION ALL SELECT 'python_wheels：这次给的行', (SELECT count(*) FROM ld_wheels)::text
  UNION ALL SELECT 'python_wheels：插入', (SELECT count(*) FROM ld_wheel_ids)::text
  UNION ALL SELECT 'python_wheels：平台里已经有、没有动',
                   ((SELECT count(*) FROM ld_wheels w JOIN python_packages p ON p.name = w.name AND p.version = w.version)
                    - (SELECT count(*) FROM ld_wheel_ids))::text
  UNION ALL SELECT 'python_wheels：包版本不在 python_packages 里、没有写',
                   (SELECT count(*) FROM ld_wheels w LEFT JOIN python_packages p ON p.name = w.name AND p.version = w.version
                    WHERE p.id IS NULL)::text
  UNION ALL SELECT 'python_wheels：插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻',
                   (SELECT count(*) FROM ld_wheel_ids i JOIN ld_wheels w ON w.filename = i.filename WHERE w.uploaded_at IS NULL)::text
  UNION ALL SELECT 'python_wheels：插入的行里大小没有取到、size 是 0（表示未知）',
                   (SELECT count(*) FROM ld_wheel_ids i JOIN ld_wheels w ON w.filename = i.filename WHERE w.size = 0)::text
) r;

-- 4. 记台账：把实际插入的行写进台账目录里的两个台账文件（提交以前写；写不成时整个事务撤回，什么都没有装进去）。
\copy ld_pkg_ids TO '%s' CSV HEADER
\copy ld_wheel_ids TO '%s' CSV HEADER
COMMIT;
`, pkgInsert, pkgLedger, wheelLedger)
	return b.String(), nil
}

// wheelTempDDL 是装载脚本里放这次 wheel 文件的临时表。第一次装载与再次装载的脚本相同。
const wheelTempDDL = `
CREATE TEMP TABLE ld_wheels (
    name text NOT NULL, version text NOT NULL, python_tag text NOT NULL, abi_tag text NOT NULL,
    platform_tag text NOT NULL, filename text PRIMARY KEY, sha256 text NOT NULL, size bigint NOT NULL, uploaded_at timestamptz) ON COMMIT DROP;
`

// packageDataSQL 把这次的包版本写进脚本：每 rowsPerInsert 行一条 INSERT INTO ld_packages（要先执行 pkgTempDDL）。
// 第一次装载与再次装载的脚本用同一段。
func packageDataSQL(b *strings.Builder, pkgs []platform.Row, cols []string) error {
	for start := 0; start < len(pkgs); start += rowsPerInsert {
		end := min(start+rowsPerInsert, len(pkgs))
		b.WriteString("INSERT INTO ld_packages VALUES\n")
		for i, r := range pkgs[start:end] {
			if i > 0 {
				b.WriteString(",\n")
			}
			var vals []string
			for _, c := range cols {
				v, err := platform.Literal("python_packages", c, r[c])
				if err != nil {
					return fmt.Errorf("第 %d 行: %w", start+i+1, err)
				}
				vals = append(vals, v)
			}
			b.WriteString("(" + strings.Join(vals, ",") + ")")
		}
		b.WriteString(";\n")
	}
	return nil
}

// wheelDataSQL 把这次的 wheel 文件写进脚本：每 rowsPerInsert 行一条 INSERT INTO ld_wheels（要先执行 wheelTempDDL）。
// uploaded 与 wheels 一一对应。size 没有取到时写 0（表示未知）。第一次装载与再次装载的脚本用同一段。
func wheelDataSQL(b *strings.Builder, wheels []platform.WheelRow, uploaded []any) error {
	for start := 0; start < len(wheels); start += rowsPerInsert {
		end := min(start+rowsPerInsert, len(wheels))
		b.WriteString("INSERT INTO ld_wheels VALUES\n")
		for i, w := range wheels[start:end] {
			if i > 0 {
				b.WriteString(",\n")
			}
			vals := make([]string, 0, 9)
			for _, p := range []struct{ col, val string }{
				{"name", w.Name}, {"version", w.Version}, {"python_tag", w.PythonTag}, {"abi_tag", w.ABITag},
				{"platform_tag", w.PlatformTag}, {"filename", w.Filename}, {"sha256", w.SHA256},
			} {
				v, err := platform.Literal("python_wheels", p.col, p.val)
				if err != nil {
					return fmt.Errorf("wheel 文件 %s: %w", w.Filename, err)
				}
				vals = append(vals, v)
			}
			// size：没有取到时写 0（表示未知）。
			size := w.Size
			if !w.Known || size <= 0 {
				size = 0
			}
			vals = append(vals, strconv.FormatInt(size, 10))
			v, err := platform.Literal("python_wheels", "uploaded_at", uploaded[start+i])
			if err != nil {
				return fmt.Errorf("wheel 文件 %s: %w", w.Filename, err)
			}
			vals = append(vals, v)
			b.WriteString("(" + strings.Join(vals, ",") + ")")
		}
		b.WriteString(";\n")
	}
	return nil
}

// unitsCTE 按设计稿第 8.2 节的七条规则，从 python_wheels 算出每个包版本覆盖的运行时版本（与 wheel.File 的 Runtimes 相同）：
// 只看平台标记是 ohos_aarch64 的文件；Python 标记可以是用点连起来的几个，每个各算；py3 算全部运行时版本；
// cp312 这类算它写的那个版本，写在 3.12 到 3.15 以外的不算；ABI 标记是 abi3 时算它写的那个版本及以上的运行时版本。
const unitsCTE = `WITH runtimes(rt, minor) AS (VALUES ('3.12', 12), ('3.13', 13), ('3.14', 14), ('3.15', 15)),
tags AS (
  SELECT p.name, p.version, rt.rt, rt.minor,
         (t.tag = 'py3') AS is_py3,
         (w.abi_tag = 'abi3') AS is_abi3,
         CASE WHEN regexp_replace(t.tag, '^cp', '') ~ '^3\.[0-9]+$' THEN substr(regexp_replace(t.tag, '^cp', ''), 4)::integer
              WHEN regexp_replace(t.tag, '^cp', '') ~ '^3[0-9]+$' THEN substr(regexp_replace(t.tag, '^cp', ''), 2)::integer
              ELSE -1 END AS lowest
  FROM python_wheels w
  JOIN python_packages p ON p.id = w.package_id
  CROSS JOIN unnest(string_to_array(w.python_tag, '.')) AS t(tag)
  CROSS JOIN runtimes rt
  WHERE w.platform_tag = 'ohos_aarch64'
),
covered AS (
  SELECT DISTINCT name, version, rt FROM tags WHERE is_py3 OR minor = lowest OR (is_abi3 AND minor > lowest)
)`

// verifySQL 生成核对脚本（只读）。
func verifySQL(generatedAt string, m *Manifest) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 核对脚本（只读）：装进 Python 两张表以后核对行数、适配单元数、uploaded_at 与 size。由 ohpcd-artifacts python-load 生成（%s）。\n", generatedAt)
	b.WriteString(`-- 用法：psql -X -v ON_ERROR_STOP=1 -d <平台的库> -f verify.sql
-- 第 2 节的「期望」是这次的数据按设计稿第 8.2 节的七条规则算出来的数。平台的 python_wheels 里在装载以前没有别的行时，
-- 装载以后「适配单元数」应当与「期望」相同；装载以前就有别的行时，两列的差是那些行算出来的数。
-- 第 3 节是「验证通过」与「合计」的参考数（与网站相同的算法，架构会话第 43 条）；网站的实现以平台门户会话的为准。
-- 第 4 节是 python_wheels 的 uploaded_at，第 5 节是 python_wheels 的 size。
\set ON_ERROR_STOP on
SET client_encoding = 'UTF8';
BEGIN READ ONLY;
SET LOCAL standard_conforming_strings = on;

-- 1. 两张表的行数
SELECT 'python_packages 的行数' AS 项目, count(*)::text AS 值 FROM python_packages
UNION ALL SELECT 'python_wheels 的行数', count(*)::text FROM python_wheels;
`)
	// 期望值：按运行时版本列出。
	var expected []string
	for _, rt := range wheel.DefaultRuntimes {
		expected = append(expected, fmt.Sprintf("('%s', %d)", rt, m.UnitsByRuntime[rt]))
	}
	fmt.Fprintf(&b, `
-- 2. 适配单元（已适配）：从 python_wheels 按七条规则算，按运行时版本分
%s,
got AS (SELECT rt, count(*) AS n FROM covered GROUP BY rt)
SELECT got.rt AS 运行时版本, got.n AS 适配单元数, e.n AS 期望
FROM got FULL JOIN (VALUES %s) AS e(rt, n) ON e.rt = got.rt
ORDER BY 1;

%s
SELECT count(*) AS 适配单元数, %d AS 期望 FROM covered;

-- 3. 参考数：「验证通过」（状态清单里无需适配的包，去掉有本平台 wheel 的包；按包名数，不分大小写）与合计
SELECT x.验证通过, x.验证通过 + y.已适配 AS 合计
FROM (SELECT count(DISTINCT lower(trim(ps.name))) AS 验证通过
      FROM python_support ps
      WHERE ps.flag = '否'
        AND NOT EXISTS (SELECT 1 FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
                        WHERE lower(p.name) = lower(trim(ps.name)))) x
CROSS JOIN (%s
            SELECT count(*) AS 已适配 FROM covered) y;

-- 4. python_wheels 的 uploaded_at：这次装入的行里写装载时刻的行数（没有版本标签的推送时间的行）。
--    装载的时刻不早于这次数据的生成时间，所以按生成时间区分；装载以前就在平台的表里的行不在这个数里。
--    「期望」是清单里的 python_wheels_without_push_time：装载结果里「包版本不在 python_packages 里、没有写」的行数是 0 时两列相同。
SELECT count(*) AS 写装载时刻的行数, %d AS 期望 FROM python_wheels WHERE uploaded_at >= '%s'::timestamptz;
--    平台里全部 wheel 行的 uploaded_at 最早、最晚的值。
SELECT min(uploaded_at) AS uploaded_at最早, max(uploaded_at) AS uploaded_at最晚 FROM python_wheels;

-- 5. python_wheels 的 size：大小没有取到的行（size 是 0，表示未知）。
--    「期望」是清单里的 python_wheels_without_size，只算这次装入的行。平台的 python_wheels 里在装载以前就有别的行时，
--    那些行里 size 是 0 的也数在这里面：两列的差是那些行的数目（这个脚本不带台账，分不出哪些行是这次装入的）。
SELECT count(*) AS 大小未知的行数, %d AS 期望 FROM python_wheels WHERE size = 0;
--    这次装入的行以外的核对：有文件大小的行数与大小的合计。
SELECT count(*) AS 有大小的行数, COALESCE(sum(size), 0)::text AS 大小合计 FROM python_wheels WHERE size <> 0;
ROLLBACK;
`, unitsCTE, strings.Join(expected, ", "), unitsCTE, m.Units, unitsCTE, m.WheelsWithoutPushTime, generatedAt, m.WheelsWithoutSize)
	return b.String(), nil
}

// rollbackSQL 生成撤回脚本。
func rollbackSQL(generatedAt string) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 撤回脚本：删掉装载脚本插进 Python 两张表的行（按装载时记的台账）。由 ohpcd-artifacts python-load 生成（%s）。\n", generatedAt)
	// 这一段里的 % 是 PL/pgSQL 报错信息里的占位符，所以不用 fmt。
	b.WriteString(`-- 用法（两个参数都要带；有一个不带或不对时不做任何事）：
--     psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<装载时的台账目录> -f <这个脚本所在的目录>/rollback.sql
--   target=production 是生产的库，target=rehearsal 是演练用的库。
--   只删装载时记进台账的行，先删 python_wheels、后删 python_packages。
--   先核对：台账里的行都还在、包名版本或文件名没有变；没有别的 python_wheels 行指向这次装入的包版本。
--   有一处不对就不撤回（事务整体撤回，报出原因），只读核对以后再决定。
--   台账目录里没有台账文件（这里没有装过载）时不撤回。
--   自增的编号不退回去（表的编号接着往后排，没有影响）。台账文件不删：上一次装载撤回以后，换一个目录装下一次。
\set ON_ERROR_STOP on
SET client_encoding = 'UTF8';
`)
	b.WriteString(paramsBlock(false))
	b.WriteString(strings.NewReplacer("@pkg@", pkgLedger, "@wheel@", wheelLedger).Replace(`
BEGIN;
CREATE TEMP TABLE rb_pkg (id bigint PRIMARY KEY, name text NOT NULL, version text NOT NULL) ON COMMIT DROP;
\copy rb_pkg FROM '@pkg@' CSV HEADER
CREATE TEMP TABLE rb_wheel (id bigint PRIMARY KEY, filename text NOT NULL) ON COMMIT DROP;
\copy rb_wheel FROM '@wheel@' CSV HEADER
DO $rollback$
DECLARE
  gone integer;
  changed integer;
  others integer;
BEGIN
  SELECT count(*) INTO gone FROM rb_pkg r LEFT JOIN python_packages p ON p.id = r.id WHERE p.id IS NULL;
  IF gone > 0 THEN
    RAISE EXCEPTION '台账里记的 python_packages 的行里有 % 行已经不在了，不撤回', gone;
  END IF;
  SELECT count(*) INTO changed FROM rb_pkg r JOIN python_packages p ON p.id = r.id
    WHERE p.name <> r.name OR p.version <> r.version;
  IF changed > 0 THEN
    RAISE EXCEPTION '台账里记的 python_packages 的行里有 % 行的包名或版本已经变了，不撤回', changed;
  END IF;
  SELECT count(*) INTO gone FROM rb_wheel r LEFT JOIN python_wheels w ON w.id = r.id WHERE w.id IS NULL;
  IF gone > 0 THEN
    RAISE EXCEPTION '台账里记的 python_wheels 的行里有 % 行已经不在了，不撤回', gone;
  END IF;
  SELECT count(*) INTO changed FROM rb_wheel r JOIN python_wheels w ON w.id = r.id WHERE w.filename <> r.filename;
  IF changed > 0 THEN
    RAISE EXCEPTION '台账里记的 python_wheels 的行里有 % 行的文件名已经变了，不撤回', changed;
  END IF;
  SELECT count(*) INTO others FROM python_wheels w JOIN rb_pkg r ON r.id = w.package_id
    WHERE w.id NOT IN (SELECT id FROM rb_wheel);
  IF others > 0 THEN
    RAISE EXCEPTION '有 %行 python_wheels 不在这次装载的台账里、却指向这次装载的包版本（装载以后别的程序写入的），不撤回', others;
  END IF;
END
$rollback$;
DELETE FROM python_wheels WHERE id IN (SELECT id FROM rb_wheel);
DELETE FROM python_packages WHERE id IN (SELECT id FROM rb_pkg);
SELECT 'python_wheels：删除' AS 项目, (SELECT count(*) FROM rb_wheel)::text AS 行数
UNION ALL SELECT 'python_packages：删除', (SELECT count(*) FROM rb_pkg)::text;
COMMIT;
`))
	return b.String(), nil
}

// fixtureTSV 写出每个 wheel 文件一行：包名、版本、python_tag、abi_tag、platform_tag、arch、文件名、uploaded_at（版本标签的推送时间，
// 世界时；没有时是空）、size（文件的大小，字节；没有取到时是 0）；制表符分隔、带表头，压缩。
// withSHA 为真时（再次装载）最后一列多一项 sha256：核对脚本逐行核对时要比对它。第一次装载的文件里没有这一列（保持不变）。
func fixtureTSV(wheels []platform.WheelRow, uploaded []any, withSHA bool) ([]byte, error) {
	var text strings.Builder
	text.WriteString("name\tversion\tpython_tag\tabi_tag\tplatform_tag\tarch\tfilename\tuploaded_at\tsize")
	if withSHA {
		text.WriteString("\tsha256")
	}
	text.WriteString("\n")
	for i, w := range wheels {
		for _, s := range []string{w.Name, w.Version, w.PythonTag, w.ABITag, w.PlatformTag, w.Filename} {
			if strings.ContainsAny(s, "\t\n\r") {
				return nil, fmt.Errorf("wheel 文件 %s 的字段里有制表符或换行，不能写成制表符分隔的文件", w.Filename)
			}
		}
		if withSHA && strings.ContainsAny(w.SHA256, "\t\n\r") {
			return nil, fmt.Errorf("wheel 文件 %s 的 sha256 里有制表符或换行，不能写成制表符分隔的文件", w.Filename)
		}
		at := ""
		if tm, ok := uploaded[i].(time.Time); ok {
			at = tm.UTC().Format("2006-01-02T15:04:05Z")
		}
		size := int64(0)
		if w.Known && w.Size > 0 {
			size = w.Size
		}
		text.WriteString(w.Name + "\t" + w.Version + "\t" + w.PythonTag + "\t" + w.ABITag + "\t" + w.PlatformTag + "\taarch64\t" + w.Filename + "\t" + at +
			"\t" + strconv.FormatInt(size, 10))
		if withSHA {
			text.WriteString("\t" + w.SHA256)
		}
		text.WriteString("\n")
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(text.String())); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
