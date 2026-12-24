// Package config 读组件的设置文件。
//
// 设置文件只放不敏感的项。凭据不写进文件，运行时从环境变量读（见 Secrets）。
package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// Config 是设置文件的全部内容。没有写的项取默认值。
type Config struct {
	Registry Registry `yaml:"registry"`
	Files    Files    `yaml:"files"`
	Support  Support  `yaml:"support"`
	Conan    Conan    `yaml:"conan"`
	Brew     Brew     `yaml:"brew"`
	Export   Export   `yaml:"export"`

	Platform Platform `yaml:"platform"`
}

// Platform 是组件与平台数据库之间关系的设置。
type Platform struct {
	Write bool `yaml:"write"` // 切换以后为真：每件事写完自己的库以后，把这件事涉及的表写进平台的数据库。并行运行期间为假，组件只写自己的库
	// Tables 是 platform.tables：只写这几张表（约定的 9 张表的表名），没有写时这件事涉及的表都写。
	// 恰好是 python_wheels 与 python_packages 两张时是「只写 Python 两张表」的方式（PythonTables）；写了 python_wheels
	// 就只能是这两张。
	Tables []string `yaml:"tables"`
}

// Selected 报告 platform.tables 选没选这张表；没有写 platform.tables 时都选。
func (p Platform) Selected(table string) bool {
	if len(p.Tables) == 0 {
		return true
	}
	for _, t := range p.Tables {
		if strings.EqualFold(strings.TrimSpace(t), table) {
			return true
		}
	}
	return false
}

// PythonTables 报告是不是「只写 Python 两张表」的方式（设计第 8.7 节；架构会话第 41 条）：platform.tables 恰好是
// python_wheels 与 python_packages 两张。这种方式下 registry 只写这两张表，不写 reg_packages；python_packages 只插入
// 平台里没有的行，已有的行不改，不删任何行（不看 registry.purge_registries）；python_wheels 按文件名插入。
// 没有写 platform.tables（这件事涉及的表都写）或者还选了别的表时，不是这种方式。
func (p Platform) PythonTables() bool {
	return len(p.Tables) == 2 && p.Selected("python_wheels") && p.Selected("python_packages")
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
	IndexBase      string `yaml:"index_base"`      // pip 索引的基地址（到 simple 为止）
	Threads        int    `yaml:"threads"`         // 同时取页面的个数
	TimeoutSeconds int    `yaml:"timeout_seconds"` // 单个请求的超时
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

// Conan 是 Conan 采集的设置：在本机调用 conan 命令行。
type Conan struct {
	Binary string `yaml:"binary"` // conan 可执行文件
	Remote string `yaml:"remote"` // conan 里配置好的 remote 的名字
}

// Brew 是 brew 配方同步的设置：检出配方仓库、运行里面的生成脚本、取官方配方清单的条数。
type Brew struct {
	RepoURL     string `yaml:"repo_url"`     // 配方仓库
	RepoDir     string `yaml:"repo_dir"`     // 检出到本机的目录
	OutPath     string `yaml:"out_path"`     // 生成出来的配方清单
	GenScript   string `yaml:"gen_script"`   // 仓库里生成清单的脚本
	Python      string `yaml:"python"`       // 运行脚本的 Python
	CoreJWSURL  string `yaml:"core_jws_url"` // 官方配方清单
	TimeoutSecs int    `yaml:"timeout_secs"` // 取官方清单的超时
}

// Export 是导出发布集的设置。
type Export struct {
	RepoURL       string `yaml:"repo_url"`        // distro 仓库；组件从这里取 data 分支上一批的文件，也推送到这里
	Branch        string `yaml:"branch"`          // 发布集所在的分支
	RepoSlug      string `yaml:"repo_slug"`       // 指纹文件里记的仓库名
	DistroDir     string `yaml:"distro_dir"`      // distro 仓库的检出，两个生成脚本在这里；组件只读它
	CheckoutDir   string `yaml:"checkout_dir"`    // 组件自己的检出（推 data 分支用）
	CommitName    string `yaml:"commit_name"`     // 推送 data 分支时的提交人
	CommitEmail   string `yaml:"commit_email"`    // 推送 data 分支时的提交人邮箱
	Python        string `yaml:"python"`          // 运行 distro 仓库里脚本的 Python
	BrewManifest  string `yaml:"brew_manifest"`   // 生成 brew 签名文件用的配方清单（brew 这件事写出来的）
	BrewManifest2 string `yaml:"brew_manifest_2"` // 上面那个文件没有时用的备用清单（配方仓库自带的）
	IncludeWheels bool   `yaml:"include_wheels"`  // 是否发布 python-wheels.json.gz（切换的第 6 步打开）
	Push          *bool  `yaml:"push"`            // 导出后推不推送。没有写时推送；测试机上写 false，只生成、比较（命令行的 --no-push 相同）。不推送时组件不是发布者：指纹文件与配方清单写在数据目录里，不写网关读的那两个文件
}

// PushEnabled 报告导出后推不推送：没有写 push 时推送。
func (e Export) PushEnabled() bool { return e.Push == nil || *e.Push }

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
			IndexBase:      "https://pypi.cnb.cool/OpenHarmonyPCDeveloper/pypi/-/packages/simple",
			Threads:        4,
			TimeoutSeconds: 30,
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
		Conan: Conan{Binary: "conan", Remote: "ohpcd"},
		Brew: Brew{
			RepoURL:     "https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git",
			RepoDir:     "/opt/ohpcd-brew",
			OutPath:     "/opt/ohpcd-data/brew-manifest.json",
			GenScript:   "tools/gen_manifest.py",
			Python:      "python3",
			CoreJWSURL:  "https://harmonybrew.atomgit.com/api/formula.jws.json",
			TimeoutSecs: 120,
		},
		Export: Export{
			RepoURL:       "https://gitcode.com/OpenHarmonyPCDeveloper/distro.git",
			Branch:        "data",
			RepoSlug:      "OpenHarmonyPCDeveloper/distro",
			DistroDir:     "/opt/ohpcd-distro",
			CheckoutDir:   "/var/lib/ohpcd-artifacts/distro-data",
			CommitName:    "OHPCD Bot",
			CommitEmail:   "bot@ohpcd.atomgit.com",
			Python:        "python3",
			BrewManifest:  "/opt/ohpcd-data/brew-manifest.json",
			BrewManifest2: "/opt/ohpcd-brew/manifest.json",
		},
	}
}

// Load 读设置文件。文件不存在时只用默认值；文件里写了的项覆盖默认值。
func Load(path string) (Config, error) {
	cfg, def := Default(), Default()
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
	// platform.tables：去掉首尾空白与空项，合并重复的，表名统一成小写；表名要是约定的表之一。
	// 写了 python_wheels 时只能写这两张表（python_wheels 由 python_packages 里的行得出，不与别的表一起写）。
	var tables []string
	seen := map[string]bool{}
	for _, t := range cfg.Platform.Tables {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		if _, ok := platform.TableByName(t); !ok {
			return cfg, fmt.Errorf("设置文件 %s：platform.tables 里的 %s 不是约定的表", path, t)
		}
		seen[t] = true
		tables = append(tables, t)
	}
	cfg.Platform.Tables = tables
	if seen["python_wheels"] && !(len(tables) == 2 && seen["python_packages"]) {
		return cfg, fmt.Errorf("设置文件 %s：platform.tables 里有 python_wheels 时只能写 python_wheels 与 python_packages 这两张表", path)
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
	if cfg.Support.TimeoutSeconds <= 0 {
		cfg.Support.TimeoutSeconds = Default().Support.TimeoutSeconds
	}
	if cfg.Conan.Binary == "" {
		cfg.Conan.Binary = Default().Conan.Binary
	}
	if cfg.Conan.Remote == "" {
		cfg.Conan.Remote = Default().Conan.Remote
	}
	if cfg.Brew.RepoURL == "" || cfg.Brew.RepoDir == "" || cfg.Brew.OutPath == "" || cfg.Brew.GenScript == "" {
		cfg.Brew = Default().Brew
	}
	if cfg.Brew.Python == "" {
		cfg.Brew.Python = Default().Brew.Python
	}
	if cfg.Brew.CoreJWSURL == "" {
		cfg.Brew.CoreJWSURL = Default().Brew.CoreJWSURL
	}
	if cfg.Brew.TimeoutSecs <= 0 {
		cfg.Brew.TimeoutSecs = Default().Brew.TimeoutSecs
	}
	if cfg.Export.RepoURL == "" || cfg.Export.DistroDir == "" || cfg.Export.CheckoutDir == "" {
		cfg.Export = Default().Export
	}
	for _, pair := range [][2]*string{
		{&cfg.Export.Branch, &def.Export.Branch}, {&cfg.Export.RepoSlug, &def.Export.RepoSlug}, {&cfg.Export.CommitName, &def.Export.CommitName},
		{&cfg.Export.CommitEmail, &def.Export.CommitEmail}, {&cfg.Export.Python, &def.Export.Python},
		{&cfg.Export.BrewManifest, &def.Export.BrewManifest}, {&cfg.Export.BrewManifest2, &def.Export.BrewManifest2},
	} {
		if *pair[0] == "" {
			*pair[0] = *pair[1]
		}
	}
	return cfg, nil
}

// Secrets 是运行时从环境变量读到的凭据。它的值不写日志、不进运行记录。
type Secrets struct {
	RegistryUser      string // CNB_REGISTRY_USER
	RegistryToken     string // CNB_REGISTRY_TOKEN
	PurgeRegistries   string // CNB_PURGE_REGISTRIES：逗号分隔，写了就覆盖设置文件里的
	DatabaseURL       string // OHPCD_DB_URL：平台数据库。compare 用它只读；设置里 platform.write 为真时组件用它写平台的表
	GitPushToken      string // OHPCD_GIT_PUSH_TOKEN
	BrewJWSPrivateKey string // BREW_JWS_PRIVATE_KEY
	FingerprintsPath  string // DISCOVERY_FINGERPRINTS_PATH：不是凭据，但只在环境里给
	ControlToken      string // OHPCD_ARTIFACTS_CONTROL_TOKEN
	GitHubToken       string // GITHUB_API_TOKEN：流水线里由 Actions 提供。support 列「无需适配清单」的目录时访问 GitHub 的接口用它，只发给设置里的那一个主机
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
		GitHubToken:       os.Getenv("GITHUB_API_TOKEN"),
	}
}

// Credentials 是凭据的变量名与值，每项是「变量名, 值」。组件启动时把它们登记进 redact，
// 组件写出的文字里出现这些值的地方换成占位符。不是凭据的两项（PurgeRegistries、FingerprintsPath）不在里面。
func (s Secrets) Credentials() [][2]string {
	return [][2]string{
		{"CNB_REGISTRY_TOKEN", s.RegistryToken},
		{"OHPCD_DB_URL", s.DatabaseURL},
		{"OHPCD_GIT_PUSH_TOKEN", s.GitPushToken},
		{"OHPCD_ARTIFACTS_CONTROL_TOKEN", s.ControlToken},
		{"BREW_JWS_PRIVATE_KEY", s.BrewJWSPrivateKey},
		{"CNB_REGISTRY_USER", s.RegistryUser},
		{"GITHUB_API_TOKEN", s.GitHubToken},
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
