// contractcheck 按《制品数据发布格式 约定》核对发布集（distro 仓库 data 分支上的 6 个文件与发现文档），以及流水线发布的数据包。
//
//	check-set       --dir <目录>                 核对目录里每个文件的格式，以及指纹与文件是否一致
//	check-baseline  --dir <目录> --baseline <文件> 核对目录里的文件与基线逐字节相同，并通过格式核对
//	compare         --baseline <目录> --candidate <目录> [--json]
//	                                             核对新的一批相对旧的一批是「只增」还是「不兼容」
//	readers         --dir <目录>                 打印每个读方模型在各文件上读到的条数
//	check-release   --dir <目录> [--tag <标签>] [--repository <组织/仓库>]
//	                                             核对流水线发布的数据包（平台各表的附件、release.json、SHA256SUMS），
//	                                             见 internal/release 的 Check；给了 --tag、--repository 时还与说明文件里的相同才算通过
//
// 核对全部通过时退出码是 0，有问题时是 1，用法不对时是 2。
// compare 另有一个退出码 3：没有不兼容的改动，但有数据不同或取值有改动的文件，需要人看过。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/contract"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/release"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var code int
	switch os.Args[1] {
	case "check-set":
		code = exitCode(checkSet(os.Args[2:]))
	case "check-baseline":
		code = exitCode(checkBaseline(os.Args[2:]))
	case "compare":
		code = compare(os.Args[2:])
	case "readers":
		code = exitCode(readers(os.Args[2:]))
	case "check-release":
		code = exitCode(checkRelease(os.Args[2:]))
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		code = 2
	}
	if code != 0 {
		os.Exit(code)
	}
}

// exitCode 把「是否通过」换成退出码：通过 0，有问题 1。
func exitCode(ok bool) int {
	if ok {
		return 0
	}
	return 1
}

func usage() {
	fmt.Fprintln(os.Stderr, "用法：contractcheck <check-set|check-baseline|compare|readers|check-release> [参数]")
	fmt.Fprintln(os.Stderr, "  check-set      --dir <目录>")
	fmt.Fprintln(os.Stderr, "  check-baseline --dir <目录> --baseline <基线文件>")
	fmt.Fprintln(os.Stderr, "  compare        --baseline <目录> --candidate <目录> [--json]")
	fmt.Fprintln(os.Stderr, "  readers        --dir <目录>")
	fmt.Fprintln(os.Stderr, "  check-release  --dir <目录> [--tag <标签>] [--repository <组织/仓库>]")
}

// checkRelease 核对一个数据包，每个文件一行，再列出发现的问题。
func checkRelease(args []string) bool {
	fs := flag.NewFlagSet("check-release", flag.ContinueOnError)
	dir := fs.String("dir", "", "数据包所在的目录")
	tag := fs.String("tag", "", "正在取的 Release 的标签；给了就与说明文件里的相同才算通过")
	repository := fs.String("repository", "", "发布数据包的仓库（组织加仓库名）；给了就与说明文件里的相同才算通过")
	if fs.Parse(args) != nil || *dir == "" {
		usage()
		return false
	}
	r := release.Check(*dir, release.CheckOptions{Tag: strings.TrimSpace(*tag), Repository: strings.TrimSpace(*repository)})
	ok := true
	for _, f := range r.Files {
		state := "通过"
		if !f.OK {
			state, ok = "不通过", false
		}
		if f.Rows >= 0 {
			fmt.Printf("%s：%d 字节，%d 行，%s\n", f.Name, f.Bytes, f.Rows, state)
		} else {
			fmt.Printf("%s：%d 字节，%s\n", f.Name, f.Bytes, state)
		}
	}
	printList("问题：", r.Problems)
	if r.Passed() {
		fmt.Println("结论：通过")
	} else {
		fmt.Println("结论：不通过")
	}
	return ok && r.Passed()
}

func checkSet(args []string) bool {
	fs := flag.NewFlagSet("check-set", flag.ContinueOnError)
	dir := fs.String("dir", "", "发布集所在的目录")
	if fs.Parse(args) != nil || *dir == "" {
		usage()
		return false
	}
	r := contract.CheckSet(*dir)
	ok := true
	for _, name := range append(contract.PublishedFiles, contract.DiscoveryFile) {
		problems, checked := r.Files[name]
		if !checked {
			continue
		}
		if len(problems) == 0 {
			fmt.Printf("%s：通过\n", name)
		} else {
			ok = false
			fmt.Printf("%s：不通过\n", name)
			printList("  ", problems)
		}
		printList("  与模式文件的已知出入（不算不通过）：", r.Known[name])
	}
	if r.FingerprintSource != "" {
		fmt.Printf("指纹来源：%s\n", r.FingerprintSource)
		if len(r.Fingerprints) == 0 {
			fmt.Println("指纹与文件：一致")
		}
		for _, k := range sortedKeys(r.Fingerprints) {
			ok = false
			fmt.Printf("指纹 %s：与文件不一致\n", k)
			printList("  ", r.Fingerprints[k])
		}
	} else {
		fmt.Println("目录里没有 discovery.json 或 fingerprints.json，没有核对指纹")
	}
	if ok {
		fmt.Println("结论：通过")
	} else {
		fmt.Println("结论：不通过")
	}
	return ok
}

func checkBaseline(args []string) bool {
	fs := flag.NewFlagSet("check-baseline", flag.ContinueOnError)
	dir := fs.String("dir", "", "")
	baseline := fs.String("baseline", "", "")
	if fs.Parse(args) != nil || *dir == "" || *baseline == "" {
		usage()
		return false
	}
	b, err := contract.LoadBaseline(*baseline)
	if err != nil {
		fmt.Println("基线文件读不了：", err)
		return false
	}
	results := contract.CheckBaseline(*dir, b)
	ok := true
	for _, f := range b.Files {
		problems := results[f.Name]
		if len(problems) == 0 {
			fmt.Printf("%s：与基线逐字节相同，格式通过（%d 字节，blob %s）\n", f.Name, f.Bytes, short(f.GitBlobSHA1))
			continue
		}
		ok = false
		fmt.Printf("%s：与基线不同或格式不通过\n", f.Name)
		printList("  ", problems)
	}
	if ok {
		fmt.Println("结论：通过")
	} else {
		fmt.Println("结论：不通过")
	}
	return ok
}

func compare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	base := fs.String("baseline", "", "")
	cand := fs.String("candidate", "", "")
	asJSON := fs.Bool("json", false, "")
	if fs.Parse(args) != nil || *base == "" || *cand == "" {
		usage()
		return 2
	}
	r := contract.Compare(*base, *cand)
	if *asJSON {
		out, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(out))
		return compareCode(r)
	}
	for _, f := range r.Files {
		printFileCompare(f)
	}
	switch {
	case r.OK:
		fmt.Println("结论：新的一批相对旧的一批只增（或没有变化、只多了新文件）")
	case r.Compatible:
		fmt.Println("结论：没有不兼容的改动；有数据不同或取值有改动的文件（见上面），需要人看过")
	default:
		fmt.Println("结论：新的一批相对旧的一批有不兼容的改动，见上面标为不兼容或基线有问题的文件")
	}
	return compareCode(r)
}

// reviewNeeded 是 compare 的第三个退出码：没有不兼容的改动，但有需要人看的文件。
const reviewNeeded = 3

func compareCode(r contract.CompareReport) int {
	switch {
	case r.OK:
		return 0
	case r.Compatible:
		return reviewNeeded
	}
	return 1
}

func printFileCompare(f contract.FileCompare) {
	switch f.State {
	case contract.StateUnchanged:
		fmt.Printf("%s：没有变化\n", f.Name)
		return
	case contract.StateNewFile:
		fmt.Printf("%s：新增文件，格式通过\n", f.Name)
		return
	}
	fmt.Printf("%s：%s\n", f.Name, f.State)
	printList("  问题：", f.Problems)
	printList("  与模式文件的已知出入（不算不通过）：", f.Known)
	printList("  新增的键：", f.Added)
	printList("  被去掉的键：", f.Removed)
	printList("  类型变了的键：", f.TypeChanged)
	printList("  取值变了的键：", f.ValueChanged)
	printList("  长度变了的数组：", f.LengthChanged)
	printList("  每次生成都会变的：", f.TimeVarying)
	printList("  读方不接受的地址：", f.URLs)
	for _, r := range f.Readers {
		state := "相同"
		if !r.Same {
			state = "不同"
		}
		fmt.Printf("  读方 %s：%s%s\n", r.Name, state, suffix(r.Note))
	}
}

func readers(args []string) bool {
	fs := flag.NewFlagSet("readers", flag.ContinueOnError)
	dir := fs.String("dir", "", "")
	if fs.Parse(args) != nil || *dir == "" {
		usage()
		return false
	}
	for _, name := range contract.ListFiles(*dir) {
		d := contract.Load(*dir, name)
		fmt.Printf("%s（%d 字节，blob %s）\n", name, len(d.Raw), short(contract.GitBlobID(d.Raw)))
		if d.Err != "" {
			fmt.Println("  读不了：", d.Err)
			continue
		}
		v := contract.Check(name, d)
		if len(v.Problems) == 0 {
			fmt.Println("  格式：通过")
		} else {
			fmt.Println("  格式：不通过")
			printList("    ", v.Problems)
		}
		printList("  与模式文件的已知出入（不算不通过）：", v.Known)
		for _, r := range contract.ReaderSummary(name, d) {
			fmt.Printf("  %s：%s\n", r.Name, r.Note)
		}
	}
	return true
}

func printList(prefix string, items []string) {
	const max = 40
	for i, s := range items {
		if i == max {
			fmt.Printf("%s……另有 %d 处\n", prefix, len(items)-max)
			return
		}
		fmt.Println(prefix + s)
	}
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func suffix(note string) string {
	if note == "" {
		return ""
	}
	return "（" + strings.TrimSpace(note) + "）"
}
