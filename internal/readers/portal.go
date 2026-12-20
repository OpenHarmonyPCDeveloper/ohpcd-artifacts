package readers

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

var portalHTTPS = regexp.MustCompile(`^https://`)

// 门户网页（ECS/web/src/lib/resources/load.ts）不解析压缩的清单文件，只读发现文档和 manifest.json。

// PortalUsableDiscovery 转写 isUsableDiscovery（load.ts 第 52–62 行）：
// repositories 是数组、artifact_repo 是对象、catalog_fingerprints 是对象，三者都满足才算可用。
func PortalUsableDiscovery(doc map[string]any) bool {
	if doc == nil {
		return false
	}
	_, repos := doc["repositories"].([]any)
	ar := obj(doc["artifact_repo"])
	fp := obj(doc["catalog_fingerprints"])
	return repos && ar != nil && fp != nil
}

// PortalManifestURL 转写 loadManifest 取地址的那一步（load.ts 第 87–89 行）：非空且以 https:// 开头才去取。
func PortalManifestURL(doc map[string]any) string {
	u := str(obj(doc["artifact_repo"])["manifest"])
	if !portalHTTPS.MatchString(u) {
		return ""
	}
	return u
}

// PortalManifestUsable 转写 loadManifest 取回清单后的检查（load.ts 第 96–98 行）：packages 必须是对象。
func PortalManifestUsable(manifest map[string]any) bool {
	return obj(manifest["packages"]) != nil
}

// ──────────────────────────────────────────────────────────────────
// 网关（ECS/backend/gateway/routers）：用指纹文件拼出发现文档，并把 manifest.json 整理成目录接口的应答
// ──────────────────────────────────────────────────────────────────

// GatewayInjectFingerprints 转写 discovery.py 里 _build_doc 的第四层（routers/discovery.py 第 252–270 行）：
// 指纹文件的 files 整体成为发现文档的 catalog_fingerprints，repo 成为 catalog_repo；
// files 里有 manifest.json 的 blob_sha 时，把它拼成内容寻址地址写进 artifact_repo.manifest。
// 返回注入后的文档（不改传入的 doc）。
func GatewayInjectFingerprints(doc, fingerprints map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range doc {
		out[k] = v
	}
	files := obj(fingerprints["files"])
	if len(files) == 0 {
		return out
	}
	out["catalog_fingerprints"] = files
	if repo := str(fingerprints["repo"]); repo != "" {
		out["catalog_repo"] = repo
	}
	mblob := str(obj(files["manifest.json"])["blob_sha"])
	if mblob != "" {
		repo := str(fingerprints["repo"])
		if repo == "" {
			repo = "OpenHarmonyPCDeveloper/distro"
		}
		ar := map[string]any{}
		for k, v := range obj(out["artifact_repo"]) {
			ar[k] = v
		}
		ar["manifest"] = "https://raw.atomgit.com/" + repo + "/blobs/" + mblob + "/manifest.json"
		out["artifact_repo"] = ar
	}
	return out
}

// GatewayStripHTTP 转写 _strip_http（discovery.py 第 274–298 行）：生产模式下，值以 http:// 或 // 开头的字段
// 被剥掉；仓库条目剥掉之后除 id、kind、languages、recommended、role 之外再没有非空字段时，整条移除。
func GatewayStripHTTP(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if s, isStr := e.(string); isStr && (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "//")) {
				continue
			}
			out[k] = GatewayStripHTTP(e)
		}
		return out
	case []any:
		list := []any{}
		for _, e := range x {
			cleaned := GatewayStripHTTP(e)
			if c := obj(cleaned); obj(e) != nil && c != nil {
				if _, hasID := c["id"]; hasID {
					payload := false
					for k, val := range c {
						switch k {
						case "id", "kind", "languages", "recommended", "role":
							continue
						}
						if truthy(val) {
							payload = true
						}
					}
					if !payload {
						continue
					}
				}
			}
			list = append(list, cleaned)
		}
		return list
	}
	return v
}

// GatewayNormalize 转写 runtimes.py 的 _normalize（routers/runtimes.py 第 262–334 行）：
// manifest.json 的每个包整理成一条目录记录，版本键按第一个 / 拆成「系统版本/版本号」，
// 版本按（系统版本，版本号）从高到低排序，包按名字排序；path 规范化后进 files。
func GatewayNormalize(manifest map[string]any) map[string]any {
	packages := []any{}
	files := map[string]any{}
	pkgMap := obj(manifest["packages"])
	for _, name := range sortedKeys(pkgMap) {
		pkg := obj(pkgMap[name])
		versions := []map[string]any{}
		verMap := obj(pkg["versions"])
		for _, key := range sortedKeys(verMap) {
			v := obj(verMap[key])
			sysver, version, _ := strings.Cut(key, "/")
			if version == "" {
				version = str(v["version"])
			}
			changelog := []map[string]string{}
			for _, e := range arr(v["changelog"]) {
				if c := obj(e); c != nil {
					changelog = append(changelog, map[string]string{"version": jsString(c["version"]), "date": jsString(c["date"]), "note": jsString(c["note"])})
				}
			}
			versions = append(versions, map[string]any{
				"id": key, "sysver": sysver, "version": version,
				"os": orDefault(v["os"], "ohos"), "arch": orDefault(v["arch"], ""), "kernel": orDefault(v["kernel"], ""),
				"path": orDefault(v["path"], ""), "url": orDefault(v["url"], ""), "sha256": orDefault(v["sha256"], ""),
				"size": orDefault(v["size"], json.Number("0")), "min_os_api": v["min_os_api"],
				"provides": orDefault(v["provides"], []any{}), "requires": orDefault(v["requires"], []any{}),
				"install": orDefault(v["install"], map[string]any{}), "format": orDefault(v["format"], ""),
				"hue_meta": orNull(v["hue_meta"]), "changelog": changelog, "channels": []string{},
			})
			if p := str(v["path"]); p != "" {
				files[normalizePath(p)] = map[string]any{"sha256": orDefault(v["sha256"], ""), "size": orDefault(v["size"], json.Number("0")), "url": orDefault(v["url"], "")}
			}
		}
		sort.SliceStable(versions, func(i, j int) bool {
			a, b := versions[i], versions[j]
			if str(a["sysver"]) != str(b["sysver"]) {
				return str(a["sysver"]) > str(b["sysver"])
			}
			return str(a["version"]) > str(b["version"])
		})
		packages = append(packages, map[string]any{
			"name": name, "category": orDefault(pkg["category"], "runtime"), "summary": orDefault(pkg["summary"], ""),
			"homepage": orDefault(pkg["homepage"], ""), "license": orDefault(pkg["license"], ""),
			"maintainer": orDefault(pkg["maintainer"], ""), "versions": versions,
		})
	}
	return map[string]any{
		"repo_base": "<raw>",
		"updated":   orDefault(manifest["updated"], ""), "schema_version": manifest["schema_version"],
		"channels": map[string]any{}, "packages": packages, "files": files,
	}
}

// orDefault 转写 v.get(key, default)：键不存在时用 default。
func orDefault(v, def any) any {
	if v == nil {
		return def
	}
	return v
}

// orNull 转写 v.get("hue_meta") or None：假值一律变成 None。
func orNull(v any) any {
	if !truthy(v) {
		return nil
	}
	return v
}

// normalizePath 转写 _normalize_path（runtimes.py 第 205–216 行）：去掉首尾空白与前导斜杠，
// 忽略空段与「.」，「..」抵消上一段。
func normalizePath(p string) string {
	parts := []string{}
	for _, seg := range strings.Split(strings.TrimSpace(p), "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, "/")
}
