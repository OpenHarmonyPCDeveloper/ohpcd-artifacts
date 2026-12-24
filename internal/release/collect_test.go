package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeArtifacts 是假的组件程序（collect.sh 调用的那一个）：认 due 与四件事。每一次调用在 $FAKE_LOG 里记一行，
// 写明是哪一件事、带没带制品仓的令牌、GITHUB_API_TOKEN 与 CONAN_HOME、各个目录与设置文件是什么、due 带的是 --jobs 还是 --all。
// $FAKE_DUE 是假的 due 写出的文件（每一件事一行「事名 run」或「事名 skip」）。其余几个 FAKE_* 让某一件事按需要出错：
//
//	FAKE_REGISTRY_EXIT  registry 以这个退出码结束；FAKE_FAIL_JOB 是以 1 结束的那件事；
//	FAKE_SUPPORT_HOT_ERROR 设了时 support 的输出里带 hot_error；
//	FAKE_LOG_LINES 设了时，出错的那件事先往标准错误写这么多行日志（核对 collect.sh 只写出最后 30 行）。
const fakeArtifacts = `#!/usr/bin/env bash
set -euo pipefail
job=$1
shift
write="" data="" run="" config="" jobs="" all=""
while [ $# -gt 0 ]; do
	case $1 in
		--write) write=$2; shift 2 ;;
		--data-dir) data=$2; shift 2 ;;
		--run-dir) run=$2; shift 2 ;;
		--config) config=$2; shift 2 ;;
		--jobs) jobs=$2; shift 2 ;;
		--all) all=1; shift ;;
		*) echo "假的组件程序不认识参数：$1" >&2; exit 2 ;;
	esac
done
echo "$job|token=${CNB_REGISTRY_TOKEN:-无}|user=${CNB_REGISTRY_USER:-无}|github=${GITHUB_API_TOKEN:-无}|home=${CONAN_HOME:-无}|data=$data|run=$run|config=$config|jobs=$jobs|all=$all" >> "$FAKE_LOG"
# noise：出错以前先写几行日志。最后三行是一个带令牌的写法、一个 450 个字符的长行、一行普通的日志。
noise() {
	for ((i = 1; i <= ${FAKE_LOG_LINES:-0}; i++)); do echo "日志第 $i 行" >&2; done
	[ -z "${FAKE_LOG_LINES:-}" ] || { echo "Authorization: Bearer abc123DEF456-xyz" >&2; printf '长行%s\n' "$(head -c 450 /dev/zero | tr '\0' x)" >&2; echo "最后一条普通的日志" >&2; }
}
case $job in
	due)
		cp "$FAKE_DUE" "$write"
		echo '{"result":{},"elapsed_seconds":0}'
		;;
	registry)
		echo '{"result":{"ok":true},"elapsed_seconds":0.5}'
		if [ -n "${FAKE_REGISTRY_EXIT:-}" ]; then
			noise
			echo "registry 出错: 假的出错信息" >&2
			exit "$FAKE_REGISTRY_EXIT"
		fi
		;;
	support)
		hot=""
		[ -z "${FAKE_SUPPORT_HOT_ERROR:-}" ] || hot=',"hot_error":"制品仓 pypi 的第 1 页没有取到：HTTP 401"'
		echo "{\"result\":{\"ok\":true$hot},\"elapsed_seconds\":0.1}"
		if [ "${FAKE_FAIL_JOB:-}" = support ]; then
			noise
			echo "support 出错: 假的出错信息" >&2
			exit 1
		fi
		;;
	conan | brew)
		echo '{"result":{"ok":true},"elapsed_seconds":0.1}'
		if [ "${FAKE_FAIL_JOB:-}" = "$job" ]; then
			noise
			echo "$job 出错: 假的出错信息" >&2
			exit 1
		fi
		;;
	*) echo "假的组件程序不认识：$job" >&2; exit 2 ;;
esac
`

// 流水线「采集」那一步调用的 collect.sh（《设计》第 4.2 节第 4 步、第 6 节）：用假的组件程序核对它的次序与取舍——
// 运行哪几件、令牌只交给哪两件、每件事带着哪些目录、手动运行没有指定时怎样、制品仓的认证失败时怎样、别的失败时怎样。
// 按天判断与采集本身的测试在 internal/jobs（due 与各件事），这里不联网。
func TestCollectScript(t *testing.T) {
	bash, usrBin := gitShell(t)
	root := repoRoot(t)
	script := filepath.ToSlash(filepath.Join(root, ".github", "publish", "collect.sh"))
	slash := func(p string) string { return filepath.ToSlash(p) }
	work := t.TempDir()
	bin := filepath.Join(work, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	program := slash(filepath.Join(bin, "ohpcd-artifacts"))
	if err := os.WriteFile(program, []byte(fakeArtifacts), 0o755); err != nil {
		t.Fatal(err)
	}
	config := slash(filepath.Join(work, "config.yaml"))
	if err := os.WriteFile(config, []byte("platform:\n  write: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(work, "conan-home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	due, log := slash(filepath.Join(work, "due.txt")), slash(filepath.Join(work, "calls.log"))
	outputsFile := slash(filepath.Join(work, "outputs"))

	type call struct{ job, token, user, github, home, data, run, config, jobs, all string }
	field := func(parts []string, key string) string {
		for _, p := range parts[1:] {
			if strings.HasPrefix(p, key+"=") {
				return strings.TrimPrefix(p, key+"=")
			}
		}
		return ""
	}
	// calls 读假的组件程序记下的每一次调用。
	calls := func() []call {
		b, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var out []call
		for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if line == "" {
				continue
			}
			parts := strings.Split(line, "|")
			out = append(out, call{parts[0], field(parts, "token"), field(parts, "user"), field(parts, "github"), field(parts, "home"),
				field(parts, "data"), field(parts, "run"), field(parts, "config"), field(parts, "jobs"), field(parts, "all")})
		}
		return out
	}
	names := func(cs []call) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.job)
		}
		return strings.Join(out, ",")
	}
	// run 让 due 给出 dueLines，运行 collect.sh 一次；extra 是这一回另外带上的环境变量，chosen 是最后一个参数：
	// 手动指定的几件、「-」（按天判断）或者空（手动运行没有指定）。
	run := func(dueLines string, extra map[string]string, chosen string) (code int, out string, written string) {
		t.Helper()
		if err := os.WriteFile(due, []byte(dueLines), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(log, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// GitHub 给每一步一个新的输出文件；这里每次运行以前清空它。
		if err := os.WriteFile(outputsFile, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		tmp := filepath.Join(work, "runner-temp")
		if err := os.RemoveAll(tmp); err != nil {
			t.Fatal(err)
		}
		env := append(os.Environ(), "PATH="+bashPath(bin, usrBin), "FAKE_LOG="+log, "FAKE_DUE="+due,
			"CONAN_HOME="+slash(home), "CNB_REGISTRY_TOKEN=t-secret", "CNB_REGISTRY_USER=cnb", "GITHUB_API_TOKEN=test-gh-0123456789")
		for _, k := range []string{"FAKE_REGISTRY_EXIT", "FAKE_FAIL_JOB", "FAKE_SUPPORT_HOT_ERROR", "FAKE_LOG_LINES"} {
			env = append(env, k+"="+extra[k])
		}
		if v, ok := extra["CONAN_HOME"]; ok {
			env = append(env, "CONAN_HOME="+v)
		}
		args := []string{script, "run", program, slash(tmp), config, outputsFile}
		if chosen != "" {
			args = append(args, chosen)
		}
		cmd := exec.Command(bash, args...)
		cmd.Env = env
		cmd.Dir = root
		outb, err := cmd.CombinedOutput()
		code = 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		ob, _ := os.ReadFile(outputsFile)
		return code, string(outb), string(ob)
	}
	all := "registry run\nconan run\nsupport run\nbrew run\n"

	// 1. 按天判断（最后一个参数是「-」）：conan 今天已经成功运行过，不运行它；其余按 registry、support、brew 的次序运行。
	// 制品仓的令牌只交给 registry 与 support；GITHUB_API_TOKEN 只交给 support。
	code, out, outputs := run("registry run\nconan skip\nsupport run\nbrew run\n", nil, "-")
	if code != 0 {
		t.Fatalf("退出码应是 0，得到 %d：\n%s", code, out)
	}
	cs := calls()
	if got := names(cs); got != "due,registry,support,brew" {
		t.Errorf("应当先按天判断，再依次运行 registry、support、brew，得到 %s", got)
	}
	for _, c := range cs {
		if c.home != slash(home) || c.config != config || !strings.HasSuffix(c.data, "/runner-temp/data") || !strings.HasSuffix(c.run, "/runner-temp/run") {
			t.Errorf("%s 运行时带的环境或目录不对：%+v", c.job, c)
		}
		wantToken, wantUser := "无", "无"
		if c.job == "due" || c.job == "registry" || c.job == "support" {
			wantToken, wantUser = "t-secret", "cnb"
		}
		if c.token != wantToken || c.user != wantUser {
			t.Errorf("%s 运行时令牌应当是 %s，得到 %s / %s", c.job, wantToken, c.token, c.user)
		}
		wantGitHub := "无"
		if c.job == "support" {
			wantGitHub = "test-gh-0123456789"
		}
		if c.github != wantGitHub {
			t.Errorf("%s 运行时 GITHUB_API_TOKEN 应当是 %s，得到 %s", c.job, wantGitHub, c.github)
		}
	}
	if cs[0].jobs != "" || cs[0].all != "" || !strings.HasSuffix(cs[0].data, "/data") {
		t.Errorf("按天判断时 due 不带 --jobs，也不带 --all：%+v", cs[0])
	}
	if outputs != "jobs=registry,support,brew\ntoken_failed=false\n" {
		t.Errorf("输出文件的内容不对：%q", outputs)
	}
	for _, want := range []string{"今天已经成功运行过、这一次不运行的：conan", "registry：成功", "support：成功", "brew：成功"} {
		if !strings.Contains(out, want) {
			t.Errorf("说明里应有「%s」：\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(work, "runner-temp", "out", "registry.json")); err != nil {
		t.Errorf("应把 registry 的输出存成 out/registry.json：%v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "runner-temp", "out", "conan.json")); err == nil {
		t.Error("conan 没有运行，不该有它的输出")
	}

	// 2. 手动指定的几件交给 due 的 --jobs；手动运行没有指定时（最后一个参数是空的）due 带 --all，不做判断。
	if code, out, _ = run(all, nil, "brew,support"); code != 0 {
		t.Fatalf("退出码应是 0，得到 %d：\n%s", code, out)
	} else if c := calls()[0]; c.jobs != "brew,support" || c.all != "" {
		t.Errorf("手动指定的几件应原样交给 due 的 --jobs，得到 %+v", c)
	}
	if code, out, _ = run(all, nil, ""); code != 0 {
		t.Fatalf("手动运行没有指定时退出码应是 0，得到 %d：\n%s", code, out)
	} else if c := calls()[0]; c.all != "1" || c.jobs != "" {
		t.Errorf("手动运行没有指定时 due 应带 --all、不带 --jobs，得到 %+v", c)
	}

	// 3. 制品仓的认证失败（registry 以 4 退出）：不算失败，其余的几件照常运行，token_failed 是 true。
	code, out, outputs = run(all, map[string]string{"FAKE_REGISTRY_EXIT": "4"}, "")
	if code != 0 || outputs != "jobs=registry,conan,support,brew\ntoken_failed=true\n" {
		t.Errorf("认证失败时退出码应是 0、token_failed 应是 true：退出码 %d，输出 %q", code, outputs)
	}
	if got := names(calls()); got != "due,registry,conan,support,brew" {
		t.Errorf("认证失败时其余的几件照常运行，得到 %s", got)
	}
	for _, want := range []string{"这一期不建 Release", "假的出错信息", "registry 日志的最后 30 行："} {
		if !strings.Contains(out, want) {
			t.Errorf("说明里应有「%s」：\n%s", want, out)
		}
	}

	// 4. registry 因为别的原因失败：立刻停下，退出码是 1，后面的几件不再运行。
	if code, out, outputs = run(all, map[string]string{"FAKE_REGISTRY_EXIT": "1"}, ""); code != 1 {
		t.Errorf("别的失败时退出码应是 1，得到 %d：\n%s", code, out)
	} else if got := names(calls()); got != "due,registry" || !strings.Contains(outputs, "token_failed=false") {
		t.Errorf("失败后不该再运行后面的几件：%s，输出 %q", got, outputs)
	}

	// 5. support 失败：它后面的 brew 不再运行。它的日志的最后 30 行写进说明与运行日志（假的组件程序写了 38 行，再加最后一行出错）：
	//    带「Bearer 令牌」的写法被遮住，太长的行只留前 400 个字符。
	if code, out, _ = run(all, map[string]string{"FAKE_FAIL_JOB": "support", "FAKE_LOG_LINES": "35"}, ""); code != 1 {
		t.Errorf("support 失败时退出码应是 1，得到 %d", code)
	} else if got := names(calls()); got != "due,registry,conan,support" {
		t.Errorf("support 失败后不该再运行 brew：%s", got)
	}
	for _, want := range []string{"support 日志的最后 30 行：", "日志第 10 行", "日志第 35 行", "最后一条普通的日志",
		"support 出错: 假的出错信息", "Bearer …", "长行" + strings.Repeat("x", 398) + "…"} {
		if !strings.Contains(out, want) {
			t.Errorf("失败时写出的日志里应有「%.60s」：\n%s", want, out)
		}
	}
	for _, not := range []string{"日志第 9 行", "abc123DEF456", strings.Repeat("x", 399)} {
		if strings.Contains(out, not) {
			t.Errorf("失败时写出的日志里不应有「%.60s」：\n%s", not, out)
		}
	}

	// 6. 热门制品统计没有写：只记日志，这一件事不算失败，说明里写明。
	if code, out, outputs = run(all, map[string]string{"FAKE_SUPPORT_HOT_ERROR": "1"}, ""); code != 0 || !strings.Contains(outputs, "token_failed=false") {
		t.Errorf("热门制品统计没有写不算失败：退出码 %d，输出 %q", code, outputs)
	} else if !strings.Contains(out, "热门制品统计没有写") {
		t.Errorf("说明里应写明热门制品统计没有写：\n%s", out)
	}

	// 7. 按天判断、今天都已经成功运行过：只判断一次，什么都不运行。
	if code, out, outputs = run("registry skip\nconan skip\nsupport skip\nbrew skip\n", nil, "-"); code != 0 {
		t.Errorf("退出码应是 0，得到 %d", code)
	} else if got := names(calls()); got != "due" {
		t.Errorf("都不运行时只应调用 due，得到 %s", got)
	}
	if outputs != "jobs=\ntoken_failed=false\n" || !strings.Contains(out, "今天四件事都已经成功运行过，这一次没有要运行的事") {
		t.Errorf("都不运行时的输出不对：%q\n%s", outputs, out)
	}

	// 8. 没有设 CONAN_HOME、或者没有设置文件：不运行组件，以 1 退出并写明原因。
	if code, out, _ = run(all, map[string]string{"CONAN_HOME": ""}, ""); code != 1 || !strings.Contains(out, "CONAN_HOME") || len(calls()) != 0 {
		t.Errorf("没有设 CONAN_HOME 时应以 1 退出并写明原因：退出码 %d\n%s", code, out)
	}
	// 没有设置文件：把设置文件挪走再运行，运行完放回去。
	if err := os.Rename(config, config+".away"); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run(all, nil, "")
	if err := os.Rename(config+".away", config); err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(out, "设置文件") || len(calls()) != 0 {
		t.Errorf("没有设置文件时应以 1 退出并写明原因、不运行组件：退出码 %d\n%s", code, out)
	}

	// 9. 用法不对时以 2 退出。
	if out, err := exec.Command(bash, script, "run", program).CombinedOutput(); err == nil {
		t.Errorf("参数不够时应当报用法不对：%s", out)
	} else if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 {
		t.Errorf("参数不够时退出码应是 2，得到 %v", err)
	}
}
