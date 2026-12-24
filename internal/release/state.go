package release

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
)

// 取回状态附件以前的核对（《制品数据发布格式 约定》第 3.7 节第 4 版）。流水线下一次运行只从上一期的 Release 下载
// 说明文件、校验文件与状态附件三个文件（不下载 13 个数据附件），所以这里不跑整套 Check，只核对这三者。

// StateCheck 是核对从 Release 取回的状态附件的结果。
type StateCheck struct {
	HasState bool     // 这个 Release 带不带状态附件（说明文件里有没有 state 一项）
	Bytes    int      // 状态附件的字节数
	SHA256   string   // 状态附件的 SHA-256（64 位小写的十六进制）
	Problems []string // 发现的问题；空表示通过
}

// Passed 报告核对有没有通过。
func (r StateCheck) Passed() bool { return len(r.Problems) == 0 }

// CheckState 核对从同一个 Release 取回的三个文件，它们都在 dir 这一层：release.json、SHA256SUMS、state.tar.gz。
//
//  1. release.json 在 SHA256SUMS 里的一行与文件一致，SHA256SUMS 的写法合乎约定（说明文件没有损坏）；
//  2. 给了标签时与说明文件里的相同（取的是要取的那一期）；
//  3. 说明文件里有 state 一项时，状态附件在目录里，它的字节数、SHA-256 与这一项相同（状态附件没有损坏）。
//     没有这一项时 HasState 是假：较早的 Release 不带状态附件，这时流水线按冷启动处理，不算出错。
//
// 状态包里面各个文件与它自带的说明文件是否一致，由取回状态的程序再核对一遍（internal/state 的 Restore）。
func CheckState(dir string, opts CheckOptions) StateCheck {
	var r StateCheck
	manifest, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", ManifestName, err))
		return r
	}
	sums, err := os.ReadFile(filepath.Join(dir, SumsName))
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", SumsName, err))
		return r
	}
	sumsByName, problems := checkSums(sums)
	r.Problems = append(r.Problems, problems...)
	switch sum, ok := sumsByName[ManifestName]; {
	case !ok:
		r.Problems = append(r.Problems, SumsName+" 里没有 "+ManifestName+" 的一行")
	case sum != sha256Hex(manifest):
		r.Problems = append(r.Problems, ManifestName+" 在 "+SumsName+" 里的一行与文件不一致")
	}
	if _, listed := sumsByName[StateName]; listed {
		r.Problems = append(r.Problems, SumsName+" 里不该有 "+StateName+" 的一行（状态附件不列进校验文件）")
	}
	doc, err := jsonorder.Parse(manifest)
	if err != nil {
		r.Problems = append(r.Problems, ManifestName+" 读不懂："+err.Error())
		return r
	}
	if opts.Tag != "" {
		if tag, _ := stringField(doc, "tag"); tag != opts.Tag {
			r.Problems = append(r.Problems, fmt.Sprintf("说明文件里的标签是 %q，正在取的标签是 %s", tag, opts.Tag))
		}
	}
	v, has := doc.Get("state")
	if !has {
		return r
	}
	so, isObj := v.(*jsonorder.Object)
	if !isObj {
		r.Problems = append(r.Problems, ManifestName+" 里 state 要是对象")
		return r
	}
	want, p := checkManifestState(so)
	r.Problems = append(r.Problems, p...)
	if want.name == "" || want.sha256 == "" {
		return r
	}
	r.HasState = true
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(want.name)))
	if err != nil {
		r.Problems = append(r.Problems, fmt.Sprintf("读不了 %s：%v", want.name, err))
		return r
	}
	r.Bytes, r.SHA256 = len(data), sha256Hex(data)
	switch {
	case int64(len(data)) != want.bytes:
		r.Problems = append(r.Problems, fmt.Sprintf("%s：%d 字节，说明文件里记的是 %d 字节", want.name, len(data), want.bytes))
	case r.SHA256 != want.sha256:
		r.Problems = append(r.Problems, fmt.Sprintf("%s：SHA-256 与说明文件里记的不同", want.name))
	}
	return r
}
