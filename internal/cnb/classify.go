package cnb

import "strings"

// classifyRule 是一条分类规则：包名（或描述）里含有这个词就归入这个分类。
type classifyRule struct {
	keyword  string
	category string
}

// classifyRules 按优先级排列，先列的先用。移植自 ECS/backend/collector/package_classifier.py。
var classifyRules = []classifyRule{
	{"ffmpeg", "multimedia"},
	{"gst", "multimedia"},
	{"pulseaudio", "multimedia"},
	{"alsa", "multimedia"},
	{"sdl", "multimedia"},
	{"opengl", "graphic"},
	{"vulkan", "graphic"},
	{"skia", "graphic"},
	{"cairo", "graphic"},
	{"drm", "graphic"},
	{"curl", "network"},
	{"openssl", "network"},
	{"nghttp2", "network"},
	{"libuv", "network"},
	{"websocket", "network"},
	{"sqlite", "database"},
	{"leveldb", "database"},
	{"rocksdb", "database"},
	{"zlib", "compression"},
	{"brotli", "compression"},
	{"zstd", "compression"},
	{"lz4", "compression"},
	{"crypto", "security"},
	{"mbedtls", "security"},
	{"gnutls", "security"},
	{"json", "serialization"},
	{"xml", "serialization"},
	{"yaml", "serialization"},
	{"protobuf", "serialization"},
	{"spdlog", "logging"},
	{"glog", "logging"},
	{"log4", "logging"},
	{"gtest", "testing"},
	{"gmock", "testing"},
	{"benchmark", "testing"},
	{"qt", "ui"},
	{"gtk", "ui"},
	{"cmake", "build"},
	{"ninja", "build"},
	{"make", "build"},
}

// DefaultCategory 是没有规则命中时的分类。
const DefaultCategory = "uncategorized"

// Classify 按包名（可带描述作线索）推断分类。永远返回非空的分类。
func Classify(name, hint string) string {
	if name == "" {
		return DefaultCategory
	}
	// Conan 的包名可能带着 user/channel（如 ffmpeg/6.0）：只看第一段。
	base := strings.ToLower(strings.SplitN(name, "/", 2)[0])
	hintLower := strings.ToLower(hint)
	for _, r := range classifyRules {
		if strings.Contains(base, r.keyword) || (hintLower != "" && strings.Contains(hintLower, r.keyword)) {
			return r.category
		}
	}
	return DefaultCategory
}
