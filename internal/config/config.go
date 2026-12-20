// Package config 读组件的设置文件。
//
// 设置文件只放不敏感的项。凭据不写进文件，运行时从环境变量读（见 Secrets）。
package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config 是设置文件的全部内容。没有写的项取默认值。
type Config struct {
	Registry Registry `yaml:"registry"`
	Files    Files    `yaml:"files"`
	Support  Support  `yaml:"support"`
}

// Registry 是制品仓接口的设置，默认值与平台后端现在的相同。
type Registry struct {
	Group           string   `yaml:"group"`            // 制品仓所在的组
	APIBase         string   `yaml:"api_base"`         // 接口的基地址
	WebBase         string   `yaml:"web_base"`         // 网页端的基地址
	Username        string   `yaml:"username"`         // HTTP Basic 认证的用户名
	Registries      []string `yaml:"registries"`       // 要同步的仓库名
	PurgeRegistries []string `yaml:"purge_registries"` // 允许删除旧行的仓库名
	PageSize        int      `yaml:"page_size"`        // 列包接口每页的条数
	TimeoutSeconds  int      `yaml:"timeout_seconds"`  // 单个请求的超时
	DetailThreads   int      `yaml:"detail_threads"`   // 同时取包详情的个数
}

// Files 是制品仓文件列表页的设置。
type Files struct {
	IndexBase             string `yaml:"index_base"`              // pip 索引的基地址（到 simple 为止）
	Threads               int    `yaml:"threads"`                 // 同时取页面的个数
	TimeoutSeconds        int    `yaml:"timeout_seconds"`         // 单个请求的超时
	RefetchUnchangedHours int    `yaml:"refetch_unchanged_hours"` // 标签没有变的包隔多少小时重新取一次页面
}

// Support 是支持列表同步用到的几个公开地址，默认值与平台后端现在的相同。
type Support struct {
	ListURL          string `yaml:"list_url"`           // 上游适配清单（Markdown）
	CategoryBase     string `yaml:"category_base"`      // 8 个分类文件的基地址
	NpmSearchURL     string `yaml:"npm_search_url"`     // npm 搜索接口
	GhContentsURL    string `yaml:"gh_contents_url"`    // 无需适配清单的目录列表
	GhRawBase        string `yaml:"gh_raw_base"`        // 无需适配清单的原始文件基地址
	NpmDownloadsBase string `yaml:"npm_downloads_base"` // npm 下载量接口的基地址
	TimeoutSeconds   int    `yaml:"timeout_seconds"`    // 单个请求的超时
}

// Default 是各项的默认值。
func Default() Config {
	return Config{
		Registry: Registry{
			Group:           "OpenHarmonyPCDeveloper",
			APIBase:         "https://api.cnb.cool",
			WebBase:         "https://cnb.cool",
			Username:        "cnb",
			Registries:      []string{"conan", "pypi"},
			PurgeRegistries: []string{"pypi"},
			PageSize:        50,
			TimeoutSeconds:  30,
			DetailThreads:   10,
		},
		Files: Files{
			IndexBase:             "https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple",
			Threads:               4,
			TimeoutSeconds:        30,
			RefetchUnchangedHours: 168,
		},
		Support: Support{
			ListURL:          "https://ohos-python.github.io/ohos-python-support-list/support_list.md",
			CategoryBase:     "https://raw.githubusercontent.com/ohos-python/ohos-python-support-list/main/data/categories",
			NpmSearchURL:     "https://registry.npmjs.org/-/v1/search",
			GhContentsURL:    "https://api.github.com/repos/ohos-ports/ohos-compatible-packages/contents/data",
			GhRawBase:        "https://raw.githubusercontent.com/ohos-ports/ohos-compatible-packages/main/data",
			NpmDownloadsBase: "https://api.npmjs.org/downloads/point/last-month",
			TimeoutSeconds:   30,
		},
	}
}

// Load 读设置文件。文件不存在时只用默认值；文件里写了的项覆盖默认值。
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("读设置文件 %s: %w", path, err)
	}
	if n := len(cfg.Registry.Registries); n == 0 {
		cfg.Registry.Registries = Default().Registry.Registries
	}
	if cfg.Registry.PageSize <= 0 {
		cfg.Registry.PageSize = Default().Registry.PageSize
	}
	if cfg.Registry.TimeoutSeconds <= 0 {
		cfg.Registry.TimeoutSeconds = Default().Registry.TimeoutSeconds
	}
	if cfg.Registry.DetailThreads <= 0 {
		cfg.Registry.DetailThreads = Default().Registry.DetailThreads
	}
	if cfg.Files.Threads <= 0 {
		cfg.Files.Threads = Default().Files.Threads
	}
	if cfg.Files.TimeoutSeconds <= 0 {
		cfg.Files.TimeoutSeconds = Default().Files.TimeoutSeconds
	}
	if cfg.Files.RefetchUnchangedHours < 0 {
		cfg.Files.RefetchUnchangedHours = Default().Files.RefetchUnchangedHours
	}
	if cfg.Support.TimeoutSeconds <= 0 {
		cfg.Support.TimeoutSeconds = Default().Support.TimeoutSeconds
	}
	return cfg, nil
}

// Secrets 是运行时从环境变量读到的凭据。它的值不写日志、不进运行记录。
type Secrets struct {
	RegistryUser      string // CNB_REGISTRY_USER
	RegistryToken     string // CNB_REGISTRY_TOKEN
	PurgeRegistries   string // CNB_PURGE_REGISTRIES：逗号分隔，写了就覆盖设置文件里的
	DatabaseURL       string // OHPCD_DB_URL：平台数据库，空表示不写平台的表
	GitPushToken      string // OHPCD_GIT_PUSH_TOKEN
	BrewJWSPrivateKey string // BREW_JWS_PRIVATE_KEY
	FingerprintsPath  string // DISCOVERY_FINGERPRINTS_PATH：不是凭据，但只在环境里给
	ControlToken      string // OHPCD_ARTIFACTS_CONTROL_TOKEN
}

// SecretsFromEnv 从环境变量读凭据。
func SecretsFromEnv() Secrets {
	return Secrets{
		RegistryUser:      os.Getenv("CNB_REGISTRY_USER"),
		RegistryToken:     os.Getenv("CNB_REGISTRY_TOKEN"),
		PurgeRegistries:   os.Getenv("CNB_PURGE_REGISTRIES"),
		DatabaseURL:       os.Getenv("OHPCD_DB_URL"),
		GitPushToken:      os.Getenv("OHPCD_GIT_PUSH_TOKEN"),
		BrewJWSPrivateKey: os.Getenv("BREW_JWS_PRIVATE_KEY"),
		FingerprintsPath:  os.Getenv("DISCOVERY_FINGERPRINTS_PATH"),
		ControlToken:      os.Getenv("OHPCD_ARTIFACTS_CONTROL_TOKEN"),
	}
}

// PurgeRegistries 返回允许删除旧行的仓库名：环境变量写了就用它，否则用设置文件里的。
func (c Config) PurgeRegistries(env Secrets) []string {
	if strings.TrimSpace(env.PurgeRegistries) != "" {
		var out []string
		for _, s := range strings.Split(env.PurgeRegistries, ",") {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return c.Registry.PurgeRegistries
}
