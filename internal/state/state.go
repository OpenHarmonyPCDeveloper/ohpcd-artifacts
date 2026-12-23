// Package state 把组件数据目录里的状态存成一个文件（状态附件），以及把它取回数据目录。
//
// 流水线每一次成功的运行都把状态存下来：存进 Actions 的缓存（快），建了 Release 时另外作为这一期的状态附件
// 发布出去（备用的那一份）。下一次运行先取缓存里的，取不到再取上一期 Release 里的，都取不到就按冷启动处理
// （《制品采集-流水线运行与发布 设计》第 4.2 节第 2 步；《制品数据发布格式 约定》第 3.7 节）。
//
// 状态包是一个 gzip 压缩的 tar 文件（state.tar.gz），里面是数据目录最上一层的全部文件，没有目录：
// 组件自己的库 artifacts.db、brew 配方清单、指纹文件等。lock/、export-staging/ 与各个 git 检出目录是运行中间的东西，
// 不在里面。第一项是说明文件 state.json，记着表结构的版本号、存状态的时刻、这一期的标签、运行编号、程序的提交号，
// 以及包里每个文件的名字、字节数与 SHA-256。取回时逐个核对，核对不过的不用。
//
// 包里不放凭据：凭据只从环境变量读，不写进数据目录；存以前再把这一次运行拿到的凭据的值在每个文件里查一遍，
// 查到就不存。
package state

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// Name 是状态包在数据包与 Release 里的名字；DescriptorName 是包里说明文件的名字；DBName 是组件自己的库在数据目录里的名字。
const (
	Name           = "state.tar.gz"
	DescriptorName = "state.json"
	DBName         = "artifacts.db"

	timeFormat = "2006-01-02T15:04:05Z"
)

// ErrNewerSchema 表示状态包里的库的表结构版本比这个程序的新：这个程序读不了它，按冷启动处理。
var ErrNewerSchema = errors.New("状态包里的表结构版本比这个程序的新，这个程序读不了")

// SchemaVersion 是这个程序认识的表结构的版本号（与 internal/store 的 SchemaVersion 相同）。
func SchemaVersion() int { return store.SchemaVersion() }

// ErrTagMismatch 表示状态包不是要取的那一期留下的（给了要取的标签时）。
var ErrTagMismatch = errors.New("状态包不是要取的那一期留下的")

// Descriptor 是状态包里的说明文件（state.json）：各项的顺序就是文件里的顺序。
type Descriptor struct {
	SchemaVersion   int     `json:"schema_version"`   // 库的表结构版本号（PRAGMA user_version）
	SavedAt         string  `json:"saved_at"`         // 存状态的时刻（世界时，年-月-日T时:分:秒Z）
	Tag             string  `json:"tag"`              // 这一次运行给这一期定的标签；没有给时是空
	RunID           string  `json:"run_id"`           // 这一次运行的编号（GitHub 上的运行编号）；没有给时是空
	ComponentCommit string  `json:"component_commit"` // 存状态所用程序的提交号
	Files           []Entry `json:"files"`            // 包里的各个文件，按名字排序；不含说明文件自己
}

// Entry 是状态包里的一个文件。
type Entry struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// SaveOptions 是存状态时要给的几项。
type SaveOptions struct {
	Tag             string   // 这一次运行给这一期定的标签；没有给时是空
	RunID           string   // 这一次运行的编号；没有给时是空
	ComponentCommit string   // 程序的提交号
	Secrets         []string // 这一次运行拿到的凭据的值：出现在数据目录的任何文件里就不存
}

// Save 把 dataDir 里的状态存成 out（一个状态包）。
//
// 先把库的 WAL 写进库文件并关掉库，再把数据目录最上一层的全部文件（库的 -wal、-shm 两个文件不算）打进包里，
// 各项按名字排序、修改时间统一写成存状态的时刻。数据目录里还没有库时不存。
// opts.Secrets 里的每个值在要存进去的每个文件里查一遍，查到就返回错误、不写 out。
func Save(dataDir, out string, opts SaveOptions) (*Descriptor, error) {
	dbPath := filepath.Join(dataDir, DBName)
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("数据目录里没有库 %s，没有状态可存", DBName)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, err
	}
	version, err := store.UserVersion(st.DB())
	if err != nil {
		st.Close()
		return nil, err
	}
	if err := store.Checkpoint(st.DB()); err != nil {
		st.Close()
		return nil, err
	}
	if err := st.Close(); err != nil {
		return nil, err
	}
	names, err := stateFiles(dataDir)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Truncate(time.Second)
	desc := &Descriptor{
		SchemaVersion: version, SavedAt: now.Format(timeFormat),
		Tag: opts.Tag, RunID: opts.RunID, ComponentCommit: opts.ComponentCommit,
	}
	var contents [][]byte
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		for _, secret := range opts.Secrets {
			if secret != "" && bytes.Contains(data, []byte(secret)) {
				return nil, fmt.Errorf("数据目录里的 %s 里有这一次运行拿到的凭据的值，状态不存", name)
			}
		}
		sum := sha256.Sum256(data)
		desc.Files = append(desc.Files, Entry{Name: name, Bytes: int64(len(data)), SHA256: hex.EncodeToString(sum[:])})
		contents = append(contents, data)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return nil, err
	}
	if err := write(out, desc, contents, now); err != nil {
		return nil, err
	}
	return desc, nil
}

// stateFiles 给出数据目录最上一层要存进状态包的文件的名字，按名字排序：只算是普通文件的项（目录、链接不算），
// 库的 -wal、-shm 两个文件不算（它们的内容已经写进库文件）。
func stateFiles(dataDir string) ([]string, error) {
	ents, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") {
			continue
		}
		if !plainName(name) {
			return nil, fmt.Errorf("数据目录最上一层有名字不合要求的文件 %q", name)
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// plainName 报告一个文件名能不能放进状态包：不是空、不是 . 或 ..、没有路径分隔符。
func plainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}

// write 写出状态包：第一项是说明文件，然后是各个文件；各项的修改时间、权限、属主都一样。
func write(out string, desc *Descriptor, contents [][]byte, at time.Time) error {
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	add := func(name string, data []byte) error {
		hdr := &tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(data)), Mode: 0o644,
			ModTime: at, Format: tar.FormatPAX}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	body, err := json.Marshal(desc)
	if err != nil {
		return err
	}
	if err := add(DescriptorName, append(body, '\n')); err != nil {
		return err
	}
	for i, f := range desc.Files {
		if err := add(f.Name, contents[i]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// walk 读一个状态包，先核对它的写法，再对包里的每个文件调用 fn（r 是这个文件的内容，只能读一遍）：
// 第一项必须是说明文件 state.json，各项都是名字合乎要求的普通文件、不重复，除了说明文件恰好是说明文件里列出的那些。
// fn 返回错误时原样交回。返回说明文件。
func walk(in string, fn func(e Entry, r io.Reader) error) (*Descriptor, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s 不是 gzip 压缩包", filepath.Base(in))
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return nil, fmt.Errorf("%s 里没有说明文件 %s", filepath.Base(in), DescriptorName)
	}
	if hdr.Name != DescriptorName || hdr.Typeflag != tar.TypeReg {
		return nil, fmt.Errorf("%s 的第一项应是说明文件 %s，现在是 %q", filepath.Base(in), DescriptorName, hdr.Name)
	}
	body, err := io.ReadAll(tr)
	if err != nil {
		return nil, err
	}
	desc, err := parseDescriptor(body)
	if err != nil {
		return nil, err
	}
	want := make(map[string]Entry, len(desc.Files))
	for _, e := range desc.Files {
		want[e.Name] = e
	}
	seen := make(map[string]bool, len(want))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg || !plainName(hdr.Name) {
			return nil, fmt.Errorf("%s 里有不是普通文件、或者名字不合要求的项 %q", filepath.Base(in), hdr.Name)
		}
		e, ok := want[hdr.Name]
		if !ok {
			return nil, fmt.Errorf("%s 里多出来说明文件没有列出的文件 %s", filepath.Base(in), hdr.Name)
		}
		if seen[hdr.Name] {
			return nil, fmt.Errorf("%s 里 %s 出现了不止一次", filepath.Base(in), hdr.Name)
		}
		seen[hdr.Name] = true
		if err := fn(e, tr); err != nil {
			return nil, err
		}
	}
	for _, e := range desc.Files {
		if !seen[e.Name] {
			return nil, fmt.Errorf("%s 里缺少说明文件列出的文件 %s", filepath.Base(in), e.Name)
		}
	}
	// tar 读到末尾以后把压缩流读到头：gzip 自带的校验（全部内容的 CRC 与长度）在这一步核对。
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return nil, fmt.Errorf("%s 的压缩数据校验不过（文件损坏）：%v", filepath.Base(in), err)
	}
	return desc, nil
}

// parseDescriptor 读说明文件并核对它的写法：各项齐全、类型对、文件按名字排序且名字合乎要求、SHA-256 是 64 位小写的十六进制。
func parseDescriptor(body []byte) (*Descriptor, error) {
	var desc Descriptor
	if err := json.Unmarshal(body, &desc); err != nil {
		return nil, fmt.Errorf("%s 读不懂：%v", DescriptorName, err)
	}
	bad := func(reason string) error { return fmt.Errorf("%s %s", DescriptorName, reason) }
	switch {
	case desc.SchemaVersion <= 0:
		return nil, bad("里 schema_version 要是正整数")
	case !utcTime(desc.SavedAt):
		return nil, bad("里 saved_at 要是世界时的时间（年-月-日T时:分:秒Z）")
	case len(desc.Files) == 0:
		return nil, bad("里 files 是空的")
	}
	for i, e := range desc.Files {
		switch {
		case !plainName(e.Name):
			return nil, bad("里有名字不合要求的文件")
		case e.Bytes < 0:
			return nil, bad(fmt.Sprintf("里 %s 的字节数是负数", e.Name))
		case !isHex64(e.SHA256):
			return nil, bad(fmt.Sprintf("里 %s 的 sha256 不是 64 位小写的十六进制", e.Name))
		}
		if i > 0 && desc.Files[i-1].Name >= e.Name {
			return nil, bad("里 files 没有按名字排序，或者有重复的名字")
		}
	}
	return &desc, nil
}

func utcTime(s string) bool {
	_, err := time.Parse(timeFormat, s)
	return err == nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// verify 是对包里每个文件做的事：算字节数与 SHA-256，与说明文件里的相同才算通过。
func verify(e Entry, r io.Reader) error {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return fmt.Errorf("读 %s：%v", e.Name, err)
	}
	if n != e.Bytes {
		return fmt.Errorf("%s 是 %d 字节，说明文件里记的是 %d 字节", e.Name, n, e.Bytes)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != e.SHA256 {
		return fmt.Errorf("%s 的 SHA-256 与说明文件里记的不同", e.Name)
	}
	return nil
}

// Verify 读一个状态包并逐个核对包里的文件与说明文件相同，返回说明文件。有不一致时返回错误。
func Verify(in string) (*Descriptor, error) {
	return walk(in, verify)
}

// Info 读一个状态包的说明文件（只读第一项，不读各个文件的内容）。
func Info(in string) (*Descriptor, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("%s 不是 gzip 压缩包", filepath.Base(in))
	}
	tr := tar.NewReader(gz)
	hdr, err := tr.Next()
	if err != nil {
		return nil, fmt.Errorf("%s 里没有说明文件 %s", filepath.Base(in), DescriptorName)
	}
	if hdr.Name != DescriptorName || hdr.Typeflag != tar.TypeReg {
		return nil, fmt.Errorf("%s 的第一项应是说明文件 %s，现在是 %q", filepath.Base(in), DescriptorName, hdr.Name)
	}
	body, err := io.ReadAll(tr)
	if err != nil {
		return nil, err
	}
	return parseDescriptor(body)
}

// RestoreOptions 是取回状态时可以另外给的项。
type RestoreOptions struct {
	ExpectTag string // 要取的那一期的标签；给了时说明文件里的 tag 要与它相同
}

// Restore 把状态包 in 取回 dataDir：先像 Verify 那样逐个核对包里的文件，核对通过才写进数据目录。
//
// dataDir 还不存在时建它；已经存在时里面不能有任何东西（不从状态包里取东西与目录里原有的文件混在一起）。
// 说明文件里的表结构版本比这个程序的新时不取，返回 ErrNewerSchema——调用方按冷启动处理。
// 写完以后打开库核对一遍（PRAGMA quick_check），表结构比这个程序的旧时升到最新。
// 中途出错时取回的文件全部撤掉，数据目录里不留东西。
func Restore(in, dataDir string, opts RestoreOptions) (*Descriptor, error) {
	desc, err := Info(in)
	if err != nil {
		return nil, err
	}
	if desc.SchemaVersion > store.SchemaVersion() {
		return desc, ErrNewerSchema
	}
	if opts.ExpectTag != "" && desc.Tag != opts.ExpectTag {
		return desc, fmt.Errorf("%w：状态包是 %s 这一期的，要取的是 %s", ErrTagMismatch, desc.Tag, opts.ExpectTag)
	}
	if err := checkNothing(dataDir); err != nil {
		return desc, err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return desc, err
	}
	var written []string
	fail := func(err error) (*Descriptor, error) {
		for _, name := range written {
			os.Remove(filepath.Join(dataDir, filepath.FromSlash(name)))
		}
		return desc, err
	}
	_, err = walk(in, func(e Entry, r io.Reader) error {
		h := sha256.New()
		out, err := os.OpenFile(filepath.Join(dataDir, filepath.FromSlash(e.Name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		written = append(written, e.Name)
		n, err := io.Copy(io.MultiWriter(out, h), r)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("写 %s：%v", e.Name, err)
		}
		if n != e.Bytes || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
			return fmt.Errorf("%s 与说明文件里记的不同", e.Name)
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	st, err := store.Open(filepath.Join(dataDir, DBName))
	if err != nil {
		return fail(err)
	}
	var check string
	if err := st.DB().QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		st.Close()
		return fail(err)
	}
	if err := st.Close(); err != nil {
		return fail(err)
	}
	if check != "ok" {
		return fail(fmt.Errorf("取回的库核对不过（%s），不用这份状态", check))
	}
	return desc, nil
}

// checkNothing 报告 dataDir 里有没有东西：目录不存在，或者存在且是空目录时通过。
func checkNothing(dataDir string) error {
	ents, err := os.ReadDir(dataDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(ents) > 0 {
		return fmt.Errorf("数据目录 %s 里已经有东西，不从状态包里取（取回状态要在空的数据目录里做）", dataDir)
	}
	return nil
}
