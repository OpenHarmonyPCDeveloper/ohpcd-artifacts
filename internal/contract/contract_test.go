package contract

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/readers"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/schema"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/schemas"
)

const (
	publishedDir = "../../testdata/published/data-b6cfe75"
	samplesDir   = "../../testdata/samples"
)

// ──────────────────────────────────────────────────────────────────
// 固定下来的那一批：distro 仓库 data 分支提交 b6cfe75a3cf0a25ef0858b36f26eff9b7fd38fb5 的 6 个文件
// ──────────────────────────────────────────────────────────────────

func TestPublishedBatchMatchesBaseline(t *testing.T) {
	b, err := LoadBaseline(publishedDir + "/baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Files) != len(PublishedFiles) {
		t.Fatalf("基线应当有 %d 个文件，实际 %d", len(PublishedFiles), len(b.Files))
	}
	for _, f := range b.Files {
		for _, p := range CheckBaseline(publishedDir, b)[f.Name] {
			t.Errorf("%s：%s", f.Name, p)
		}
	}
}

func TestBaselinePinsRecordedValues(t *testing.T) {
	// 字节数、git blob 编号、SHA-256 三样都与仓库里那一批的记录相同
	want := map[string]string{
		"manifest.json":               "549952 24cb868574777f49f308af9177524057fc53ad06 82d4d2fc1075f2d6faed27eb50d69128c1785e6452c012dd167bba1b2c7176b9",
		"python-status.json.gz":       "522842 eae581815210999a1d045e61fc98b43d90edfda2 3c7e28bab697cdc9a7aab6b0612676c7ab2369a99c45540799460af43f66dc6d",
		"python-packages.json.gz":     "79358 f12965f31b935c8bfc05f81f6ba74beef0f771d9 f056c60cfd723d1e229f86df1133834f5e5fa34e721001fc64d21b0b4e6f7a33",
		"npm-packages.json.gz":        "822158 051b410fdcea4827bfcf15e4119949285e40d372 31f84bec8aaccfce60603f3d892d639494d3a2d22061e3fae582e3357ee5000d",
		"conan-packages.json.gz":      "81801 906e59cf4828664e26590adc05f4ffd0b8aeef4b bfc09696e6adf4d70e6a926b5c01f5ff5967e5a5034606fc87ce8af8dd15b0e6",
		"ohpcd-brew-formula.jws.json": "65273 5ca04bbae33f202ebda6880b8bb7453c8ad643d3 07fa9a62f269cbf120dc30b3fb5642a3251fc285dbcaaa13094f80dfcfed451a",
	}
	b, err := LoadBaseline(publishedDir + "/baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Files {
		got := fmt.Sprintf("%d %s %s", f.Bytes, f.GitBlobSHA1, f.SHA256)
		if got != want[f.Name] {
			t.Errorf("%s：期望「%s」，实际「%s」", f.Name, want[f.Name], got)
		}
	}
}

func TestPublishedSetPassesCheckSet(t *testing.T) {
	r := CheckSet(publishedDir)
	for name, problems := range r.Files {
		for _, p := range problems {
			t.Errorf("%s：%s", name, p)
		}
	}
	if r.FingerprintSource != "fingerprints.json" {
		t.Errorf("指纹来源应当是 fingerprints.json，实际 %q", r.FingerprintSource)
	}
	if len(r.Fingerprints) != 0 {
		t.Errorf("指纹应当与文件一致，实际 %v", r.Fingerprints)
	}
	// manifest.json 里 mitmproxy 的一版没有 install 键，与 distro 自己的模式文件有一处出入；读方都读得下去，单独列出
	if len(r.Known["manifest.json"]) != 1 {
		t.Errorf("manifest.json 应当有 1 处已知出入，实际 %v", r.Known)
	}
}

// 读方模型在固定那一批上的条数，与按读方源码的字符规则另外用 Python 数出来的结果相同。
func TestReaderModelsOnPublishedBatch(t *testing.T) {
	status := Load(publishedDir, "python-status.json.gz")
	packages := Load(publishedDir, "python-packages.json.gz")
	manifest := Load(publishedDir, "manifest.json")
	if n := len(readers.DevBoxPyStatus(status.Doc)); n != 56110 {
		t.Errorf("DevBox 状态目录应当读到 56110 条，实际 %d", n)
	}
	if n := len(readers.DevBoxPyVersions(packages.Doc)); n != 7343 {
		t.Errorf("DevBox 版本目录应当读到 7343 个包，实际 %d", n)
	}
	if n := len(readers.DevBoxNpm(Load(publishedDir, "npm-packages.json.gz").Doc)); n != 90074 {
		t.Errorf("DevBox npm 目录应当读到 90074 条，实际 %d", n)
	}
	if n := len(readers.DevBoxConan(Load(publishedDir, "conan-packages.json.gz").Doc)); n != 11284 {
		t.Errorf("DevBox Conan 目录应当读到 11284 条，实际 %d", n)
	}
	index := readers.PolarisCatalog(status.Doc, packages.Doc)
	if n := len(index["status"].(map[string]map[string]any)); n != 56364 {
		t.Errorf("PolarisTerm 状态索引应当有 56364 项，实际 %d", n)
	}
	if n := len(index["versions"].(map[string][]any)); n != 7346 {
		t.Errorf("PolarisTerm 版本索引应当有 7346 个包，实际 %d", n)
	}
	if n := len(readers.DevBoxManifest(manifest.Doc)); n != len(obj(manifest.Doc["packages"])) {
		t.Errorf("DevBox 清单应当读到 %d 个包，实际 %d", len(obj(manifest.Doc["packages"])), n)
	}
	if n := len(readers.GatewayNormalize(manifest.Doc)["packages"].([]any)); n != 82 {
		t.Errorf("网关目录接口应当整理出 82 个包，实际 %d", n)
	}
	if n := len(readers.DevBoxBrewFormulas(Load(publishedDir, readers.BrewFile).Doc)); n != 35 {
		t.Errorf("DevBox brew 目录应当读到 35 条配方，实际 %d", n)
	}
}

// 相邻两批真实文件（数据分支上前后各一小时）：六个文件的字节都不同，没有不兼容的改动；
// 数据没有变的文件判为没有变化，数据变了的文件判为数据不同。
func TestTwoHourlyBatchesAreCompatible(t *testing.T) {
	r := Compare(publishedDir+"-prev", publishedDir)
	if !r.Compatible {
		t.Fatalf("相邻两批应当没有不兼容的改动，实际 %+v", r.Files)
	}
	want := map[string]string{
		"manifest.json": StateUnchanged, "python-status.json.gz": StateUnchanged,
		"python-packages.json.gz": StateDataDiffers, "npm-packages.json.gz": StateUnchanged,
		"conan-packages.json.gz": StateUnchanged, readers.BrewFile: StateUnchanged,
	}
	seen := map[string]bool{}
	for _, f := range r.Files {
		if _, wanted := want[f.Name]; !wanted {
			continue
		}
		seen[f.Name] = true
		if f.State != want[f.Name] {
			t.Errorf("%s 应当判为「%s」，实际「%s」：%+v", f.Name, want[f.Name], f.State, f)
		}
		for _, rc := range f.Readers {
			if !rc.Same {
				t.Errorf("%s：读方 %s 读到的内容变了：%s", f.Name, rc.Name, rc.Note)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("应当核对 %d 个文件，实际 %d", len(want), len(seen))
	}
	if r.OK {
		t.Errorf("有数据不同的文件时，结论不应当是只增")
	}
}

// ──────────────────────────────────────────────────────────────────
// 模式文件
// ──────────────────────────────────────────────────────────────────

func TestSchemaCopiesDoNotCarryPortalAddress(t *testing.T) {
	// distro 的 discovery.schema.json 用一个带门户主机名的地址做 $id；副本里换成占位主机
	var doc map[string]any
	if err := json.Unmarshal(schemas.Discovery, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["$id"] != "https://portal.example/api/discovery.protocol-v2.schema.json" {
		t.Errorf("discovery.schema.json 副本的 $id 应当用占位主机，实际 %v", doc["$id"])
	}
	for name, raw := range map[string][]byte{"catalog": schemas.Catalog, "discovery": schemas.Discovery, "manifest": schemas.Manifest} {
		if bytes.Contains(raw, []byte("portal.example")) != (name == "discovery") {
			t.Errorf("%s 模式文件副本里占位主机名的出现情况不对", name)
		}
	}
}

func TestSchemasUseOnlySupportedKeywords(t *testing.T) {
	for name, s := range map[string]*schema.Schema{"catalog": catalogSchema, "discovery": discoverySchema, "manifest": manifestSchema} {
		for k := range s.Keywords() {
			if !schema.Supported[k] {
				t.Errorf("%s 模式文件用到了解释器不支持的关键字 %q", name, k)
			}
		}
	}
}

// 解释器遇到 $ref 时只按指向的定义核对；模式文件里带 $ref 的节点不能同时写着别的判定关键字，
// 否则那些关键字会被漏掉。distro 的三份模式文件目前没有这样写。
func TestSchemaRefNodesHaveNoSiblingRules(t *testing.T) {
	for name, raw := range map[string][]byte{"catalog": schemas.Catalog, "discovery": schemas.Discovery, "manifest": schemas.Manifest} {
		var v any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		walkSchema(v, name, "", t)
	}
}

func walkSchema(v any, name, path string, t *testing.T) {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	if _, hasRef := m["$ref"]; hasRef {
		for k := range m {
			if k != "$ref" && schema.Supported[k] && !annotationOnly[k] {
				t.Errorf("%s 模式文件 %s 处的 $ref 旁边还有判定关键字 %q", name, path, k)
			}
		}
	}
	for _, k := range []string{"$defs", "properties"} {
		if subs, ok := m[k].(map[string]any); ok {
			for key, sub := range subs {
				walkSchema(sub, name, path+"."+k+"."+key, t)
			}
		}
	}
	for _, k := range []string{"items", "additionalProperties"} {
		walkSchema(m[k], name, path+"."+k, t)
	}
}

var annotationOnly = map[string]bool{"$schema": true, "$id": true, "title": true, "description": true, "format": true, "default": true, "examples": true}

// ──────────────────────────────────────────────────────────────────
// 样例
// ──────────────────────────────────────────────────────────────────

func TestValidSamplesPassCheckSet(t *testing.T) {
	for _, d := range []string{"valid", "extended"} {
		r := CheckSet(samplesDir + "/" + d)
		for name, problems := range r.Files {
			for _, p := range problems {
				t.Errorf("%s/%s：%s", d, name, p)
			}
		}
		if r.FingerprintSource != DiscoveryFile || len(r.Fingerprints) != 0 {
			t.Errorf("%s：指纹应当取自 discovery.json 且与文件一致，实际来源 %q，问题 %v", d, r.FingerprintSource, r.Fingerprints)
		}
	}
}

func fileByName(t *testing.T, r CompareReport, name string) FileCompare {
	t.Helper()
	for _, f := range r.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("核对结果里没有 %s", name)
	return FileCompare{}
}

func assertReadersSame(t *testing.T, f FileCompare) {
	t.Helper()
	for _, r := range f.Readers {
		if !r.Same {
			t.Errorf("%s：读方 %s 读到的内容变了（%s）", f.Name, r.Name, r.Note)
		}
	}
}

// 加了字段的样例：已有的文件都判为「只增」，新文件判为「新增文件」，每个读方读到的内容都不变。
func TestExtendedSampleIsAdditive(t *testing.T) {
	r := Compare(samplesDir+"/valid", samplesDir+"/extended")
	if !r.OK {
		t.Errorf("加字段的样例应当判为只增：%+v", r)
	}
	want := map[string]string{
		"python-status.json.gz":       StateAdditive,
		"python-packages.json.gz":     StateAdditive,
		"npm-packages.json.gz":        StateAdditive,
		"conan-packages.json.gz":      StateAdditive,
		"manifest.json":               StateAdditive,
		"ohpcd-brew-formula.jws.json": StateUnchanged,
		DiscoveryFile:                 StateAdditive,
		"python-wheels.json.gz":       StateNewFile,
	}
	for name, state := range want {
		f := fileByName(t, r, name)
		if f.State != state {
			t.Errorf("%s 应当判为「%s」，实际「%s」", name, state, f.State)
		}
		assertReadersSame(t, f)
	}
	if len(r.Files) != len(want) {
		t.Errorf("核对结果应当有 %d 个文件，实际 %d", len(want), len(r.Files))
	}
}

type expectation struct {
	State    string   `json:"state"`
	Keywords []string `json:"keywords"`
	About    string   `json:"about"`
}

// compareText 把一个文件的核对结果拼成一段文本，供查找关键词。
func compareText(f FileCompare) string {
	var b strings.Builder
	for _, list := range [][]string{f.Problems, f.Removed, f.TypeChanged, f.ValueChanged, f.LengthChanged, f.URLs} {
		for _, s := range list {
			b.WriteString(s)
			b.WriteByte('\n')
		}
	}
	for _, r := range f.Readers {
		if !r.Same {
			b.WriteString(r.Name)
			b.WriteString(r.Note)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// 不兼容的反例：每个都被拦下，问题里带着 expect 里写明的词。
func TestIncompatibleSamplesAreRejected(t *testing.T) {
	raw, err := os.ReadFile(samplesDir + "/incompatible.json")
	if err != nil {
		t.Fatal(err)
	}
	var exps map[string]expectation
	if err := json.Unmarshal(raw, &exps); err != nil {
		t.Fatal(err)
	}
	if len(exps) != 18 {
		t.Fatalf("应当有 18 个反例，实际 %d", len(exps))
	}
	for name, e := range exps {
		t.Run(name, func(t *testing.T) {
			dir := samplesDir + "/incompatible/" + name
			if e.State == "指纹不一致" {
				// 指纹与文件对不上：文件之间的比较看不出来，要靠发布集一致性核对
				r := CheckSet(dir)
				if len(r.Fingerprints) == 0 {
					t.Fatalf("发布集一致性核对应当发现指纹不一致：%+v", r)
				}
				for _, problems := range r.Fingerprints {
					for _, p := range problems {
						for _, k := range e.Keywords {
							if !strings.Contains(p, k) {
								t.Errorf("%s：问题「%s」里没有「%s」", name, p, k)
							}
						}
					}
				}
				return
			}
			r := Compare(samplesDir+"/valid", dir)
			if r.OK || r.Compatible {
				t.Errorf("%s：应当判为不兼容（%s）", name, e.About)
			}
			text, found := "", false
			for _, f := range r.Files {
				if f.State == e.State {
					found = true
					text += compareText(f)
				}
			}
			if !found {
				t.Fatalf("%s：应当有文件判为「%s」（%s），实际 %+v", name, e.State, e.About, r.Files)
			}
			for _, k := range e.Keywords {
				if !strings.Contains(text, k) {
					t.Errorf("%s（%s）：核对结果里没有「%s」；实际结果：\n%s", name, e.About, k, text)
				}
			}
		})
	}
}

// rewriteSample 把有效样例复制到临时目录，改过内容的文件按发布的形态重新写入，
// 发现文档里的指纹按新的文件重新计算。返回临时目录与被改过的文件名。
func rewriteSample(t *testing.T, edit func(name string, doc map[string]any)) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	var changed []string
	for _, name := range PublishedFiles {
		d := Load(samplesDir+"/valid", name)
		if d.Err != "" {
			t.Fatal(d.Err)
		}
		before := readers.Canon(d.Doc)
		edit(name, d.Doc)
		if readers.Canon(d.Doc) == before {
			continue
		}
		changed = append(changed, name)
		writePublished(t, filepath.Join(dir, name), name, d.Doc)
	}
	for _, name := range PublishedFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(samplesDir, "valid", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := Load(samplesDir+"/valid", DiscoveryFile)
	fps := obj(d.Doc["catalog_fingerprints"])
	for _, name := range changed {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		blob := GitBlobID(raw)
		fps[name] = map[string]any{"blob_sha": blob, "bytes": len(raw)}
		if name == "manifest.json" {
			obj(d.Doc["artifact_repo"])["manifest"] = rawBlobBase + str(d.Doc["catalog_repo"]) + "/blobs/" + blob + "/manifest.json"
		}
	}
	writePublished(t, filepath.Join(dir, DiscoveryFile), DiscoveryFile, d.Doc)
	return dir, changed
}

func writePublished(t *testing.T, path, name string, doc map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if name == "manifest.json" || name == DiscoveryFile {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(doc); err != nil {
		t.Fatal(err)
	}
	data := bytes.TrimRight(buf.Bytes(), "\n")
	if strings.HasSuffix(name, ".gz") {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		data = b.Bytes()
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// 只是数据更新（多了一个包、一个包的版本号变了）：文件之间判为「数据不同」「取值有改动」，
// 不判为不兼容，读方读到的内容除多出来的部分外不变。
func TestDataChangesAreNotIncompatible(t *testing.T) {
	dir, changed := rewriteSample(t, func(name string, doc map[string]any) {
		switch name {
		case "python-status.json.gz":
			doc["packages"] = append(arr(doc["packages"]), map[string]any{"name": "zz-new-package", "status": "pure_python", "category": "other", "version": "1.0"})
			doc["rows_total"] = len(arr(doc["packages"]))
		case "python-packages.json.gz":
			arr(doc["packages"])[0].(map[string]any)["version"] = "99.99.99"
		}
	})
	if len(changed) != 2 {
		t.Fatalf("应当改了 2 个文件，实际 %v", changed)
	}
	r := Compare(samplesDir+"/valid", dir)
	if !r.Compatible {
		t.Errorf("数据更新不应当判为不兼容：%+v", r.Files)
	}
	if f := fileByName(t, r, "python-status.json.gz"); f.State != StateDataDiffers {
		t.Errorf("多了一个包的清单应当判为「数据不同」，实际「%s」", f.State)
	} else {
		assertReadersSame(t, f)
	}
	if f := fileByName(t, r, "python-packages.json.gz"); f.State != StateValueChange {
		t.Errorf("版本号变了的清单应当判为「取值有改动」，实际「%s」", f.State)
	} else {
		assertReadersSame(t, f)
	}
	if f := fileByName(t, r, DiscoveryFile); f.State != StateUnchanged {
		t.Errorf("只换了指纹的发现文档应当判为「没有变化」，实际「%s」", f.State)
	}
	if f := fileByName(t, r, "manifest.json"); f.State != StateUnchanged {
		t.Errorf("没有改动的清单应当判为「没有变化」，实际「%s」", f.State)
	}
	// 改完的样例自己仍然是一个自洽的发布集
	if set := CheckSet(dir); len(set.Fingerprints) != 0 || len(set.Files[DiscoveryFile]) != 0 {
		t.Errorf("改完的样例应当通过发布集一致性核对：%+v", set)
	}
}

// 新的一批里去掉一个已有的文件，或者把 .json.gz 的文件换成不压缩的内容，都判为不兼容。
func TestMissingFileAndPlainGzipAreIncompatible(t *testing.T) {
	dir := t.TempDir()
	for _, name := range PublishedFiles {
		raw, err := os.ReadFile(filepath.Join(samplesDir, "valid", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "conan-packages.json.gz" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if f := fileByName(t, Compare(samplesDir+"/valid", dir), "conan-packages.json.gz"); f.State != StateIncompatible {
		t.Errorf("去掉一个已有的文件应当判为不兼容，实际「%s」", f.State)
	}
	plain := Load(samplesDir+"/valid", "python-packages.json.gz")
	if err := os.WriteFile(filepath.Join(dir, "python-packages.json.gz"), plain.Content, 0o644); err != nil {
		t.Fatal(err)
	}
	if f := fileByName(t, Compare(samplesDir+"/valid", dir), "python-packages.json.gz"); f.State != StateIncompatible {
		t.Errorf(".json.gz 里放不压缩的内容应当判为不兼容，实际「%s」", f.State)
	}
}

func TestNewCatalogFileMustStillFollowCatalogSchema(t *testing.T) {
	dir := t.TempDir()
	for _, name := range PublishedFiles {
		raw, err := os.ReadFile(filepath.Join(samplesDir, "valid", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	doc := map[string]any{"schema_version": 1, "generated_at": "2026-12-20T09:00:07Z", "kind": "packages", "ecosystem": "python",
		"rows_total": 2, "packages": []any{map[string]any{"name": "a", "version": "1"}}, "note": "行数与条数不一致"}
	writePublished(t, filepath.Join(dir, "other-list.json.gz"), "other-list.json.gz", doc)
	if problems := Validate("other-list.json.gz", Load(dir, "other-list.json.gz")); len(problems) != 1 || !strings.Contains(problems[0], "rows_total") {
		t.Errorf("新文件也要符合清单模式文件，实际 %v", problems)
	}
	f := fileByName(t, Compare(samplesDir+"/valid", dir), "other-list.json.gz")
	if f.State != StateIncompatible {
		t.Errorf("不合模式的新文件应当判为不兼容，实际「%s」", f.State)
	}
}
