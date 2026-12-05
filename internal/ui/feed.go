package ui

import (
	"fmt"
	"strings"

	"biliterm/internal/bili"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// FeedKind 表示列表数据来源。
type FeedKind int

const (
	FeedPopular FeedKind = iota
	FeedRanking
	FeedSearch
)

// Feed 是一个可滚动的视频列表。
type Feed struct {
	Kind    FeedKind
	RidIdx  int // 排行榜分区下标
	Keyword string
	Items   []bili.Video
	Page    int
	HasMore bool
	Loaded  bool
	Loading bool
	Err     string
	Cursor  int
	Offset  int
	gen     int // 请求代次，用于丢弃过期响应
}

func newFeed(kind FeedKind) *Feed {
	return &Feed{Kind: kind, Page: 1}
}

func (f *Feed) label() string {
	switch f.Kind {
	case FeedPopular:
		return "热门"
	case FeedRanking:
		if f.RidIdx >= 0 && f.RidIdx < len(bili.RankingRids) {
			return "排行·" + bili.RankingRids[f.RidIdx].Name
		}
		return "排行榜"
	default:
		if f.Keyword == "" {
			return "搜索"
		}
		return "搜索·" + f.Keyword
	}
}

func (f *Feed) rowCount(bodyH int) int {
	n := bodyH / 2
	if n < 1 {
		n = 1
	}
	return n
}

// move 移动光标并维护滚动窗口。
func (f *Feed) move(delta, bodyH int) {
	if len(f.Items) == 0 {
		return
	}
	f.Cursor = clamp(f.Cursor+delta, 0, len(f.Items)-1)
	rows := f.rowCount(bodyH)
	if f.Cursor < f.Offset {
		f.Offset = f.Cursor
	}
	if f.Cursor >= f.Offset+rows {
		f.Offset = f.Cursor - rows + 1
	}
}

func (f *Feed) current() (bili.Video, bool) {
	if f.Cursor >= 0 && f.Cursor < len(f.Items) {
		return f.Items[f.Cursor], true
	}
	return bili.Video{}, false
}

// view 渲染列表区域，宽 w 高 h。
func (f *Feed) view(w, h int) string {
	if f.Loading && len(f.Items) == 0 {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, stDim.Render("正在拉取列表…"))
	}
	if f.Err != "" && len(f.Items) == 0 {
		msg := stWarn.Render("× "+f.Err) + "\n\n" + stDim.Render("按 r 重试 · q 退出")
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg)
	}
	if len(f.Items) == 0 {
		msg := stDim.Render("这里空空如也")
		if f.Kind == FeedSearch && f.Keyword == "" {
			msg = stDim.Render("按 / 输入关键词开始搜索")
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg)
	}

	rows := f.rowCount(h)
	lines := make([]string, 0, h)
	for i := 0; i < rows; i++ {
		idx := f.Offset + i
		if idx >= len(f.Items) {
			break
		}
		lines = append(lines, videoRow(idx+1, f.Items[idx], w, idx == f.Cursor)...)
	}
	return fitLines(lines, h)
}

// videoRow 渲染一条两行的视频条目。
func videoRow(no int, v bili.Video, w int, selected bool) []string {
	const prefixW = 5 // 光标条 + 空格 + 序号 + 空格
	const durW = 9

	if w < prefixW+durW+8 {
		w = prefixW + durW + 8
	}

	titleW := w - prefixW - durW
	title := truncWidth(cleanText(v.Title), titleW)
	dur := humanDuration(v.Duration)
	durCell := padLeft(dur, durW)

	meta := v.OwnerName + " · " + humanCount(v.Stat.View) + "播放"
	if v.Stat.Danmaku > 0 {
		meta += " · " + humanCount(v.Stat.Danmaku) + "弹幕"
	}
	if v.Videos > 1 {
		meta += fmt.Sprintf(" · %dP", v.Videos)
	}
	meta += " · " + humanAgo(v.Pubdate)
	meta = truncWidth(meta, w-prefixW)

	idx := fmt.Sprintf("%02d", no)
	if no > 99 {
		idx = "99"
	}

	if selected {
		var b strings.Builder
		b.WriteString(stBarOn.Render("▌"))
		b.WriteString(stRowSelBg.Render(" "))
		b.WriteString(stRowSelTxt.Render(idx))
		b.WriteString(stRowSelBg.Render(" "))
		b.WriteString(stRowSelTxt.Render(padRight(title, titleW)))
		b.WriteString(stRowSelTxt.Render(durCell))
		line1 := fitRow(b.String(), w, stRowSelTxt)

		var b2 strings.Builder
		b2.WriteString(stBarOn.Render("▌"))
		b2.WriteString(stRowSelBg.Render("   "))
		b2.WriteString(stRowSelDim.Render(padRight(meta, w-prefixW)))
		return []string{line1, fitRow(b2.String(), w, stRowSelBg)}
	}

	line1 := stBarOff.Render(" ") + " " + stFaint.Render(idx) + " " +
		stText.Render(padRight(title, titleW)) + stDim.Render(durCell)
	line2 := stBarOff.Render(" ") + "   " + stDim.Render(padRight(meta, w-prefixW))
	return []string{fitRow(line1, w, stText), fitRow(line2, w, stText)}
}

// fitRow 把一行补齐或裁到精确宽度，避免宽字符测量误差导致错位。
func fitRow(s string, w int, fill lipgloss.Style) string {
	cur := lipgloss.Width(s)
	if cur < w {
		return s + fill.Render(strings.Repeat(" ", w-cur))
	}
	if cur > w {
		// 补一个重置序列，防止截断后样式溢出到下一行
		return ansi.Truncate(s, w, "…") + "\x1b[0m"
	}
	return s
}

// padLeft 左侧补空格。
func padLeft(s string, w int) string {
	gap := w - width(s)
	if gap <= 0 {
		return s
	}
	return strings.Repeat(" ", gap) + s
}
