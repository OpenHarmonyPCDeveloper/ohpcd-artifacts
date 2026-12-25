package release

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// 下面几个判断用的说明文件是手写的：files 里每个附件一项，只写名字与 SHA-256（判断只读这两项与生成的时间）。
// sha 生成 64 位十六进制的 SHA-256：同一个数重复 32 遍，不同的数互不相同。
func sha(n int) string { return strings.Repeat(fmt.Sprintf("%02x", n), 32) }

// manifestFor 写一份说明文件：files 是「附件的名字 → SHA-256」。
func manifestFor(generatedAt time.Time, files map[string]string) []byte {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var b bytes.Buffer
	fmt.Fprintf(&b, `{"schema_version":1,"tag":"catalog-x","repository":"example-org/example-repo","generated_at":%q,"files":[`,
		generatedAt.UTC().Format(timeFormat))
	for i, name := range names {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"name":%q,"sha256":%q}`, name, files[name])
	}
	b.WriteString("]}\n")
	return b.Bytes()
}

// attachmentsWith 给出全部附件的「名字 → SHA-256」：主数据都是 main，易变数据都是 volatile。
func attachmentsWith(main, volatile string) map[string]string {
	m := map[string]string{}
	for _, a := range Attachments {
		if a.MainData() {
			m[a.Name] = main
		} else {
			m[a.Name] = volatile
		}
	}
	return m
}

var decidedAt = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func TestDecidePublishFirstRelease(t *testing.T) {
	d, err := DecidePublish(nil, manifestFor(decidedAt, attachmentsWith(sha(1), sha(2))), decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publish || len(d.Changed)+len(d.Removed) != 0 || d.Since != 0 {
		t.Fatalf("还没有 Release 时要建第一期：%+v", d)
	}
}

func TestDecidePublishComparesMainDataOnly(t *testing.T) {
	prevAt := decidedAt.Add(-2 * time.Hour)
	previous := manifestFor(prevAt, attachmentsWith(sha(1), sha(2)))
	current := manifestFor(decidedAt, attachmentsWith(sha(1), sha(9)))
	// 主数据相同、易变数据不同：不建。
	d, err := DecidePublish(previous, current, decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if d.Publish || len(d.Changed)+len(d.Removed) != 0 {
		t.Fatalf("只有易变数据不同时不建：%+v", d)
	}
	if d.Since != 2*time.Hour {
		t.Fatalf("Since 应是 2 小时：%v", d.Since)
	}
	if !strings.Contains(d.Reason, "主数据没有变化") || !strings.Contains(d.Reason, "2 小时") {
		t.Fatalf("原因里要写明没有变化与距今多久：%s", d.Reason)
	}
	// 距上一期过了很久也一样：只有主数据有变化才建（2026-12-25 起不再按时间建）。
	d, err = DecidePublish(previous, current, prevAt.Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if d.Publish || len(d.Changed)+len(d.Removed) != 0 || !strings.Contains(d.Reason, "不建 Release") || !strings.Contains(d.Reason, "720 小时") {
		t.Fatalf("主数据没有变化时，距上一期再久也不建：%+v", d)
	}
}

func TestDecidePublishChangedMainData(t *testing.T) {
	prevAt := decidedAt.Add(-30 * time.Minute)
	previous := manifestFor(prevAt, attachmentsWith(sha(1), sha(2)))
	// 一个主数据附件的 SHA-256 不同：建，并列出它。
	changed := attachmentsWith(sha(1), sha(9))
	changed[PlatformDir+"python_packages.jsonl.gz"] = sha(3)
	d, err := DecidePublish(previous, manifestFor(decidedAt, changed), decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publish || !reflect.DeepEqual(d.Changed, []string{PlatformDir + "python_packages.jsonl.gz"}) || len(d.Removed) != 0 {
		t.Fatalf("主数据有一个附件不同时要建：%+v", d)
	}
	// 上一期没有其中一项：算不同。上一期多出来的、这一期不认识的一项不算变化。
	older := attachmentsWith(sha(1), sha(2))
	delete(older, PlatformDir+"python_wheels.jsonl.gz")
	older[PlatformDir+"以后不认识的附件.jsonl.gz"] = sha(7)
	d, err = DecidePublish(manifestFor(prevAt, older), manifestFor(decidedAt, attachmentsWith(sha(1), sha(2))), decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publish || !reflect.DeepEqual(d.Changed, []string{PlatformDir + "python_wheels.jsonl.gz（上一期没有）"}) {
		t.Fatalf("上一期少一项主数据附件时要建：%+v", d)
	}
	// 这一期没有其中一项：算变化。
	this := attachmentsWith(sha(1), sha(2))
	delete(this, PlatformDir+"python_wheels.jsonl.gz")
	d, err = DecidePublish(previous, manifestFor(decidedAt, this), decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publish || !reflect.DeepEqual(d.Removed, []string{PlatformDir + "python_wheels.jsonl.gz"}) ||
		!strings.Contains(d.Reason, "1 个附件这一期没有") {
		t.Fatalf("这一期少一项主数据附件时要建：%+v", d)
	}
	// 上一期里写的 SHA-256 是大写、首尾带空格：与这一期的小写相同。
	upper := attachmentsWith(sha(1), sha(2))
	for name, s := range upper {
		if strings.HasPrefix(name, PlatformDir) && !strings.Contains(name, "volatile") {
			upper[name] = " " + strings.ToUpper(s) + " "
		}
	}
	d, err = DecidePublish(manifestFor(prevAt, upper), manifestFor(decidedAt, attachmentsWith(sha(1), sha(2))), decidedAt)
	if err != nil {
		t.Fatal(err)
	}
	if d.Publish {
		t.Fatalf("SHA-256 只是大小写与空格不同时不算变化：%+v", d)
	}
}

func TestDecidePublishReadErrors(t *testing.T) {
	ok := string(manifestFor(decidedAt, attachmentsWith(sha(1), sha(2))))
	for _, tc := range []struct {
		name, previous, current string
	}{
		{"这一期不是 JSON", "", "{"},
		{"这一期没有生成的时间", "", `{"files":[{"name":"a","sha256":"x"}]}`},
		{"这一期 files 是空的", "", `{"generated_at":"2026-12-23T12:00:00Z","files":[]}`},
		{"上一期不是 JSON", "{", ok},
		{"上一期的时间读不懂", `{"generated_at":"2026-12-23 12:00:00","files":[{"name":"a","sha256":"x"}]}`, ok},
		{"上一期 files 里有重复的名字", `{"generated_at":"2026-12-23T11:00:00Z","files":[{"name":"a","sha256":"x"},{"name":"a","sha256":"y"}]}`,
			ok},
	} {
		_, err := DecidePublish([]byte(tc.previous), []byte(tc.current), decidedAt)
		if err == nil {
			t.Errorf("%s：应报错", tc.name)
			continue
		}
		want := "这一期的说明文件"
		if tc.previous != "" && tc.current == ok {
			want = "上一期的说明文件"
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s：出错时要说明是哪一份说明文件：%v", tc.name, err)
		}
	}
}

// 用 package 真正写出的两份说明文件判断：只改易变数据不建，改了主数据才建。
func TestDecidePublishWithBuiltPackages(t *testing.T) {
	db, _ := newDB(t)
	seed(t, db)
	build := func(at time.Time) *Package {
		t.Helper()
		opts := testOptions()
		opts.GeneratedAt = at
		pk, err := Build(context.Background(), db, opts)
		if err != nil {
			t.Fatal(err)
		}
		return pk
	}
	file := func(pk *Package, name string) []byte {
		t.Helper()
		for _, f := range pk.Attachments {
			if f.Name == name {
				return f.Data
			}
		}
		t.Fatalf("数据包里没有 %s", name)
		return nil
	}
	first := build(generatedAt)
	// 只改拉取次数（易变数据）。
	if _, err := db.Exec(`UPDATE py_packages SET pull_count = pull_count + 100`); err != nil {
		t.Fatal(err)
	}
	second := build(generatedAt.Add(2 * time.Hour))
	if bytes.Equal(file(first, PlatformDir+"python_packages.volatile.jsonl.gz"), file(second, PlatformDir+"python_packages.volatile.jsonl.gz")) {
		t.Fatal("改了拉取次数以后，易变数据的附件应该不同")
	}
	if !bytes.Equal(file(first, PlatformDir+"python_packages.jsonl.gz"), file(second, PlatformDir+"python_packages.jsonl.gz")) {
		t.Fatal("只改易变数据时，主数据的附件不应该变")
	}
	d, err := DecidePublish(first.Manifest, second.Manifest, generatedAt.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if d.Publish || d.Since != 3*time.Hour {
		t.Fatalf("只有易变数据变了：不建（%s）", d.Reason)
	}
	// 距上一期过了 8 小时：易变数据变了也不建。
	d, err = DecidePublish(first.Manifest, second.Manifest, generatedAt.Add(8*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if d.Publish {
		t.Fatalf("只有易变数据变了，距上一期过了 8 小时也不建：%s", d.Reason)
	}
	// 改一个包的说明（主数据）。
	if _, err := db.Exec(`UPDATE py_packages SET summary = '改了' WHERE name = 'numpy'`); err != nil {
		t.Fatal(err)
	}
	third := build(generatedAt.Add(2 * time.Hour))
	d, err = DecidePublish(second.Manifest, third.Manifest, generatedAt.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Publish || !reflect.DeepEqual(d.Changed, []string{PlatformDir + "python_packages.jsonl.gz"}) {
		t.Fatalf("主数据变了要建，并列出变了的附件：%+v", d)
	}
}

func releaseAt(tag string, published time.Time) ReleaseInfo {
	return ReleaseInfo{Tag: tag, PublishedAt: published}
}

func TestDecidePrune(t *testing.T) {
	now := decidedAt
	day := 24 * time.Hour
	releases := []ReleaseInfo{
		releaseAt("catalog-20261223-0900", now.Add(-3*time.Hour)),
		releaseAt("catalog-20261223-0300", now.Add(-9*time.Hour)),
		releaseAt("catalog-20261216-1200", now.Add(-7*day)),
		releaseAt("catalog-20261209-1200", now.Add(-14*day)), // 刚好 14 天：保留
		releaseAt("catalog-20261209-1100", now.Add(-14*day-time.Hour)),
		releaseAt("catalog-20261101-0000", now.Add(-22*day)),
		releaseAt("v0.1.0", now.Add(-30*day)),                    // 不是流水线建的标签
		{Tag: "catalog-20261101-1200", Draft: true},              // 草稿不在这里
		{Tag: "catalog-20261101-1300", PublishedAt: time.Time{}}, // 没有发布时间的不算
	}
	d := DecidePrune(releases, now, DefaultReleaseMaxAge)
	if want := []string{"catalog-20261101-0000", "catalog-20261209-1100"}; !reflect.DeepEqual(d.Delete, want) {
		t.Fatalf("要删除的应是 %v，得到 %v", want, d.Delete)
	}
	if len(d.Kept) != 0 {
		t.Fatalf("超过保留期的最新两期不该出现在这里：%v", d.Kept)
	}
	// 流水线停了很久以后再发布：上一期虽然超过保留期也不删，更早的删。
	releases = []ReleaseInfo{
		releaseAt("catalog-20261223-0900", now.Add(-time.Hour)),
		releaseAt("catalog-20261120-0900", now.Add(-33*day)),
		releaseAt("catalog-20261110-0900", now.Add(-43*day)),
		releaseAt("catalog-20261101-0900", now.Add(-52*day)),
	}
	d = DecidePrune(releases, now, DefaultReleaseMaxAge)
	if want := []string{"catalog-20261101-0900", "catalog-20261110-0900"}; !reflect.DeepEqual(d.Delete, want) {
		t.Fatalf("要删除的应是 %v，得到 %v", want, d.Delete)
	}
	if want := []string{"catalog-20261120-0900"}; !reflect.DeepEqual(d.Kept, want) {
		t.Fatalf("因是上一期而留下的应是 %v，得到 %v", want, d.Kept)
	}
	// 只有一期时什么都不删；两期且上一期超过保留期时不删，只把它列在留下的里。
	for _, n := range []int{0, 1} {
		if d := DecidePrune(releases[:n], now, DefaultReleaseMaxAge); len(d.Delete)+len(d.Kept) != 0 {
			t.Errorf("只有 %d 期时不该有要删除或留下的：%+v", n, d)
		}
	}
	if d := DecidePrune(releases[:2], now, DefaultReleaseMaxAge); len(d.Delete) != 0 || !reflect.DeepEqual(d.Kept, []string{"catalog-20261120-0900"}) {
		t.Errorf("只有两期时不删，上一期列在留下的里：%+v", d)
	}
	// 按发布时间从新到旧排，不按清单里的顺序；发布时间相同的按标签从新到旧。
	unordered := []ReleaseInfo{
		releaseAt("catalog-20261101-0000", now.Add(-40*day)),
		releaseAt("catalog-20261223-0900", now.Add(-time.Hour)),
		releaseAt("catalog-20261222-0900", now.Add(-25*day)),
		releaseAt("catalog-20261221-0900", now.Add(-25*day)),
	}
	d = DecidePrune(unordered, now, DefaultReleaseMaxAge)
	if want := []string{"catalog-20261101-0000", "catalog-20261221-0900"}; !reflect.DeepEqual(d.Delete, want) {
		t.Fatalf("要删除的应是 %v（从早到晚），得到 %v", want, d.Delete)
	}
	if want := []string{"catalog-20261222-0900"}; !reflect.DeepEqual(d.Kept, want) {
		t.Fatalf("因是上一期而留下的应是 %v，得到 %v", want, d.Kept)
	}
}

func TestStaleDraftsAndPreviousRelease(t *testing.T) {
	releases := []ReleaseInfo{
		releaseAt("catalog-20261223-0900", decidedAt.Add(-time.Hour)),
		{Tag: "catalog-20261223-1000", Draft: true},
		{Tag: "catalog-20261222-2359", Draft: true},
		{Tag: "v0.2.0", Draft: true},
		releaseAt("v0.1.0", decidedAt.Add(-2*time.Hour)),
	}
	if want := []string{"catalog-20261223-1000", "catalog-20261222-2359"}; !reflect.DeepEqual(StaleDrafts(releases), want) {
		t.Fatalf("草稿应是 %v，得到 %v", want, StaleDrafts(releases))
	}
	tag, ok := PreviousRelease(releases)
	if !ok || tag != "catalog-20261223-0900" {
		t.Fatalf("上一期应是 catalog-20261223-0900，得到 %q（%v）", tag, ok)
	}
	if _, ok := PreviousRelease([]ReleaseInfo{{Tag: "v0.1.0", PublishedAt: decidedAt}, {Tag: "catalog-20261223-1000", Draft: true}}); ok {
		t.Fatal("只有别的标签与草稿时没有上一期")
	}
	if _, ok := PreviousRelease(nil); ok {
		t.Fatal("没有 Release 时没有上一期")
	}
}

func TestParseReleaseList(t *testing.T) {
	// gh release list --json tagName,isDraft,publishedAt 的输出：草稿的 publishedAt 是 null（也可能是空字符串）。
	data := `[{"isDraft":false,"publishedAt":"2026-12-23T09:30:00Z","tagName":"catalog-20261223-0930"},
		{"isDraft":true,"publishedAt":null,"tagName":"catalog-20261223-1000"},
		{"isDraft":true,"publishedAt":"","tagName":"catalog-20261223-1001"}]`
	list, err := ParseReleaseList([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Tag != "catalog-20261223-0930" || list[0].Draft || list[0].PublishedAt.Hour() != 9 ||
		!list[1].Draft || !list[1].PublishedAt.IsZero() || !list[2].Draft {
		t.Fatalf("读出的清单不对：%+v", list)
	}
	// 带小数秒的时间也认；空的清单也是合法的。
	for _, ok := range []string{`[{"tagName":"a","isDraft":false,"publishedAt":"2026-12-23T09:30:00.123Z"}]`, `[]`} {
		if _, err := ParseReleaseList([]byte(ok)); err != nil {
			t.Errorf("应能读：%s（%v）", ok, err)
		}
	}
	for _, bad := range []string{
		`{"tagName":"a"}`,
		`[{"isDraft":false,"publishedAt":"2026-12-23","tagName":"a"}]`,
		`[{"isDraft":false,"publishedAt":"2026-12-23T09:30:00Z","tagName":""}]`,
	} {
		if _, err := ParseReleaseList([]byte(bad)); err == nil {
			t.Errorf("应报错：%s", bad)
		}
	}
}

func TestRoundDuration(t *testing.T) {
	for in, want := range map[time.Duration]string{
		30 * time.Second:    "不足 1 分钟",
		5 * time.Minute:     "5 分钟",
		2 * time.Hour:       "2 小时",
		90 * time.Minute:    "1 小时 30 分钟",
		14 * 24 * time.Hour: "336 小时",
		24 * time.Hour:      "24 小时",
	} {
		if got := roundDuration(in); got != want {
			t.Errorf("%v：%s，应是 %s", in, got, want)
		}
	}
}

// 附件在 Release 里的名字互不相同，也不与说明文件、校验文件相同（RestoreLayout 按它找文件）。
func TestAttachmentAssetNamesAreUnique(t *testing.T) {
	seen := map[string]string{ManifestName: ManifestName, SumsName: SumsName}
	for _, a := range Attachments {
		asset := AssetName(a.Name)
		if other, dup := seen[asset]; dup {
			t.Errorf("%s 与 %s 在 Release 里的名字相同（%s）", a.Name, other, asset)
		}
		seen[asset] = a.Name
	}
	if len(Attachments) != 13 {
		t.Errorf("附件应有 13 个，现在是 %d 个", len(Attachments))
	}
}

func builtPackage(t *testing.T) *Package {
	t.Helper()
	db, _ := newDB(t)
	seed(t, db)
	pk, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	return pk
}

// writeFlat 把数据包按从 Release 下载下来的样子写一份：每个文件用它在 Release 里的名字，都放在一层。
func writeFlat(t *testing.T, pk *Package, dir string) {
	t.Helper()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, AssetName(name)), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range pk.Attachments {
		write(f.Name, f.Data)
	}
	write(ManifestName, pk.Manifest)
	write(SumsName, pk.Sums)
}

func TestRestoreLayout(t *testing.T) {
	pk := builtPackage(t)
	flat := filepath.Join(t.TempDir(), "downloaded")
	if err := os.Mkdir(flat, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFlat(t, pk, flat)
	moved, err := RestoreLayout(flat)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != len(Attachments) {
		t.Fatalf("应放回 %d 个附件，得到 %d 个：%v", len(Attachments), len(moved), moved)
	}
	// 放回以后每个文件与 package 写出的一样，核对通过。
	r := Check(flat, CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository})
	if !r.Passed() {
		t.Fatalf("放回以后核对应通过：%v", r.Problems)
	}
	for _, f := range pk.Attachments {
		b, err := os.ReadFile(filepath.Join(flat, filepath.FromSlash(f.Name)))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(b, f.Data) {
			t.Errorf("%s 放回以后与原来的不同", f.Name)
		}
	}
}

func TestRestoreLayoutRefusesUnexpectedFiles(t *testing.T) {
	pk := builtPackage(t)
	for _, tc := range []struct {
		name   string
		change func(flat string) error
	}{
		{"多出来一个文件", func(flat string) error {
			return os.WriteFile(filepath.Join(flat, "多出来的.txt"), []byte("x"), 0o644)
		}},
		{"少了一个文件", func(flat string) error { return os.Remove(filepath.Join(flat, "python_wheels.jsonl.gz")) }},
		{"多出来一个目录", func(flat string) error { return os.Mkdir(filepath.Join(flat, "platform"), 0o755) }},
		{"说明文件读不了", func(flat string) error { return os.Remove(filepath.Join(flat, ManifestName)) }},
	} {
		flat := filepath.Join(t.TempDir(), "downloaded")
		if err := os.Mkdir(flat, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFlat(t, pk, flat)
		if err := tc.change(flat); err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreLayout(flat); err == nil {
			t.Errorf("%s：应报错", tc.name)
		}
		// 报错时不挪动任何文件。
		if _, err := os.Stat(filepath.Join(flat, "python_support.jsonl.gz")); err != nil {
			t.Errorf("%s：报错时不应挪动文件", tc.name)
		}
	}
	// 两个附件在 Release 里的名字相同。
	dir := t.TempDir()
	manifest := `{"generated_at":"2026-12-23T12:00:00Z","files":[{"name":"platform/a.jsonl.gz","sha256":"x"},{"name":"a.jsonl.gz","sha256":"y"}]}`
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreLayout(dir); err == nil || !strings.Contains(err.Error(), "名字相同") {
		t.Fatalf("两个附件在 Release 里的名字相同时应报错：%v", err)
	}
}

// fakeGH 是 release.sh 用的假 gh：只认它用到的几条命令，把每条命令的参数记进 $GH_FAKE_LOG（一行一条）。
// Release 的状态放在 $GH_FAKE_STATE 下：每个 Release 一个目录，名字是标签，里面是附件与一项 meta（draft，或者 published 加发布的时间）。
// 设了 $GH_FAKE_CORRUPT 时，上传名字与它相同的附件时把内容换掉（模拟传到一半中断）；
// 设了 $GH_FAKE_FAIL_DELETE 时，删除这个标签的 Release 失败。
// view 问 isDraft 时（--json isDraft --jq .isDraft）按草稿与否回答 true、false；download 可以带几个 --pattern。
const fakeGH = `#!/usr/bin/env bash
set -euo pipefail
[ "$1" = release ] || { echo "假的 gh 只认识 release，不认识：$1" >&2; exit 2; }
sub=$2
shift 2
echo "$sub $*" >> "$GH_FAKE_LOG"
pos=()
out=""
pats=()
json=""
while [ $# -gt 0 ]; do
	case $1 in
		--dir) out=$2; shift 2 ;;
		--pattern) pats+=("$2"); shift 2 ;;
		--json) json=$2; shift 2 ;;
		--repo|--limit|--target|--title|--notes-file) shift 2 ;;
		--*) shift ;;
		*) pos+=("$1"); shift ;;
	esac
done
d="$GH_FAKE_STATE"
case $sub in
	list)
		first=1
		printf '['
		for r in "$d"/*/; do
			r=${r%/}
			[ -f "$r/meta" ] || continue
			[ $first -eq 1 ] || printf ','
			first=0
			if [ "$(cat "$r/meta")" = draft ]; then
				printf '{"isDraft":true,"publishedAt":null,"tagName":"%s"}' "${r##*/}"
			else
				printf '{"isDraft":false,"publishedAt":"%s","tagName":"%s"}' "$(cut -d' ' -f2 "$r/meta")" "${r##*/}"
			fi
		done
		printf ']\n'
		;;
	create)
		r="$d/${pos[0]}"
		mkdir "$r"
		for f in "${pos[@]:1}"; do
			cp "$f" "$r/$(basename "$f")"
		done
		[ -z "${GH_FAKE_CORRUPT:-}" ] || printf '残缺' > "$r/$GH_FAKE_CORRUPT"
		echo draft > "$r/meta"
		;;
	download)
		r="$d/${pos[0]}"
		for f in "$r"/*; do
			name="$(basename "$f")"
			[ "$name" = meta ] && continue
			if [ ${#pats[@]} -gt 0 ]; then
				keep=0
				for pat in "${pats[@]}"; do
					[[ $name == $pat ]] && keep=1
				done
				[ $keep -eq 1 ] || continue
			fi
			cp "$f" "$out/$name"
		done
		;;
	edit)
		echo "published $(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$d/${pos[0]}/meta"
		;;
	delete)
		[ "${GH_FAKE_FAIL_DELETE:-}" != "${pos[0]}" ] || { echo "删除失败（假的 gh）" >&2; exit 1; }
		rm -rf "$d/${pos[0]}"
		;;
	view)
		[ -f "$d/${pos[0]}/meta" ] || exit 1
		# 问 isDraft 时按假的 gh --jq 的写法直接回答 true 或 false；别的只回答标签。
		if [ "$json" = isDraft ]; then
			[ "$(cat "$d/${pos[0]}/meta")" = draft ] && echo true || echo false
		else
			printf '{"tagName":"%s"}\n' "${pos[0]}"
		fi
		;;
	*) echo "假的 gh 不认识：$sub" >&2; exit 2 ;;
esac
`

// fakeDate 是假的 date：时间取环境变量 FAKE_NOW（从 1970-01-01 起的秒数），只认「date -u +<格式>」。
// 工作流用 date 算这一期的标签（写到分钟）；测试里几轮连着跑会落在同一分钟，所以让每一轮有自己的时间。
const fakeDate = `#!/usr/bin/env bash
set -euo pipefail
fmt="${@: -1}"
[ "${fmt#+}" != "$fmt" ] || { echo "假的 date 只认识 +<格式>" >&2; exit 2; }
fmt=${fmt#+}
prefix=""
if [[ $fmt == catalog-* ]]; then
	prefix="catalog-"
	fmt=${fmt#catalog-}
fi
printf -v out "%($fmt)T" "$FAKE_NOW"
echo "$prefix$out"
`

// repoRoot 是组件仓库的根目录：这个包在 internal/release 下。
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("查不到这个文件的位置")
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

// gitShell 给出跑 release.sh 要用的 bash 与要加进 PATH 的目录。Windows 上用 Git 自带的 bash（从 git 的安装位置找），
// 别的可能落到别的 bash 上；没有 bash 时跳过测试。
func gitShell(t *testing.T) (string, string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		bash, err := exec.LookPath("bash")
		if err != nil {
			t.Skip("没有 bash")
		}
		return bash, ""
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("没有 git")
	}
	out, err := exec.Command(git, "--exec-path").Output()
	if err != nil {
		t.Skip("查不到 git 的安装位置")
	}
	root := filepath.Join(strings.TrimSpace(string(out)), "..", "..", "..")
	// 用 Git 自带的 bash 本身（usr\bin\bash.exe），不用外层的启动程序（bin\bash.exe）：外层的那一个启动时会把 Git 自己的
	// /mingw64/bin 与 /usr/bin 加到 PATH 的最前面，测试放在 PATH 前面的程序（假的 gh、假的 date）就不起作用了。
	bash := filepath.Join(root, "usr", "bin", "bash.exe")
	usrBin := filepath.Join(root, "usr", "bin")
	if _, err := os.Stat(bash); err != nil {
		t.Skip("没有 Git Bash")
	}
	return bash, usrBin
}

// bashPath 把给 bash 用的 PATH 写成 bash 自己的写法：前面的目录参数在前，然后是现在的 PATH。
// Windows 上每个目录写成「/c/目录」、分隔符写成冒号。
func bashPath(dirs ...string) string {
	entries := append([]string{}, dirs...)
	entries = append(entries, filepath.SplitList(os.Getenv("PATH"))...)
	var out []string
	for _, e := range entries {
		if runtime.GOOS == "windows" && len(e) >= 3 && e[1] == ':' && (e[2] == '\\' || e[2] == '/') {
			e = "/" + strings.ToLower(e[:1]) + filepath.ToSlash(e[2:])
		}
		if e != "" {
			out = append(out, e)
		}
	}
	return strings.Join(out, ":")
}

func TestReleaseScript(t *testing.T) {
	bash, usrBin := gitShell(t)
	root := repoRoot(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go"+exeSuffix())
	check := filepath.Join(t.TempDir(), "contractcheck"+exeSuffix())
	build := exec.Command(goBin, "build", "-o", check, "./cmd/contractcheck")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("编 contractcheck 出错：%v\n%s", err, out)
	}
	script := filepath.Join(root, ".github", "publish", "release.sh")
	if b, err := os.ReadFile(script); err != nil {
		t.Fatal(err)
	} else if bytes.Contains(b, []byte("\r\n")) {
		t.Fatalf("%s 里有回车符（要写成 LF）", script)
	}
	pk := builtPackage(t)
	// current 是这一次运行上传的数据包：一般是不带状态附件的那一个，带状态附件的情形（第六种）换成另一个。
	current := pk
	opts := testOptions()
	target := strings.Repeat("ab", 20)

	type existing struct {
		tag   string
		age   time.Duration // 发布于多久以前
		draft bool
	}
	type result struct {
		code      int
		output    string
		calls     []string
		remaining []string // 仓库里还留着的 Release：标签加它们的状态
	}
	// run 用假的 gh 把 release.sh 跑一遍；prior 是仓库里已有的 Release。
	run := func(env map[string]string, prior []existing) result {
		t.Helper()
		work := t.TempDir()
		pkg := filepath.Join(work, "package")
		if err := current.Write(pkg); err != nil {
			t.Fatal(err)
		}
		state := filepath.Join(work, "state")
		if err := os.Mkdir(state, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, e := range prior {
			r := filepath.Join(state, e.tag)
			if err := os.Mkdir(r, 0o755); err != nil {
				t.Fatal(err)
			}
			meta := "published " + time.Now().UTC().Add(-e.age).Format(time.RFC3339)
			if e.draft {
				meta = "draft"
			}
			if err := os.WriteFile(filepath.Join(r, "meta"), []byte(meta), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		notes := filepath.Join(work, "notes.md")
		if err := os.WriteFile(notes, []byte("正文\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(work, "bin")
		if err := os.Mkdir(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
			t.Fatal(err)
		}
		log := filepath.Join(work, "gh.log")
		// Windows 上给 bash 的路径一律用斜杠。
		slash := func(p string) string { return filepath.ToSlash(p) }
		args := []string{slash(script), slash(pkg), opts.Tag, opts.Repository, slash(check), slash(notes), target}
		cmd := exec.Command(bash, args...)
		cmd.Env = append(os.Environ(), "GH_TOKEN=x", "GH_FAKE_LOG="+log, "GH_FAKE_STATE="+slash(state), "PATH="+bashPath(bin, "", usrBin))
		for k, v := range env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		out, err := cmd.CombinedOutput()
		res := result{output: string(out)}
		if err != nil {
			ee, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatal(err)
			}
			res.code = ee.ExitCode()
		}
		if b, err := os.ReadFile(log); err == nil {
			res.calls = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		}
		ents, _ := os.ReadDir(state)
		for _, e := range ents {
			meta, _ := os.ReadFile(filepath.Join(state, e.Name(), "meta"))
			state := "已发布"
			if strings.HasPrefix(string(meta), "draft") {
				state = "草稿"
			}
			res.remaining = append(res.remaining, e.Name()+"（"+state+"）")
		}
		sort.Strings(res.remaining)
		return res
	}
	called := func(r result, sub string) []string {
		var out []string
		for _, c := range r.calls {
			if strings.HasPrefix(c, sub+" ") {
				out = append(out, c)
			}
		}
		return out
	}
	day := 24 * time.Hour

	// 一、仓库里还没有 Release：建草稿、下载回来核对、发布；没有旧的可删。
	r := run(nil, nil)
	if r.code != 0 {
		t.Fatalf("应成功，退出码 %d：\n%s\n%s", r.code, r.output, r.calls)
	}
	if want := []string{"list", "view", "create", "download", "edit", "list"}; !reflect.DeepEqual(commandNames(r), want) {
		t.Fatalf("调用 gh 的次序应是 %v，得到 %v", want, commandNames(r))
	}
	if !strings.Contains(r.output, "已发布："+opts.Tag) {
		t.Errorf("输出里要写明已发布：\n%s", r.output)
	}
	if !reflect.DeepEqual(r.remaining, []string{opts.Tag + "（已发布）"}) {
		t.Errorf("仓库里应只有这一期，且已发布：%v", r.remaining)
	}
	if c := called(r, "create"); len(c) != 1 || !strings.Contains(c[0], "--draft --target "+target+" --title "+opts.Tag) ||
		!strings.Contains(c[0], "/release.json ") || !strings.Contains(c[0], "/SHA256SUMS ") || strings.Count(c[0], "platform/") != 13 {
		t.Errorf("建草稿的命令不对：%v", c)
	}
	if c := called(r, "edit"); len(c) != 1 || !strings.Contains(c[0], "--draft=false --latest") {
		t.Errorf("发布的命令不对：%v", c)
	}

	// 二、仓库里有上一次留下的草稿、保留期以内的与以前的两期、别的标签的 Release：
	// 草稿与保留期以前的删掉，别的标签与保留期以内的不动。
	old := []existing{
		{"catalog-20261222-2359", 0, true},
		{"catalog-20261220-0000", 3 * day, false},
		{"catalog-20261101-0000", 30 * day, false},
		{"v0.1.0", 300 * day, false},
		{"v0.2.0", 0, true},
	}
	r = run(nil, old)
	if r.code != 0 {
		t.Fatalf("应成功，退出码 %d：\n%s\n%s", r.code, r.output, r.calls)
	}
	if want := []string{"list", "delete", "view", "create", "download", "edit", "list", "delete"}; !reflect.DeepEqual(commandNames(r), want) {
		t.Fatalf("调用 gh 的次序应是 %v，得到 %v", want, commandNames(r))
	}
	if d := called(r, "delete"); len(d) != 2 ||
		!strings.HasPrefix(d[0], "delete catalog-20261222-2359 ") || strings.Contains(d[0], "--cleanup-tag") ||
		!strings.HasPrefix(d[1], "delete catalog-20261101-0000 ") || !strings.Contains(d[1], "--cleanup-tag") {
		t.Errorf("删除的命令不对（草稿不带 --cleanup-tag，旧的带）：%v", d)
	}
	if want := []string{"catalog-20261220-0000（已发布）", "catalog-20261223-0930（已发布）", "v0.1.0（已发布）", "v0.2.0（草稿）"}; !reflect.DeepEqual(r.remaining, want) {
		t.Errorf("仓库里留下的 Release 应是 %v，得到 %v", want, r.remaining)
	}

	// 三、传上去的附件与原来的不同：核对不过，不发布，草稿留着。
	r = run(map[string]string{"GH_FAKE_CORRUPT": "python_wheels.jsonl.gz"}, nil)
	if r.code != 1 || !strings.Contains(r.output, "没有发布") {
		t.Errorf("核对不过时应以 1 退出并写明没有发布：退出码 %d\n%s", r.code, r.output)
	}
	if want := []string{"list", "view", "create", "download"}; !reflect.DeepEqual(commandNames(r), want) {
		t.Errorf("核对不过时不应发布、不应删旧的：%v", r.calls)
	}
	if !reflect.DeepEqual(r.remaining, []string{opts.Tag + "（草稿）"}) {
		t.Errorf("核对不过时草稿应留着：%v", r.remaining)
	}

	// 三之二、仓库里已经有一个标签相同的 Release（标签只写到分钟，同一分钟里又发布一期）：停下，不建、不删。
	r = run(nil, []existing{{opts.Tag, time.Minute, false}})
	if r.code != 1 || !strings.Contains(r.output, "已经有一个标签是 "+opts.Tag+" 的 Release") {
		t.Errorf("标签已经用过时应以 1 退出并写明原因：退出码 %d\n%s", r.code, r.output)
	}
	if want := []string{"list", "view"}; !reflect.DeepEqual(commandNames(r), want) {
		t.Errorf("标签已经用过时不应再建、不应删旧的：%v", r.calls)
	}
	if !reflect.DeepEqual(r.remaining, []string{opts.Tag + "（已发布）"}) {
		t.Errorf("标签已经用过时原来那一期应原样留着：%v", r.remaining)
	}

	// 四、删旧的 Release 失败：不影响这一次发布。
	r = run(map[string]string{"GH_FAKE_FAIL_DELETE": "catalog-20261101-0000"}, old)
	if r.code != 0 || !strings.Contains(r.output, "已发布：") || !strings.Contains(r.output, "删除旧的 Release 失败：catalog-20261101-0000") {
		t.Errorf("删旧的失败时仍应发布并以 0 退出：退出码 %d\n%s", r.code, r.output)
	}

	// 五、参数不对、没有令牌：不调用 gh。
	if r := run(map[string]string{"GH_TOKEN": ""}, nil); r.code != 1 || len(r.calls) != 0 {
		t.Errorf("没有 GH_TOKEN 时应以 1 退出、不调用 gh：退出码 %d\n%s\n%v", r.code, r.output, r.calls)
	}

	// 六、数据包里带有状态附件：建草稿时一起上传；下载回来核对通过（它不列进校验文件，按说明文件里 state 一项核对）。
	current = builtWithState(t)
	defer func() { current = pk }()
	r = run(nil, nil)
	if r.code != 0 || !strings.Contains(r.output, "已发布："+opts.Tag) {
		t.Errorf("带状态附件时应成功发布：退出码 %d\n%s", r.code, r.output)
	}
	if c := called(r, "create"); len(c) != 1 || !strings.HasSuffix(c[0], "/state.tar.gz") {
		t.Errorf("建草稿的命令里应有状态附件：%v", c)
	}
	if !reflect.DeepEqual(r.remaining, []string{opts.Tag + "（已发布）"}) {
		t.Errorf("仓库里应只有这一期，且已发布：%v", r.remaining)
	}
}

// commandNames 给出 gh 被调用的子命令的次序（每条记录的第一个词）。
func commandNames(r struct {
	code      int
	output    string
	calls     []string
	remaining []string
}) []string {
	var names []string
	for _, c := range r.calls {
		names = append(names, strings.Fields(c)[0])
	}
	return names
}

// 把 JSON 里的时间再读一遍，确认 ParseReleaseList 读的格式与 gh 写出的一样（gh 把时间写成 RFC 3339）。
func TestGHTimeFormat(t *testing.T) {
	var doc struct {
		PublishedAt *time.Time `json:"publishedAt"`
	}
	if err := json.Unmarshal([]byte(`{"publishedAt":"2026-12-23T09:30:00.123456789Z"}`), &doc); err != nil || doc.PublishedAt.IsZero() {
		t.Fatalf("读不出时间：%v", err)
	}
	if _, err := ParseReleaseList([]byte(fmt.Sprintf(`[{"tagName":"a","isDraft":false,"publishedAt":%q}]`, doc.PublishedAt.Format(time.RFC3339Nano)))); err != nil {
		t.Fatal(err)
	}
}
