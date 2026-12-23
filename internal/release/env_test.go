package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// 流水线「准备环境」那一步调用的 env.sh（《设计》第 4.2 节第 3 步、第 4.3 节）：用假的 python3 与 conan 核对它调了什么、
// 什么情况下停下，写出的设置文件组件读得懂。装 Conan 要联网，这里不真的装。
func TestEnvScript(t *testing.T) {
	bash, usrBin := gitShell(t)
	root := repoRoot(t)
	work := t.TempDir()
	slash := func(p string) string { return filepath.ToSlash(p) }
	tools, bin := filepath.Join(work, "tools"), filepath.Join(work, "bin")
	for _, d := range []string{tools, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 假的 python3 只认「-m venv <目录>」：在 <目录>/bin 里放假的 python 与 conan。
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(fakePython3), 0o755); err != nil {
		t.Fatal(err)
	}
	// 假的 python（也就是 pip）与 conan 是同一个脚本，按被叫的名字行事。
	if err := os.WriteFile(filepath.Join(tools, "faketool"), []byte(fakeTool), 0o755); err != nil {
		t.Fatal(err)
	}
	script := slash(filepath.Join(root, ".github", "publish", "env.sh"))
	requirements := slash(filepath.Join(root, ".github", "publish", "requirements-conan.txt"))
	log := slash(filepath.Join(work, "calls.log"))
	remotes := slash(filepath.Join(work, "remotes.txt"))
	// run 运行 env.sh 一次，返回退出码与输出；extra 是这一回另外带上的环境变量。
	run := func(extra map[string]string, args ...string) (int, string) {
		t.Helper()
		if extra == nil {
			extra = map[string]string{}
		}
		for _, k := range []string{"FAKE_PIP_FAIL", "FAKE_CONAN_VERSION"} {
			if _, ok := extra[k]; !ok {
				extra[k] = ""
			}
		}
		cmd := exec.Command(bash, append([]string{script}, args...)...)
		cmd.Env = append(os.Environ(), "PATH="+bashPath(bin, usrBin), "FAKE_LOG="+log, "FAKE_CONAN_STATE="+remotes,
			"FAKE_TOOL="+slash(filepath.Join(tools, "faketool")), "FAKE_PIP_FAIL="+extra["FAKE_PIP_FAIL"],
			"FAKE_CONAN_VERSION="+extra["FAKE_CONAN_VERSION"])
		out, err := cmd.CombinedOutput()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return code, string(out)
	}
	calls := func() string {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	install := slash(filepath.Join(work, "conan"))

	t.Run("装 Conan：只按带摘要的清单装，版本与清单相同", func(t *testing.T) {
		code, out := run(nil, "conan-install", install, requirements)
		if code != 0 {
			t.Fatalf("应以 0 退出（%d）：\n%s", code, out)
		}
		got := calls()
		venv := install + "/venv"
		for _, want := range []string{
			"python3 -m venv " + venv + "\n",
			"python -m pip install --disable-pip-version-check --no-cache-dir --only-binary=:all: " +
				"--require-hashes --index-url https://pypi.org/simple --requirement " + requirements + "\n",
			"conan --version\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("应调用：\n%s\n实际调用：\n%s", want, got)
			}
		}
		if n := strings.Count(got, "\n"); n != 3 {
			t.Errorf("除了建虚拟环境、pip、看版本以外不应调用别的：\n%s", got)
		}
		if !strings.Contains(out, "Conan：Conan version 2.30.0。") || !strings.Contains(out, "（15 个包，") {
			t.Errorf("说明里应写版本与包的个数：\n%s", out)
		}
	})
	t.Run("装 Conan：装上的版本与清单不同时停下", func(t *testing.T) {
		os.Remove(log)
		code, out := run(map[string]string{"FAKE_CONAN_VERSION": "9.9.9"}, "conan-install", install, requirements)
		if code != 1 {
			t.Fatalf("应以 1 退出（%d）：\n%s", code, out)
		}
		if !strings.Contains(out, "9.9.9") || !strings.Contains(out, "2.30.0") {
			t.Errorf("应写明装上的版本与清单里的版本：\n%s", out)
		}
	})
	t.Run("装 Conan：pip 装不上时停下并写出它的输出", func(t *testing.T) {
		os.Remove(log)
		code, out := run(map[string]string{"FAKE_PIP_FAIL": "1"}, "conan-install", install, requirements)
		if code != 1 {
			t.Fatalf("应以 1 退出（%d）：\n%s", code, out)
		}
		if !strings.Contains(out, "没有成功") || !strings.Contains(out, "假的 pip：装不上") {
			t.Errorf("应写明没有装上，并带上 pip 输出的末尾：\n%s", out)
		}
		if strings.Contains(calls(), "conan --version") {
			t.Errorf("装不上时不应该再看版本：\n%s", calls())
		}
	})
	t.Run("装 Conan：找不到清单时停下", func(t *testing.T) {
		code, out := run(nil, "conan-install", install, install+"/no-such.txt")
		if code != 1 || !strings.Contains(out, "找不到带摘要的清单") {
			t.Fatalf("应以 1 退出并写明原因（%d）：\n%s", code, out)
		}
	})

	home := slash(filepath.Join(work, "conan-home"))
	url1, url2 := "https://example.invalid/one/-/packages", "https://example.invalid/two/-/packages"
	t.Run("登记制品仓：新登记、地址相同不改、地址不同改掉", func(t *testing.T) {
		os.Remove(log)
		code, out := run(nil, "conan-remote", install, home, "ohpcd", url1)
		if code != 0 || !strings.Contains(out, "登记制品仓 ohpcd（不登录）。") {
			t.Fatalf("应登记并说明（%d）：\n%s", code, out)
		}
		if !strings.Contains(calls(), "conan remote add ohpcd "+url1+"\n") {
			t.Errorf("应调用 conan remote add：\n%s", calls())
		}
		code, out = run(nil, "conan-remote", install, home, "ohpcd", url1)
		if code != 0 || !strings.Contains(out, "已经登记，地址不变") {
			t.Fatalf("第二次登记相同的地址时应说明不改（%d）：\n%s", code, out)
		}
		if n := strings.Count(calls(), "conan remote add"); n != 1 {
			t.Errorf("地址相同时不应再登记：%s", calls())
		}
		code, out = run(nil, "conan-remote", install, home, "ohpcd", url2)
		if code != 0 || !strings.Contains(out, "已改成给出的地址") {
			t.Fatalf("地址不同时应改成给出的地址（%d）：\n%s", code, out)
		}
		if !strings.Contains(calls(), "conan remote add --force ohpcd "+url2+"\n") {
			t.Errorf("改地址应带 --force：\n%s", calls())
		}
		b, err := os.ReadFile(remotes)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != "ohpcd: "+url2+" [Verify SSL: True, Enabled: True]\n" {
			t.Errorf("改成给出的地址以后，登记的应只有新的这一条：%s", b)
		}
	})

	t.Run("写设置文件：组件读得懂，不写平台的数据库、不推送", func(t *testing.T) {
		tmp := slash(filepath.Join(work, "runner-temp"))
		outFile := filepath.Join(work, "etc", "config.yaml")
		code, out := run(nil, "config", slash(outFile), tmp, install)
		if code != 0 {
			t.Fatalf("应以 0 退出（%d）：\n%s", code, out)
		}
		if raw, err := os.ReadFile(outFile); err != nil || strings.Contains(string(raw), "\r") {
			t.Fatalf("设置文件应是 LF 行尾：%v", err)
		}
		cfg, err := config.Load(outFile)
		if err != nil {
			t.Fatal(err)
		}
		def := config.Default()
		if cfg.Platform.Write {
			t.Errorf("流水线里不写平台的数据库")
		}
		if cfg.Conan.Binary != install+"/venv/bin/conan" || cfg.Conan.Remote != "ohpcd" {
			t.Errorf("Conan 的程序与制品仓的名字不对：%s %s", cfg.Conan.Binary, cfg.Conan.Remote)
		}
		if cfg.Brew.RepoDir != tmp+"/brew-repo" || cfg.Brew.OutPath != tmp+"/data/brew-manifest.json" || cfg.Brew.RepoURL != def.Brew.RepoURL ||
			cfg.Brew.GenScript != def.Brew.GenScript {
			t.Errorf("brew 配方仓库检出的位置不对：%s %s", cfg.Brew.RepoDir, cfg.Brew.OutPath)
		}
		if cfg.Export.PushEnabled() || cfg.Export.DistroDir != tmp+"/distro" || cfg.Export.CheckoutDir != tmp+"/distro-data" {
			t.Errorf("流水线里不推送；export 用的两个目录应在临时目录下：push=%v %s %s", cfg.Export.PushEnabled(),
				cfg.Export.DistroDir, cfg.Export.CheckoutDir)
		}
		// 其余的项取组件的默认值（制品仓接口与文件列表页的地址、支持列表的几个公开地址）。
		if cfg.Registry.APIBase != def.Registry.APIBase || cfg.Files.IndexBase != def.Files.IndexBase ||
			cfg.Support.ListURL != def.Support.ListURL {
			t.Errorf("没有写的项应取默认值")
		}
	})
}

// fakePython3 是假的 python3：只认「-m venv <目录>」，在 <目录>/bin 里放假的 python 与 conan（FAKE_TOOL 指到的脚本）。
const fakePython3 = `#!/bin/bash
set -e
echo "python3 $*" >> "$FAKE_LOG"
if [ "$1" != "-m" ] || [ "$2" != "venv" ]; then
	echo "假的 python3 只认 -m venv <目录>，收到：$*" >&2
	exit 3
fi
mkdir -p "$3/bin"
cp "$FAKE_TOOL" "$3/bin/python"
cp "$FAKE_TOOL" "$3/bin/conan"
`

// fakeTool 是假的 python（当 pip 用）与 conan：调用的参数记进 FAKE_LOG；登记的制品仓记在 FAKE_CONAN_STATE。
// FAKE_PIP_FAIL 为 1 时 pip 失败；FAKE_CONAN_VERSION 是 conan 报的版本（没有写时是 2.30.0）。
const fakeTool = `#!/bin/bash
name="$(basename "$0")"
echo "$name $*" >> "$FAKE_LOG"
case "$name" in
python)
	if [ "$FAKE_PIP_FAIL" = "1" ]; then
		echo "假的 pip：装不上"
		exit 1
	fi
	;;
conan)
	case "$1" in
	--version)
		echo "Conan version ${FAKE_CONAN_VERSION:-2.30.0}"
		;;
	remote)
		case "$2" in
		list)
			if [ -f "$FAKE_CONAN_STATE" ]; then cat "$FAKE_CONAN_STATE"; else echo "conancenter: https://example.invalid [Verify SSL: True, Enabled: True]"; fi
			;;
		add)
			if [ "$3" = "--force" ]; then name=$4; url=$5; else name=$3; url=$4; fi
			awk -v key="$name:" '$1 != key' "$FAKE_CONAN_STATE" > "$FAKE_CONAN_STATE.new" 2>/dev/null || true
			mv "$FAKE_CONAN_STATE.new" "$FAKE_CONAN_STATE"
			echo "$name: $url [Verify SSL: True, Enabled: True]" >> "$FAKE_CONAN_STATE"
			;;
		esac
		;;
	esac
	;;
esac
`

// 流水线装 Conan 用的带摘要的清单：每个包的版本写明，至少一条 SHA-256；包就是探测运行装到的那 15 个（底稿第 5.2 节）。
func TestConanRequirementsFile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "publish", "requirements-conan.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\r") {
		t.Fatal("requirements-conan.txt 应是 LF 行尾")
	}
	nameLine := regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)==([A-Za-z0-9][A-Za-z0-9.+!-]*) \\$`)
	hashLine := regexp.MustCompile(`^    --hash=sha256:([0-9a-f]{64})( \\)?$`)
	var names []string
	current, hashes := "", 0
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, "#"):
		case nameLine.MatchString(line):
			if current != "" && hashes == 0 {
				t.Fatalf("%s 没有列出 SHA-256", current)
			}
			current = nameLine.FindStringSubmatch(line)[1]
			for _, n := range names {
				if n == current {
					t.Fatalf("%s 列了两次", current)
				}
			}
			names = append(names, current)
			hashes = 0
		case hashLine.MatchString(line):
			if current == "" {
				t.Fatalf("第 %d 行的摘要没有对应的包：%s", i+1, line)
			}
			hashes++
		default:
			t.Fatalf("第 %d 行不是认识的写法：%s", i+1, line)
		}
	}
	if hashes == 0 {
		t.Fatalf("%s 没有列出 SHA-256", current)
	}
	want := []string{"certifi", "charset-normalizer", "colorama", "conan", "distro", "fasteners", "idna", "Jinja2", "MarkupSafe",
		"patch-ng", "python-dateutil", "PyYAML", "requests", "six", "urllib3"}
	sort.Strings(names)
	sort.Strings(want)
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("清单里的包应是探测运行装到的那 15 个：\n%s", strings.Join(names, " "))
	}
}
