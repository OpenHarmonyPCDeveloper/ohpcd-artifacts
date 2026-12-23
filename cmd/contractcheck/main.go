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
//	release-decide  --current <release.json> [--previous <上一期的 release.json>] [--min-age 6h] [--now <时间>]
//	                                             判断这一期要不要建 Release：主数据与上一期不同，或者距上一期满 --min-age 才建
//	release-select  --list <文件> [--previous|--drafts] [--max-age 336h] [--now <时间>]
//	                                             按 gh release list --json tagName,isDraft,publishedAt 的输出挑出标签，一行一个：
//	                                             不带选择项时是发布了新的一期以后要删除的旧 Release，
//	                                             --previous 是上一期的标签，--drafts 是流水线留下的草稿
//	release-restore --dir <目录>                 把从 Release 下载下来的一批文件按说明文件放回数据包的目录结构
//	check-state     --dir <目录> [--tag <标签>]   核对从 Release 取回的状态附件（目录里是 release.json、SHA256SUMS、state.tar.gz），
//	                                             见 internal/release 的 CheckState；说明文件里没有 state 一项时退出码是 3
//
// 核对全部通过时退出码是 0，有问题时是 1，用法不对时是 2。
// compare 另有一个退出码 3：没有不兼容的改动，但有数据不同或取值有改动的文件，需要人看过。
// release-decide 要建 Release 时退出码是 0，不建时是 3。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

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
	case "release-decide":
		code = releaseDecide(os.Args[2:])
	case "release-select":
		code = releaseSelect(os.Args[2:])
	case "release-restore":
		code = releaseRestore(os.Args[2:])
	case "check-state":
		code = checkState(os.Args[2:])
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

// notNeeded 是 release-decide 的第三个退出码：这一期不建 Release。
const notNeeded = 3

func usage() {
	fmt.Fprintln(os.Stderr, "用法：contractcheck <check-set|check-baseline|compare|readers|check-release|release-decide|release-select|release-restore|check-state> [参数]")
	fmt.Fprintln(os.Stderr, "  check-set       --dir <目录>")
	fmt.Fprintln(os.Stderr, "  check-baseline  --dir <目录> --baseline <基线文件>")
	fmt.Fprintln(os.Stderr, "  compare         --baseline <目录> --candidate <目录> [--json]")
	fmt.Fprintln(os.Stderr, "  readers         --dir <目录>")
	fmt.Fprintln(os.Stderr, "  check-release   --dir <目录> [--tag <标签>] [--repository <组织/仓库>]")
	fmt.Fprintln(os.Stderr, "  release-decide  --current <release.json> [--previous <上一期的 release.json>] [--min-age 6h] [--now <时间>]")
	fmt.Fprintln(os.Stderr, "  release-select  --list <文件> [--previous|--drafts] [--max-age 336h] [--now <时间>]")
	fmt.Fprintln(os.Stderr, "  release-restore --dir <目录>")
	fmt.Fprintln(os.Stderr, "  check-state     --dir <目录> [--tag <标签>]   核对从 Release 取回的状态附件（目录里是 release.json、SHA256SUMS、state.tar.gz）")
	fmt.Fprintln(os.Stderr, "退出码：通过 0，有问题 1，用法不对 2；compare 另有 3（需要人看过）；release-decide 另有 3（这一期不建 Release）；")
	fmt.Fprintln(os.Stderr, "      check-state 另有 3（这个 Release 不带状态附件）")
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

// releaseDecide 判断这一期要不要建 Release：要建时退出码 0，不建时是 3；出错是 1，用法不对是 2。
// --now 给了时按它判断距今多久（年-月-日T时:分:秒Z，或者带时区的写法）；不给就是现在。
func releaseDecide(args []string) int {
	fs := flag.NewFlagSet("release-decide", flag.ContinueOnError)
	current := fs.String("current", "", "这一期的说明文件 release.json")
	previous := fs.String("previous", "", "最新一个 Release 里的说明文件；还没有 Release 时不给")
	minAge := fs.Duration("min-age", release.DefaultMinPublishAge, "主数据没有变化时，两期之间至少隔多久才再建一期")
	now := fs.String("now", "", "按什么时间判断距上一期多久；不给就是现在")
	if fs.Parse(args) != nil || *current == "" {
		usage()
		return 2
	}
	at, code := parseNow(*now)
	if code != 0 {
		return code
	}
	var prev []byte
	if *previous != "" {
		var err error
		if prev, err = os.ReadFile(*previous); err != nil {
			fmt.Println("读不了上一期的说明文件：", err)
			return 1
		}
	}
	cur, err := os.ReadFile(*current)
	if err != nil {
		fmt.Println("读不了这一期的说明文件：", err)
		return 1
	}
	d, err := release.DecidePublish(prev, cur, at, *minAge)
	if err != nil {
		fmt.Println("判断不了这一期要不要建 Release：", err)
		return 1
	}
	printList("与上一期不同的附件：", d.Changed)
	printList("上一期有、这一期没有的附件：", d.Removed)
	if d.Publish {
		fmt.Println("结论：这一期建 Release——" + d.Reason)
		return 0
	}
	fmt.Println("结论：这一期不建 Release——" + d.Reason)
	return notNeeded
}

// releaseSelect 按 gh release list 的输出挑出标签，一行一个写到标准输出：不带选择项时是发布了新的一期以后要删除的
// 旧 Release（超过 --max-age 的，最新的一期与上一期除外），--previous 是上一期的标签，--drafts 是流水线留下的草稿。
// 没有要给出的标签时什么都不输出。出错是 1，用法不对是 2。
func releaseSelect(args []string) int {
	fs := flag.NewFlagSet("release-select", flag.ContinueOnError)
	list := fs.String("list", "", "gh release list --json tagName,isDraft,publishedAt 的输出（文件，- 是标准输入）")
	previous := fs.Bool("previous", false, "给出上一期的标签")
	drafts := fs.Bool("drafts", false, "给出流水线留下的草稿的标签")
	maxAge := fs.Duration("max-age", release.DefaultReleaseMaxAge, "一个 Release 保留多久")
	now := fs.String("now", "", "按什么时间判断保留期；不给就是现在")
	if fs.Parse(args) != nil || *list == "" || (*previous && *drafts) {
		usage()
		return 2
	}
	at, code := parseNow(*now)
	if code != 0 {
		return code
	}
	var data []byte
	var err error
	if *list == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(*list)
	}
	if err != nil {
		fmt.Println("读不了 Release 的清单：", err)
		return 1
	}
	releases, err := release.ParseReleaseList(data)
	if err != nil {
		fmt.Println("读不了 Release 的清单：", err)
		return 1
	}
	var tags []string
	switch {
	case *previous:
		if tag, ok := release.PreviousRelease(releases); ok {
			tags = []string{tag}
		}
	case *drafts:
		tags = release.StaleDrafts(releases)
	default:
		d := release.DecidePrune(releases, at, *maxAge)
		tags = d.Delete
		// 最新的一期与上一期超过保留期也不删；写到这里是为了在运行记录里看得到。
		if len(d.Kept) > 0 {
			fmt.Fprintln(os.Stderr, "超过保留期、因为是最新的两期而留下的："+strings.Join(d.Kept, "、"))
		}
	}
	for _, tag := range tags {
		fmt.Println(tag)
	}
	return 0
}

// releaseRestore 把从 Release 下载下来的一批文件放回数据包的目录结构；放回以后再用 check-release 核对。
func releaseRestore(args []string) int {
	fs := flag.NewFlagSet("release-restore", flag.ContinueOnError)
	dir := fs.String("dir", "", "从 Release 下载下来的文件所在的目录")
	if fs.Parse(args) != nil || *dir == "" {
		usage()
		return 2
	}
	moved, err := release.RestoreLayout(*dir)
	if err != nil {
		fmt.Println("放回目录结构出错：", err)
		return 1
	}
	for _, name := range moved {
		fmt.Printf("%s 放回 platform/ 目录\n", name)
	}
	fmt.Printf("结论：放回了 %d 个附件\n", len(moved))
	return 0
}

// parseNow 读 --now：不给就是现在。读不懂时打印原因并返回退出码 1。
func parseNow(now string) (time.Time, int) {
	if now == "" {
		return time.Now(), 0
	}
	// RFC3339Nano 的写法读的时候也认不带小数秒的（2026-12-23T12:00:00Z）。
	at, err := time.Parse(time.RFC3339Nano, now)
	if err != nil {
		fmt.Println("读不懂 --now 的时间", strconv.Quote(now), "：要写成 2026-12-23T12:00:00Z")
		return time.Time{}, 1
	}
	return at, 0
}

// noState 是 check-state 的第三个退出码：这个 Release 不带状态附件（较早的 Release）。
const noState = 3

// checkState 核对从 Release 取回的状态附件：目录里是从同一个 Release 下载下来的 release.json、SHA256SUMS、state.tar.gz
// （见 internal/release 的 CheckState）。通过是 0，有问题是 1；说明文件里没有 state 一项时是 3，这时流水线按冷启动处理。
func checkState(args []string) int {
	fs := flag.NewFlagSet("check-state", flag.ContinueOnError)
	dir := fs.String("dir", "", "从 Release 下载下来的 release.json、SHA256SUMS、state.tar.gz 所在的目录")
	tag := fs.String("tag", "", "正在取的 Release 的标签；给了就与说明文件里的相同才算通过")
	if fs.Parse(args) != nil || *dir == "" {
		usage()
		return 2
	}
	r := release.CheckState(*dir, release.CheckOptions{Tag: strings.TrimSpace(*tag)})
	if !r.HasState && r.Passed() {
		fmt.Println("结论：这个 Release 不带状态附件")
		return noState
	}
	if r.HasState {
		state := "通过"
		if !r.Passed() {
			state = "不通过"
		}
		fmt.Printf("%s：%d 字节，%s\n", release.StateName, r.Bytes, state)
	}
	printList("问题：", r.Problems)
	if r.Passed() {
		fmt.Println("结论：通过")
		return 0
	}
	fmt.Println("结论：不通过")
	return 1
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
