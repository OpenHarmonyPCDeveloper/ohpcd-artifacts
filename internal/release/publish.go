package release

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 判断一期要不要建 Release、发布以后删哪些旧的 Release，以及 Release 里的文件与数据包目录的对应
// （《制品采集-流水线运行与发布 设计》第 4.2 节第 8 步、第 5 节）。这里只做判断、不动 GitHub：
// 流水线把上一期的说明文件、Release 的清单交给这里，再按结果调用 gh（.github/publish/release.sh）。

// ReleaseTagPrefix 是流水线建的 Release 的标签的前缀。不以它开头的标签不是流水线建的，流水线不碰。
const ReleaseTagPrefix = "catalog-"

// 两段时间的默认值：没有变化时两期之间至少隔多久（《设计》第 5 节「什么时候建」），以及一个 Release 保留多久
// （《设计》第 5 节「保留几个」）。
const (
	DefaultMinPublishAge = 6 * time.Hour
	DefaultReleaseMaxAge = 14 * 24 * time.Hour
)

// PublishDecision 是「这一期要不要建 Release」的判断结果。
type PublishDecision struct {
	Publish bool          // 要建
	Reason  string        // 要建或不要建的原因
	Changed []string      // 与上一期不同的主数据附件：SHA-256 不同，或者上一期没有这一项
	Removed []string      // 上一期有、这一期没有的主数据附件
	Since   time.Duration // 上一期生成以后到现在过了多久；没有上一期时是 0
}

// manifestEntry 是说明文件 files 里的一项。
type manifestEntry struct {
	name   string
	sha256 string
}

// manifestDoc 是 readManifest 从说明文件里取出的几项。
type manifestDoc struct {
	generatedAt time.Time
	files       map[string]manifestEntry
	state       *manifestEntry // state 一项（状态附件）；说明文件里没有这一项时为空
}

// readManifest 读说明文件：取生成的时间、files 里每一项的名字和 SHA-256，以及 state 一项（有这一项时）。
// 只取判断要用到的几项，不要求这份说明文件合乎现在的约定——上一期的说明文件是按当时的约定写的，
// 以后约定只增不改时，它可能比这一期的少几项，或者多出这一期不认识的键。
func readManifest(data []byte) (*manifestDoc, error) {
	var doc struct {
		GeneratedAt string `json:"generated_at"`
		Files       []struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
		State *struct {
			Name string `json:"name"`
		} `json:"state"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, errors.New("不是 JSON 对象")
	}
	generated, err := time.Parse(timeFormat, doc.GeneratedAt)
	if err != nil {
		return nil, errors.New("generated_at 不是世界时的时间（年-月-日T时:分:秒Z）")
	}
	if len(doc.Files) == 0 {
		return nil, errors.New("files 是空的")
	}
	out := &manifestDoc{generatedAt: generated, files: make(map[string]manifestEntry, len(doc.Files))}
	for _, f := range doc.Files {
		if f.Name == "" {
			return nil, errors.New("files 里有一项没有名字")
		}
		if _, dup := out.files[f.Name]; dup {
			return nil, errors.New("files 里有重复的名字 " + f.Name)
		}
		out.files[f.Name] = manifestEntry{name: f.Name, sha256: strings.ToLower(strings.TrimSpace(f.SHA256))}
	}
	if doc.State != nil {
		out.state = &manifestEntry{name: doc.State.Name}
	}
	return out, nil
}

// mainDataFiles 按固定的顺序给出主数据附件的名字（易变数据的附件不算，它们每次采集都会变）。
func mainDataFiles() []string {
	var names []string
	for _, a := range Attachments {
		if a.MainData() {
			names = append(names, a.Name)
		}
	}
	return names
}

// DecidePublish 判断这一期要不要建 Release（《制品采集-流水线运行与发布 设计》第 5 节「什么时候建」）。
//
// 没有上一期时建。有上一期时：这一期的主数据附件与上一期说明文件里的相比，任何一个 SHA-256 不同、
// 或者上一期少了其中一项，就建（易变数据的附件每一期都会变，不算变化——架构会话第 67 条）。
// 没有不同时，上一期生成的时间距 now 满 minAge 也建一期：带上新的易变数据，同时说明流水线还在运行；
// 不满就不建。
//
// previous 是最新一个 Release 的说明文件；还没有 Release 时给 nil。current 是这一期的说明文件。
func DecidePublish(previous, current []byte, now time.Time, minAge time.Duration) (PublishDecision, error) {
	d := PublishDecision{}
	cur, err := readManifest(current)
	if err != nil {
		return d, fmt.Errorf("这一期的说明文件 %s: %w", ManifestName, err)
	}
	if len(previous) == 0 {
		d.Publish, d.Reason = true, "还没有 Release，建第一期"
		return d, nil
	}
	prev, err := readManifest(previous)
	if err != nil {
		return d, fmt.Errorf("上一期的说明文件 %s: %w", ManifestName, err)
	}
	for _, name := range mainDataFiles() {
		c, hasCur := cur.files[name]
		p, hasPrev := prev.files[name]
		switch {
		case !hasCur:
			d.Removed = append(d.Removed, name)
		case !hasPrev:
			d.Changed = append(d.Changed, name+"（上一期没有）")
		case c.sha256 != p.sha256:
			d.Changed = append(d.Changed, name)
		}
	}
	d.Since = now.Sub(prev.generatedAt)
	switch {
	case len(d.Changed)+len(d.Removed) > 0:
		d.Publish = true
		d.Reason = fmt.Sprintf("主数据有变化：%d 个附件与上一期不同，%d 个附件这一期没有", len(d.Changed), len(d.Removed))
	case d.Since >= minAge:
		d.Publish = true
		d.Reason = fmt.Sprintf("主数据没有变化；上一期生成于 %s，距今 %s，已满 %s，建一期",
			prev.generatedAt.Format(timeFormat), roundDuration(d.Since), roundDuration(minAge))
	default:
		d.Publish = false
		d.Reason = fmt.Sprintf("主数据没有变化；上一期生成于 %s，距今 %s，不满 %s，这一期不建 Release",
			prev.generatedAt.Format(timeFormat), roundDuration(d.Since), roundDuration(minAge))
	}
	return d, nil
}

// roundDuration 把一段时间写成「X 小时 Y 分」这样的文字（不足一分钟的部分舍去）。
func roundDuration(d time.Duration) string {
	d = d.Truncate(time.Minute)
	if d < time.Minute {
		return "不足 1 分钟"
	}
	h, m := d/time.Hour, (d%time.Hour)/time.Minute
	switch {
	case h == 0:
		return fmt.Sprintf("%d 分钟", m)
	case m == 0:
		return fmt.Sprintf("%d 小时", h)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}

// ReleaseInfo 是 GitHub 上一个 Release 的几项。
type ReleaseInfo struct {
	Tag         string    // 标签
	Draft       bool      // 是不是草稿
	PublishedAt time.Time // 发布的时间；草稿还没有发布，是零值
}

// PruneDecision 是「发布了一期以后删哪些旧的 Release」的判断结果。
type PruneDecision struct {
	Delete []string // 要删除的 Release 的标签，按发布时间从早到晚
	Kept   []string // 发布时间已经超过保留期、因为不删最新的一期与上一期而留下的标签（最新的一期在前）
}

// ParseReleaseList 读 gh release list --json tagName,isDraft,publishedAt 的输出。
// 草稿的 publishedAt 是空字符串。
func ParseReleaseList(data []byte) ([]ReleaseInfo, error) {
	var list []struct {
		TagName     string `json:"tagName"`
		IsDraft     bool   `json:"isDraft"`
		PublishedAt string `json:"publishedAt"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("Release 的清单不是 gh release list --json tagName,isDraft,publishedAt 的输出: %w", err)
	}
	out := make([]ReleaseInfo, 0, len(list))
	for _, r := range list {
		info := ReleaseInfo{Tag: strings.TrimSpace(r.TagName), Draft: r.IsDraft}
		if r.PublishedAt != "" {
			t, err := time.Parse(time.RFC3339, r.PublishedAt)
			if err != nil {
				return nil, fmt.Errorf("Release %s 的发布时间 %q 读不懂", info.Tag, r.PublishedAt)
			}
			info.PublishedAt = t
		}
		if info.Tag == "" {
			return nil, errors.New("Release 的清单里有一项没有标签")
		}
		out = append(out, info)
	}
	return out, nil
}

// pipelineReleases 取流水线建的、已经发布的 Release：标签以 ReleaseTagPrefix 开头、不是草稿。
// 按发布时间从新到旧排；发布时间相同的按标签从新到旧排。
func pipelineReleases(releases []ReleaseInfo) []ReleaseInfo {
	var out []ReleaseInfo
	for _, r := range releases {
		if r.Draft || !strings.HasPrefix(r.Tag, ReleaseTagPrefix) || r.PublishedAt.IsZero() {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].PublishedAt.Equal(out[j].PublishedAt) {
			return out[i].PublishedAt.After(out[j].PublishedAt)
		}
		return out[i].Tag > out[j].Tag
	})
	return out
}

// DecidePrune 给出发布了新的一期以后要删除的 Release（《制品采集-流水线运行与发布 设计》第 5 节「保留几个」）。
//
// 只看流水线建的、已经发布的 Release。保留发布时间在 now-maxAge 以后的；更早的删除，
// 但最新的一期（releases 里发布时间最新的那一个，就是刚发布的这一期）与上一期不删（架构会话第 67 条）。
// 别的标签不是流水线建的，不在这里出现；草稿由 StaleDrafts 给出。
// 只能在发布了新的一期以后调用：没有发布的那一次运行不删除任何 Release。
func DecidePrune(releases []ReleaseInfo, now time.Time, maxAge time.Duration) PruneDecision {
	var d PruneDecision
	published := pipelineReleases(releases)
	cutoff := now.Add(-maxAge)
	for i, r := range published {
		if !r.PublishedAt.Before(cutoff) {
			continue
		}
		if i < 2 {
			d.Kept = append(d.Kept, r.Tag)
			continue
		}
		d.Delete = append(d.Delete, r.Tag)
	}
	// published 是从新到旧的；要删除的按从早到晚列出，删的时候先删最旧的。
	for i, j := 0, len(d.Delete)-1; i < j; i, j = i+1, j-1 {
		d.Delete[i], d.Delete[j] = d.Delete[j], d.Delete[i]
	}
	return d
}

// PreviousRelease 给出上一期的标签：流水线建的、已经发布的 Release 里发布时间最新的那一个。
// 还没有时返回假。别的标签的 Release（不是流水线建的）与草稿不算上一期。
func PreviousRelease(releases []ReleaseInfo) (string, bool) {
	published := pipelineReleases(releases)
	if len(published) == 0 {
		return "", false
	}
	return published[0].Tag, true
}

// StaleDrafts 给出流水线留下的草稿 Release 的标签（标签以 ReleaseTagPrefix 开头的草稿），按标签从新到旧。
// 上一次运行建 Release 失败、或者传附件传到一半中断时会留下草稿；建 Release 以前先把它们删掉
// （《制品采集-流水线运行与发布 设计》第 6 节）。
func StaleDrafts(releases []ReleaseInfo) []string {
	var out []string
	for _, r := range releases {
		if r.Draft && strings.HasPrefix(r.Tag, ReleaseTagPrefix) {
			out = append(out, r.Tag)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out
}

// AssetName 是一个文件在 Release 里的名字：不带目录的那一段。GitHub 的 Release 里附件名没有目录，
// gh 上传时取文件的基本名字（cli/cli v2.63.0 的 pkg/cmd/release/shared/upload.go），platform/ 下的附件传上去
// 以后叫它自己的文件名。数据包里的名字（说明文件与校验文件里写的）不变，下载以后按说明文件放回目录（RestoreLayout）。
func AssetName(name string) string { return path.Base(name) }

// RestoreLayout 把从 Release 下载下来的一批文件放回数据包的目录结构，返回挪动了的文件（按名字排序）。
//
// 下载下来的文件都在一层（见 AssetName）。这里按说明文件里记的名字放回原来的位置：platform/ 下的附件放进
// platform/ 目录，说明文件、校验文件与状态附件不动。放回以后目录的结构与 package 写出的一样，才能用 Check 核对
// （校验文件里 platform/ 下的附件带着目录）。
//
// 目录里的文件必须正好是说明文件 files 列出的附件加上说明文件与校验文件，另有状态附件 state.tar.gz 时它不动
// （说明文件里有 state 一项时必须有它；没有这一项时可以有，第 4 版以前的 Release 不带它）：多出来的文件、少掉的文件、
// 多出来的目录都报错，这时不挪动任何文件。
// 这里只看名字；每个文件的内容是否与说明文件相同由 Check 核对。
func RestoreLayout(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		return nil, fmt.Errorf("读不了 %s: %w", ManifestName, err)
	}
	manifest, err := readManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestName, err)
	}
	if manifest.state != nil && manifest.state.name != StateName {
		return nil, fmt.Errorf("%s 里 state 一项的名字是 %q，应是 %s", ManifestName, manifest.state.name, StateName)
	}
	// want：Release 里的名字 → 数据包里的名字。状态附件在说明文件里有 state 一项时才必须要有（hasState）。
	want := map[string]string{ManifestName: ManifestName, SumsName: SumsName}
	hasState := manifest.state != nil
	if hasState {
		want[StateName] = StateName
	}
	var names []string
	for name := range manifest.files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		asset := AssetName(name)
		if other, dup := want[asset]; dup {
			return nil, fmt.Errorf("%s 与 %s 在 Release 里的名字相同（%s）", name, other, asset)
		}
		want[asset] = name
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type move struct{ from, to string }
	var moves []move
	seen := map[string]bool{}
	for _, f := range files {
		if !f.Type().IsRegular() {
			return nil, fmt.Errorf("%s 不是文件", f.Name())
		}
		name, ok := want[f.Name()]
		if !ok && f.Name() == StateName && !hasState {
			// 说明文件里没有记状态附件而下载到了它：不算多出来的文件，留在原处。
			ok = true
			name = StateName
		}
		if !ok {
			return nil, fmt.Errorf("多出来一个文件 %s", f.Name())
		}
		seen[f.Name()] = true
		if name != f.Name() {
			moves = append(moves, move{f.Name(), name})
		}
	}
	for asset := range want {
		if !seen[asset] {
			return nil, fmt.Errorf("少了文件 %s", asset)
		}
	}
	var moved []string
	for _, m := range moves {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, filepath.FromSlash(m.to))), 0o755); err != nil {
			return nil, err
		}
		if err := os.Rename(filepath.Join(dir, m.from), filepath.Join(dir, filepath.FromSlash(m.to))); err != nil {
			return nil, fmt.Errorf("把 %s 放回 %s: %w", m.from, m.to, err)
		}
		moved = append(moved, m.from)
	}
	return moved, nil
}
