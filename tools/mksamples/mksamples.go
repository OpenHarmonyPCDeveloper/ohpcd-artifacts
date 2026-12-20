// mksamples 从固定下来的那一批发布文件（testdata/published/data-b6cfe75）生成三组样例，写进 testdata/samples：
//
//	valid          有效样例：结构、取值形态与真实文件相同，条目是真实文件的一小部分；发现文档里的
//	               门户地址换成占位主机 portal.example
//	extended       加了字段的样例：在有效样例上给条目和文档加新键，并多一个新文件 python-wheels.json.gz
//	incompatible   不兼容的反例：每个目录是有效样例加上一处改动；应当得出的结论与问题里应当出现的词
//	               汇总写在 testdata/samples/incompatible.json
//
// 用法（在仓库根目录）：go run ./tools/mksamples
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/contract"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/readers"
)

const (
	srcDir = "testdata/published/data-b6cfe75"
	dstDir = "testdata/samples"
	portal = "https://portal.example"
	repo   = "OpenHarmonyPCDeveloper/distro"
)

type sample struct {
	docs map[string]map[string]any // 以 .json.gz、.json 结尾的文件的内容
	raw  map[string][]byte         // 需要按原始字节写入的文件（例如故意不压缩的反例）
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "生成样例失败：", err)
		os.Exit(1)
	}
}

func run() error {
	if err := writeBaseline(); err != nil {
		return err
	}
	if err := os.RemoveAll(dstDir); err != nil {
		return err
	}
	valid := buildValid()
	if err := valid.write(filepath.Join(dstDir, "valid")); err != nil {
		return err
	}
	extended := buildExtended(valid)
	if err := extended.write(filepath.Join(dstDir, "extended")); err != nil {
		return err
	}
	// 每个反例目录里只放发布集文件；应当得出的结论汇总写在 incompatible.json 里
	expectations := map[string]any{}
	for _, neg := range negatives() {
		s := valid.clone()
		neg.mutate(s)
		dir := filepath.Join(dstDir, "incompatible", neg.name)
		if err := s.write(dir); err != nil {
			return err
		}
		expectations[neg.name] = map[string]any{"state": neg.state, "keywords": neg.keywords, "about": neg.about}
	}
	expect, _ := json.MarshalIndent(expectations, "", "  ")
	if err := os.WriteFile(filepath.Join(dstDir, "incompatible.json"), append(expect, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Println("样例已写入", dstDir)
	return nil
}

// writeBaseline 给固定下来的那一批写 baseline.json（字节数、git blob 编号、SHA-256）与 fingerprints.json
// （导出程序写出的指纹文件的形态）。
func writeBaseline() error {
	var files []contract.BaselineFile
	fps := map[string]any{}
	for _, name := range contract.PublishedFiles {
		raw, err := os.ReadFile(filepath.Join(srcDir, name))
		if err != nil {
			return err
		}
		files = append(files, contract.BaselineFile{Name: name, Bytes: len(raw), GitBlobSHA1: contract.GitBlobID(raw), SHA256: contract.SHA256Hex(raw)})
		fps[name] = map[string]any{"blob_sha": contract.GitBlobID(raw), "bytes": len(raw)}
	}
	baseline, _ := json.MarshalIndent(contract.Baseline{
		Schema: 1,
		Source: map[string]string{"repo": repo, "branch": "data", "commit": "b6cfe75a3cf0a25ef0858b36f26eff9b7fd38fb5"},
		Files:  files,
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(srcDir, "baseline.json"), append(baseline, '\n'), 0o644); err != nil {
		return err
	}
	fp, _ := json.MarshalIndent(map[string]any{"generated_at": "2026-12-20T09:00:07Z", "repo": repo, "files": fps}, "", "  ")
	return os.WriteFile(filepath.Join(srcDir, "fingerprints.json"), append(fp, '\n'), 0o644)
}

func load(name string) map[string]any {
	d := contract.Load(srcDir, name)
	if d.Err != "" {
		panic(name + "：" + d.Err)
	}
	return d.Doc
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

func obj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func compact(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func pretty(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func gz(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Bytes()
}

// buildValid 从真实文件里挑一小部分条目，组成一套自洽的样例。
func buildValid() *sample {
	s := &sample{docs: map[string]map[string]any{}, raw: map[string][]byte{}}

	status := load("python-status.json.gz")
	want := map[string]bool{"numpy": true, "requests": true, "pip": true, "wheel": true, "setuptools": true, "pandas": true, "mitmproxy": true}
	var kept []any
	names := map[string]bool{}
	for i, e := range arr(status["packages"]) {
		p := obj(e)
		_, isWanted := want[str(p["name"])]
		if isWanted || i%1500 == 0 || (str(p["version"]) == "-" && len(kept) < 80 && i%1500 != 0 && !names[str(p["name"])]) {
			kept = append(kept, p)
			names[str(p["name"])] = true
		}
	}
	status["packages"] = kept
	status["rows_total"] = len(kept)
	s.docs["python-status.json.gz"] = status

	packages := load("python-packages.json.gz")
	perName := map[string]int{}
	var pk []any
	for _, e := range arr(packages["packages"]) {
		p := obj(e)
		if !names[str(p["name"])] || perName[str(p["name"])] >= 3 {
			continue
		}
		perName[str(p["name"])]++
		pk = append(pk, p)
	}
	packages["packages"] = pk
	packages["rows_total"] = len(pk)
	s.docs["python-packages.json.gz"] = packages

	npm := load("npm-packages.json.gz")
	var nk []any
	for i, e := range arr(npm["packages"]) {
		p := obj(e)
		if i%4000 == 0 || strings.Contains(str(p["version"]), " / ") {
			nk = append(nk, p)
		}
	}
	npm["packages"] = nk
	npm["rows_total"] = len(nk)
	s.docs["npm-packages.json.gz"] = npm

	conan := load("conan-packages.json.gz")
	var ck []any
	emptySeen, oddSeen := false, false
	for i, e := range arr(conan["packages"]) {
		p := obj(e)
		odd := strings.ContainsAny(str(p["name"]), "/@")
		switch {
		case i%500 == 0:
			ck = append(ck, p)
		case str(p["version"]) == "" && !emptySeen:
			ck = append(ck, p)
			emptySeen = true
		case odd && !oddSeen:
			ck = append(ck, p)
			oddSeen = true
		}
	}
	conan["packages"] = ck
	conan["rows_total"] = len(ck)
	s.docs["conan-packages.json.gz"] = conan

	manifest := load("manifest.json")
	small := map[string]any{"schema_version": manifest["schema_version"], "updated": manifest["updated"], "packages": map[string]any{}}
	runtimeTaken, toolTaken := false, false
	var names2 []string
	for n := range obj(manifest["packages"]) {
		names2 = append(names2, n)
	}
	sort.Strings(names2)
	for _, n := range names2 {
		p := obj(manifest["packages"])[n]
		category := str(obj(p)["category"])
		take := n == "mitmproxy" || (category == "runtime" && !runtimeTaken) || (category == "tool" && !toolTaken)
		if take {
			obj(small["packages"])[n] = p
			if category == "runtime" {
				runtimeTaken = true
			}
			if category == "tool" {
				toolTaken = true
			}
		}
	}
	s.docs["manifest.json"] = small

	jws := load("ohpcd-brew-formula.jws.json")
	var formulas []any
	_ = json.Unmarshal([]byte(str(jws["payload"])), &formulas)
	if len(formulas) > 1 {
		jws["payload"] = string(compact(formulas[:1]))
	}
	s.docs["ohpcd-brew-formula.jws.json"] = jws
	return s
}

func (s *sample) clone() *sample {
	c := &sample{docs: map[string]map[string]any{}, raw: map[string][]byte{}}
	for name, doc := range s.docs {
		c.docs[name] = decodeMap(compact(doc))
	}
	for name, raw := range s.raw {
		c.raw[name] = append([]byte(nil), raw...)
	}
	return c
}

func decodeMap(b []byte) map[string]any {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func (s *sample) content(name string) []byte {
	switch name {
	case "manifest.json":
		return pretty(s.docs[name])
	case "ohpcd-brew-formula.jws.json":
		return append(compact(s.docs[name]), '\n')
	}
	return compact(s.docs[name])
}

func (s *sample) bytes(name string) []byte {
	if raw, ok := s.raw[name]; ok {
		return raw
	}
	data := s.content(name)
	if strings.HasSuffix(name, ".gz") {
		return gz(data)
	}
	return data
}

func (s *sample) fingerprints() map[string]any {
	fps := map[string]any{}
	for name := range s.docs {
		raw := s.bytes(name)
		fps[name] = map[string]any{"blob_sha": contract.GitBlobID(raw), "bytes": len(raw)}
	}
	return fps
}

// discovery 按线上发现文档的结构拼一份样例；指纹由本套样例的文件算出。
func (s *sample) discovery() map[string]any {
	fps := s.fingerprints()
	manifestSHA := str(obj(fps["manifest.json"])["blob_sha"])
	return map[string]any{
		"protocol_version": 2,
		"updated_at":       "2026-12-20T09:00:07Z",
		"ttl_seconds":      3600,
		"artifact_repo": map[string]any{
			"manifest_schema": 1,
			"bootstrap":       "https://artifacts-cn-beijing.volces.com/repository/ophcd.pkg/bootstrap.sh",
			"categories":      []any{"runtime", "tool", "image"},
			"catalog_api":     portal + "/api/runtimes/catalog",
			"manifest":        "https://raw.atomgit.com/" + repo + "/blobs/" + manifestSHA + "/manifest.json",
		},
		"platform_apis": map[string]any{
			"base": portal + "/api", "python_support": "/python/support",
			"python_packages": "/python/packages", "npm_packages": "/npm/packages",
		},
		"catalogs": map[string]any{
			"manifest": "catalog/manifest.json", "python_status": "catalog/python-status.json",
			"python_packages": "catalog/python-packages.json", "npm_packages": "catalog/npm-packages.json",
			"conan_packages": "catalog/conan-packages.json",
		},
		"repositories": []any{
			map[string]any{"id": "pip-ohpcd", "kind": "pip", "languages": []any{"python"}, "role": "adapted", "recommended": true,
				"index": "https://pypi.cnb.cool/" + repo + "/pypi/-/packages/simple", "trusted_host": "pypi.cnb.cool"},
			map[string]any{"id": "pip-official", "kind": "pip", "languages": []any{"python"}, "role": "general", "index": "https://pypi.org/simple"},
			map[string]any{"id": "pip-tsinghua", "kind": "pip", "languages": []any{"python"}, "role": "mirror", "index": "https://pypi.tuna.tsinghua.edu.cn/simple/"},
			map[string]any{"id": "pip-aliyun", "kind": "pip", "languages": []any{"python"}, "role": "mirror", "index": "https://mirrors.aliyun.com/pypi/simple"},
			map[string]any{"id": "npm-ohpcd", "kind": "npm", "languages": []any{"javascript", "typescript"}, "role": "adapted", "recommended": true, "registry": "https://registry.npmjs.org", "scope": "@ohos-ports"},
			map[string]any{"id": "npm-huawei", "kind": "npm", "languages": []any{"javascript", "typescript"}, "role": "mirror", "registry": "https://mirrors.huaweicloud.com/repository/npm/"},
			map[string]any{"id": "npm-tencent", "kind": "npm", "languages": []any{"javascript", "typescript"}, "role": "mirror", "registry": "https://mirrors.cloud.tencent.com/npm/"},
			map[string]any{"id": "conan-ohpcd", "kind": "conan", "languages": []any{"c", "cpp"}, "role": "adapted", "recommended": true,
				"remote": "https://conan.cnb.cool/" + repo + "/Conan/-/packages", "search_api": "https://conan.cnb.cool/" + repo + "/Conan/-/packages/v2/conans/search"},
			map[string]any{"id": "maven-ohpcd", "kind": "maven", "languages": []any{"java"}, "role": "adapted", "recommended": true, "registry": "https://maven.cnb.cool/openharmonypcdeveloper/maven"},
			map[string]any{"id": "brew-harmony", "kind": "brew", "languages": []any{}, "role": "adapted", "recommended": true,
				"site":            "https://harmonybrew.atomgit.com",
				"install_command": "/bin/zsh -c \"$(curl -fsSL https://harmonybrew.atomgit.com/install.sh)\"",
				"tap_repo":        "https://gitcode.com/" + repo + "/ohpcd-brew.git", "tap_name": "harmony/ohos",
				"tap_catalog": portal + "/api/brew/catalog", "core_packages_api": portal + "/api/formula.jws.json",
				"core_packages_url": portal + "/packages/", "tap_packages_api": portal + "/api/ohpcd-brew/formula.jws.json",
				"tap_packages_url": portal + "/ohpcd-brew/packages/"},
		},
		"runtimes": map[string]any{
			"python":     map[string]any{"bootstrap": "python", "package_repos": []any{"pip-ohpcd", "pip-official"}, "latest": "3.12.15"},
			"node":       map[string]any{"bootstrap": "node", "package_repos": []any{"npm-ohpcd", "npm-huawei", "npm-tencent"}, "latest": "24.19.0"},
			"rust":       map[string]any{"bootstrap": "rust", "package_repos": []any{}, "latest": "1.95.0"},
			"BiShengJDK": map[string]any{"bootstrap": "BiShengJDK", "package_repos": []any{"maven-ohpcd"}, "latest": "17.0.13"},
			"go":         map[string]any{"bootstrap": "go", "package_repos": []any{}, "latest": "1.24.5"},
		},
		"docs": "https://atomgit.com/" + repo + "/blob/main/docs/DISCOVERY.md",
		"software_source": map[string]any{
			"repo": repo + "/ohpcd-software", "branch": "main", "root": "apps/",
			"base_url": "https://atomgit.com/{repo}/blobs/{sha}/{path}",
		},
		"catalog_fingerprints": fps,
		"catalog_repo":         repo,
	}
}

// write 把这套样例写进目录：各文件按发布的形态写入，发现文档写成 discovery.json
// （setDiscovery 存过的文档原样写出）。
func (s *sample) write(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name := range s.docs {
		if err := os.WriteFile(filepath.Join(dir, name), s.bytes(name), 0o644); err != nil {
			return err
		}
	}
	doc, ok := s.raw[contract.DiscoveryFile]
	if !ok {
		doc = pretty(s.discovery())
	}
	return os.WriteFile(filepath.Join(dir, contract.DiscoveryFile), append(doc, '\n'), 0o644)
}

// buildExtended 在有效样例上加字段：条目里加 pythons、wheels，文档里加 counts，
// 并多一个新文件 python-wheels.json.gz（发现文档里加上它的指纹与 catalogs 路径）。
func buildExtended(v *sample) *sample {
	s := v.clone()
	for _, e := range arr(s.docs["python-status.json.gz"]["packages"]) {
		p := obj(e)
		p["pythons"] = []any{"3.12", "3.13"}
		p["wheels"] = 2
	}
	s.docs["python-status.json.gz"]["counts"] = map[string]any{"adapted": 1, "pure_python": 2, "in_progress": 0}
	for _, e := range arr(s.docs["python-packages.json.gz"]["packages"]) {
		obj(e)["pythons"] = []any{"3.12"}
	}
	for _, e := range arr(s.docs["npm-packages.json.gz"]["packages"]) {
		obj(e)["license"] = "MIT"
	}
	for _, e := range arr(s.docs["conan-packages.json.gz"]["packages"]) {
		obj(e)["system"] = "0.7"
	}
	for _, p := range obj(s.docs["manifest.json"]["packages"]) {
		for _, ver := range obj(obj(p)["versions"]) {
			obj(ver)["wheels"] = 0
		}
	}
	wheels := map[string]any{
		"schema_version": 1, "generated_at": "2026-12-20T09:00:04Z", "kind": "packages", "ecosystem": "python",
		"rows_total": 2, "packages": []any{
			map[string]any{"name": "numpy", "version": "2.3.1", "python": "3.12", "wheel": "numpy-2.3.1-cp312-cp312-manylinux_2_39_aarch64.whl"},
			map[string]any{"name": "numpy", "version": "2.3.1", "python": "3.13", "wheel": "numpy-2.3.1-cp313-cp313-manylinux_2_39_aarch64.whl"},
		},
		"note": "wheel 级数据（样例）",
	}
	s.docs["python-wheels.json.gz"] = wheels
	d := s.discovery()
	obj(d["catalogs"])["python_wheels"] = "catalog/python-wheels.json"
	d["counts"] = map[string]any{"python_status_rows": 40, "python_wheels_rows": 2}
	s.setDiscovery(d)
	return s
}

type negative struct {
	name     string
	about    string
	state    string
	keywords []string
	mutate   func(*sample)
}

func (s *sample) discoveryDoc() map[string]any {
	return s.discovery()
}

func (s *sample) setDiscovery(d map[string]any) {
	// 发现文档是由各文件算出来的；要改它，就先把改好的文档存进 raw，再让 write 原样写出
	s.raw[contract.DiscoveryFile] = pretty(d)
}

func negatives() []negative {
	return []negative{
		{"catalog-schema-version-bumped", "清单文件的 schema_version 从 1 改成 2", contract.StateIncompatible,
			[]string{"schema_version"}, func(s *sample) { s.docs["python-status.json.gz"]["schema_version"] = 2 }},
		{"catalog-packages-key-renamed", "清单文件里的 packages 改名为 items", contract.StateIncompatible,
			[]string{"packages"}, func(s *sample) {
				d := s.docs["python-status.json.gz"]
				d["items"] = d["packages"]
				delete(d, "packages")
			}},
		{"catalog-status-value-unknown", "状态清单里出现约定之外的 status 取值", contract.StateIncompatible,
			[]string{"status"}, func(s *sample) {
				arr(s.docs["python-status.json.gz"]["packages"])[0].(map[string]any)["status"] = "building"
			}},
		{"catalog-version-holds-many-values", "把「已适配的 Python 版本」多个值写进现有的 version 字段（DevBox 会把全部适配包丢掉）", contract.StateIncompatible,
			[]string{"DevBox 状态目录"}, func(s *sample) {
				for _, e := range arr(s.docs["python-status.json.gz"]["packages"]) {
					obj(e)["version"] = "3.12, 3.13"
				}
			}},
		{"catalog-file-not-gzip", "文件名仍是 .json.gz，内容却是不压缩的 JSON", contract.StateIncompatible,
			[]string{"不是 gzip"}, func(s *sample) { s.raw["python-status.json.gz"] = s.content("python-status.json.gz") }},
		{"catalog-rows-total-as-string", "rows_total 从数字改成字符串", contract.StateIncompatible,
			[]string{"rows_total"}, func(s *sample) { s.docs["conan-packages.json.gz"]["rows_total"] = "23" }},
		{"catalog-timestamp-with-offset", "generated_at 不再是 UTC 的「年-月-日T时:分:秒Z」", contract.StateIncompatible,
			[]string{"generated_at"}, func(s *sample) { s.docs["npm-packages.json.gz"]["generated_at"] = "2026-12-20T17:00:04+08:00" }},
		{"manifest-packages-becomes-array", "manifest.json 的 packages 从对象改成数组", contract.StateIncompatible,
			[]string{"实际是 array"}, func(s *sample) {
				m := s.docs["manifest.json"]
				m["packages"] = []any{obj(m["packages"])}
			}},
		{"manifest-version-key-not-numeric", "版本键的最后一段不以数字开头（DevBox 会跳过这一版）", contract.StateIncompatible,
			[]string{"DevBox 清单"}, func(s *sample) {
				for _, p := range obj(s.docs["manifest.json"]["packages"]) {
					versions := obj(obj(p)["versions"])
					keys := make([]string, 0, len(versions))
					for key := range versions {
						keys = append(keys, key)
					}
					sort.Strings(keys)
					for _, key := range keys {
						parts := strings.SplitN(key, "/", 2)
						if len(parts) == 2 {
							versions[parts[0]+"/v"+parts[1]] = versions[key]
							delete(versions, key)
						}
					}
				}
			}},
		{"manifest-download-host-changed", "下载地址换到客户端白名单之外的主机", contract.StateIncompatible,
			[]string{"DevBox 清单", "不接受这个主机"}, func(s *sample) {
				for _, p := range obj(s.docs["manifest.json"]["packages"]) {
					for _, ver := range obj(obj(p)["versions"]) {
						obj(ver)["url"] = "https://downloads.example.invalid/pkg.tar.gz"
					}
				}
			}},
		{"brew-payload-becomes-object", "brew 签名清单的 payload 从数组改成对象（DevBox 一条配方都读不到）", contract.StateIncompatible,
			[]string{"payload", "DevBox brew 目录", "一条都读不到"}, func(s *sample) {
				s.docs[readers.BrewFile]["payload"] = `{"formulas":[]}`
			}},
		{"brew-formula-name-blank", "brew 签名清单里配方的 name 为空（DevBox 跳过这一条）", contract.StateIncompatible,
			[]string{"DevBox brew 目录", "读不到它了"}, func(s *sample) {
				var formulas []any
				_ = json.Unmarshal([]byte(str(s.docs[readers.BrewFile]["payload"])), &formulas)
				obj(formulas[0])["name"] = ""
				s.docs[readers.BrewFile]["payload"] = string(compact(formulas))
			}},
		{"discovery-protocol-version-lowered", "发现文档的 protocol_version 从 2 降到 1（三个客户端都拒收）", contract.StateIncompatible,
			[]string{"protocol_version", "DevBox 发现文档", "PolarisTerm 发现文档"}, func(s *sample) {
				d := s.discoveryDoc()
				d["protocol_version"] = 1
				s.setDiscovery(d)
			}},
		{"discovery-fingerprint-key-renamed", "发现文档里 python-status.json.gz 的指纹改了键名（DevBox 按原来的键名找不到下载地址）", contract.StateIncompatible,
			[]string{"catalog_fingerprints", "DevBox 发现文档"}, func(s *sample) {
				d := s.discoveryDoc()
				fps := obj(d["catalog_fingerprints"])
				fps["python-status.v2.json.gz"] = fps["python-status.json.gz"]
				delete(fps, "python-status.json.gz")
				s.setDiscovery(d)
			}},
		{"discovery-catalogs-python-status-removed", "发现文档里去掉 catalogs.python_status（PolarisTerm 就不再加载两份 Python 清单）", contract.StateIncompatible,
			[]string{"python_status", "PolarisTerm 清单加载条件"}, func(s *sample) {
				d := s.discoveryDoc()
				delete(obj(d["catalogs"]), "python_status")
				s.setDiscovery(d)
			}},
		{"discovery-repository-url-not-https", "仓库条目里的地址改成 http（PolarisTerm 会把整个条目剥掉）", contract.StateIncompatible,
			[]string{"https", "PolarisTerm 发现文档"}, func(s *sample) {
				d := s.discoveryDoc()
				obj(arr(d["repositories"])[0])["index"] = "http://pypi.cnb.cool/" + repo + "/pypi/-/packages/simple"
				s.setDiscovery(d)
			}},
		{"discovery-oversize", "发现文档超过网关 8192 字节的上限", contract.StateIncompatible,
			[]string{"上限"}, func(s *sample) {
				d := s.discoveryDoc()
				d["note"] = strings.Repeat("x", 9000)
				s.setDiscovery(d)
			}},
		{"discovery-fingerprint-bytes-wrong", "发现文档里 manifest.json 的字节数与文件对不上（只有「发布集一致性」核对能发现）", "指纹不一致",
			[]string{"bytes"}, func(s *sample) {
				d := s.discoveryDoc()
				obj(obj(d["catalog_fingerprints"])["manifest.json"])["bytes"] = 1
				s.setDiscovery(d)
			}},
	}
}
