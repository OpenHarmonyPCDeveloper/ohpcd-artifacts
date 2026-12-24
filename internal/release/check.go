package release

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// 核对一个数据包（约定第 3.7 节「核对的次序」里现在适用的几步，与第 3.6.2 节对附件的要求）。
// 用公钥核对签名文件的那一步现在没有：Release 里没有签名文件（以后的计划）。

// CheckOptions 是核对一个数据包时可以另外给的项：给了就与说明文件里的相同才算通过，不给时不比。
type CheckOptions struct {
	Tag        string // 正在取的 Release 的标签
	Repository string // 配置里的仓库名（组织加仓库名）
}

// CheckedFile 是核对过的一个文件。
type CheckedFile struct {
	Name  string
	Bytes int
	Rows  int // platform/ 下的附件的行数；其余的文件是 -1
	OK    bool
}

// CheckResult 是核对一个数据包的结果。
type CheckResult struct {
	Files    []CheckedFile
	Problems []string // 发现的问题，按核对的次序；空表示通过
}

// Passed 报告核对有没有通过。
func (r CheckResult) Passed() bool { return len(r.Problems) == 0 }

var (
	utcRE  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)
	dateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	sumRE  = regexp.MustCompile(`^([0-9a-f]{64})  (\S+)$`)
)

// manifestKeys 是说明文件最外层各键的固定顺序。data_branch（两边 data 分支的提交号）现在不写，写的时候在 sources 与 files 之间。
// 这一期带状态附件时，最后另有一项 state（约定第 3.7 节第 4 版，只增的改动）；没有时不写这一项。
var manifestKeys = []string{"schema_version", "tag", "repository", "generated_at", "cold_start", "component", "sources", "files"}

// Check 核对 dir 里的一个数据包：
//
//  1. release.json 是约定的写法（缩进 2 格、末尾一个换行、键的顺序固定），各项的类型对；
//  2. SHA256SUMS 只含 ASCII 字符，每行的写法与 sha256sum 的输出相同，按名字排序、不重复，release.json 在其中一行，
//     并且这一行与 release.json 的字节数、SHA-256 都对得上；
//  3. 说明文件里的 tag、repository 与给出的一样（给出了才比）；
//  4. 目录里的文件恰好是说明文件 files 里列出的附件加上 release.json 与 SHA256SUMS，不多不少；platform/ 下的附件恰好是约定的 13 个；
//  5. 说明文件列出的附件加上 release.json 与 SHA256SUMS，各文件在 Release 里的名字（不带目录的那一段，AssetName）互不相同；
//  6. 其余每个附件的字节数、SHA-256（platform/ 下的另有行数）与说明文件、校验文件都对得上；
//  7. platform/ 下的每个附件合乎约定第 3.6.2 节：每行的键与顺序、值的写法、按唯一键排序且不重复、紧凑的写法、压缩包的头部。
//
// 状态附件 state.tar.gz（这一期带状态时才有）不算在第 4 步的「不多不少」里，校验文件里也没有它的一行：
// 说明文件最外层有 state 一项时，目录里要有它列出的那一个文件，字节数与 SHA-256 与这一项相同（第 6 步）；
// 没有这一项时目录里不能有它。第 5 步的「名字互不相同」算上它。
//
// 任何一个不对都记进 Problems；全部通过时 Problems 为空。
func Check(dir string, opts CheckOptions) CheckResult {
	var r CheckResult
	manifest, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", ManifestName, err))
		return r
	}
	doc, files, stateFile, problems := checkManifest(manifest)
	r.Problems = append(r.Problems, problems...)
	if doc == nil {
		return r
	}
	if opts.Tag != "" {
		if tag, _ := stringField(doc, "tag"); tag != opts.Tag {
			r.Problems = append(r.Problems, fmt.Sprintf("说明文件里的标签是 %q，正在取的标签是 %s", tag, opts.Tag))
		}
	}
	if opts.Repository != "" {
		if repo, _ := stringField(doc, "repository"); repo != opts.Repository {
			r.Problems = append(r.Problems, fmt.Sprintf("说明文件里的仓库是 %q，配置里的是 %s", repo, opts.Repository))
		}
	}

	sums, err := os.ReadFile(filepath.Join(dir, SumsName))
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", SumsName, err))
		return r
	}
	sumsByName, problems := checkSums(sums)
	r.Problems = append(r.Problems, problems...)

	present := listFiles(dir, &r)
	want := map[string]bool{ManifestName: true, SumsName: true}
	for _, f := range files {
		want[f.name] = true
	}
	// 状态附件不算在「不多不少」里（约定第 3.7 节第 4 版）：说明文件里有 state 一项时目录里要有它（下面再核对内容），
	// 没有这一项时它在不在都可以——第 4 版以前的 Release 不带它，读方与这里都不因为它判定这一批不能用。
	if stateFile != nil && stateFile.name != "" {
		want[stateFile.name] = true
	}
	for name := range want {
		if !present[name] {
			r.Problems = append(r.Problems, fmt.Sprintf("缺少文件 %s", name))
		}
	}
	for name := range present {
		if !want[name] && name != StateName {
			r.Problems = append(r.Problems, fmt.Sprintf("多出文件 %s（说明文件里没有列出）", name))
		}
	}
	r.Problems = append(r.Problems, checkAssetNames(files, stateFile)...)
	if sum, ok := sumsByName[ManifestName]; ok {
		r.Files = append(r.Files, CheckedFile{Name: ManifestName, Bytes: len(manifest), Rows: -1,
			OK: sum == sha256Hex(manifest)})
		if sum != sha256Hex(manifest) {
			r.Problems = append(r.Problems, fmt.Sprintf("%s 在 %s 里的一行与文件不一致", ManifestName, SumsName))
		}
	}
	if _, listed := sumsByName[StateName]; listed {
		r.Problems = append(r.Problems, fmt.Sprintf("%s 里不该有 %s 的一行（状态附件不列进校验文件）", SumsName, StateName))
	}
	for _, name := range sortedKeys(want) {
		if name == ManifestName || name == SumsName || name == StateName {
			continue
		}
		if _, ok := sumsByName[name]; !ok {
			r.Problems = append(r.Problems, fmt.Sprintf("%s 里没有 %s 的一行", SumsName, name))
		}
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.name)))
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", f.name, err))
			continue
		}
		cf := CheckedFile{Name: f.name, Bytes: len(data), Rows: -1}
		sha := sha256Hex(data)
		cf.OK = int64(len(data)) == f.bytes && sha == f.sha256 && sumsByName[f.name] == sha
		switch {
		case int64(len(data)) != f.bytes:
			r.Problems = append(r.Problems, fmt.Sprintf("%s：%d 字节，说明文件里记的是 %d 字节", f.name, len(data), f.bytes))
		case sha != f.sha256:
			r.Problems = append(r.Problems, fmt.Sprintf("%s：SHA-256 与说明文件里记的不同", f.name))
		case sumsByName[f.name] != sha:
			r.Problems = append(r.Problems, fmt.Sprintf("%s：SHA-256 与 %s 里记的不同", f.name, SumsName))
		}
		if a, ok := AttachmentByName(f.name); ok && f.rows >= 0 {
			rows, problems := ValidateAttachment(a, data)
			cf.Rows = rows
			for _, p := range problems {
				r.Problems = append(r.Problems, f.name+"："+p)
			}
			if int64(rows) != f.rows {
				r.Problems = append(r.Problems, fmt.Sprintf("%s：%d 行，说明文件里记的是 %d 行", f.name, rows, f.rows))
			}
			cf.OK = cf.OK && int64(rows) == f.rows && len(problems) == 0
		}
		r.Files = append(r.Files, cf)
	}
	if stateFile != nil && stateFile.name != "" {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stateFile.name)))
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", stateFile.name, err))
		} else {
			cf := CheckedFile{Name: stateFile.name, Bytes: len(data), Rows: -1}
			sha := sha256Hex(data)
			cf.OK = int64(len(data)) == stateFile.bytes && sha == stateFile.sha256
			switch {
			case int64(len(data)) != stateFile.bytes:
				r.Problems = append(r.Problems, fmt.Sprintf("%s：%d 字节，说明文件里记的是 %d 字节", stateFile.name, len(data), stateFile.bytes))
			case sha != stateFile.sha256:
				r.Problems = append(r.Problems, fmt.Sprintf("%s：SHA-256 与说明文件里记的不同", stateFile.name))
			}
			r.Files = append(r.Files, cf)
		}
	}
	return r
}

// manifestFile 是说明文件 files 里的一项，也是 state 一项的写法（这时 rows 一直是 -1）。
type manifestFile struct {
	name   string
	bytes  int64 // 从说明文件里读出来的数按 int64 存放，不换成 int
	sha256 string
	rows   int64 // platform/ 下的附件的行数；其余是 -1
}

// checkManifest 核对说明文件的写法与各项；返回读出的对象、files，以及 state 一项（说明文件里没有这一项时为空）。
func checkManifest(data []byte) (*jsonorder.Object, []manifestFile, *manifestFile, []string) {
	doc, err := jsonorder.Parse(data)
	if err != nil {
		return nil, nil, nil, []string{ManifestName + " 读不懂：" + err.Error()}
	}
	var problems []string
	got, base := strings.Join(doc.Keys, ","), strings.Join(manifestKeys, ",")
	if got != base && got != base+",state" {
		problems = append(problems, fmt.Sprintf("%s 最外层各键的顺序是 [%s]，约定是 [%s]（带了状态附件时最后另有一项 state）", ManifestName, got, strings.Join(manifestKeys, ", ")))
	}
	if want := append(jsonorder.EncodeIndent(doc), '\n'); !bytes.Equal(want, data) {
		problems = append(problems, ManifestName+" 的写法不是约定的写法（缩进 2 格、末尾一个换行）")
	}
	if v, ok := doc.Get("schema_version"); !ok || v != json.Number("1") {
		problems = append(problems, ManifestName+" 里 schema_version 不是 1")
	}
	tag, okTag := stringField(doc, "tag")
	if !okTag || tag == "" {
		problems = append(problems, ManifestName+" 里 tag 要是不为空的字符串")
	}
	repo, _ := stringField(doc, "repository")
	if !repositoryRE.MatchString(repo) {
		problems = append(problems, ManifestName+" 里 repository 要是「组织加仓库名」")
	}
	if s, ok := field[string](doc, "generated_at"); !ok || !utcRE.MatchString(s) || !validTime(s) {
		problems = append(problems, ManifestName+" 里 generated_at 要是世界时的时间（年-月-日T时:分:秒Z）")
	}
	if _, ok := field[bool](doc, "cold_start"); !ok {
		problems = append(problems, ManifestName+" 里 cold_start 要是布尔值")
	}
	comp, ok := field[*jsonorder.Object](doc, "component")
	if !ok || strings.Join(comp.Keys, ",") != "version,commit,program_sha256" {
		problems = append(problems, ManifestName+" 里 component 的键要是 version、commit、program_sha256")
	} else {
		if _, ok := field[string](comp, "version"); !ok {
			problems = append(problems, ManifestName+" 里 component.version 要是字符串")
		}
		if _, ok := field[string](comp, "commit"); !ok {
			problems = append(problems, ManifestName+" 里 component.commit 要是字符串")
		}
		if s, ok := field[string](comp, "program_sha256"); !ok || !hex64RE.MatchString(s) {
			problems = append(problems, ManifestName+" 里 component.program_sha256 要是 64 位小写的十六进制")
		}
	}
	src, ok := field[*jsonorder.Object](doc, "sources")
	if !ok {
		problems = append(problems, ManifestName+" 里 sources 要是对象")
	} else {
		for _, k := range src.Keys {
			s, ok := src.Values[k].(string)
			if !slicesContains(sourceJobs, k) {
				problems = append(problems, ManifestName+" 里 sources 有不认识的来源 "+k)
			} else if !ok || !utcRE.MatchString(s) || !validTime(s) {
				problems = append(problems, ManifestName+" 里来源 "+k+" 的时刻要是世界时的时间")
			}
		}
	}
	items, ok := field[[]any](doc, "files")
	if !ok || len(items) == 0 {
		return doc, nil, nil, append(problems, ManifestName+" 里 files 要是不为空的数组")
	}
	var files []manifestFile
	seen := map[string]bool{}
	for i, it := range items {
		fo, ok := it.(*jsonorder.Object)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s 里 files 的第 %d 项不是对象", ManifestName, i+1))
			continue
		}
		f, p := checkManifestFile(fo)
		problems = append(problems, p...)
		if seen[f.name] {
			problems = append(problems, ManifestName+" 里 files 有重复的名字 "+f.name)
		}
		seen[f.name] = true
		files = append(files, f)
	}
	for i := 1; i < len(files); i++ {
		if files[i-1].name >= files[i].name {
			problems = append(problems, ManifestName+" 里 files 没有按 name 排序")
			break
		}
	}
	for _, a := range Attachments {
		if !seen[a.Name] {
			problems = append(problems, ManifestName+" 里没有列出附件 "+a.Name)
		}
	}
	for name := range seen {
		if strings.HasPrefix(name, PlatformDir) {
			if _, ok := AttachmentByName(name); !ok {
				problems = append(problems, ManifestName+" 里列出了约定里没有的附件 "+name)
			}
		}
	}
	var stateFile *manifestFile
	if v, ok := doc.Get("state"); ok {
		so, isObj := v.(*jsonorder.Object)
		if !isObj {
			problems = append(problems, ManifestName+" 里 state 要是对象")
		} else {
			s, p := checkManifestState(so)
			problems = append(problems, p...)
			stateFile = &s
		}
	}
	if stateFile != nil && seen[stateFile.name] {
		problems = append(problems, ManifestName+" 里 "+stateFile.name+" 不该列在 files 里（它记在 state 一项里）")
	}
	return doc, files, stateFile, problems
}

// checkManifestState 核对说明文件里 state 一项（状态附件的名字、字节数与 SHA-256）：键的顺序、类型与取值。
func checkManifestState(so *jsonorder.Object) (manifestFile, []string) {
	var f manifestFile
	var problems []string
	if strings.Join(so.Keys, ",") != "name,bytes,sha256" {
		problems = append(problems, ManifestName+" 里 state 的键要是 name、bytes、sha256")
	}
	name, okName := field[string](so, "name")
	if !okName || name != StateName {
		problems = append(problems, fmt.Sprintf("%s 里 state 的 name 要是 %s", ManifestName, StateName))
	} else {
		f.name = name
	}
	if n, ok := intField(so, "bytes"); !ok || n < 0 {
		problems = append(problems, fmt.Sprintf("%s 里 state 的 bytes 要是不为负的整数", ManifestName))
	} else {
		f.bytes = n
	}
	if s, ok := field[string](so, "sha256"); !ok || !hex64RE.MatchString(s) {
		problems = append(problems, fmt.Sprintf("%s 里 state 的 sha256 要是 64 位小写的十六进制", ManifestName))
	} else {
		f.sha256 = s
	}
	f.rows = -1
	return f, problems
}

// checkAssetNames 核对同一个 Release 里全部附件在 Release 里的名字互不相同（约定第 3.7 节）：
// 说明文件列出的附件加上 release.json、SHA256SUMS，不带目录的那一段（AssetName）两两不同；
// 这一期带状态附件时也算上它。Release 里附件的名字没有目录，两个文件不带目录的名字相同时，上传以后分不出是哪一个。
// 返回发现的问题，按 Release 里的名字排序。
func checkAssetNames(files []manifestFile, stateFile *manifestFile) []string {
	owners := map[string][]string{ManifestName: {ManifestName}, SumsName: {SumsName}}
	for _, f := range files {
		a := AssetName(f.name)
		owners[a] = append(owners[a], f.name)
	}
	if stateFile != nil {
		a := AssetName(stateFile.name)
		owners[a] = append(owners[a], stateFile.name)
	}
	var assets []string
	for a := range owners {
		assets = append(assets, a)
	}
	sort.Strings(assets)
	var problems []string
	for _, a := range assets {
		names := owners[a]
		if len(names) > 1 {
			problems = append(problems, fmt.Sprintf("%s 与 %s 在 Release 里的名字相同（都是 %s）", strings.Join(names[:len(names)-1], "、"), names[len(names)-1], a))
		}
	}
	return problems
}

// checkManifestFile 核对 files 里的一项：键的顺序、类型与取值。
func checkManifestFile(fo *jsonorder.Object) (manifestFile, []string) {
	var f manifestFile
	var problems []string
	want := []string{"name", "bytes", "sha256"}
	name, okName := field[string](fo, "name")
	isPlatform := okName && strings.HasPrefix(name, PlatformDir)
	if isPlatform {
		want = append(want, "rows")
	}
	optional := ""
	if a, ok := AttachmentByName(name); ok && !a.Volatile && (a.Table == "python_packages" || a.Table == "reg_packages") {
		want = append(want, "delete_allowed")
		if a.Table == "reg_packages" {
			optional = "url_pattern" // 只在允许删除时才有
		}
	}
	// 键的顺序固定：前面的键必须与 want 相同，后面至多一个可选的键。
	if len(fo.Keys) < len(want) || strings.Join(fo.Keys[:len(want)], ",") != strings.Join(want, ",") {
		problems = append(problems, fmt.Sprintf("files 里 %s 一项的键要是 [%s]，现在是 [%s]", name, strings.Join(want, ", "), strings.Join(fo.Keys, ", ")))
	}
	for _, k := range fo.Keys[len(want):] {
		if k != optional {
			problems = append(problems, fmt.Sprintf("files 里 %s 一项有不认识的键 %s", name, k))
		}
	}
	if !okName || name == "" {
		problems = append(problems, "files 里有一项的 name 不是字符串")
		return f, problems
	}
	f.name, f.rows = name, -1
	if n, ok := intField(fo, "bytes"); !ok || n < 0 {
		problems = append(problems, fmt.Sprintf("files 里 %s 一项的 bytes 要是不为负的整数", name))
	} else {
		f.bytes = n
	}
	if s, ok := field[string](fo, "sha256"); !ok || !hex64RE.MatchString(s) {
		problems = append(problems, fmt.Sprintf("files 里 %s 一项的 sha256 要是 64 位小写的十六进制", name))
	} else {
		f.sha256 = s
	}
	if isPlatform {
		if n, ok := intField(fo, "rows"); !ok || n < 0 {
			problems = append(problems, fmt.Sprintf("files 里 %s 一项的 rows 要是不为负的整数", name))
		} else {
			f.rows = n
		}
	} else if _, ok := fo.Get("rows"); ok {
		problems = append(problems, fmt.Sprintf("files 里 %s 一项不该有 rows", name))
	}
	if v, ok := fo.Get("delete_allowed"); ok {
		if _, isBool := v.(bool); !isBool || !isPlatform {
			problems = append(problems, fmt.Sprintf("files 里 %s 一项的 delete_allowed 用得不对", name))
		}
	}
	if v, ok := fo.Get("url_pattern"); ok {
		if s, isStr := v.(string); !isStr || s == "" || !strings.HasPrefix(name, PlatformDir+"reg_packages.") {
			problems = append(problems, fmt.Sprintf("files 里 %s 一项的 url_pattern 用得不对", name))
		}
	}
	return f, problems
}

func intField(o *jsonorder.Object, key string) (int64, bool) {
	v, ok := o.Get(key)
	n, isNum := v.(json.Number)
	if !ok || !isNum {
		return 0, false
	}
	i, err := strconv.ParseInt(n.String(), 10, 64)
	return i, err == nil && n.String() == strconv.FormatInt(i, 10)
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// validTime 报告一个按 timeFormat 写的时间是不是真实存在的时间。
func validTime(s string) bool {
	_, err := time.Parse(timeFormat, s)
	return err == nil
}

// checkSums 核对校验文件：只有 ASCII 字符；每行是「64 位小写十六进制的 SHA-256、两个空格、附件的名字」；
// 按名字排序，不重复；有 release.json 的一行。返回各行的名字到摘要。
func checkSums(data []byte) (map[string]string, []string) {
	var problems []string
	for _, b := range data {
		if b > 0x7e || (b < 0x20 && b != '\n') {
			problems = append(problems, SumsName+" 里有不是 ASCII 的字符")
			break
		}
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		problems = append(problems, SumsName+" 的最后一行没有以换行结束")
	}
	out := map[string]string{}
	var names []string
	for i, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "" {
			if len(data) > 0 {
				problems = append(problems, fmt.Sprintf("%s 的第 %d 行是空行", SumsName, i+1))
			}
			continue
		}
		m := sumRE.FindStringSubmatch(line)
		if m == nil {
			problems = append(problems, fmt.Sprintf("%s 的第 %d 行不是「64 位小写十六进制的 SHA-256、两个空格、附件的名字」：%q", SumsName, i+1, line))
			continue
		}
		if _, dup := out[m[2]]; dup {
			problems = append(problems, SumsName+" 里 "+m[2]+" 出现了不止一次")
		}
		out[m[2]] = m[1]
		names = append(names, m[2])
	}
	if sort.SliceIsSorted(names, func(i, j int) bool { return names[i] < names[j] }) == false {
		problems = append(problems, SumsName+" 没有按名字排序")
	}
	if _, ok := out[ManifestName]; !ok {
		problems = append(problems, SumsName+" 里没有 "+ManifestName+" 的一行")
	}
	return out, problems
}

// listFiles 列出 dir 里全部的文件（相对 dir 的路径，目录用斜杠分开）。
func listFiles(dir string, r *CheckResult) map[string]bool {
	present := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			present[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if err != nil {
		r.Problems = append(r.Problems, "列不出目录里的文件："+err.Error())
	}
	return present
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ValidateAttachment 核对一个平台各表的附件合不合约定第 3.6.2 节，返回行数与发现的问题：
// 压缩包的头部不写生成时间与原文件名；解开以后是 UTF-8 的 JSON Lines；每一行的键与约定里这张表的列相同、顺序相同；
// 值的写法合乎列的类型与规定；行按唯一键排序，唯一键不重复；每行是紧凑的写法（没有多余的空格，非 ASCII 字符原样写出）。
func ValidateAttachment(a Attachment, data []byte) (int, []string) {
	var problems []string
	if len(data) < 10 {
		return 0, []string{"不是 gzip 压缩包"}
	}
	if data[3] != 0 || !bytes.Equal(data[4:8], []byte{0, 0, 0, 0}) {
		problems = append(problems, "压缩包的头部写了生成时间或原文件名")
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return 0, append(problems, "解不开压缩："+err.Error())
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return 0, append(problems, "解不开压缩："+err.Error())
	}
	return validateLines(a, raw, problems)
}

// validateLines 核对解开以后的 JSON Lines。
func validateLines(a Attachment, raw []byte, problems []string) (int, []string) {
	if !utf8Valid(raw) {
		problems = append(problems, "不是 UTF-8 编码")
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		problems = append(problems, "最后一行没有以换行结束")
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(raw) == 0 {
		lines = nil
	}
	keys := a.Keys()
	var prev *jsonorder.Object
	for i, line := range lines {
		o, err := jsonorder.Parse([]byte(line))
		if err != nil {
			problems = append(problems, fmt.Sprintf("第 %d 行不是 JSON 对象：%v", i+1, err))
			prev = nil
			continue
		}
		if strings.Join(o.Keys, ",") != strings.Join(a.Columns, ",") {
			problems = append(problems, fmt.Sprintf("第 %d 行的键与约定里这张表的列不同或顺序不同", i+1))
			prev = nil
			continue
		}
		for _, c := range a.Columns {
			if p := a.validateDecoded(c, o.Values[c]); p != "" {
				problems = append(problems, fmt.Sprintf("第 %d 行的 %s 列%s", i+1, c, p))
			}
		}
		if want := jsonorder.EncodeCompact(o); string(want) != line {
			problems = append(problems, fmt.Sprintf("第 %d 行不是紧凑的写法", i+1))
		}
		if prev != nil {
			if equalByKey(keys, prev, o) {
				problems = append(problems, fmt.Sprintf("第 %d 行与上一行的唯一键重复", i+1))
			} else if !lessByKey(keys, prev, o) {
				problems = append(problems, fmt.Sprintf("第 %d 行没有按唯一键排序", i+1))
			}
		}
		prev = o
	}
	if len(problems) > 30 {
		problems = append(problems[:30], fmt.Sprintf("……另有 %d 处", len(problems)-30))
	}
	return len(lines), problems
}

// validateDecoded 核对从附件里读出的一个值合不合这一列的写法；不合时返回原因。
func (a Attachment) validateDecoded(col string, v any) string {
	if v == nil {
		if err := a.checkValue(col, nil); err != nil {
			return "：" + err.Error()
		}
		return ""
	}
	s, isStr := v.(string)
	switch columnKinds[a.Table][col] {
	case kindTime:
		if !isStr || !utcRE.MatchString(s) || !validTime(s) {
			return "：时间要写成世界时的 年-月-日T时:分:秒Z"
		}
	case kindDate:
		if !isStr || !dateRE.MatchString(s) {
			return "：日期要写成 年-月-日"
		}
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return "：不是真实的日期"
		}
	case kindInt16, kindInt32:
		n, isNum := v.(json.Number)
		if !isNum || !isInteger(n.String()) {
			return "：要是整数"
		}
		i, err := strconv.Atoi(n.String())
		if err != nil {
			return "：整数超出范围"
		}
		limit := int32(mathMax32)
		if columnKinds[a.Table][col] == kindInt16 {
			limit = mathMax16
		}
		if i < -int(limit)-1 || i > int(limit) {
			return "：整数超出范围"
		}
		if err := a.checkValue(col, i); err != nil {
			return "：" + err.Error()
		}
	default:
		if !isStr {
			return "：要是字符串"
		}
		if !utf8ValidString(s) {
			return "：文字不是 UTF-8 编码"
		}
		if err := a.checkValue(col, s); err != nil {
			return "：" + err.Error()
		}
	}
	return ""
}

func isInteger(s string) bool {
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil && s == strconv.FormatInt(mustInt(s), 10)
}

func mustInt(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

const (
	mathMax16 = 1<<15 - 1
	mathMax32 = 1<<31 - 1
)

func utf8Valid(b []byte) bool { return utf8.Valid(b) }

func utf8ValidString(s string) bool { return utf8.ValidString(s) }

// field 取一个键的值并核对类型；没有这个键或类型不对时返回假。
func field[T any](o *jsonorder.Object, key string) (T, bool) {
	var zero T
	v, ok := o.Get(key)
	t, is := v.(T)
	if !ok || !is {
		return zero, false
	}
	return t, true
}
