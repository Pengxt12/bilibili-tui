package ui

import (
	"os"
	"strings"
	"testing"

	"biliterm/internal/config"
)

func setupSettingsApp(t *testing.T) (*App, *config.Config) {
	t.Helper()
	t.Setenv("BILITERM_HOME", t.TempDir())
	cfg := config.Default()
	a := testApp()
	a.cfg = cfg
	return a, cfg
}

func TestSettingsAdjustAndSave(t *testing.T) {
	a, cfg := setupSettingsApp(t)

	a.Update(key(","))
	if a.settings == nil {
		t.Fatal("逗号未打开设置页")
	}
	s := a.settings
	idx := -1
	for i, it := range s.items {
		if it.Label == "帧率" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("设置页缺少帧率项")
	}
	s.cursor = idx

	a.Update(key("l"))
	if cfg.TUIFPS != 11 {
		t.Fatalf("帧率 = %d, want 11", cfg.TUIFPS)
	}
	a.Update(key("h"))
	a.Update(key("h"))
	if cfg.TUIFPS != 9 {
		t.Fatalf("帧率 = %d, want 9", cfg.TUIFPS)
	}

	// 已经写盘
	p, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("配置文件未写入: %v", err)
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.TUIFPS != 9 {
		t.Fatalf("磁盘上的帧率 = %d", loaded.TUIFPS)
	}

	// 边界
	for i := 0; i < 30; i++ {
		a.Update(key("l"))
	}
	if cfg.TUIFPS != 24 {
		t.Fatalf("帧率上限失效: %d", cfg.TUIFPS)
	}

	a.Update(key("esc"))
	if a.settings != nil {
		t.Fatal("esc 未关闭设置页")
	}
}

func TestSettingsTextEditor(t *testing.T) {
	a, cfg := setupSettingsApp(t)
	a.Update(key(","))
	s := a.settings
	for i, it := range s.items {
		if it.Label == "外部播放器" {
			s.cursor = i
		}
	}

	a.Update(key("enter")) // 进入编辑
	if !s.editing {
		t.Fatal("enter 未进入编辑态")
	}
	a.Update(key("D://tools//mpv.exe"))
	a.Update(key("enter"))
	if !strings.HasSuffix(cfg.Player, "mpv.exe") {
		t.Fatalf("播放器路径未保存: %q", cfg.Player)
	}
	if s.editing {
		t.Fatal("编辑态未退出")
	}
	if !strings.Contains(s.View(100, 30), "mpv.exe") {
		t.Fatal("设置页没有展示新的播放器路径")
	}
}

func TestSettingsColorAndWidth(t *testing.T) {
	a, cfg := setupSettingsApp(t)
	a.Update(key(","))
	s := a.settings

	for i, it := range s.items {
		switch it.Label {
		case "色彩模式":
			s.cursor = i
			a.Update(key("l"))
		case "像素宽度":
			s.cursor = i
			a.Update(key("l"))
		}
	}
	if cfg.TUIColor != "256" {
		t.Fatalf("色彩模式 = %q", cfg.TUIColor)
	}
	if cfg.TUIMaxWidth != 140 {
		t.Fatalf("像素宽度 = %d, want 140", cfg.TUIMaxWidth)
	}
}

func TestSettingsViewFits(t *testing.T) {
	a, _ := setupSettingsApp(t)
	a.Update(key(","))
	for _, size := range [][2]int{{100, 30}, {80, 22}, {140, 44}} {
		out := a.settings.View(size[0], size[1])
		lines := strings.Split(out, "\n")
		if len(lines) != size[1] {
			t.Fatalf("%v: 行数 %d", size, len(lines))
		}
		for i, l := range lines {
			if w := width(l); w > size[0] {
				t.Fatalf("%v: 第 %d 行超宽 %d", size, i, w)
			}
		}
	}
}

func TestSettingsFromDetailAndOptions(t *testing.T) {
	a, cfg := setupSettingsApp(t)
	a.stack = append(a.stack, &Detail{Bvid: "BV1", Loading: false})

	a.Update(key(","))
	if a.settings == nil {
		t.Fatal("详情页无法打开设置")
	}
	s := a.settings
	for i, it := range s.items {
		switch it.Label {
		case "帧率":
			s.cursor = i
			a.Update(key("l"))
		case "色彩模式":
			s.cursor = i
			a.Update(key("l"))
		case "像素宽度":
			s.cursor = i
			a.Update(key("l"))
		}
	}
	opts := a.playerOptions(1920, 1080)
	if opts.FPS != cfg.TUIFPS || opts.FPS == 10 {
		t.Fatalf("播放器帧率未取到新配置: %d", opts.FPS)
	}
	if opts.Color != "256" {
		t.Fatalf("播放器色彩模式未生效: %q", opts.Color)
	}
	if opts.AspectW != 1920 || opts.AspectH != 1080 {
		t.Fatalf("宽高比丢失: %dx%d", opts.AspectW, opts.AspectH)
	}

	a.Update(key("esc"))
	if a.settings != nil {
		t.Fatal("esc 未关闭设置")
	}
	if len(a.stack) != 1 {
		t.Fatal("关闭设置后详情栈被破坏")
	}
}
