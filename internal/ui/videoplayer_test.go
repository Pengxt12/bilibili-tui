package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"biliterm/internal/bili"

	tea "github.com/charmbracelet/bubbletea"
)

// 用 ffmpeg 本地生成测试视频，验证解码 -> 帧消息 -> 渲染的整条链路。
func TestPlayerPipeline(t *testing.T) {
	ff, err := ffmpegExecutable()
	if err != nil {
		t.Skip("没有可用的 ffmpeg")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "test.mp4")
	gen := exec.Command(ff, "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x90:rate=10:duration=2",
		"-pix_fmt", "yuv420p", video)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("生成测试视频失败: %v %s", err, out)
	}

	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{video}, Length: 2000, Quality: 64},
		"BV1xx411c7mD", 1, "测试视频", playerOptions{FPS: 10, MaxWidth: 120}, 100, 30)
	frames := make(chan playerFrameMsg, 128)
	ends := make(chan playerEndMsg, 4)
	p.SetSender(func(m tea.Msg) {
		switch msg := m.(type) {
		case playerFrameMsg:
			select {
			case frames <- msg:
			default:
			}
		case playerEndMsg:
			select {
			case ends <- msg:
			default:
			}
		}
	})

	if err := p.Start(); err != nil {
		t.Fatalf("启动失败: %v", err)
	}
	defer p.Close()

	select {
	case f := <-frames:
		p.applyFrame(f)
	case <-time.After(10 * time.Second):
		t.Fatalf("10 秒内没有拿到帧: %v", p.Err)
	}
	if !p.HasFrame {
		t.Fatal("HasFrame 未置位")
	}
	if p.pw <= 0 || p.ph <= 0 || p.ph%2 != 0 {
		t.Fatalf("像素尺寸异常: %dx%d", p.pw, p.ph)
	}
	if len(p.Pix) != p.pw*p.ph*3 {
		t.Fatalf("帧长度 %d，期望 %d", len(p.Pix), p.pw*p.ph*3)
	}

	// 暂停：允许一帧在途，之后必须停止出帧
	if !p.TogglePause() {
		t.Fatal("暂停失败")
	}
	quiet := time.After(600 * time.Millisecond)
	for waiting := true; waiting; {
		select {
		case f := <-frames:
			p.applyFrame(f)
		case <-quiet:
			waiting = false
		}
	}
	select {
	case <-frames:
		t.Fatal("暂停后仍在持续出帧")
	case <-time.After(500 * time.Millisecond):
	}
	if !p.PausedNow() {
		t.Fatal("暂停状态丢失")
	}

	// 继续播放并跳转
	p.TogglePause()
	p.Seek(1.0)
	if p.Pos < 1.0 {
		t.Fatalf("跳转后位置异常: pos=%v", p.Pos)
	}
	if !p.HasFrame {
		t.Fatal("跳转时应保留最后一帧，避免黑屏闪烁")
	}
	select {
	case f := <-frames:
		p.applyFrame(f)
		if p.Pos < 1.0 {
			t.Fatalf("跳转后位置回退: %v", p.Pos)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("跳转后没有新帧")
	}

	// 播放到结尾
	select {
	case e := <-ends:
		p.end(e)
		if !p.Ended {
			t.Fatalf("未标记播放结束: err=%v", e.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("没有收到流结束消息")
	}
}

// 校验色块渲染：上半像素取前景色，下半像素取背景色，行宽严格对齐。
func TestRenderBlocks(t *testing.T) {
	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{"x"}, Length: 1000, Quality: 64}, "BV", 1, "t",
		playerOptions{FPS: 10, MaxWidth: 40, AspectW: 4, AspectH: 2}, 20, 12)
	p.pw, p.ph = 4, 2
	p.Pix = []byte{
		255, 0, 0, 0, 255, 0, 0, 0, 255, 9, 9, 9, // 上半行
		0, 0, 255, 255, 255, 0, 10, 20, 30, 40, 50, 60, // 下半行
	}
	p.HasFrame = true

	lines := p.videoLines(20, 8)
	if len(lines) != 8 {
		t.Fatalf("行数 = %d, want 8", len(lines))
	}
	joined := strings.Join(lines, "\n")
	want := "\x1b[38;2;255;0;0m\x1b[48;2;0;0;255m▀"
	if !strings.Contains(joined, want) {
		t.Fatalf("缺少首个色块序列 %q", want)
	}
	for i, l := range lines {
		if w := width(strings.ReplaceAll(l, reset, "")); w != 20 {
			t.Fatalf("第 %d 行宽度 %d, want 20", i, w)
		}
	}
}

func TestComputePixelSize(t *testing.T) {
	cases := []struct{ w, h int }{{120, 34}, {100, 30}, {80, 20}, {60, 16}, {200, 60}}
	for _, c := range cases {
		pw, ph := computePixelSize(c.w, c.h, 16, 9, 120)
		if pw%2 == 0 && ph%2 != 0 {
			t.Fatalf("%v: ph 必须是偶数, got %d", c, ph)
		}
		if pw > c.w-2 && c.w > 20 {
			t.Fatalf("%v: pw=%d 超出可用宽度", c, pw)
		}
		if ph/2 > c.h-4 && c.h > 10 {
			t.Fatalf("%v: 视频行数 %d 超出区域 %d", c, ph/2, c.h-4)
		}
		ratio := float64(pw) / float64(ph)
		if ratio < 1.5 || ratio > 2.1 {
			t.Fatalf("%v: 宽高比异常 %.2f", c, ratio)
		}
	}

	// 竖屏 / 4:3 不能被拉成 16:9
	pw, ph := computePixelSize(100, 30, 9, 16, 120)
	if r := float64(pw) / float64(ph); r > 0.7 || r < 0.4 {
		t.Fatalf("竖屏比例异常 %.2f (%dx%d)", r, pw, ph)
	}
	pw, ph = computePixelSize(100, 30, 4, 3, 120)
	if r := float64(pw) / float64(ph); r < 1.2 || r > 1.45 {
		t.Fatalf("4:3 比例异常 %.2f (%dx%d)", r, pw, ph)
	}
	// 宽度上限生效
	pw, _ = computePixelSize(200, 60, 16, 9, 80)
	if pw > 80 {
		t.Fatalf("像素宽度上限未生效: %d", pw)
	}
}

func TestPlayerKeys(t *testing.T) {
	a := testApp()
	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{"x"}, Length: 600, Quality: 64}, "BV1", 1, "t",
		playerOptions{FPS: 10, MaxWidth: 120}, 120, 34)
	a.player = p

	a.Update(key(" "))
	if !p.PausedNow() {
		t.Fatal("空格未暂停")
	}
	a.Update(key(" "))
	if p.PausedNow() {
		t.Fatal("空格未恢复")
	}

	// 播放中按键不应影响底层列表
	before := a.tab
	a.Update(key("j"))
	if a.tab != before {
		t.Fatal("播放中按键串到了列表")
	}

	a.Update(key("esc"))
	if a.player != nil {
		t.Fatal("esc 未关闭播放页")
	}
}

func TestPlayerViewFits(t *testing.T) {
	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{"x"}, Length: 600, Quality: 64}, "BV", 1, "标题",
		playerOptions{FPS: 10, MaxWidth: 120}, 100, 30)
	p.pw, p.ph = 32, 18
	p.Pix = make([]byte, p.pw*p.ph*3)
	for i := range p.Pix {
		p.Pix[i] = byte(i % 251)
	}
	p.HasFrame = true

	for _, size := range [][2]int{{100, 30}, {80, 20}, {60, 16}, {140, 45}} {
		out := p.View(size[0], size[1])
		lines := strings.Split(out, "\n")
		if len(lines) != size[1] {
			t.Fatalf("%v: 行数 %d", size, len(lines))
		}
		for i, l := range lines {
			if w := width(l); w > size[0] {
				t.Fatalf("%v: 第 %d 行宽 %d", size, i, w)
			}
		}
	}
}

var _ = fmt.Sprint
var _ = os.Stat

func BenchmarkPlayerView(b *testing.B) {
	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{"x"}, Length: 600, Quality: 64}, "BV", 1, "标题",
		playerOptions{FPS: 10, MaxWidth: 120}, 120, 40)
	p.pw, p.ph = 120, 68
	p.Pix = make([]byte, p.pw*p.ph*3)
	for i := range p.Pix {
		p.Pix[i] = byte((i * 7) % 251)
	}
	p.HasFrame = true
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := p.View(120, 40)
		if len(out) == 0 {
			b.Fatal("empty")
		}
	}
	b.SetBytes(int64(len(p.View(120, 40))))
}

func TestRender256(t *testing.T) {
	p := newVideoPlayer(&bili.PlayInfo{URLs: []string{"x"}, Length: 1000, Quality: 64}, "BV", 1, "t",
		playerOptions{FPS: 10, MaxWidth: 40, AspectW: 4, AspectH: 2, Color: "256"}, 20, 12)
	p.pw, p.ph = 2, 2
	p.Pix = []byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255}
	p.HasFrame = true

	joined := strings.Join(p.videoLines(20, 4), "\n")
	if !strings.Contains(joined, "\x1b[38;5;") {
		t.Fatal("256 色模式没有使用 256 色转义")
	}
	if strings.Contains(joined, "\x1b[38;2;") {
		t.Fatal("256 色模式不应输出真彩转义")
	}
	_ = colorIndex256(255, 255, 255)
}
