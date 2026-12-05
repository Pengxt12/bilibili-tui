package ui

import (
	"fmt"
	"strings"

	"biliterm/internal/bili"
)

// Detail 是视频详情页（含简介 / 评论 / 相关推荐三个子页）。
type Detail struct {
	Bvid      string
	TnameHint string // 列表页给的分区名兜底
	Data      *bili.Detail
	Related   []bili.Video

	Comments     []bili.Comment
	CommentTotal int
	CommentPage  int
	CommentsDone bool
	CommentsLoad bool
	CommentErr   string

	Loading bool
	Err     string

	Tab       int // 0 简介 1 评论 2 相关
	Scroll    int
	RelCursor int
	RelOffset int

	PageIdx int // 当前选中的分 P（从 0 开始）
}

func newDetail(bvid string) *Detail {
	return &Detail{Bvid: bvid, Loading: true, CommentPage: 1}
}

const detailTabCount = 3

// headerLines 渲染标题区（标题 / 作者 / 数据 / 子页标签 / 分隔线）。
func (d *Detail) headerLines(w int) []string {
	inner := w - 2
	var lines []string

	title := "视频详情"
	if d.Data != nil {
		title = d.Data.Title
	}
	wrapped := wrapText(cleanTextKeep(title), inner)
	if len(wrapped) > 3 {
		wrapped = wrapped[:3]
		wrapped[2] = truncWidth(wrapped[2], inner)
	}
	for _, l := range wrapped {
		lines = append(lines, " "+stTitle.Render(l))
	}

	if d.Data != nil {
		v := d.Data
		meta := fmt.Sprintf("%s · %s · %s · %s", v.OwnerName, fallback(v.Tname, fallback(d.TnameHint, "未分区")),
			humanDuration(v.Duration), humanDate(v.Pubdate))
		lines = append(lines, " "+stDim.Render(truncWidth(meta, inner)))

		stats := fmt.Sprintf("播放 %s · 弹幕 %s · 评论 %s · 点赞 %s · 投币 %s · 收藏 %s",
			humanCount(v.Stat.View), humanCount(v.Stat.Danmaku), humanCount(v.Stat.Reply),
			humanCount(v.Stat.Like), humanCount(v.Stat.Coin), humanCount(v.Stat.Favorite))
		lines = append(lines, " "+stDim.Render(truncWidth(stats, inner)))
	}

	tabs := []string{
		fmt.Sprintf("简介"),
		fmt.Sprintf("评论 %s", humanCount(int64(d.CommentTotal))),
		fmt.Sprintf("相关 %d", len(d.Related)),
	}
	var tb strings.Builder
	for i, t := range tabs {
		if i == d.Tab {
			tb.WriteString(stTabOn.Render(t))
		} else {
			tb.WriteString(stTabOff.Render(t))
		}
	}
	lines = append(lines, " "+tb.String())
	lines = append(lines, sepLine(w))
	return lines
}

func cleanTextKeep(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " ")
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// contentLines 生成当前子页的完整内容行。
func (d *Detail) contentLines(w int) []string {
	inner := w - 4
	var out []string

	switch d.Tab {
	case 0:
		v := d.Data
		out = append(out, stHead.Render("简介"))
		desc := cleanTextKeep(v.Desc)
		if desc == "" {
			desc = "（UP 主没有填写简介）"
		}
		for _, l := range wrapText(desc, inner) {
			out = append(out, " "+stText.Render(l))
		}
		out = append(out, "")

		out = append(out, stHead.Render("视频信息"))
		info := [][2]string{
			{"BV 号", v.Bvid},
			{"av 号", fmt.Sprintf("av%d", v.Aid)},
			{"UP 主", fmt.Sprintf("%s（UID %d）", v.OwnerName, v.OwnerMid)},
			{"分区", fallback(v.Tname, fallback(d.TnameHint, "未分区"))},
			{"时长", humanDuration(v.Duration)},
			{"发布", fmt.Sprintf("%s（%s）", humanDate(v.Pubdate), humanAgo(v.Pubdate))},
		}
		for _, kv := range info {
			out = append(out, " "+stDim.Render(padRight(kv[0], 8))+stText.Render(truncWidth(kv[1], inner-8)))
		}

		if len(v.Pages) > 1 {
			out = append(out, "")
			out = append(out, stHead.Render(fmt.Sprintf("分 P（共 %d P · 按数字键播放）", len(v.Pages))))
			for i, p := range v.Pages {
				mark := "  "
				line := fmt.Sprintf("%s%d. %s  %s", mark, p.Page, p.Part, humanDuration(p.Duration))
				st := stText
				if i == d.PageIdx {
					st = stAccentB
				}
				out = append(out, " "+st.Render(truncWidth(line, inner)))
			}
		}

	case 1:
		head := fmt.Sprintf("热门评论 · 共 %s 条", humanCount(int64(d.CommentTotal)))
		out = append(out, stHead.Render(head))
		if d.CommentsLoad {
			out = append(out, " "+stDim.Render("正在加载评论…"))
			break
		}
		if d.CommentErr != "" {
			out = append(out, " "+stWarn.Render("× "+d.CommentErr))
			break
		}
		if len(d.Comments) == 0 {
			out = append(out, " "+stDim.Render("还没有评论"))
			break
		}
		out = append(out, "")
		for _, c := range d.Comments {
			meta := fmt.Sprintf("%s · %s · 赞 %s", c.Uname, humanAgo(c.Ctime), humanCount(c.Like))
			out = append(out, " "+stAccentB.Render(truncWidth(meta, inner)))
			for _, l := range wrapText(cleanTextKeep(c.Message), inner-2) {
				out = append(out, "  "+stText.Render(l))
			}
			if c.ReplyCount > 0 {
				out = append(out, "  "+stDim.Render(fmt.Sprintf("└ 共 %d 条回复", c.ReplyCount)))
			}
			out = append(out, "")
		}

	case 2:
		if len(d.Related) == 0 {
			out = append(out, " "+stDim.Render("暂无相关推荐"))
			break
		}
		for i, v := range d.Related {
			out = append(out, videoRow(i+1, v, inner, i == d.RelCursor)...)
		}
	}
	return out
}

// bodyHeight 返回内容区可用行数。
func (d *Detail) bodyHeight(w, h int) int {
	return h - len(d.headerLines(w))
}

// maxScroll 返回当前子页最大滚动值。
func (d *Detail) maxScroll(w, h int) int {
	if d.Tab == 2 {
		rows := d.bodyHeight(w, h) / 2
		if rows < 1 {
			rows = 1
		}
		return clamp(len(d.Related)-rows, 0, len(d.Related))
	}
	return clamp(len(d.contentLines(w))-d.bodyHeight(w, h), 0, 1<<20)
}

// move 处理光标/滚动。
func (d *Detail) move(delta, w, h int) {
	if d.Tab == 2 {
		if len(d.Related) == 0 {
			return
		}
		d.RelCursor = clamp(d.RelCursor+delta, 0, len(d.Related)-1)
		rows := d.bodyHeight(w, h) / 2
		if rows < 1 {
			rows = 1
		}
		if d.RelCursor < d.RelOffset {
			d.RelOffset = d.RelCursor
		}
		if d.RelCursor >= d.RelOffset+rows {
			d.RelOffset = d.RelCursor - rows + 1
		}
		return
	}
	d.Scroll = clamp(d.Scroll+delta, 0, d.maxScroll(w, h))
}

// currentRelated 返回相关推荐中选中的视频。
func (d *Detail) currentRelated() (bili.Video, bool) {
	if d.Tab == 2 && d.RelCursor >= 0 && d.RelCursor < len(d.Related) {
		return d.Related[d.RelCursor], true
	}
	return bili.Video{}, false
}

// pageCid 返回当前选中分 P 的 cid。
func (d *Detail) pageCid() int64 {
	if d.Data == nil {
		return 0
	}
	if d.PageIdx >= 0 && d.PageIdx < len(d.Data.Pages) {
		return d.Data.Pages[d.PageIdx].Cid
	}
	return d.Data.FirstCid()
}

// View 渲染详情页。
func (d *Detail) View(w, h int) string {
	header := d.headerLines(w)
	bodyH := h - len(header)
	if bodyH < 1 {
		bodyH = 1
	}

	var body []string
	switch {
	case d.Loading:
		body = []string{"", " " + stDim.Render("正在加载视频信息…")}
	case d.Err != "":
		body = []string{"", " " + stWarn.Render("× "+d.Err), "", " " + stDim.Render("esc 返回 · r 重试")}
	default:
		lines := d.contentLines(w)
		off := d.Scroll
		if d.Tab == 2 {
			off = d.RelOffset * 2
		}
		if d.Tab == 2 {
			// 相关推荐按整条视频对齐，避免半行截断
			rows := bodyH / 2
			if rows < 1 {
				rows = 1
			}
			off = clamp(off, 0, maxInt(0, len(lines)-rows*2))
			lines = lines[off:]
			body = lines[:minInt(len(lines), rows*2)]
		} else {
			off = clamp(off, 0, maxInt(0, len(lines)-bodyH))
			if off < len(lines) {
				body = lines[off:]
			}
		}
	}

	out := append([]string{}, header...)
	out = append(out, body...)
	return fitLines(out, h)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
