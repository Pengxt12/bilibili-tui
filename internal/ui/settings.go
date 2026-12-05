package ui

import (
	"fmt"
	"strings"

	"biliterm/internal/bili"
	"biliterm/internal/config"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type settingKind int

const (
	setGroup settingKind = iota
	setChoice
	setNumber
	setText
)

// settingItem 是设置页的一行。group 行只作分隔标题，不可选中。
type settingItem struct {
	Label   string
	Hint    string
	Kind    settingKind
	Choices []string
	Values  []int

	Value  func() string   // 当前值的展示文本
	Adjust func(delta int) // 调整（choice / number）
	Text   func() string   // 文本项当前值
}

// Settings 是设置页模型。
type Settings struct {
	cfg     *config.Config
	items   []settingItem
	cursor  int
	offset  int
	editing bool
	input   textinput.Model
	err     string
}

func newSettings(cfg *config.Config) *Settings {
	s := &Settings{cfg: cfg}

	save := func() {
		if err := cfg.Save(); err != nil {
			s.err = "保存失败: " + err.Error()
			return
		}
		s.err = ""
	}

	qualityNames := []string{"360P 流畅", "480P 清晰", "720P 高清", "1080P 高清", "1080P+", "4K 超清"}
	qualityValues := []int{16, 32, 64, 80, 112, 120}

	s.items = []settingItem{
		{Kind: setGroup, Label: "播放"},
		{
			Label:   "清晰度",
			Hint:    "请求的清晰度；durl 实际最高 720P，更高的源需要 DASH",
			Kind:    setChoice,
			Choices: qualityNames,
			Values:  qualityValues,
			Value:   func() string { return bili.QualityName(cfg.Quality) },
			Adjust: func(d int) {
				idx := 0
				for i, v := range qualityValues {
					if v == cfg.Quality {
						idx = i
					}
				}
				idx = (idx + d + len(qualityValues)) % len(qualityValues)
				cfg.Quality = qualityValues[idx]
				save()
			},
		},
		{
			Label: "外部播放器",
			Hint:  "留空自动探测 mpv → vlc → ffplay；也可以填完整路径",
			Kind:  setText,
			Value: func() string {
				if cfg.Player == "" {
					return "自动探测"
				}
				return cfg.Player
			},
			Text: func() string { return cfg.Player },
		},

		{Kind: setGroup, Label: "色块播放"},
		{
			Label:  "帧率",
			Hint:   "越高越流畅，但每秒写入终端的转义序列也越多",
			Kind:   setNumber,
			Values: []int{4, 24, 1},
			Value:  func() string { return fmt.Sprintf("%d fps", cfg.TUIFPS) },
			Adjust: func(d int) {
				cfg.TUIFPS = clamp(cfg.TUIFPS+d, 4, 24)
				save()
			},
		},
		{
			Label:  "像素宽度",
			Hint:   "画面横向像素上限，越大越清晰、每帧数据量也越大",
			Kind:   setNumber,
			Values: []int{40, 240, 20},
			Value:  func() string { return fmt.Sprintf("%d 像素", cfg.TUIMaxWidth) },
			Adjust: func(d int) {
				cfg.TUIMaxWidth = clamp(cfg.TUIMaxWidth+d*20, 40, 240)
				save()
			},
		},
		{
			Label:   "色彩模式",
			Hint:    "真彩画质最好；256 色兼容性更好、每帧数据少一半",
			Kind:    setChoice,
			Choices: []string{"真彩 16m", "256 色"},
			Values:  []int{0, 1},
			Value: func() string {
				if cfg.TUIColor == "256" {
					return "256 色"
				}
				return "真彩 16m"
			},
			Adjust: func(d int) {
				if cfg.TUIColor == "256" {
					cfg.TUIColor = "truecolor"
				} else {
					cfg.TUIColor = "256"
				}
				save()
			},
		},

		{Kind: setGroup, Label: "列表"},
		{
			Label:  "每页条数",
			Hint:   "热门 / 搜索列表一次拉取多少条",
			Kind:   setNumber,
			Values: []int{10, 50, 10},
			Value:  func() string { return fmt.Sprintf("%d 条", cfg.PageSize) },
			Adjust: func(d int) {
				cfg.PageSize = clamp(cfg.PageSize+d*10, 10, 50)
				save()
			},
		},
	}

	s.input = textinput.New()
	s.input.Prompt = ""
	s.input.CharLimit = 200
	s.input.Width = 36
	s.input.TextStyle = stText

	s.cursor = s.firstSelectable()
	return s
}

func (s *Settings) firstSelectable() int {
	for i, it := range s.items {
		if it.Kind != setGroup {
			return i
		}
	}
	return 0
}

func (s *Settings) move(delta int) {
	n := len(s.items)
	if n == 0 {
		return
	}
	for step := 1; step <= n; step++ {
		idx := ((s.cursor+delta*step)%n + n) % n
		if s.items[idx].Kind != setGroup {
			s.cursor = idx
			return
		}
	}
}

func (s *Settings) current() *settingItem {
	if s.cursor >= 0 && s.cursor < len(s.items) {
		return &s.items[s.cursor]
	}
	return nil
}

func (s *Settings) saveConfig() {
	if err := s.cfg.Save(); err != nil {
		s.err = "保存失败: " + err.Error()
	}
}

// Update 处理按键，返回是否要关闭设置页。
func (s *Settings) Update(key tea.KeyMsg) (closed bool, cmd tea.Cmd) {
	if s.editing {
		switch key.String() {
		case "esc":
			s.editing = false
			s.input.Blur()
			return false, nil
		case "enter":
			it := s.current()
			if it != nil {
				s.cfg.Player = strings.TrimSpace(s.input.Value())
				s.saveConfig()
			}
			s.editing = false
			s.input.Blur()
			return false, nil
		}
		var c tea.Cmd
		s.input, c = s.input.Update(key)
		return false, c
	}

	switch key.String() {
	case "esc", "q", ",":
		return true, nil
	case "j", "down":
		s.move(1)
	case "k", "up":
		s.move(-1)
	case "g", "home":
		s.cursor = s.firstSelectable()
	case "G", "end":
		s.cursor = len(s.items) - 1
		for s.cursor > 0 && s.items[s.cursor].Kind == setGroup {
			s.cursor--
		}
	case "h", "left":
		s.adjust(-1)
	case "l", "right":
		s.adjust(1)
	case "enter":
		it := s.current()
		if it == nil {
			break
		}
		if it.Kind == setText {
			s.editing = true
			s.input.SetValue(it.Text())
			s.input.CursorEnd()
			s.input.Focus()
			return false, textinput.Blink
		}
		s.adjust(1)
	}
	return false, nil
}

func (s *Settings) adjust(delta int) {
	it := s.current()
	if it == nil || it.Adjust == nil {
		return
	}
	it.Adjust(delta)
}

// previewLines 用一组标准彩条 + 灰阶渐变演示当前色彩模式的实际观感。
func (s *Settings) previewLines(w, rows int) []string {
	pw := s.cfg.TUIMaxWidth
	if pw > w-4 {
		pw = w - 4
	}
	if pw < 8 {
		pw = 8
	}
	ph := rows * 2
	pix := make([]byte, pw*ph*3)

	bars := [7][3]byte{
		{235, 235, 235}, {235, 235, 16}, {16, 235, 235}, {16, 235, 16},
		{235, 16, 235}, {235, 16, 16}, {16, 16, 235},
	}
	for y := 0; y < ph; y++ {
		for x := 0; x < pw; x++ {
			i := (y*pw + x) * 3
			var c [3]byte
			if y < ph*3/5 {
				c = bars[x*len(bars)/pw]
			} else {
				v := byte(x * 255 / maxInt(1, pw-1))
				c = [3]byte{v, v, v}
			}
			pix[i], pix[i+1], pix[i+2] = c[0], c[1], c[2]
		}
	}

	leftPad := (w - pw) / 2
	if leftPad < 0 {
		leftPad = 0
	}
	rightPad := w - pw - leftPad
	if rightPad < 0 {
		rightPad = 0
	}

	out := make([]string, 0, rows)
	for y := 0; y < rows; y++ {
		var b strings.Builder
		b.WriteString(blackBg)
		b.WriteString(strings.Repeat(" ", leftPad))
		writeCells(&b, pix, pw, y, s.cfg.TUIColor)
		b.WriteString(blackBg)
		b.WriteString(strings.Repeat(" ", rightPad))
		b.WriteString(reset)
		out = append(out, fitWidth(b.String(), w))
	}
	return out
}

// View 渲染设置页。
func (s *Settings) View(w, h int) string {
	path := ""
	if p, err := config.Path(); err == nil {
		path = p
	}

	left := stBadge.Render("BiliTerm") + " " + stAccentB.Render("设置")
	right := stDim.Render(truncWidth(path, maxInt(10, w-30)))
	lines := []string{joinSides(left, right, w), sepLine(w)}

	bodyH := h - 4
	if bodyH < 6 {
		bodyH = 6
	}
	hintRows := 3
	listH := bodyH - hintRows
	if listH < 4 {
		listH = 4
	}

	// 条目超出可用高度时跟随光标滚动
	if s.cursor < s.offset {
		s.offset = s.cursor
	}
	if s.cursor >= s.offset+listH {
		s.offset = s.cursor - listH + 1
	}
	if s.offset < 0 {
		s.offset = 0
	}

	var body []string
	for i := s.offset; i < len(s.items) && len(body) < listH; i++ {
		body = append(body, s.itemLines(i, w)...)
	}

	// 还有空间才放分辨率 / 提示 / 预览，避免小窗口把设置项挤掉
	extra := s.extraLines(w, h)
	if len(body)+len(extra)+3 <= listH {
		body = append(body, extra...)
	}
	if remain := listH - len(body); remain >= 5 {
		rows := remain - 2
		if rows > 6 {
			rows = 6
		}
		body = append(body, "", "  "+stHead.Render("预览"))
		body = append(body, s.previewLines(w, rows)...)
	}
	for len(body) < listH {
		body = append(body, "")
	}
	if len(body) > listH {
		body = body[:listH]
	}

	var hint []string
	if it := s.current(); it != nil {
		hint = append(hint, "  "+stAccent.Render(it.Label)+"  "+stDim.Render(truncWidth(it.Hint, w-6)))
		switch {
		case it.Kind == setText && s.editing:
			hint = append(hint, "  "+stFaint.Render("enter 保存 · esc 取消"))
		case it.Kind == setText:
			hint = append(hint, "  "+stFaint.Render("enter 编辑路径 · esc 取消"))
		default:
			hint = append(hint, "  "+stFaint.Render("←/→ 或 h/l 调整 · 改动立即写盘"))
		}
	}
	hint = append(hint, "  "+stFaint.Render("配置文件  "+truncWidth(path, w-14)))
	for len(hint) < hintRows {
		hint = append(hint, "")
	}

	lines = append(lines, body...)
	lines = append(lines, hint...)

	footerLeft := hintLine([][2]string{
		{"j/k", "选择"}, {"←/→", "调整"}, {"enter", "编辑"}, {"esc", "返回"},
	})
	footer := joinSides(footerLeft, stFaint.Render("改动自动保存"), w)
	lines = append(lines, sepLine(w))
	lines = append(lines, ansiTruncate(footer, w))

	return fitLines(lines, h)
}

// itemLines 渲染单行设置项（分组标题会多一行空行）。
func (s *Settings) itemLines(i, w int) []string {
	it := s.items[i]
	if it.Kind == setGroup {
		return []string{"", "  " + stHead.Render(it.Label)}
	}

	sel := i == s.cursor
	bar := "  "
	labelStyle := stText
	valueStyle := stDim
	if sel {
		bar = stAccentB.Render("▸") + " "
		labelStyle = stAccentB
		valueStyle = stText
	}

	label := padRight(truncWidth(it.Label, 16), 16)
	value := it.Value()
	if s.editing && sel {
		value = s.input.View()
	}
	return []string{bar + labelStyle.Render(label) + "  " + valueStyle.Render(truncWidth(value, maxInt(8, w-30)))}
}

// extraLines 是设置项下面的说明块（分辨率、提示）。
func (s *Settings) extraLines(w, h int) []string {
	pw, ph := computePixelSize(w, h, 16, 9, s.cfg.TUIMaxWidth)
	mode := map[bool]string{true: "256 色", false: "真彩"}[s.cfg.TUIColor == "256"]
	out := []string{
		"",
		"  " + stFaint.Render(fmt.Sprintf("当前窗口约 %d×%d 像素 · %d fps · %s", pw, ph, s.cfg.TUIFPS, mode)),
		"  " + stHead.Render("提示"),
		"  " + stDim.Render("· 色块参数在下次按 P 播放时生效（播放中不能调）"),
		"  " + stDim.Render("· 字体需等宽且支持半块字符 ▀，Windows Terminal 已验证"),
		"  " + stDim.Render("· 256 色模式每帧数据约省一半，适合老终端 / SSH"),
	}
	if s.err != "" {
		out = append(out, "  "+stWarn.Render("× "+s.err))
	}
	return out
}
