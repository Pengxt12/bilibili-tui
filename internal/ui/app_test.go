package ui

import (
	"strings"
	"testing"

	"biliterm/internal/bili"
	"biliterm/internal/config"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func testApp() *App {
	cfg := config.Default()
	cli := bili.New("", "", "fake-buvid3", "fake-buvid4")
	a := NewApp(cfg, cli)
	a.w, a.h = 120, 34
	a.ready = true
	return a
}

func withItems(a *App, n int) {
	for i := 0; i < n; i++ {
		a.feeds[0].Items = append(a.feeds[0].Items, bili.Video{
			Bvid:      "BV1xx411c7mD",
			Aid:       int64(1000 + i),
			Title:     "测试视频标题，包含中文与 English mixed 内容，长度足够触发截断逻辑",
			OwnerName: "测试UP主",
			Duration:  754,
			Pubdate:   1765000000,
			Stat:      bili.Stat{View: 1234567, Danmaku: 2345, Like: 9999},
			Tname:     "动画",
			Videos:    2,
		})
	}
	a.feeds[0].Loaded = true
	a.feeds[0].Page = 1
	a.feeds[0].HasMore = true
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	default:
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

func TestFeedCursor(t *testing.T) {
	a := testApp()
	withItems(a, 20)

	a.Update(key("j"))
	if a.feeds[0].Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", a.feeds[0].Cursor)
	}
	a.Update(key("k"))
	if a.feeds[0].Cursor != 0 {
		t.Fatalf("cursor = %d, want 0", a.feeds[0].Cursor)
	}
	a.Update(key("k"))
	if a.feeds[0].Cursor != 0 {
		t.Fatalf("上边界未生效: %d", a.feeds[0].Cursor)
	}

	bodyH := a.bodyHeight()
	rows := a.feeds[0].rowCount(bodyH)
	for i := 0; i < rows+3; i++ {
		a.Update(key("j"))
	}
	if a.feeds[0].Offset == 0 {
		t.Fatal("滚动窗口没有跟随光标")
	}
	if a.feeds[0].Cursor < a.feeds[0].Offset || a.feeds[0].Cursor >= a.feeds[0].Offset+rows {
		t.Fatalf("光标不在可见窗口内: cursor=%d offset=%d rows=%d", a.feeds[0].Cursor, a.feeds[0].Offset, rows)
	}

	a.Update(key("G"))
	if a.feeds[0].Cursor != 19 {
		t.Fatalf("G 未跳到底部: %d", a.feeds[0].Cursor)
	}
	a.Update(key("g"))
	if a.feeds[0].Cursor != 0 || a.feeds[0].Offset != 0 {
		t.Fatalf("g 未回到顶部: cursor=%d offset=%d", a.feeds[0].Cursor, a.feeds[0].Offset)
	}
}

func TestTabs(t *testing.T) {
	a := testApp()
	a.Update(key("2"))
	if a.tab != 1 {
		t.Fatalf("tab = %d, want 1", a.tab)
	}
	a.Update(key("tab"))
	if a.tab != 2 {
		t.Fatalf("tab = %d, want 2", a.tab)
	}
	a.Update(key("tab"))
	if a.tab != 0 {
		t.Fatalf("tab 循环失败: %d", a.tab)
	}
}

func TestSearchFlow(t *testing.T) {
	a := testApp()
	a.Update(key("/"))
	if !a.searching {
		t.Fatal("未进入搜索输入状态")
	}
	// 逐字符输入
	for _, r := range "机械键盘" {
		a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	if got := a.search.Value(); got != "机械键盘" {
		t.Fatalf("输入框 = %q", got)
	}
	_, cmd := a.Update(key("enter"))
	if a.searching {
		t.Fatal("回车后未退出输入状态")
	}
	if a.tab != 2 {
		t.Fatalf("未切到搜索页: %d", a.tab)
	}
	if a.feeds[2].Keyword != "机械键盘" {
		t.Fatalf("关键词 = %q", a.feeds[2].Keyword)
	}
	if cmd == nil {
		t.Fatal("未发起搜索请求")
	}
}

func TestDetailNavigation(t *testing.T) {
	a := testApp()
	withItems(a, 5)

	a.stack = append(a.stack, &Detail{Bvid: "BV1xx411c7mD", Loading: false, Related: []bili.Video{
		{Bvid: "BV1", Title: "相关一", Duration: 120},
		{Bvid: "BV2", Title: "相关二", Duration: 60},
	}})

	a.Update(key("2")) // 切到评论
	a.Update(key("3")) // 切到相关
	if a.stack[0].Tab != 2 {
		t.Fatalf("子页 = %d, want 2", a.stack[0].Tab)
	}
	a.Update(key("j"))
	if a.stack[0].RelCursor != 1 {
		t.Fatalf("相关光标 = %d", a.stack[0].RelCursor)
	}
	_, cmd := a.Update(key("enter"))
	if cmd == nil {
		t.Fatal("enter 未打开相关视频")
	}
	if len(a.stack) != 2 {
		t.Fatalf("详情栈长度 = %d, want 2", len(a.stack))
	}
	a.Update(key("esc"))
	if len(a.stack) != 1 {
		t.Fatalf("esc 未返回: %d", len(a.stack))
	}
}

func TestRenderWidths(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {100, 26}, {80, 20}, {60, 16}} {
		a := testApp()
		a.w, a.h = size[0], size[1]
		withItems(a, 12)
		out := a.View()
		lines := strings.Split(out, "\n")
		if len(lines) > size[1] {
			t.Fatalf("%v: 渲染 %d 行，超出高度", size, len(lines))
		}
		for i, l := range lines {
			if w := lipgloss.Width(l); w > size[0] {
				t.Fatalf("%v: 第 %d 行宽度 %d 超出", size, i, w)
			}
		}
	}
}

func TestVideoRowWidth(t *testing.T) {
	v := bili.Video{Title: "一个非常非常长的标题，用来验证中文宽度截断是否准确无误", OwnerName: "UP", Duration: 3671, Pubdate: 1765000000}
	for _, w := range []int{40, 60, 88} {
		for _, sel := range []bool{false, true} {
			for _, line := range videoRow(1, v, w, sel) {
				if got := lipgloss.Width(line); got != w {
					t.Fatalf("width=%d sel=%v 行宽=%d: %q", w, sel, got, line)
				}
			}
		}
	}
}

func TestRenderSweep(t *testing.T) {
	for w := 40; w <= 140; w += 10 {
		for h := 10; h <= 40; h += 6 {
			a := testApp()
			a.w, a.h = w, h
			withItems(a, 8)
			_ = a.View()

			a.stack = append(a.stack, &Detail{Bvid: "BV1xx411c7mD", Loading: true})
			_ = a.View()
			a.stack[0].Loading = false
			a.stack[0].Data = &bili.Detail{Bvid: "BV1xx411c7mD", Title: "标题", Desc: "简介", Stat: bili.Stat{View: 1}, Pages: []bili.Page{{Cid: 1, Page: 1, Part: "P1", Duration: 60}}}
			a.stack[0].Tab = 2
			a.stack[0].Related = []bili.Video{{Bvid: "BV1", Title: "相关", Duration: 60}}
			_ = a.View()

			a.showHelp = true
			_ = a.View()
		}
	}
}
