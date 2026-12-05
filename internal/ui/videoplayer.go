package ui

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"

	"biliterm/internal/bili"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	blackBg = "\x1b[48;2;0;0;0m"
	reset   = "\x1b[0m"

	minTUIFPS = 4
	maxTUIFPS = 24
)

// playerFrameMsg 是一帧解码完成的 RGB24 画面。
type playerFrameMsg struct {
	gen int
	pix []byte
}

// playerEndMsg 表示解码流结束。
type playerEndMsg struct {
	gen int
	err error
}

// VideoPlayer 把视频解码成字符色块在终端里播放（图一乐模式）。
type VideoPlayer struct {
	Bvid     string
	Cid      int64
	Title    string
	Quality  int
	Duration int // 秒，0 表示未知
	FPS      int

	W, H int // 整个播放页尺寸

	pw, ph           int // 像素尺寸（每字符格 1×2 像素）
	aspectW, aspectH int // 画面宽高比
	maxW             int // 像素宽度上限
	colorMode        string

	Pix      []byte // 当前帧
	HasFrame bool

	Pos        float64 // 当前播放位置（秒）
	seekBase   float64
	frameCount int

	Loading bool
	Ended   bool
	Err     string

	url    string
	ffmpeg string
	send   func(tea.Msg)

	mu     sync.Mutex
	cond   *sync.Cond
	gen    int
	cmd    *exec.Cmd
	stop   bool
	paused bool
}

// playerOptions 是色块播放的可调参数（来自设置页）。
type playerOptions struct {
	FPS      int
	MaxWidth int
	Color    string
	AspectW  int
	AspectH  int
}

func newVideoPlayer(info *bili.PlayInfo, bvid string, cid int64, title string, opts playerOptions, w, h int) *VideoPlayer {
	fps := clamp(opts.FPS, minTUIFPS, maxTUIFPS)
	maxW := opts.MaxWidth
	if maxW <= 0 {
		maxW = 120
	}
	aw, ah := opts.AspectW, opts.AspectH
	if aw <= 0 || ah <= 0 {
		aw, ah = 16, 9
	}
	color := opts.Color
	if color != "256" {
		color = "truecolor"
	}
	v := &VideoPlayer{
		Bvid:      bvid,
		Cid:       cid,
		Title:     title,
		Quality:   info.Quality,
		Duration:  info.Length / 1000,
		FPS:       fps,
		W:         w,
		H:         h,
		Loading:   true,
		url:       info.URLs[0],
		aspectW:   aw,
		aspectH:   ah,
		maxW:      maxW,
		colorMode: color,
	}
	v.cond = sync.NewCond(&v.mu)
	v.pw, v.ph = computePixelSize(w, h, aw, ah, maxW)
	return v
}

// Start 启动 ffmpeg 解码。
func (v *VideoPlayer) Start() error {
	ff, err := ffmpegExecutable()
	if err != nil {
		return err
	}
	v.ffmpeg = ff
	v.begin(0)
	if v.Err != "" {
		return fmt.Errorf("%s", v.Err)
	}
	return nil
}

// SetSender 注入向 UI 发送消息的函数。
func (v *VideoPlayer) SetSender(f func(tea.Msg)) { v.send = f }

// computePixelSize 按视频真实宽高比计算像素网格，ph 保持偶数以便半块字符渲染。
func computePixelSize(w, h, aw, ah, maxW int) (pw, ph int) {
	areaH := h - 4
	if areaH < 2 {
		areaH = 2
	}
	areaW := w - 2
	if maxW > 0 && areaW > maxW {
		areaW = maxW
	}
	if areaW < 4 {
		areaW = 4
	}
	if aw <= 0 || ah <= 0 {
		aw, ah = 16, 9
	}

	ph = areaH * 2
	pw = int(float64(ph)*float64(aw)/float64(ah) + 0.5)
	if pw > areaW {
		pw = areaW
		ph = int(float64(pw)*float64(ah)/float64(aw) + 0.5)
		if ph%2 != 0 {
			ph--
		}
	}
	if ph < 2 {
		ph = 2
	}
	if pw < 4 {
		pw = 4
	}
	return pw, ph
}

// Resize 跟随窗口变化；已经出画面时按新尺寸重启解码。
func (v *VideoPlayer) Resize(w, h int) {
	v.W, v.H = w, h
	pw, ph := computePixelSize(w, h, v.aspectW, v.aspectH, v.maxW)
	if pw == v.pw && ph == v.ph && v.pw != 0 {
		return
	}
	v.pw, v.ph = pw, ph
	v.mu.Lock()
	running := v.cmd != nil
	v.mu.Unlock()
	// 解码尺寸变了必须重启，否则帧长度与像素网格对不上
	if running || v.HasFrame {
		v.HasFrame = false
		v.Pix = nil
		v.restart(v.Pos)
	}
}

// TogglePause 暂停/继续（暂停时不读管道，ffmpeg 会被管道反压自然阻塞）。
func (v *VideoPlayer) TogglePause() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.stop {
		return false
	}
	v.paused = !v.paused
	if !v.paused {
		v.cond.Broadcast()
	}
	p := v.paused
	return p
}

// Paused 返回当前暂停状态。
func (v *VideoPlayer) PausedNow() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.paused
}

// Seek 相对跳转，单位秒。
func (v *VideoPlayer) Seek(delta float64) {
	target := v.Pos + delta
	if target < 0 {
		target = 0
	}
	if v.Duration > 0 {
		max := float64(v.Duration) - 1
		if max < 0 {
			max = 0
		}
		if target > max {
			target = max
		}
	}
	v.restart(target)
}

// restart 以指定位置重新起播。
func (v *VideoPlayer) restart(at float64) {
	v.kill()
	v.seekBase = at
	v.Pos = at
	v.frameCount = 0
	v.Err = ""
	v.Loading = true
	v.begin(at)
}

func (v *VideoPlayer) begin(at float64) {
	cmd := frameCommand(v.ffmpeg, v.url, v.pw, v.ph, v.FPS, at)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		v.Err = "无法读取 ffmpeg 输出: " + err.Error()
		return
	}
	if err := cmd.Start(); err != nil {
		v.Err = "ffmpeg 启动失败: " + err.Error()
		return
	}

	v.mu.Lock()
	v.gen++
	gen := v.gen
	v.cmd = cmd
	v.mu.Unlock()

	go v.readLoop(gen, stdout, v.pw, v.ph, cmd)
}

func (v *VideoPlayer) readLoop(gen int, r io.Reader, pw, ph int, cmd *exec.Cmd) {
	// 读循环结束时统一回收进程，避免僵尸进程/句柄泄漏
	defer func() { _ = cmd.Wait() }()

	size := pw * ph * 3
	buf := make([]byte, size)

	for {
		v.mu.Lock()
		for v.paused && !v.stop && v.gen == gen {
			v.cond.Wait()
		}
		active := !v.stop && v.gen == gen
		v.mu.Unlock()
		if !active {
			return
		}

		if _, err := io.ReadFull(r, buf); err != nil {
			v.mu.Lock()
			stale := v.gen != gen
			v.mu.Unlock()
			if !stale && v.send != nil {
				v.send(playerEndMsg{gen: gen, err: err})
			}
			return
		}

		pix := make([]byte, size)
		copy(pix, buf)
		if v.send != nil {
			v.send(playerFrameMsg{gen: gen, pix: pix})
		}
	}
}

// applyFrame 在 UI 线程消费一帧。
func (v *VideoPlayer) applyFrame(m playerFrameMsg) {
	v.mu.Lock()
	stale := m.gen != v.gen
	v.mu.Unlock()
	if stale || len(m.pix) != v.pw*v.ph*3 {
		return
	}
	v.Pix = m.pix
	v.HasFrame = true
	v.Loading = false
	v.Err = ""
	v.frameCount++
	if v.Duration > 0 {
		pos := v.seekBase + float64(v.frameCount)/float64(v.FPS)
		if pos > float64(v.Duration) {
			pos = float64(v.Duration)
		}
		v.Pos = pos
	} else {
		v.Pos = v.seekBase + float64(v.frameCount)/float64(v.FPS)
	}
}

// end 处理流结束。
func (v *VideoPlayer) end(m playerEndMsg) {
	v.mu.Lock()
	stale := m.gen != v.gen
	v.mu.Unlock()
	if stale {
		return
	}
	if m.err != nil && m.err != io.EOF && m.err != io.ErrUnexpectedEOF {
		v.Err = "解码中断: " + m.err.Error()
	} else {
		v.Ended = true
	}
	v.Loading = false
}

func (v *VideoPlayer) kill() {
	v.mu.Lock()
	v.gen++
	v.paused = false
	if v.cond != nil {
		v.cond.Broadcast()
	}
	cmd := v.cmd
	v.cmd = nil
	v.mu.Unlock()

	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// Close 停止解码并释放 ffmpeg 进程。
func (v *VideoPlayer) Close() {
	v.mu.Lock()
	v.stop = true
	v.cond.Broadcast()
	v.mu.Unlock()
	v.kill()
}

// ---------------------------------------------------------------- 渲染

// View 渲染整个播放页。
func (v *VideoPlayer) View(w, h int) string {
	areaH := h - 4
	if areaH < 1 {
		areaH = 1
	}

	lines := make([]string, 0, h)
	lines = append(lines, v.header(w))
	lines = append(lines, sepLine(w))
	lines = append(lines, v.videoLines(w, areaH)...)
	lines = append(lines, v.progressLine(w))
	lines = append(lines, v.hintLine(w))
	return fitLines(lines, h)
}

func (v *VideoPlayer) header(w int) string {
	left := stBadge.Render("BiliTerm") + " " + stAccentB.Render("色块播放") + " " +
		stDim.Render(truncWidth(cleanText(v.Title), maxInt(10, w-46)))

	state := "▶"
	switch {
	case v.Ended:
		state = "■"
	case v.PausedNow():
		state = "⏸"
	case v.Loading && v.HasFrame:
		state = "⏳"
	}
	right := stDim.Render(fmt.Sprintf("%s %s · %d×%d · %d fps", state, bili.QualityName(v.Quality), v.pw, v.ph, v.FPS))
	return fitWidth(joinSides(left, right, w), w)
}

func (v *VideoPlayer) videoLines(w, areaH int) []string {
	rows := v.ph / 2
	top := (areaH - rows) / 2
	if top < 0 {
		top = 0
	}

	var lines []string

	if v.Err != "" || !v.HasFrame || len(v.Pix) < v.pw*v.ph*3 {
		msg := "正在解码…"
		if v.Err != "" {
			msg = "× " + v.Err
		}
		mid := areaH / 2
		for i := 0; i < areaH; i++ {
			if i == mid {
				lines = append(lines, blackRow(w, stDim.Render(msg)))
			} else {
				lines = append(lines, blackRow(w, ""))
			}
		}
		return lines
	}

	for i := 0; i < top && len(lines) < areaH; i++ {
		lines = append(lines, blackRow(w, ""))
	}
	leftPad := maxInt(0, (w-v.pw)/2)
	rightPad := maxInt(0, w-v.pw-leftPad)

	for y := 0; y < rows && len(lines) < areaH; y++ {
		var b strings.Builder
		b.Grow(v.pw * 40)
		b.WriteString(blackBg)
		if leftPad > 0 {
			b.WriteString(strings.Repeat(" ", leftPad))
		}
		writeCells(&b, v.Pix, v.pw, y, v.colorMode)
		b.WriteString(blackBg)
		if rightPad > 0 {
			b.WriteString(strings.Repeat(" ", rightPad))
		}
		b.WriteString(reset)
		lines = append(lines, b.String())
	}
	for len(lines) < areaH {
		lines = append(lines, blackRow(w, ""))
	}
	return lines[:areaH]
}

func (v *VideoPlayer) progressLine(w int) string {
	pos := v.Pos
	total := float64(v.Duration)

	label := clock(pos)
	if total > 0 {
		label = clock(pos) + " / " + clock(total)
	}

	barW := w - width(label) - 4
	if barW < 10 {
		barW = 10
	}
	ratio := 0.0
	if total > 0 {
		ratio = clampFloat(pos/total, 0, 1)
	}
	filled := int(float64(barW) * ratio)
	if filled > barW {
		filled = barW
	}
	bar := stAccent.Render(strings.Repeat("█", filled)) +
		stFaint.Render(strings.Repeat("░", barW-filled))

	line := " " + bar + "  " + stDim.Render(label)
	if v.PausedNow() {
		line += "  " + stWarn.Render("⏸ 已暂停")
	} else if v.Ended {
		line += "  " + stOK.Render("■ 已播完")
	}
	return fitWidth(line, w)
}

func (v *VideoPlayer) hintLine(w int) string {
	hints := hintLine([][2]string{
		{"space", "暂停"}, {"←/→", "±10s"}, {"esc", "退出"}, {"p", "外部播放"},
	})
	return ansi.Truncate(hints, w, "…")
}

// writeCells 把第 row 行的像素对写成半块字符。
func writeCells(b *strings.Builder, pix []byte, pw, row int, mode string) {
	base := row * 2 * pw * 3
	next := base + pw*3
	for x := 0; x < pw; x++ {
		i := base + x*3
		j := next + x*3
		if mode == "256" {
			fg := colorIndex256(pix[i], pix[i+1], pix[i+2])
			bg := colorIndex256(pix[j], pix[j+1], pix[j+2])
			fmt.Fprintf(b, "\x1b[38;5;%dm\x1b[48;5;%dm▀", fg, bg)
			continue
		}
		fmt.Fprintf(b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
			pix[i], pix[i+1], pix[i+2],
			pix[j], pix[j+1], pix[j+2])
	}
}

func blackRow(w int, content string) string {
	if content == "" {
		return blackBg + strings.Repeat(" ", w) + reset
	}
	cw := lipgloss.Width(content)
	if cw >= w {
		return blackBg + content + reset
	}
	left := (w - cw) / 2
	right := w - cw - left
	return blackBg + strings.Repeat(" ", left) + content + blackBg + strings.Repeat(" ", right) + reset
}

// clock 把秒数格式化成 02:31 / 1:02:31。
func clock(sec float64) string {
	s := int(sec)
	if s < 0 {
		s = 0
	}
	h := s / 3600
	m := (s % 3600) / 60
	ss := s % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, ss)
	}
	return fmt.Sprintf("%02d:%02d", m, ss)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
