package pyload

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// 这个文件是再次装载（python-reload）用的装载脚本、核对脚本与撤回脚本（架构会话 2026-12-23 的第 54 条、第 56 条、第 57 条）。
// 用在平台的表里已经有数据的时候：只插入平台里没有的行，并在同一次操作里把已有的 wheel 文件行的 uploaded_at、size 与 sha256
// 改成这次数据里的值；撤回时删掉这次插入的行，并把更新过的行改回台账里记的值。三个脚本都要带 -v expect_db=<库名>。
// 装载脚本自己不回显语句的执行回执（输出只有检查运行参数时的信息、出错信息与结果表）；核对脚本每一节没有发现不对时打印一行
// 「第 N 节：通过」（架构会话 2026-12-23 的第 59 条）。

// dbCheckBlock 是三个脚本开头共有的一段：连到的库不是 -v expect_db 给的库时不做任何事，并报出实际连到的库名。
// 变量 ld_db_ok 由前面的 SELECT … \gset 取得。
const dbCheckBlock = `\if :ld_db_ok
\else
  \echo -v expect_db 给的库名：
  \echo :expect_db
  \echo 实际连到的库：
  \echo :ld_db
  DO $params$ BEGIN RAISE EXCEPTION '实际连到的库不是 -v expect_db 给的库。不做任何事。'; END $params$;
\endif
`

// reloadParamsBlock 是再次装载的装载脚本与撤回脚本开头检查运行参数的一段。它放在事务以前，只读。
// -v target、-v ledger_dir、-v expect_db 三个参数都要带，不带时什么都不做。连上以后先核对当前连接的库就是
// -v expect_db 给的名字（架构会话第 56 条：演练时用 target=production 这一支指向演练库，只靠行数相符不能确定连到的就是演练库），
// 不是时不做任何事，并报出实际连到的库名。target 只能是 production 或 rehearsal。台账目录要已经存在（随后转到这里，
// 台账文件按相对的文件名读写；元命令的参数里变量按原样代入，所以台账目录的路径里不能有空格或引号）。
// expectWheels 为真时（装载脚本）还要带 -v expect_wheels=<装载以前 python_wheels 的行数>：由运行的人在装载以前只读地数出来，
// 要是非负整数，并且与表里现在的行数相等；不相等说明装载以前表里有了变化（或者连到的不是要装的那个库），不装。
// 撤回脚本不带它：装载以后行数已经变了。变量在 dollar 引起来的字符串里不代入，所以值先用 SELECT … \gset 取成 psql 的变量，再用 \if 判断。
func reloadParamsBlock(expectWheels bool) string {
	var b strings.Builder
	b.WriteString(`
-- 检查运行参数：-v target（production 或 rehearsal）、-v ledger_dir（台账目录）、-v expect_db（要装进的那个库的名字）`)
	if expectWheels {
		b.WriteString(`、-v expect_wheels（装载以前 python_wheels 的行数）`)
	}
	b.WriteString(`都要带，有一处不对就不做任何事。
\if :{?target}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v target=…（production 或 rehearsal）。不做任何事。'; END $params$;
\endif
\if :{?ledger_dir}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v ledger_dir=<台账目录>。不做任何事。'; END $params$;
\endif
\if :{?expect_db}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v expect_db=<库名>。不做任何事。'; END $params$;
\endif
`)
	if expectWheels {
		b.WriteString(`\if :{?expect_wheels}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v expect_wheels=<装载以前 python_wheels 的行数>。不做任何事。'; END $params$;
\endif
`)
	}
	b.WriteString(`
SELECT (current_database() = :'expect_db') AS ld_db_ok,
       current_database() AS ld_db,
       (:'target' IN ('production', 'rehearsal')) AS ld_target_ok
\gset
`)
	b.WriteString(dbCheckBlock)
	b.WriteString(`
\if :ld_target_ok
\else
  \echo 收到的 -v target 是：
  \echo :target
  DO $params$ BEGIN RAISE EXCEPTION '-v target 只能是 production 或 rehearsal。不做任何事。'; END $params$;
\endif
`)
	if expectWheels {
		b.WriteString(`
SELECT (:'expect_wheels' ~ '^[0-9]+$') AS ld_exp_ok,
       (SELECT count(*) FROM python_wheels) AS ld_wheel_rows
\gset
\if :ld_exp_ok
\else
  \echo 收到的 -v expect_wheels 是：
  \echo :expect_wheels
  DO $params$ BEGIN RAISE EXCEPTION '-v expect_wheels 要是非负整数（装载以前 python_wheels 的行数，装载以前只读地数出来）。不做任何事。'; END $params$;
\endif
SELECT (:'ld_wheel_rows'::bigint = :'expect_wheels'::bigint) AS ld_exp_match
\gset
\if :ld_exp_match
\else
  \echo -v expect_wheels 给的行数（装载以前 python_wheels 的行数）：
  \echo :expect_wheels
  \echo python_wheels 现在的行数：
  \echo :ld_wheel_rows
  DO $params$ BEGIN RAISE EXCEPTION 'python_wheels 现在的行数与 -v expect_wheels 不相同（装载以后表里有了变化，或者连到的不是要装的那个库）。不做任何事。'; END $params$;
\endif
`)
	}
	b.WriteString(`\cd :ledger_dir
`)
	return b.String()
}

// reloadLoadSQL 生成再次装载用的装载脚本。uploaded 与 wheels 一一对应（与 loadSQL 相同）。
// 脚本自己关掉命令回执的回显（开头的 \set QUIET on）：数据写在脚本里，逐批插入临时表的回执（INSERT 0 100）有几百行，
// 结果表在最后；关掉以后只打印检查运行参数时的信息、出错信息与结果表。运行时加不加 -q 输出都一样（架构会话第 59 条）。
func reloadLoadSQL(generatedAt string, pkgs []platform.Row, cols []string, wheels []platform.WheelRow, uploaded []any) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 装载脚本（再次装载）：把 Python 两张表装进平台的数据库，表里已经有数据时用。由 ohpcd-artifacts python-reload 生成（%s）。\n", generatedAt)
	fmt.Fprintf(&b, `-- 用法（四个参数都要带；有一个不带或不对时不做任何事）：
--     psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<台账目录> -v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数> -f <这个脚本所在的目录>/load.sql
--   连接参数由执行的一方给出。
--   target=production 是装进生产的库，target=rehearsal 是演练（装进一个演练用的库）。
--   expect_db 是要装进的那个库的名字：连上以后先核对当前连接的库就是它，不是时不做任何事，并报出实际连到的库名。
--   expect_wheels 是装载以前 python_wheels 的行数，由运行的人在装载以前只读地数出来再填：与表里现在的行数不相等时不装。
--   台账目录要事先建好，运行 psql 的用户要能在里面写文件。一次装载用一个台账目录：目录里已经有台账的行时不装；
--   上一次装载撤回以后换一个目录。
-- 做什么（一个事务，任何一步出错就整体撤回，平台的表不变）：
--   1. python_packages 按包名与版本、python_wheels 按文件名：平台里没有的行插入，已有的行不删。
--   2. 平台里已有的 wheel 文件行里，文件名与这次的数据相同、包的版本也相同的行：uploaded_at 改成这次的数据里版本标签的推送时间，
--      size 改成这次的数据里文件的大小，sha256 改成这次的数据里文件的 sha256。这次的数据里没有推送时间、大小没有取到（0）、
--      或没有 sha256 的那一项不改，保留平台里原来的值。文件名相同、包的版本不同的行不改。
--   3. 包版本不在 python_packages 里的 wheel 文件不写（装载以后它也不在），行数在结果里。
--   4. 把实际插入的行与更新过的行（连同改以前的值）记进 -v ledger_dir 指定的台账目录里的三个台账文件
--      （python_packages.inserted.csv、python_wheels.inserted.csv、python_wheels.updated.csv；撤回脚本 rollback.sql 只动台账里的行），
--      并打印「这一次的结果」。
-- 需要本机的 shell（读台账文件用）：Linux 上都有。
-- 输出：脚本自己不回显每条语句的执行回执（数据写在脚本里，逐批插入临时表的回执有几百行），只打印检查运行参数时的信息、
--      出错信息与最后的结果表。运行时不加 -q 也是这样；加了 -q 输出也不变。
-- 这次的数据：python_packages %d 行，python_wheels %d 行。
`, len(pkgs), len(wheels))
	b.WriteString("\\set ON_ERROR_STOP on\n\\set QUIET on\nSET client_encoding = 'UTF8';\nSET standard_conforming_strings = on;\nSET lock_timeout = '30s';\n")
	b.WriteString(reloadParamsBlock(true))
	fmt.Fprintf(&b, `
BEGIN;

-- 检查台账目录：三个台账文件里有行（上一次装载记下的）就不装——否则这一次会把台账换成它自己记下的行，
-- 上一次装载就撤不回了。
CREATE TEMP TABLE ld_seen_pkg (id bigint, name text, version text) ON COMMIT DROP;
\copy ld_seen_pkg FROM PROGRAM '%s' CSV HEADER
CREATE TEMP TABLE ld_seen_wheel (id bigint, filename text) ON COMMIT DROP;
\copy ld_seen_wheel FROM PROGRAM '%s' CSV HEADER
CREATE TEMP TABLE ld_seen_upd (id bigint, filename text, old_uploaded_at text, old_size text, new_uploaded_at text, new_size text,
                               old_sha256 text, new_sha256 text) ON COMMIT DROP;
\copy ld_seen_upd FROM PROGRAM '%s' CSV HEADER
DO $guard$
BEGIN
  IF (SELECT count(*) FROM ld_seen_pkg) > 0 OR (SELECT count(*) FROM ld_seen_wheel) > 0
     OR (SELECT count(*) FROM ld_seen_upd) > 0 THEN
    RAISE EXCEPTION '台账目录里已经有一次装载记下的行。一次装载用一个目录：换一个目录，或者先用 rollback.sql 撤回上一次装载';
  END IF;
END
$guard$;
DROP TABLE ld_seen_pkg;
DROP TABLE ld_seen_wheel;
DROP TABLE ld_seen_upd;

-- 装载以前两张表的行数（结果里用）。
CREATE TEMP TABLE ld_before ON COMMIT DROP AS
SELECT (SELECT count(*) FROM python_packages)::bigint AS pkgs, (SELECT count(*) FROM python_wheels)::bigint AS wheels;
`, ledgerCommand(pkgLedger, "id,name,version"), ledgerCommand(wheelLedger, "id,filename"),
		ledgerCommand(updLedger, "id,filename,old_uploaded_at,old_size,new_uploaded_at,new_size,old_sha256,new_sha256"))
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
`, pkgInsert)
	// 这一段里的 % 是注释里的字，不用 fmt。
	b.WriteString(`
-- 3. 平台里已有的行里，文件名与这次的数据相同、包的版本也相同的行（这次没有插入的）。
--    new_uploaded_at、new_size、new_sha256 是按规则改成的值：这次的数据里是未知的值时就是平台里原来的值。
CREATE TEMP TABLE ld_match ON COMMIT DROP AS
SELECT w.id, w.filename, w.uploaded_at AS old_uploaded_at, w.size AS old_size, w.sha256 AS old_sha256,
       COALESCE(d.uploaded_at, w.uploaded_at) AS new_uploaded_at,
       CASE WHEN d.size > 0 THEN d.size ELSE w.size END AS new_size,
       CASE WHEN d.sha256 <> '' THEN d.sha256 ELSE w.sha256 END AS new_sha256,
       (d.uploaded_at IS NOT NULL) AS data_has_time,
       (d.size > 0) AS data_has_size,
       (d.sha256 <> '') AS data_has_sha
FROM python_wheels w
JOIN python_packages p ON p.id = w.package_id
JOIN ld_wheels d ON d.filename = w.filename AND d.name = p.name AND d.version = p.version
WHERE NOT EXISTS (SELECT 1 FROM ld_wheel_ids i WHERE i.id = w.id);

-- 4. 平台里已有的行里，文件名与这次的数据相同、包的版本不同的行：不改，只计数。
CREATE TEMP TABLE ld_other ON COMMIT DROP AS
SELECT w.id, w.filename
FROM python_wheels w
JOIN python_packages p ON p.id = w.package_id
JOIN ld_wheels d ON d.filename = w.filename
WHERE (p.name IS DISTINCT FROM d.name OR p.version IS DISTINCT FROM d.version)
  AND NOT EXISTS (SELECT 1 FROM ld_wheel_ids i WHERE i.id = w.id);

-- 5. 第 3 步的行里，uploaded_at、size、sha256 至少一项与改成的值不同的行：改，并把改以前的值记下来。
CREATE TEMP TABLE ld_upd ON COMMIT DROP AS
SELECT id, filename, old_uploaded_at, old_size, new_uploaded_at, new_size, old_sha256, new_sha256
FROM ld_match
WHERE old_uploaded_at IS DISTINCT FROM new_uploaded_at OR old_size <> new_size OR old_sha256 <> new_sha256;

UPDATE python_wheels w
SET uploaded_at = u.new_uploaded_at, size = u.new_size::integer, sha256 = u.new_sha256
FROM ld_upd u
WHERE w.id = u.id;

-- 6. 这一次的结果（行数）。
SELECT * FROM (
  SELECT 'python_packages：装载以前的行' AS 项目, (SELECT pkgs::text FROM ld_before) AS 行数
  UNION ALL SELECT 'python_packages：这次给的行', (SELECT count(*) FROM ld_packages)::text
  UNION ALL SELECT 'python_packages：插入', (SELECT count(*) FROM ld_pkg_ids)::text
  UNION ALL SELECT 'python_packages：平台里已经有、没有动', ((SELECT count(*) FROM ld_packages) - (SELECT count(*) FROM ld_pkg_ids))::text
  UNION ALL SELECT 'python_wheels：装载以前的行', (SELECT wheels::text FROM ld_before)
  UNION ALL SELECT 'python_wheels：这次给的行', (SELECT count(*) FROM ld_wheels)::text
  UNION ALL SELECT 'python_wheels：插入', (SELECT count(*) FROM ld_wheel_ids)::text
  UNION ALL SELECT 'python_wheels：包版本不在 python_packages 里、没有写',
                   (SELECT count(*) FROM ld_wheels w LEFT JOIN python_packages p ON p.name = w.name AND p.version = w.version
                    WHERE p.id IS NULL)::text
  UNION ALL SELECT 'python_wheels：插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻',
                   (SELECT count(*) FROM ld_wheel_ids i JOIN ld_wheels w ON w.filename = i.filename WHERE w.uploaded_at IS NULL)::text
  UNION ALL SELECT 'python_wheels：插入的行里大小没有取到、size 是 0（表示未知）',
                   (SELECT count(*) FROM ld_wheel_ids i JOIN ld_wheels w ON w.filename = i.filename WHERE w.size = 0)::text
  UNION ALL SELECT 'python_wheels：平台里已经有、文件名与包的版本都相同', (SELECT count(*) FROM ld_match)::text
  UNION ALL SELECT 'python_wheels：已有的行里更新了', (SELECT count(*) FROM ld_upd)::text
  UNION ALL SELECT 'python_wheels：已有的行里 uploaded_at 与 size 都改了',
                   (SELECT count(*) FROM ld_upd WHERE old_uploaded_at <> new_uploaded_at AND old_size <> new_size)::text
  UNION ALL SELECT 'python_wheels：已有的行里只改了 uploaded_at',
                   (SELECT count(*) FROM ld_upd WHERE old_uploaded_at <> new_uploaded_at AND old_size = new_size)::text
  UNION ALL SELECT 'python_wheels：已有的行里只改了 size',
                   (SELECT count(*) FROM ld_upd WHERE old_uploaded_at = new_uploaded_at AND old_size <> new_size)::text
  UNION ALL SELECT 'python_wheels：已有的行里只改了 sha256',
                   (SELECT count(*) FROM ld_upd WHERE old_uploaded_at = new_uploaded_at AND old_size = new_size)::text
  UNION ALL SELECT 'python_wheels：已有的行里 sha256 改了', (SELECT count(*) FROM ld_upd WHERE old_sha256 <> new_sha256)::text
  UNION ALL SELECT 'python_wheels：已有的行里这次的数据没有 sha256、sha256 没有改',
                   (SELECT count(*) FROM ld_match WHERE NOT data_has_sha)::text
  UNION ALL SELECT 'python_wheels：已有的行里没有改（这次的数据里是未知的值，或者与平台里的相同）',
                   ((SELECT count(*) FROM ld_match) - (SELECT count(*) FROM ld_upd))::text
  UNION ALL SELECT 'python_wheels：已有的行里这次的数据没有版本标签的推送时间、uploaded_at 没有改',
                   (SELECT count(*) FROM ld_match WHERE NOT data_has_time)::text
  UNION ALL SELECT 'python_wheels：已有的行里这次的数据没有取到大小、size 没有改',
                   (SELECT count(*) FROM ld_match WHERE NOT data_has_size)::text
  UNION ALL SELECT 'python_wheels：文件名相同、包的版本不同、没有改', (SELECT count(*) FROM ld_other)::text
  UNION ALL SELECT 'python_wheels：平台里的行里这次的数据没有给的（没有动）',
                   ((SELECT wheels FROM ld_before) - (SELECT count(*) FROM ld_match) - (SELECT count(*) FROM ld_other))::text
  UNION ALL SELECT 'python_wheels：装载以后的行', (SELECT count(*) FROM python_wheels)::text
) r;

-- 7. 记台账：把实际插入的行写进台账目录里的 python_packages.inserted.csv 与 python_wheels.inserted.csv，
--    把更新过的行连同改以前的值写进 python_wheels.updated.csv（三个台账文件都在 -v ledger_dir 指定的目录里；
--    编号、文件名，改以前的与改成的 uploaded_at、size、sha256；提交以前写，写不成时整个事务撤回，什么都没有装进去）。
`)
	b.WriteString("\\copy ld_pkg_ids TO '" + pkgLedger + "' CSV HEADER\n")
	b.WriteString("\\copy ld_wheel_ids TO '" + wheelLedger + "' CSV HEADER\n")
	b.WriteString("\\copy ld_upd TO '" + updLedger + "' CSV HEADER\n")
	b.WriteString("COMMIT;\n")
	return b.String(), nil
}

// maxListedFiles 是核对脚本第 6 节里每一类不相同的行最多列出的文件名个数（架构会话第 57 条）。
const maxListedFiles = 20

// reloadVerifySQL 生成再次装载用的核对脚本（只读）。六个节：行数、台账里的行都在、适配单元、参考数、uploaded_at、size 与 sha256、逐行核对。
// 逐行核对有不相同的行时报错，并列出文件名（每一类最多 maxListedFiles 个）。台账读进这次连接自己的临时表（PostgreSQL 的只读事务里
// 不能建表，所以临时表在事务以前建，脚本不改平台的表），核对的语句都在后面的一个只读事务里。
// 每一节没有发现不对时用 \echo 打印一行「第 N 节：通过」（架构会话第 59 条）：第 1、2、6 节有不相同的地方时报错，没有这一行；
// 第 3 节到第 5 节只报告数、不设出错条件，打印这一行表示这一节算完了。
func reloadVerifySQL(generatedAt string, m *Manifest) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 核对脚本（只读）：再次装载以后核对行数、台账里的行、适配单元数、uploaded_at、size 与 sha256，并逐行核对。由 ohpcd-artifacts python-reload 生成（%s）。\n", generatedAt)
	b.WriteString(`-- 用法（四个参数都要带；有一个不带或不对时不做任何事）：
--     psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数> -v ledger_dir=<装载时的台账目录> -v data_dir=<这个脚本所在的目录> -f verify.sql
--   连接参数由执行的一方给出。expect_db 与装载时相同：连到的库不是它时不做任何事，并报出实际连到的库名。
-- 第 1 节 行数：装载以前 python_wheels 的行数（-v expect_wheels）加这次插入的行（台账）应当等于现在的行数；不相同时报错。
-- 第 2 节 台账里的行都在：这次插入的行还在、包名版本或文件名没有变；更新过的行还是这次装载写进去的值。有一行不对时报错。
-- 第 3 节 适配单元数：按设计稿第 8.2 节的七条规则从 python_wheels 算出来的数，与这次的数据算出来的「期望」并列。
--    平台的 python_wheels 里有这次的数据没有给的行时，「适配单元数」可以比「期望」多，多出来的是那些行算出来的数。
-- 第 4 节 参考数：「验证通过」与「合计」（与网站相同的算法，架构会话第 43 条；网站的实现以平台门户会话的为准）。
-- 第 5 节 uploaded_at、size 与 sha256 的几个数。
-- 第 6 节 逐行核对：用同目录里的 python-wheels.tsv.gz 比对表里的每一行（包的版本、大小、uploaded_at、sha256、三个标记）。
--    文件名相同、包的版本不同的行和表里有而数据里没有的行只列出数目（装载不改它们），不算不相同的行。
--    有不相同的行时报错，并按类别列出文件名（每一类最多 `)
	b.WriteString(strconv.Itoa(maxListedFiles))
	b.WriteString(` 个）。三个标记装载时不更新，这里只比对、报告。
--    需要本机的 gzip。没有 gzip 时前 5 节照常，这一节不运行，并明确报出「第 6 节没有运行」，脚本以出错结束：
--    核对没有完成，不能算作通过。
-- 每一节没有发现不对时打印一行「第 N 节：通过」。第 1、2、6 节有不相同的地方时报错，没有这一行；第 3 节到第 5 节只报告数、
--    不设出错条件，打印「通过」表示这一节算完了（数在上面的表里，要与期望对照时看表）。没有 gzip 时第 6 节没有这一行。
-- 平台的表一行不改：台账与数据读进这次连接自己的临时表，核对的语句在一个只读事务里。全部核对完时最后一行是「核对完成」。
\set ON_ERROR_STOP on
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
\if :{?expect_db}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v expect_db=<库名>。不做任何事。'; END $params$;
\endif
\if :{?expect_wheels}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v expect_wheels=<装载以前 python_wheels 的行数>。不做任何事。'; END $params$;
\endif
\if :{?ledger_dir}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v ledger_dir=<装载时的台账目录>。不做任何事。'; END $params$;
\endif
\if :{?data_dir}
\else
  DO $params$ BEGIN RAISE EXCEPTION '没有带 -v data_dir=<这个脚本所在的目录>。不做任何事。'; END $params$;
\endif
SELECT (current_database() = :'expect_db') AS ld_db_ok,
       current_database() AS ld_db,
       (:'expect_wheels' ~ '^[0-9]+$') AS ld_exp_ok
\gset
`)
	b.WriteString(dbCheckBlock)
	b.WriteString(`\if :ld_exp_ok
\else
  \echo 收到的 -v expect_wheels 是：
  \echo :expect_wheels
  DO $params$ BEGIN RAISE EXCEPTION '-v expect_wheels 要是非负整数（装载以前 python_wheels 的行数）。不做任何事。'; END $params$;
\endif

-- 台账读进临时表（三个台账文件装载时都写了；有一个读不到时报错）。
\cd :ledger_dir
CREATE TEMP TABLE v_exp (wheels bigint);
INSERT INTO v_exp VALUES (:'expect_wheels'::bigint);
CREATE TEMP TABLE v_pkg (id bigint PRIMARY KEY, name text NOT NULL, version text NOT NULL);
\copy v_pkg FROM '`)
	b.WriteString(pkgLedger)
	b.WriteString(`' CSV HEADER
CREATE TEMP TABLE v_wheel (id bigint PRIMARY KEY, filename text NOT NULL);
\copy v_wheel FROM '`)
	b.WriteString(wheelLedger)
	b.WriteString(`' CSV HEADER
CREATE TEMP TABLE v_upd (id bigint PRIMARY KEY, filename text NOT NULL, old_uploaded_at timestamptz NOT NULL,
                         old_size integer NOT NULL, new_uploaded_at timestamptz NOT NULL, new_size integer NOT NULL,
                         old_sha256 text NOT NULL, new_sha256 text NOT NULL);
\copy v_upd FROM '`)
	b.WriteString(updLedger)
	b.WriteString(`' CSV HEADER

-- 第 6 节要用 gzip 解开 python-wheels.tsv.gz：先看这台机器上有没有 gzip（结果记在变量 ld_gzip_ok 里，第 5 节以后用）。
CREATE TEMP TABLE v_gzip (state text);
\copy v_gzip FROM PROGRAM 'if command -v gzip >/dev/null 2>&1; then echo ok; else echo missing; fi'
SELECT (state = 'ok') AS ld_gzip_ok FROM v_gzip
\gset
CREATE TEMP TABLE v_data (name text, version text, python_tag text, abi_tag text, platform_tag text, arch text,
                          filename text, uploaded_at text, size bigint, sha256 text);
CREATE TEMP TABLE v_diff (kind text NOT NULL, filename text NOT NULL);
CREATE TEMP TABLE v_bad (data_rows bigint, missing bigint, other_version bigint, size_diff bigint,
                         time_diff bigint, sha_diff bigint, tag_diff bigint, extra bigint);

BEGIN READ ONLY;

-- 1. 行数
SELECT 'python_wheels：装载以前的行数（-v expect_wheels）' AS 项目, wheels::text AS 值 FROM v_exp
UNION ALL SELECT 'python_wheels：这次插入的行（台账）', (SELECT count(*) FROM v_wheel)::text
UNION ALL SELECT 'python_wheels：装载以前的行数加这次插入的行数', ((SELECT wheels FROM v_exp) + (SELECT count(*) FROM v_wheel))::text
UNION ALL SELECT 'python_wheels：现在的行数', (SELECT count(*) FROM python_wheels)::text
UNION ALL SELECT 'python_wheels：这次更新的行（台账）', (SELECT count(*) FROM v_upd)::text
UNION ALL SELECT 'python_packages：这次插入的行（台账）', (SELECT count(*) FROM v_pkg)::text
UNION ALL SELECT 'python_packages：现在的行数', (SELECT count(*) FROM python_packages)::text;
`)
	// 这一段里的 % 是 PL/pgSQL 报错信息里的占位符，所以不用 fmt。
	b.WriteString(`DO $verify$
DECLARE
  now_n bigint;
  exp_n bigint;
BEGIN
  SELECT wheels INTO exp_n FROM v_exp;
  exp_n := exp_n + (SELECT count(*) FROM v_wheel);
  SELECT count(*) INTO now_n FROM python_wheels;
  IF now_n <> exp_n THEN
    RAISE EXCEPTION '第 1 节：python_wheels 现在有 % 行，装载以前的行数加这次插入的行数是 % 行，不相同', now_n, exp_n;
  END IF;
END
$verify$;
\echo 第 1 节：通过

-- 2. 台账里的行都在，值没有变
DO $verify$
DECLARE
  bad bigint;
BEGIN
  SELECT count(*) INTO bad FROM v_pkg r LEFT JOIN python_packages p ON p.id = r.id
    WHERE p.id IS NULL OR p.name <> r.name OR p.version <> r.version;
  IF bad > 0 THEN
    RAISE EXCEPTION '第 2 节：这次插入的 python_packages 的行里有 % 行已经不在了，或者包名、版本变了', bad;
  END IF;
  SELECT count(*) INTO bad FROM v_wheel r LEFT JOIN python_wheels w ON w.id = r.id
    WHERE w.id IS NULL OR w.filename <> r.filename;
  IF bad > 0 THEN
    RAISE EXCEPTION '第 2 节：这次插入的 python_wheels 的行里有 % 行已经不在了，或者文件名变了', bad;
  END IF;
  SELECT count(*) INTO bad FROM v_upd r LEFT JOIN python_wheels w ON w.id = r.id
    WHERE w.id IS NULL OR w.filename <> r.filename
       OR w.uploaded_at IS DISTINCT FROM r.new_uploaded_at OR w.size IS DISTINCT FROM r.new_size
       OR w.sha256 <> r.new_sha256;
  IF bad > 0 THEN
    RAISE EXCEPTION '第 2 节：这次更新的 python_wheels 的行里有 % 行已经不在了，或者文件名、uploaded_at、size、sha256 与这次装载写进去的不同', bad;
  END IF;
END
$verify$;
\echo 第 2 节：通过

`)
	// 期望值：按运行时版本列出。
	var expected []string
	for _, rt := range wheel.DefaultRuntimes {
		expected = append(expected, fmt.Sprintf("('%s', %d)", rt, m.UnitsByRuntime[rt]))
	}
	fmt.Fprintf(&b, `-- 3. 适配单元（已适配）：从 python_wheels 按七条规则算，按运行时版本分
%s,
got AS (SELECT rt, count(*) AS n FROM covered GROUP BY rt)
SELECT got.rt AS 运行时版本, got.n AS 适配单元数, e.n AS 期望
FROM got FULL JOIN (VALUES %s) AS e(rt, n) ON e.rt = got.rt
ORDER BY 1;

%s
SELECT count(*) AS 适配单元数, %d AS 期望 FROM covered;
\echo 第 3 节：通过

-- 4. 参考数：「验证通过」（状态清单里无需适配的包，去掉有本平台 wheel 的包；按包名数，不分大小写）与合计
SELECT x.验证通过, x.验证通过 + y.已适配 AS 合计
FROM (SELECT count(DISTINCT lower(trim(ps.name))) AS 验证通过
      FROM python_support ps
      WHERE ps.flag = '否'
        AND NOT EXISTS (SELECT 1 FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
                        WHERE lower(p.name) = lower(trim(ps.name)))) x
CROSS JOIN (%s
            SELECT count(*) AS 已适配 FROM covered) y;
\echo 第 4 节：通过

-- 5. uploaded_at、size 与 sha256：这次插入的行里写装载时刻的行数（没有版本标签的推送时间的行）、大小未知的行数；
--    这次更新的行里的几个数；全部行的合计。装载的时刻不早于这次数据的生成时间，所以按生成时间区分。
SELECT 'python_wheels：这次插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻' AS 项目,
       (SELECT count(*) FROM v_wheel i JOIN python_wheels w ON w.id = i.id WHERE w.uploaded_at >= '%s'::timestamptz)::text AS 值
UNION ALL SELECT 'python_wheels：这次插入的行里大小没有取到、size 是 0（表示未知）',
       (SELECT count(*) FROM v_wheel i JOIN python_wheels w ON w.id = i.id WHERE w.size = 0)::text
UNION ALL SELECT 'python_wheels：这次更新的行里 uploaded_at 与 size 都改了',
       (SELECT count(*) FROM v_upd WHERE old_uploaded_at <> new_uploaded_at AND old_size <> new_size)::text
UNION ALL SELECT 'python_wheels：这次更新的行里只改了 uploaded_at',
       (SELECT count(*) FROM v_upd WHERE old_uploaded_at <> new_uploaded_at AND old_size = new_size)::text
UNION ALL SELECT 'python_wheels：这次更新的行里只改了 size',
       (SELECT count(*) FROM v_upd WHERE old_uploaded_at = new_uploaded_at AND old_size <> new_size)::text
UNION ALL SELECT 'python_wheels：这次更新的行里只改了 sha256',
       (SELECT count(*) FROM v_upd WHERE old_uploaded_at = new_uploaded_at AND old_size = new_size)::text
UNION ALL SELECT 'python_wheels：这次更新的行里 sha256 改了', (SELECT count(*) FROM v_upd WHERE old_sha256 <> new_sha256)::text
UNION ALL SELECT 'python_wheels：全部行里大小未知的行数（size 是 0）', (SELECT count(*) FROM python_wheels WHERE size = 0)::text
UNION ALL SELECT 'python_wheels：全部行里有大小的行数', (SELECT count(*) FROM python_wheels WHERE size <> 0)::text
UNION ALL SELECT 'python_wheels：全部行里大小的合计（字节）', (SELECT COALESCE(sum(size), 0)::text FROM python_wheels)
UNION ALL SELECT 'python_wheels：全部行里 uploaded_at 最早的值', (SELECT min(uploaded_at)::text FROM python_wheels)
UNION ALL SELECT 'python_wheels：全部行里 uploaded_at 最晚的值', (SELECT max(uploaded_at)::text FROM python_wheels);
\echo 第 5 节：通过

`, unitsCTE, strings.Join(expected, ", "), unitsCTE, m.Units, unitsCTE, generatedAt)
	// 这一段里的 % 是 PL/pgSQL 报错信息里的占位符，所以不用 fmt。
	b.WriteString(`-- 6. 逐行核对。这台机器上没有 gzip 时解不开 python-wheels.tsv.gz：明确报出「第 6 节没有运行」，并以出错结束——
--    核对没有完成，不能算作通过（前 5 节的结果有效）。
\if :ld_gzip_ok
\cd :data_dir
\copy v_data FROM PROGRAM 'gzip -dc python-wheels.tsv.gz' CSV DELIMITER E'\t' HEADER
-- 与表里的行不相同（或单列出来）的文件先记进 v_diff（类别、文件名），再从它数出各类的行数。
WITH same AS (
  -- 文件名相同、包的版本也相同的行：大小、uploaded_at、sha256、三个标记只比这些行。
  SELECT d.filename, d.size, d.uploaded_at, d.sha256, d.python_tag, d.abi_tag, d.platform_tag, d.arch,
         w.size AS table_size, w.uploaded_at AS table_uploaded_at, w.sha256 AS table_sha256,
         w.python_tag AS table_python_tag, w.abi_tag AS table_abi_tag, w.platform_tag AS table_platform_tag, w.arch AS table_arch
  FROM v_data d
  JOIN python_wheels w ON w.filename = d.filename
  JOIN python_packages p ON p.id = w.package_id
  WHERE p.name = d.name AND p.version = d.version)
INSERT INTO v_diff
SELECT 'missing', d.filename FROM v_data d WHERE NOT EXISTS (SELECT 1 FROM python_wheels w WHERE w.filename = d.filename)
UNION ALL SELECT 'other_version', d.filename FROM v_data d JOIN python_wheels w ON w.filename = d.filename JOIN python_packages p ON p.id = w.package_id
  WHERE p.name IS DISTINCT FROM d.name OR p.version IS DISTINCT FROM d.version
UNION ALL SELECT 'size', filename FROM same WHERE size > 0 AND size <> table_size
UNION ALL SELECT 'time', filename FROM same WHERE table_uploaded_at <> NULLIF(uploaded_at, '')::timestamptz
UNION ALL SELECT 'sha', filename FROM same WHERE sha256 <> '' AND table_sha256 <> sha256
UNION ALL SELECT 'tag', filename FROM same WHERE table_python_tag <> python_tag OR table_abi_tag <> abi_tag
                            OR table_platform_tag <> platform_tag OR table_arch <> arch;
INSERT INTO v_bad
SELECT (SELECT count(*) FROM v_data),
       (SELECT count(*) FROM v_diff WHERE kind = 'missing'),
       (SELECT count(*) FROM v_diff WHERE kind = 'other_version'),
       (SELECT count(*) FROM v_diff WHERE kind = 'size'),
       (SELECT count(*) FROM v_diff WHERE kind = 'time'),
       (SELECT count(*) FROM v_diff WHERE kind = 'sha'),
       (SELECT count(*) FROM v_diff WHERE kind = 'tag'),
       (SELECT count(*) FROM python_wheels w WHERE NOT EXISTS (SELECT 1 FROM v_data d WHERE d.filename = w.filename));
SELECT '数据里的文件数' AS 项目, data_rows::text AS 值 FROM v_bad
UNION ALL SELECT '数据里有、表里没有的文件', missing::text FROM v_bad
UNION ALL SELECT '包的版本与表里不同的文件（装载不改它们，单列出来）', other_version::text FROM v_bad
UNION ALL SELECT '大小与表里不同的文件（数据里的大小是 0 的不比）', size_diff::text FROM v_bad
UNION ALL SELECT 'uploaded_at 与表里不同的文件（数据里没有推送时间的不比）', time_diff::text FROM v_bad
UNION ALL SELECT 'sha256 与表里不同的文件（数据里没有 sha256 的不比）', sha_diff::text FROM v_bad
UNION ALL SELECT 'python_tag、abi_tag、platform_tag 或 arch 与表里不同的文件', tag_diff::text FROM v_bad
UNION ALL SELECT '表里有、数据里没有的文件（这次的数据没有给的行，装载不改它们）', extra::text FROM v_bad;
`)
	fmt.Fprintf(&b, `-- 有不相同的行（或单列出来的行）时按类别列出文件名，每一类最多 %d 个。
SELECT (SELECT count(*) FROM v_diff) > 0 AS ld_has_diff
\gset
\if :ld_has_diff
SELECT l.label AS 类别, d.filename AS 文件名
FROM (SELECT kind, filename, row_number() OVER (PARTITION BY kind ORDER BY filename) AS rn FROM v_diff) d
JOIN (VALUES (1, 'missing', '数据里有、表里没有的文件'),
             (2, 'other_version', '包的版本与表里不同的文件（装载不改它们，单列出来）'),
             (3, 'size', '大小与表里不同的文件（数据里的大小是 0 的不比）'),
             (4, 'time', 'uploaded_at 与表里不同的文件（数据里没有推送时间的不比）'),
             (5, 'sha', 'sha256 与表里不同的文件（数据里没有 sha256 的不比）'),
             (6, 'tag', 'python_tag、abi_tag、platform_tag 或 arch 与表里不同的文件')) AS l(ord, kind, label) ON l.kind = d.kind
WHERE d.rn <= %d
ORDER BY l.ord, d.filename;
\echo （每一类最多列 %d 个文件名。）
\endif
`, maxListedFiles, maxListedFiles, maxListedFiles)
	// 这一段里的 % 是 PL/pgSQL 报错信息里的占位符，所以不用 fmt。
	b.WriteString(`DO $verify$
DECLARE
  r record;
BEGIN
  SELECT * INTO r FROM v_bad;
  -- 包的版本不同的文件、表里有而数据里没有的文件只列出来（装载不改它们），不算核对不通过。
  IF r.missing > 0 OR r.size_diff > 0 OR r.time_diff > 0 OR r.sha_diff > 0 OR r.tag_diff > 0 THEN
    RAISE EXCEPTION '第 6 节：表里的行与这次的数据有不相同的（数据里有而表里没有 %，大小不同 %，uploaded_at 不同 %，sha256 不同 %，标记不同 %）',
      r.missing, r.size_diff, r.time_diff, r.sha_diff, r.tag_diff;
  END IF;
END
$verify$;
\echo 第 6 节：通过
\else
  \echo 第 6 节没有运行：这台机器上没有 gzip，解不开 python-wheels.tsv.gz。核对没有完成。
  DO $verify$ BEGIN RAISE EXCEPTION '第 6 节没有运行：这台机器上没有 gzip，解不开 python-wheels.tsv.gz。核对没有完成。'; END $verify$;
\endif
SELECT '核对完成' AS 结果;
ROLLBACK;
`)
	return b.String(), nil
}

// reloadRollbackSQL 生成再次装载用的撤回脚本：删掉装载时记进台账的行，并把更新过的行改回台账里记的值。
func reloadRollbackSQL(generatedAt string) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "-- 撤回脚本：再次装载（python-reload）的撤回——删掉装载时记进台账的行，把更新过的行改回台账里记的值。由 ohpcd-artifacts python-reload 生成（%s）。\n", generatedAt)
	b.WriteString(`-- 用法（三个参数都要带；有一个不带或不对时不做任何事）：
--     psql -X -v ON_ERROR_STOP=1 -d <平台的库> -v target=production -v ledger_dir=<装载时的台账目录> -v expect_db=<库名> -f <这个脚本所在的目录>/rollback.sql
--   target=production 是生产的库，target=rehearsal 是演练用的库。expect_db 与装载时相同：连到的库不是它时不做任何事，并报出实际连到的库名。
--   只动台账里的行：先删这次插入的 python_wheels 行，再删这次插入的 python_packages 行，最后把这次更新的 python_wheels 行的
--   uploaded_at、size 与 sha256 改回台账里记的改以前的值。
--   先核对：台账里的行都还在、包名版本或文件名没有变；没有别的 python_wheels 行指向这次装入的包版本；
--   更新过的行现在的值还是这次装载写进去的值。有一处不对就不撤回（事务整体撤回，报出原因），只读核对以后再决定。
--   台账目录里没有台账文件（这里没有装过载）时不撤回。
--   自增的编号不退回去（表的编号接着往后排，没有影响）。台账文件不删：撤回以后换一个目录装下一次。
\set ON_ERROR_STOP on
SET client_encoding = 'UTF8';
`)
	b.WriteString(reloadParamsBlock(false))
	b.WriteString(strings.NewReplacer("@pkg@", pkgLedger, "@wheel@", wheelLedger, "@upd@", updLedger).Replace(`
BEGIN;
CREATE TEMP TABLE rb_pkg (id bigint PRIMARY KEY, name text NOT NULL, version text NOT NULL) ON COMMIT DROP;
\copy rb_pkg FROM '@pkg@' CSV HEADER
CREATE TEMP TABLE rb_wheel (id bigint PRIMARY KEY, filename text NOT NULL) ON COMMIT DROP;
\copy rb_wheel FROM '@wheel@' CSV HEADER
CREATE TEMP TABLE rb_upd (id bigint PRIMARY KEY, filename text NOT NULL, old_uploaded_at timestamptz NOT NULL,
                          old_size integer NOT NULL, new_uploaded_at timestamptz NOT NULL, new_size integer NOT NULL,
                          old_sha256 text NOT NULL, new_sha256 text NOT NULL) ON COMMIT DROP;
\copy rb_upd FROM '@upd@' CSV HEADER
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
  SELECT count(*) INTO gone FROM rb_upd r LEFT JOIN python_wheels w ON w.id = r.id WHERE w.id IS NULL;
  IF gone > 0 THEN
    RAISE EXCEPTION '台账里记的更新过的 python_wheels 的行里有 % 行已经不在了，不撤回', gone;
  END IF;
  SELECT count(*) INTO changed FROM rb_upd r JOIN python_wheels w ON w.id = r.id WHERE w.filename <> r.filename;
  IF changed > 0 THEN
    RAISE EXCEPTION '台账里记的更新过的 python_wheels 的行里有 % 行的文件名已经变了，不撤回', changed;
  END IF;
  SELECT count(*) INTO changed FROM rb_upd r JOIN python_wheels w ON w.id = r.id
    WHERE w.uploaded_at <> r.new_uploaded_at OR w.size <> r.new_size OR w.sha256 <> r.new_sha256;
  IF changed > 0 THEN
    RAISE EXCEPTION '台账里记的更新过的 python_wheels 的行里有 % 行的 uploaded_at、size 或 sha256 在装载以后又变了（别的程序写入的），不撤回', changed;
  END IF;
END
$rollback$;
DELETE FROM python_wheels WHERE id IN (SELECT id FROM rb_wheel);
DELETE FROM python_packages WHERE id IN (SELECT id FROM rb_pkg);
UPDATE python_wheels w SET uploaded_at = r.old_uploaded_at, size = r.old_size, sha256 = r.old_sha256 FROM rb_upd r WHERE w.id = r.id;
SELECT 'python_wheels：删除' AS 项目, (SELECT count(*) FROM rb_wheel)::text AS 行数
UNION ALL SELECT 'python_packages：删除', (SELECT count(*) FROM rb_pkg)::text
UNION ALL SELECT 'python_wheels：改回台账里记的值', (SELECT count(*) FROM rb_upd)::text;
COMMIT;
`))
	return b.String(), nil
}
