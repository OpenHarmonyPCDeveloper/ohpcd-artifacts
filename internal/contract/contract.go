// Package contract 按《制品数据发布格式 约定》核对发布集：每个文件的格式、指纹与文件是否一致、
// 与固定下来的那一批是否逐字节相同，以及新的一批相对旧的一批是「只增」还是「不兼容」。
package contract

import (
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/schema"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/schemas"
)

// PublishedFiles 是发布集里的 6 个文件，都在 distro 仓库 data 分支的 catalog/ 目录下。
var PublishedFiles = []string{
	"manifest.json",
	"python-status.json.gz",
	"python-packages.json.gz",
	"npm-packages.json.gz",
	"conan-packages.json.gz",
	"ohpcd-brew-formula.jws.json",
}

// DiscoveryFile 是网关发现接口的应答存成文件时用的名字（发现文档不是 data 分支上的文件）。
const DiscoveryFile = "discovery.json"

// MaxDiscoveryBytes 是网关给发现文档定的大小上限（routers/discovery.py 第 45 行）；超过时网关每次
// 生成都会记一条错误日志，文档照常返回。
const MaxDiscoveryBytes = 8192

// maxInflatedBytes 限制解压后的大小，防止样例或误传的文件撑爆内存（现有一批里最大的是 6.4 MB）。
const maxInflatedBytes = 256 << 20

var (
	catalogSchema   = mustCompile(schemas.Catalog)
	discoverySchema = mustCompile(schemas.Discovery)
	manifestSchema  = mustCompile(schemas.Manifest)

	timestampZ  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)
	hex40       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	httpsPrefix = "https://"
	rawBlobBase = "https://raw.atomgit.com/"
	defaultRepo = "OpenHarmonyPCDeveloper/distro"
	gzipMagic   = []byte{0x1f, 0x8b}
)

func mustCompile(raw []byte) *schema.Schema {
	s, err := schema.Compile(raw)
	if err != nil {
		panic(err)
	}
	return s
}

// Document 是发布集里的一个文件：原本的字节、解压后的 JSON 与解析结果。
type Document struct {
	Name    string
	Raw     []byte
	Content []byte
	Doc     map[string]any
	Err     string
}

// Load 读取目录里的一个文件。名字以 .gz 结尾的必须是 gzip 压缩数据（PolarisTerm 按地址的 .gz 后缀决定解压）。
func Load(dir, name string) Document {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return Document{Name: name, Err: "读取失败：" + err.Error()}
	}
	d := Document{Name: name, Raw: raw}
	content := raw
	if strings.HasSuffix(name, ".gz") {
		if len(raw) < 2 || !bytes.Equal(raw[:2], gzipMagic) {
			d.Err = "不是 gzip 压缩数据（文件名以 .gz 结尾，PolarisTerm 会直接当压缩数据解压）"
			return d
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			d.Err = "解压失败：" + err.Error()
			return d
		}
		content, err = io.ReadAll(io.LimitReader(zr, maxInflatedBytes+1))
		if err != nil {
			d.Err = "解压失败：" + err.Error()
			return d
		}
		if len(content) > maxInflatedBytes {
			d.Err = "解压后超过 256 MB"
			return d
		}
	}
	d.Content = content
	m, err := schema.Decode(content)
	if err != nil {
		d.Err = "不是合法的 JSON：" + err.Error()
		return d
	}
	d.Doc = m
	return d
}

// GitBlobID 计算 git 的 blob 编号（内容寻址：对「blob <字节数>\0<内容>」做 SHA-1）。
func GitBlobID(content []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(content))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

// SHA256Hex 是内容的 SHA-256。
func SHA256Hex(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func asInt(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil {
		return 0, false
	}
	return i, true
}

func schemaProblems(s *schema.Schema, doc map[string]any) []string {
	var out []string
	for _, v := range s.Validate(doc) {
		out = append(out, "模式："+v.String())
	}
	return out
}

// ──────────────────────────────────────────────────────────────────
// 格式核对
// ──────────────────────────────────────────────────────────────────

type catalogProfile struct {
	Kind, Ecosystem string
	EntryKeys       []string // 每个条目必有、且是字符串的键
	NonEmptyVersion bool     // version 不能是空串（Conan 清单现在有空版本，允许）
}

var catalogProfiles = map[string]catalogProfile{
	"python-status.json.gz":   {Kind: "status", Ecosystem: "python", EntryKeys: []string{"name", "status", "category", "version"}, NonEmptyVersion: true},
	"python-packages.json.gz": {Kind: "packages", Ecosystem: "python", EntryKeys: []string{"name", "version"}, NonEmptyVersion: true},
	"npm-packages.json.gz":    {Kind: "packages", Ecosystem: "node", EntryKeys: []string{"name", "type", "version"}, NonEmptyVersion: true},
	"conan-packages.json.gz":  {Kind: "status", Ecosystem: "c-cpp", EntryKeys: []string{"name", "version"}},
}

// ValidateCatalog 核对一份清单文件。所有清单文件都核对：符合 catalog.schema.json；rows_total 等于条目数；
// note 是字符串；条目的 name 是非空字符串。约定里已有名字的四份清单另外核对固定的 kind 与 ecosystem，
// 以及每个条目的必备键。
func ValidateCatalog(name string, d Document) []string {
	p, known := catalogProfiles[name]
	var out []string
	out = append(out, schemaProblems(catalogSchema, d.Doc)...)
	packages := arr(d.Doc["packages"])
	if n, ok := asInt(d.Doc["rows_total"]); !ok {
		out = append(out, "rows_total 缺失或不是整数")
	} else if int(n) != len(packages) {
		out = append(out, fmt.Sprintf("rows_total（%d）与 packages 的条数（%d）不一致", n, len(packages)))
	}
	if _, isStr := d.Doc["note"].(string); !isStr {
		out = append(out, "note 缺失或不是字符串")
	}
	if known {
		if k := str(d.Doc["kind"]); k != p.Kind {
			out = append(out, fmt.Sprintf("kind 应为 %q，实际是 %q", p.Kind, k))
		}
		if e := str(d.Doc["ecosystem"]); e != p.Ecosystem {
			out = append(out, fmt.Sprintf("ecosystem 应为 %q，实际是 %q", p.Ecosystem, e))
		}
	}
	bad := map[string]int{}
	for _, e := range packages {
		pkg := obj(e)
		if pkg == nil {
			continue
		}
		keys := p.EntryKeys
		if !known {
			keys = []string{"name"}
		}
		for _, key := range keys {
			v, isStr := pkg[key].(string)
			if !isStr {
				bad[key+":类型"]++
			} else if v == "" && (key == "name" || (key == "version" && p.NonEmptyVersion)) {
				bad[key+":为空"]++
			}
		}
	}
	keys := make([]string, 0, len(bad))
	for k := range bad {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		out = append(out, fmt.Sprintf("packages 里有 %d 个条目的 %s 不合要求", bad[k], k))
	}
	return out
}

// ValidateManifest 核对 manifest.json：符合 manifest.schema.json；updated 是 UTC 秒级时间戳。
func ValidateManifest(d Document) []string {
	out := schemaProblems(manifestSchema, d.Doc)
	if !timestampZ.MatchString(str(d.Doc["updated"])) {
		out = append(out, "updated 应为 UTC 秒级时间戳（如 2026-12-20T09:00:05Z）")
	}
	return out
}

// ValidateDiscovery 核对发现文档：不超过大小上限；符合 discovery.schema.json；manifest_schema 是 1；
// catalogs 里五个键的路径是固定的；指纹覆盖 6 个文件；artifact_repo.manifest 与 manifest.json 的指纹对应。
func ValidateDiscovery(d Document) []string {
	var out []string
	if len(d.Raw) > MaxDiscoveryBytes {
		out = append(out, fmt.Sprintf("发现文档 %d 字节，超过网关的上限 %d 字节", len(d.Raw), MaxDiscoveryBytes))
	}
	out = append(out, schemaProblems(discoverySchema, d.Doc)...)
	ar := obj(d.Doc["artifact_repo"])
	if n, ok := asInt(ar["manifest_schema"]); !ok || n != 1 {
		out = append(out, "artifact_repo.manifest_schema 应为 1")
	}
	cats := obj(d.Doc["catalogs"])
	fps := obj(d.Doc["catalog_fingerprints"])
	for key, path := range map[string]string{
		"manifest": "catalog/manifest.json", "python_status": "catalog/python-status.json",
		"python_packages": "catalog/python-packages.json", "npm_packages": "catalog/npm-packages.json",
		"conan_packages": "catalog/conan-packages.json",
	} {
		if str(cats[key]) != path {
			out = append(out, fmt.Sprintf("catalogs.%s 应为 %q，实际是 %q", key, path, str(cats[key])))
		}
	}
	for _, name := range PublishedFiles {
		fp := obj(fps[name])
		if fp == nil {
			out = append(out, "catalog_fingerprints 里没有 "+name)
			continue
		}
		if !hex40.MatchString(str(fp["blob_sha"])) {
			out = append(out, "catalog_fingerprints."+name+".blob_sha 不是 40 位小写十六进制")
		}
		if n, ok := asInt(fp["bytes"]); !ok || n < 1 {
			out = append(out, "catalog_fingerprints."+name+".bytes 应为正整数")
		}
	}
	repo := str(d.Doc["catalog_repo"])
	if repo == "" {
		repo = defaultRepo
	}
	want := rawBlobBase + repo + "/blobs/" + str(obj(fps["manifest.json"])["blob_sha"]) + "/manifest.json"
	if got := str(ar["manifest"]); got != want {
		out = append(out, "artifact_repo.manifest 与 catalog_fingerprints 里 manifest.json 的 blob_sha 对不上")
	}
	return out
}

// ValidateJWS 核对 brew 的签名清单文件的结构：payload 是一段 JSON 文本（内容是数组）；
// signatures 至少一项，每项有 protected 与 signature；protected 解码后是带 alg 的 JSON 对象。
// 这里不验证签名本身。
func ValidateJWS(d Document) []string {
	var out []string
	payload := str(d.Doc["payload"])
	var list []any
	if err := json.Unmarshal([]byte(payload), &list); err != nil {
		out = append(out, "payload 不是 JSON 数组")
	}
	sigs := arr(d.Doc["signatures"])
	if len(sigs) == 0 {
		out = append(out, "signatures 不能为空")
	}
	for i, s := range sigs {
		sig := obj(s)
		if str(sig["signature"]) == "" || str(sig["protected"]) == "" {
			out = append(out, fmt.Sprintf("signatures[%d] 缺少 protected 或 signature", i))
			continue
		}
		header, err := decodeBase64JSON(str(sig["protected"]))
		if err != nil {
			out = append(out, fmt.Sprintf("signatures[%d].protected 不是 base64url 编码的 JSON", i))
			continue
		}
		if _, ok := header["alg"]; !ok {
			out = append(out, fmt.Sprintf("signatures[%d].protected 里没有 alg", i))
		}
	}
	return out
}

// knownDivergences 是 distro 仓库的模式文件与现行数据之间已知的出入（按文件的规则路径匹配）。
// 这些出入不使核对不通过，但会单独列出来；出现在这张表之外的出入才算不通过。
//
// manifest.json：由外部托管的条目（下载地址不在 distro 仓库里，例如 mitmproxy）没有 install 安装配方，
// 而 manifest.schema.json 把 install 列为必填。读方的处理：DevBox 读成空串（EnvStore.ets 第 289 行），
// 网关的目录接口读成空对象（runtimes.py 第 289 行）。
var knownDivergences = map[string]*regexp.Regexp{
	"manifest.json": regexp.MustCompile(`^packages\.[^ ]+\.versions\.[^ ]+ \[required\] 缺少必填的键 "install"$`),
}

// Verdict 是一个文件的核对结论：Problems 里是使核对不通过的问题，Known 里是与模式文件的已知出入。
type Verdict struct {
	Problems []string `json:"problems,omitempty"`
	Known    []string `json:"known,omitempty"`
}

// Check 按文件的种类选核对规则，并把与模式文件的已知出入单独列出来。
func Check(name string, d Document) Verdict {
	all := Validate(name, d)
	if d.Err != "" {
		return Verdict{Problems: all}
	}
	v := Verdict{}
	known := knownDivergences[name]
	for _, p := range all {
		if known != nil && strings.HasPrefix(p, "模式：") && known.MatchString(strings.TrimPrefix(p, "模式：")) {
			v.Known = append(v.Known, p)
			continue
		}
		v.Problems = append(v.Problems, p)
	}
	return v
}

// Validate 按文件的种类选核对规则（含与模式文件的全部出入）。
func Validate(name string, d Document) []string {
	if d.Err != "" {
		return []string{d.Err}
	}
	switch name {
	case DiscoveryFile:
		return ValidateDiscovery(d)
	case "manifest.json":
		return ValidateManifest(d)
	case "ohpcd-brew-formula.jws.json":
		return ValidateJWS(d)
	default:
		if strings.HasSuffix(name, ".json.gz") {
			return ValidateCatalog(name, d)
		}
		return []string{"不是约定里的文件名"}
	}
}

// ──────────────────────────────────────────────────────────────────
// 发布集一致性
// ──────────────────────────────────────────────────────────────────

// SetReport 是一个目录的核对结果：每个文件的格式问题、与模式文件的已知出入，以及指纹与文件是否一致。
type SetReport struct {
	Files             map[string][]string `json:"files"`
	Known             map[string][]string `json:"known,omitempty"`
	Fingerprints      map[string][]string `json:"fingerprints,omitempty"`
	FingerprintSource string              `json:"fingerprint_source,omitempty"`
}

// CheckSet 核对目录里的发布集。指纹来源优先用 discovery.json（发现文档的 catalog_fingerprints），
// 其次用 fingerprints.json（导出程序写出的指纹文件）；两者都没有时只核对文件格式。
func CheckSet(dir string) SetReport {
	report := SetReport{Files: map[string][]string{}}
	for _, name := range PublishedFiles {
		d := Load(dir, name)
		if strings.HasPrefix(d.Err, "读取失败") {
			report.Files[name] = []string{"目录里没有这个文件"}
			continue
		}
		v := Check(name, d)
		report.Files[name] = v.Problems
		if len(v.Known) > 0 {
			if report.Known == nil {
				report.Known = map[string][]string{}
			}
			report.Known[name] = v.Known
		}
	}
	var fps map[string]any
	if d := Load(dir, DiscoveryFile); d.Err == "" {
		report.FingerprintSource = DiscoveryFile
		fps = obj(d.Doc["catalog_fingerprints"])
		v := Check(DiscoveryFile, d)
		report.Files[DiscoveryFile] = v.Problems
	} else if d := Load(dir, "fingerprints.json"); d.Err == "" {
		report.FingerprintSource = "fingerprints.json"
		fps = obj(d.Doc["files"])
		report.Files["fingerprints.json"] = nil
	}
	if fps == nil {
		return report
	}
	report.Fingerprints = map[string][]string{}
	for _, key := range sortedKeys(fps) {
		fp := obj(fps[key])
		var problems []string
		d := Load(dir, key)
		if strings.HasPrefix(d.Err, "读取失败") {
			problems = append(problems, "目录里没有这个文件")
		} else {
			if got := GitBlobID(d.Raw); got != str(fp["blob_sha"]) {
				problems = append(problems, fmt.Sprintf("blob_sha 应为 %s，文件实际是 %s", str(fp["blob_sha"]), got))
			}
			if n, ok := asInt(fp["bytes"]); !ok || int(n) != len(d.Raw) {
				problems = append(problems, fmt.Sprintf("bytes 记的是 %v，文件实际是 %d 字节", fp["bytes"], len(d.Raw)))
			}
		}
		if len(problems) > 0 {
			report.Fingerprints[key] = problems
		}
	}
	return report
}

// ──────────────────────────────────────────────────────────────────
// 基线（固定下来的那一批）
// ──────────────────────────────────────────────────────────────────

// Baseline 记录某一批发文件的字节数、git blob 编号与 SHA-256。
type Baseline struct {
	Schema int               `json:"schema"`
	Source map[string]string `json:"source"`
	Files  []BaselineFile    `json:"files"`
}

type BaselineFile struct {
	Name        string `json:"name"`
	Bytes       int    `json:"bytes"`
	GitBlobSHA1 string `json:"git_blob_sha1"`
	SHA256      string `json:"sha256"`
}

// LoadBaseline 读取基线文件。
func LoadBaseline(path string) (Baseline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Baseline{}, err
	}
	var b Baseline
	if err := json.Unmarshal(raw, &b); err != nil {
		return Baseline{}, fmt.Errorf("基线文件不是合法的 JSON：%w", err)
	}
	if b.Schema != 1 || len(b.Files) == 0 {
		return Baseline{}, fmt.Errorf("基线文件要有 schema=1 与 files")
	}
	return b, nil
}

// CheckBaseline 核对目录里的文件与基线逐字节相同（字节数、blob 编号、SHA-256 三样都相同），
// 并且每个文件都通过格式核对。
func CheckBaseline(dir string, b Baseline) map[string][]string {
	out := map[string][]string{}
	for _, f := range b.Files {
		d := Load(dir, f.Name)
		if d.Err != "" {
			out[f.Name] = []string{d.Err}
			continue
		}
		var problems []string
		if len(d.Raw) != f.Bytes {
			problems = append(problems, fmt.Sprintf("字节数应为 %d，实际是 %d", f.Bytes, len(d.Raw)))
		}
		if got := GitBlobID(d.Raw); got != f.GitBlobSHA1 {
			problems = append(problems, fmt.Sprintf("git blob 编号应为 %s，实际是 %s", f.GitBlobSHA1, got))
		}
		if got := SHA256Hex(d.Raw); got != f.SHA256 {
			problems = append(problems, fmt.Sprintf("SHA-256 应为 %s，实际是 %s", f.SHA256, got))
		}
		problems = append(problems, Check(f.Name, d).Problems...)
		out[f.Name] = problems
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

func decodeBase64JSON(s string) (map[string]any, error) {
	raw, err := base64URL.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	err = json.Unmarshal(raw, &m)
	return m, err
}
