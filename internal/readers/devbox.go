package readers

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// DevBox 的五个目录服务各用一条字符规则过滤条目；不合规则的条目整条丢弃（不进界面，也到不了 shell）。
var (
	// PyCatalogService.safeToken（utils/PyCatalogService.ets 第 34–36 行）
	devboxStatusToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9@/._+\-]*$`)
	// PyVersionsService.parse（utils/PyVersionsService.ets 第 97–98 行）与 ConanCatalogService.parse
	// （utils/ConanCatalogService.ets 第 129–130 行）
	devboxVersionToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+\-]*$`)
	// NpmCatalogService.safeToken（utils/NpmCatalogService.ets 第 30–32 行）：首字符可以是 @（带作用域的包名）
	devboxNpmToken = regexp.MustCompile(`^[A-Za-z0-9@][A-Za-z0-9@/._+\-]*$`)
	// EnvStore.applyManifest（utils/EnvStore.ets 第 254、273、276 行）
	devboxPackageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+\-]*$`)
	devboxVersionKey  = regexp.MustCompile(`^[0-9][0-9a-zA-Z._+\-]*$`)
	devboxSHA256      = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// DevBoxResolveCatalogURL 转写 DiscoveryService.resolveCatalogUrl（DiscoveryService.ets 第 129–135 行）：
// 按「不带 .gz 的键」找 blob_sha，找不到再按「带 .gz 的键」找；找到就拼成内容寻址的下载地址，
// 找不到返回空串（调用方放弃本次拉取）。仓库路径写死在客户端里。
func DevBoxResolveCatalogURL(blobShas map[string]string, fileKey, filename string) string {
	sha := blobShas[fileKey]
	if sha == "" {
		sha = blobShas[fileKey+".gz"]
	}
	if sha == "" {
		return ""
	}
	return "https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/" + sha + "/" + filename
}

// DevBoxParseDiscovery 转写 DiscoveryService.parse（DiscoveryService.ets 第 263–355 行）。
// protocol_version 小于 2 时整体拒收（返回 nil）。结果只列从文档里读到的字段；
// 读不到的字段由 DevBox 用自己内置的缺省值，这里不列缺省值。
func DevBoxParseDiscovery(doc map[string]any) map[string]any {
	if jsNumber(doc["protocol_version"]) < 2 {
		return nil
	}
	fingerprints := map[string]string{}
	blobShas := map[string]string{}
	for key, entry := range obj(doc["catalog_fingerprints"]) {
		if e := obj(entry); e != nil {
			fingerprints[key] = str(e["sha256"])
			blobShas[key] = str(e["blob_sha"])
		}
	}
	pickURL := func(m map[string]any, key string) string {
		v := str(m[key])
		if !DevBoxValidURL(v) {
			return ""
		}
		return v
	}
	pipRepos := []map[string]string{}
	npmRepos := []map[string]string{}
	mavenRegistry := ""
	brew := map[string]string{}
	for _, item := range arr(doc["repositories"]) {
		r := obj(item)
		if r == nil {
			continue
		}
		repo := map[string]string{
			"id": str(r["id"]), "kind": str(r["kind"]), "role": str(r["role"]),
			"scope": str(r["scope"]), "tapName": str(r["tap_name"]), "trustedHost": str(r["trusted_host"]),
			"registry": pickURL(r, "registry"), "remote": pickURL(r, "remote"), "index": pickURL(r, "index"),
			"installScript": pickURL(r, "install_script"),
			"tapRepo":       pickURL(r, "tap_repo"), "tapCatalog": pickURL(r, "tap_catalog"),
			"corePackagesApi": pickURL(r, "core_packages_api"), "corePackagesUrl": pickURL(r, "core_packages_url"),
			"tapPackagesApi": pickURL(r, "tap_packages_api"), "tapPackagesUrl": pickURL(r, "tap_packages_url"),
		}
		if b, ok := r["recommended"].(bool); ok {
			repo["recommended"] = boolText(b)
		} else {
			repo["recommended"] = "false"
		}
		switch repo["kind"] {
		case "pip":
			pipRepos = append(pipRepos, repo)
		case "npm":
			npmRepos = append(npmRepos, repo)
		case "maven":
			if repo["recommended"] == "true" && repo["registry"] != "" {
				mavenRegistry = repo["registry"]
			}
		case "brew":
			if repo["installScript"] != "" {
				brew["installScript"] = repo["installScript"]
			}
			if repo["tapCatalog"] != "" {
				brew["catalog"] = repo["tapCatalog"] // 文档里的 catalog 键现在没有；有的话优先于 tap_catalog
			}
			if repo["tapRepo"] != "" {
				brew["tapRepo"] = repo["tapRepo"]
			}
			if repo["tapName"] != "" {
				brew["tapName"] = repo["tapName"]
			}
			if repo["corePackagesApi"] != "" {
				brew["corePackagesApi"] = repo["corePackagesApi"]
			}
			if repo["corePackagesUrl"] != "" {
				brew["corePackagesUrl"] = repo["corePackagesUrl"]
			}
			if repo["tapPackagesApi"] != "" {
				brew["tapPackagesApi"] = repo["tapPackagesApi"]
			}
			if repo["tapPackagesUrl"] != "" {
				brew["tapPackagesUrl"] = repo["tapPackagesUrl"]
			}
		}
	}
	bootstrapPath := ""
	if b := str(obj(doc["artifact_repo"])["bootstrap"]); b != "" {
		bootstrapPath = strings.TrimLeft(b, "/")
	}
	return map[string]any{
		"updatedAt": str(doc["updated_at"]), "bootstrapPath": bootstrapPath,
		"fingerprints": fingerprints, "blobShas": blobShas,
		"pipRepos": pipRepos, "npmRepos": npmRepos, "mavenRegistry": mavenRegistry, "brew": brew,
	}
}

// DevBoxCatalogURLForm 说明 DevBox 的五个下载方各自能不能从发现文档拼出下载地址：
// 值为 "blob" 表示能，"" 表示不能（发现文档的指纹里没有这个文件）。
func DevBoxCatalogURLForm(blobShas map[string]string) map[string]string {
	out := map[string]string{}
	for _, key := range []string{"manifest.json", "python-status.json", "python-packages.json", "npm-packages.json", "conan-packages.json"} {
		form := ""
		if DevBoxResolveCatalogURL(blobShas, key, key+".gz") != "" {
			form = "blob"
		}
		out[key] = form
	}
	return out
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// DevBoxPyStatus 转写 PyCatalogService.parse（PyCatalogService.ets 第 120–146 行）：
// 只读每个条目的 name、status、category、version；name 或 version 不合字符规则的条目丢弃。
func DevBoxPyStatus(doc map[string]any) []map[string]string {
	var out []map[string]string
	for _, e := range arr(doc["packages"]) {
		p := obj(e)
		if p == nil {
			continue
		}
		name, version := str(p["name"]), str(p["version"])
		if !devboxStatusToken.MatchString(name) || !devboxStatusToken.MatchString(version) {
			continue
		}
		out = append(out, map[string]string{"name": name, "status": str(p["status"]), "category": str(p["category"]), "version": version})
	}
	return out
}

// DevBoxPyVersions 转写 PyVersionsService.parse（PyVersionsService.ets 第 83–112 行）：
// name 与 version 都不能为空，且都不含 @ 和 /；按包名归组，组内按版本号从高到低排序（比较规则见 verCmpDesc）。
func DevBoxPyVersions(doc map[string]any) map[string][]string {
	m := map[string][]string{}
	for _, e := range arr(doc["packages"]) {
		p := obj(e)
		if p == nil {
			continue
		}
		name, ver := str(p["name"]), str(p["version"])
		if name == "" || ver == "" || !devboxVersionToken.MatchString(name) || !devboxVersionToken.MatchString(ver) {
			continue
		}
		m[name] = append(m[name], ver)
	}
	for _, list := range m {
		sort.SliceStable(list, func(i, j int) bool { return verCmpDesc(list[i], list[j]) < 0 })
	}
	return m
}

// verCmpDesc 转写 PyVersionsService.verCmpDesc（PyVersionsService.ets 第 115–125 行）：
// 从第一个不是数字或小数点的字符起截掉，按小数点拆成几段逐段比较，缺的段按 0。
func verCmpDesc(a, b string) int {
	pa := strings.Split(versionHead(a), ".")
	pb := strings.Split(versionHead(b), ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		x, y := 0.0, 0.0
		if i < len(pa) {
			x = jsNumber(pa[i])
		}
		if i < len(pb) {
			y = jsNumber(pb[i])
		}
		if x != y {
			if y > x {
				return -1
			}
			return 1
		}
	}
	return 0
}

func versionHead(s string) string {
	for i, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return s[:i]
		}
	}
	return s
}

// DevBoxNpm 转写 NpmCatalogService.parse（NpmCatalogService.ets 第 103–127 行）：
// 读 name、type、version、scope；name 或 version 不合字符规则的条目丢弃。
func DevBoxNpm(doc map[string]any) []map[string]string {
	var out []map[string]string
	for _, e := range arr(doc["packages"]) {
		p := obj(e)
		if p == nil {
			continue
		}
		name, version := str(p["name"]), str(p["version"])
		if !devboxNpmToken.MatchString(name) || !devboxNpmToken.MatchString(version) {
			continue
		}
		out = append(out, map[string]string{"name": name, "type": str(p["type"]), "version": version, "scope": str(p["scope"])})
	}
	return out
}

// DevBoxConan 转写 ConanCatalogService.parse（ConanCatalogService.ets 第 115–141 行）：
// name 与 version 都不能为空，且都只含字母、数字和 . _ + -。
func DevBoxConan(doc map[string]any) []map[string]string {
	var out []map[string]string
	for _, e := range arr(doc["packages"]) {
		p := obj(e)
		if p == nil {
			continue
		}
		name, ver := str(p["name"]), str(p["version"])
		if name == "" || ver == "" || !devboxVersionToken.MatchString(name) || !devboxVersionToken.MatchString(ver) {
			continue
		}
		out = append(out, map[string]string{"name": name, "version": ver})
	}
	return out
}

// DevBoxManifest 转写 EnvStore.applyManifest（utils/EnvStore.ets 第 239–310 行）。
// 包名不合规则的包整个跳过；版本键按 / 拆开，最后一段是不以数字开头的版本时跳过这一版；
// sha256 不是「空或 64 位小写十六进制」时跳过这一版；url 不合白名单时置空。
// 返回空 map 表示 DevBox 判定这份清单不可用（JSON 解析失败的情形在调用方处理）。
func DevBoxManifest(doc map[string]any) map[string]any {
	out := map[string]any{}
	packages := obj(doc["packages"])
	for _, name := range sortedKeys(packages) {
		if !devboxPackageName.MatchString(name) {
			continue
		}
		pkg := obj(packages[name])
		if pkg == nil {
			continue
		}
		list := []map[string]any{}
		for _, key := range sortedKeys(obj(pkg["versions"])) {
			info := obj(obj(pkg["versions"])[key])
			if info == nil {
				continue
			}
			seg := strings.Split(key, "/")
			verClean := key
			if len(seg) > 1 {
				verClean = seg[len(seg)-1]
			}
			if !devboxVersionKey.MatchString(verClean) {
				continue
			}
			shaClean := str(info["sha256"])
			if shaClean != "" && !devboxSHA256.MatchString(shaClean) {
				continue
			}
			u := str(info["url"])
			if !DevBoxValidURL(u) {
				u = ""
			}
			kernel := ""
			if len(seg) > 1 {
				kernel = seg[0]
			}
			list = append(list, map[string]any{
				"ver": verClean, "kernel": kernel, "sizeBytes": jsNumber(info["size"]),
				"sha256": shaClean, "path": str(info["path"]), "provides": jsJSON(info["provides"], []any{}),
				"url": u, "installRaw": rawOr(info, "install"), "activateRaw": rawOr(info, "activate"),
				"uninstallRaw": rawOr(info, "uninstall"),
			})
		}
		out[name] = map[string]any{
			"summary": str(pkg["summary"]), "category": str(pkg["category"]), "homepage": str(pkg["homepage"]),
			"license": str(pkg["license"]), "maintainer": str(pkg["maintainer"]), "versions": list,
		}
	}
	return out
}

// BrewFile 是 brew 的签名清单文件在发布集里的文件名。
const BrewFile = "ohpcd-brew-formula.jws.json"

// BrewPayload 解析 brew 签名清单文件外层的 payload（一段 JSON 文本，内容是配方数组）。
// 解析不了时返回 nil。
func BrewPayload(doc map[string]any) []any {
	var list []any
	dec := json.NewDecoder(strings.NewReader(str(doc["payload"])))
	dec.UseNumber()
	if err := dec.Decode(&list); err != nil {
		return nil
	}
	return list
}

// DevBoxBrewFormulas 转写 BrewCatalogService 里 CatalogStore.parse（utils/BrewCatalogService.ets 第 147–180 行）。
// DevBox 从网关的 /api/ohpcd-brew/formula.jws.json 取这个文件（网关转到 data 分支上的文件）。
// name 为空的配方跳过；其余字段原样取出，executables 与 dependencies 不是数组时按空数组处理。
// 解析失败与一条配方都没有时 DevBox 都得到空列表，这里返回空列表。
func DevBoxBrewFormulas(doc map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, e := range BrewPayload(doc) {
		f := obj(e)
		if f == nil {
			continue
		}
		name := str(f["name"])
		if name == "" {
			continue
		}
		versions := obj(f["versions"])
		out = append(out, map[string]any{
			"name": name, "desc": str(f["desc"]), "version": str(versions["stable"]), "tap": str(f["tap"]),
			"homepage": str(f["homepage"]), "license": str(f["license"]),
			"executables": jsJSON(f["executables"], []any{}), "dependencies": jsJSON(f["dependencies"], []any{}),
			"caveats":    str(f["caveats"]),
			"kegOnly":    f["keg_only"] == true,
			"deprecated": f["deprecated"] == true,
		})
	}
	return out
}

// jsJSON 转写 JSON.stringify(x || fallback)：x 是假值（不存在、空数组、空串等）时用 fallback。
func jsJSON(v, fallback any) string {
	if !truthy(v) {
		v = fallback
	}
	return Canon(v)
}

// rawOr 转写 x !== undefined ? JSON.stringify(x) : fallback：键不存在时用 fallback，键存在（哪怕是 null）就序列化。
func rawOr(m map[string]any, key string) string {
	v, has := m[key]
	if !has {
		return ""
	}
	return Canon(v)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case json.Number:
		return jsNumber(x) != 0
	}
	return true
}
