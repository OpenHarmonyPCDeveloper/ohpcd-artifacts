package readers

import (
	"encoding/json"
	"path"
	"strings"
)

// PolarisParseDiscovery 转写 PolarisTerm 的 discParse（src/main/devenv.ts 第 586–677 行）。
// protocol_version 不是数字或小于 2 时整体拒收（返回 nil）。
// 条目里只要有一个字符串值以 http:// 或 https:// 开头而主机不在白名单里，整个仓库条目被剥除。
// 三样（制品仓、仓库条目、运行时）一样都没有时也返回 nil。
func PolarisParseDiscovery(doc map[string]any) map[string]any {
	pv, ok := doc["protocol_version"].(json.Number)
	if !ok {
		return nil
	}
	if f, err := pv.Float64(); err != nil || f < 2 {
		return nil
	}
	out := map[string]any{"repositories": []any{}, "runtimes": map[string]any{}}

	if ar := obj(doc["artifact_repo"]); ar != nil {
		manifest := str(ar["manifest"])
		base := ""
		if b, isStr := ar["base"].(string); isStr && PolarisURLOk(b) {
			base = strings.TrimRight(b, "/")
		}
		if (manifest != "" && polarisHTTPS.MatchString(manifest) && PolarisURLOk(manifest)) || base != "" {
			schema := float64(1)
			if n, isNum := ar["manifest_schema"].(json.Number); isNum {
				if f, err := n.Float64(); err == nil {
					schema = f
				}
			}
			item := map[string]any{"manifest": manifest, "manifestSchema": schema}
			if manifest == "" {
				item["manifest"] = "manifest.json"
			}
			if base != "" {
				item["base"] = base
			}
			if b, isStr := ar["bootstrap"].(string); isStr {
				item["bootstrap"] = b
			}
			out["artifactRepo"] = item
		}
	}

	kindURL := map[string]string{"pip": "index", "npm": "registry", "conan": "remote", "brew": "site"}
	repos := []any{}
	for _, it := range arr(doc["repositories"]) {
		r := obj(it)
		id, isID := r["id"].(string)
		kind, isKind := r["kind"].(string)
		if r == nil || !isID || !isKind {
			continue
		}
		if len(PolarisBadURLs(it, "repositories."+id)) > 0 {
			continue
		}
		item := map[string]any{"id": id, "kind": kind, "languages": []any{}, "recommended": r["recommended"] == true}
		for from, to := range map[string]string{"role": "role", "scope": "scope", "catalog": "catalog", "search_api": "searchApi", "install_script": "installScript", "trusted_host": "trustedHost"} {
			if v, isStr := r[from].(string); isStr {
				item[to] = v
			}
		}
		if langs, isArr := r["languages"].([]any); isArr {
			ls := make([]any, 0, len(langs))
			for _, l := range langs {
				ls = append(ls, jsString(l))
			}
			item["languages"] = ls
		}
		if field := kindURL[kind]; field != "" {
			if u, isStr := r[field].(string); isStr {
				item["url"] = u
			}
		}
		repos = append(repos, item)
	}
	out["repositories"] = repos

	cats := map[string]string{}
	for k, v := range obj(doc["catalogs"]) {
		s, isStr := v.(string)
		if !isStr || s == "" {
			continue
		}
		switch {
		case polarisHTTPMaybe.MatchString(s):
			if PolarisURLOk(s) {
				cats[k] = s
			}
		case !strings.Contains(s, "://"):
			cats[k] = s
		}
	}
	if len(cats) > 0 {
		out["catalogs"] = cats
	}

	fps := map[string]any{}
	for fn, v := range obj(doc["catalog_fingerprints"]) {
		r := obj(v)
		if r == nil {
			continue
		}
		e := map[string]any{}
		if s := str(r["sha256"]); s != "" {
			e["sha256"] = s
		}
		if s := str(r["blob_sha"]); s != "" {
			e["blobSha"] = s
		}
		if len(e) > 0 {
			fps[fn] = e
		}
	}
	if len(fps) > 0 {
		out["catalogFingerprints"] = fps
	}

	if pa := obj(doc["platform_apis"]); pa != nil {
		if base, isStr := pa["base"].(string); isStr && PolarisURLOk(base) {
			paths := map[string]string{}
			for k, v := range pa {
				if s, isStr := v.(string); k != "base" && isStr && strings.HasPrefix(s, "/") && !strings.Contains(s, "://") {
					paths[k] = s
				}
			}
			out["platformApis"] = map[string]any{"base": base, "paths": paths}
		}
	}

	if s, isStr := doc["updated_at"].(string); isStr {
		out["updatedAt"] = s
	}

	runtimes := map[string]any{}
	for name, val := range obj(doc["runtimes"]) {
		rv := obj(val)
		if rv == nil {
			continue
		}
		boot, isStr := rv["bootstrap"].(string)
		if !isStr {
			continue
		}
		repos := []any{}
		if list, isArr := rv["package_repos"].([]any); isArr {
			for _, l := range list {
				repos = append(repos, jsString(l))
			}
		}
		runtimes[name] = map[string]any{"bootstrap": boot, "packageRepos": repos}
	}
	out["runtimes"] = runtimes

	if uc := obj(doc["update_check"]); uc != nil {
		if u, isStr := uc["url"].(string); isStr && PolarisURLOk(u) {
			out["updateCheck"] = map[string]any{"url": u}
		}
	}

	_, hasRepo := out["artifactRepo"]
	if !hasRepo && len(repos) == 0 && len(runtimes) == 0 {
		return nil
	}
	return out
}

// PolarisCatalogPlan 说明 PolarisTerm 能不能加载两份 Python 清单、走哪条下载路径（devenv.ts 第 1361–1418 行）：
// 发现文档里没有 catalogs.python_status 时两份都不加载；每份清单的指纹里有 blob_sha 走 "blob"，
// 没有 blob_sha 但制品仓带 base 时走 "base"，两者都没有就取不到（"none"）；文档里没有这份清单的路径是 "absent"。
func PolarisCatalogPlan(doc map[string]any) map[string]any {
	catPaths := map[string]string{}
	for k, v := range obj(doc["catalogs"]) {
		catPaths[k] = str(v)
	}
	base := ""
	if ar := obj(doc["artifactRepo"]); ar != nil {
		if b, isStr := ar["base"].(string); isStr {
			base = strings.TrimRight(b, "/")
		}
	}
	if catPaths["python_status"] == "" {
		return map[string]any{"loaded": false, "python_status": "absent", "python_packages": "absent"}
	}
	out := map[string]any{"loaded": true}
	fps := obj(doc["catalog_fingerprints"])
	for _, key := range []string{"python_status", "python_packages"} {
		rel := catPaths[key]
		if rel == "" {
			out[key] = "absent"
			continue
		}
		fn := path.Base(rel)
		fnGz := fn
		if !strings.HasSuffix(fn, ".gz") {
			fnGz = fn + ".gz"
		}
		fp := obj(fps[fn])
		if fp == nil {
			fp = obj(fps[fnGz])
		}
		form := "none"
		if str(fp["blob_sha"]) != "" {
			form = "blob"
		} else if base != "" {
			form = "base"
		}
		out[key] = form
	}
	return out
}

// PolarisCatalog 转写 PolarisTerm 重建清单索引的两段（devenv.ts 第 1421–1442 行）。
// 状态清单：按 name 建索引，值取 status、category、version，不做字符过滤。
// 版本清单：name 与 version 都非空的条目按 name 归组；这里不排序（读方按自己的比较规则排序，
// 排序规则不影响「改动前后读到的内容是否相同」的判断）。
func PolarisCatalog(statusDoc, versionsDoc map[string]any) map[string]any {
	status := map[string]map[string]any{}
	for _, e := range arr(statusDoc["packages"]) {
		p := obj(e)
		name := str(p["name"])
		if name == "" {
			continue
		}
		item := map[string]any{"status": p["status"], "category": p["category"], "version": p["version"]}
		if !truthy(p["status"]) {
			item["status"] = ""
		}
		status[name] = item
	}
	versions := map[string][]any{}
	for _, e := range arr(versionsDoc["packages"]) {
		p := obj(e)
		if !truthy(p["name"]) || !truthy(p["version"]) {
			continue
		}
		name := jsString(p["name"])
		versions[name] = append(versions[name], p["version"])
	}
	return map[string]any{"status": status, "versions": versions}
}
