package readers

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// 两个客户端各自写死一份允许的主机名后缀，而且两边不完全相同：
// DevBox 的白名单里没有 volces.com 与 gitcode.com；PolarisTerm 的里有 volces.com、没有 gitcode.com，
// 清华的域名写得比 DevBox 宽（tsinghua.edu.cn）。

var devboxURLChars = regexp.MustCompile(`^[A-Za-z0-9:/._?&=%,#-]+$`)

var devboxHostWhitelist = []string{
	"cnb.cool", "atomgit.com", "npmjs.org", "npmmirror.com",
	"pypi.org", "tuna.tsinghua.edu.cn", "aliyun.com", "huaweicloud.com", "tencent.com",
}

var (
	polarisHTTPS     = regexp.MustCompile(`(?i)^https://`)
	polarisHTTPMaybe = regexp.MustCompile(`(?i)^https?://`)
	polarisHostAllow = regexp.MustCompile(`(?i)(^|\.)(volces\.com|cnb\.cool|atomgit\.com|npmmirror\.com|npmjs\.org|pypi\.org|tsinghua\.edu\.cn|aliyun\.com|huaweicloud\.com|tencent\.com)$`)
)

// DevBoxValidURL 转写 DevBox 的 DiscoveryService.validUrl（utils/DiscoveryService.ets 第 367–383 行）：
// 必须以 https:// 开头；整串只允许列出的字符；主机名（小写后）等于白名单里的一项，或以「. + 一项」结尾。
func DevBoxValidURL(u string) bool {
	if !strings.HasPrefix(u, "https://") {
		return false
	}
	if !devboxURLChars.MatchString(u) {
		return false
	}
	rest := u[len("https://"):]
	host := rest
	if i := strings.IndexAny(rest, "/:"); i >= 0 {
		host = rest[:i]
	}
	host = strings.ToLower(host)
	for _, h := range devboxHostWhitelist {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// DevBoxHostAllowed 只判断主机名是否在 DevBox 的白名单里。
func DevBoxHostAllowed(host string) bool {
	host = strings.ToLower(host)
	for _, h := range devboxHostWhitelist {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// PolarisHostAllowed 只判断主机名是否在 PolarisTerm 的白名单里。
func PolarisHostAllowed(host string) bool {
	return polarisHostAllow.MatchString(strings.ToLower(host))
}

// PolarisURLOk 转写 PolarisTerm 的 discUrlOk（src/main/devenv.ts 第 570–573 行）：
// 必须是字符串、以 https:// 开头（不分大小写）、能解析出主机名，且主机名匹配白名单。
func PolarisURLOk(u string) bool {
	if !polarisHTTPS.MatchString(u) {
		return false
	}
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	return polarisHostAllow.MatchString(pu.Hostname())
}

// PolarisBadURLs 转写 discBadUrls（devenv.ts 第 576–583 行）：递归收集对象里所有「以 http:// 或 https://
// 开头（不分大小写）却不合白名单」的字符串值的路径；返回空表示全部合法。
func PolarisBadURLs(v any, prefix string) []string {
	switch x := v.(type) {
	case []any:
		var out []string
		for i, e := range x {
			out = append(out, PolarisBadURLs(e, fmt.Sprintf("%s[%d]", prefix, i))...)
		}
		return out
	case map[string]any:
		var out []string
		for k, e := range x {
			out = append(out, PolarisBadURLs(e, prefix+"."+k)...)
		}
		return out
	case string:
		if polarisHTTPMaybe.MatchString(x) && !PolarisURLOk(x) {
			return []string{prefix}
		}
	}
	return nil
}
