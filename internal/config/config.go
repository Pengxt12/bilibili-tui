// Package config 管理 biliterm 的本地配置。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config 是持久化到磁盘的用户配置。
type Config struct {
	// SessData / BiliJct 来自网页登录，用于访问需要登录的内容（1080P、个人化推荐等）。
	SessData string `json:"sessdata,omitempty"`
	BiliJct  string `json:"bili_jct,omitempty"`
	// Buvid3 / Buvid4 是设备指纹，首次运行自动生成并保存。
	Buvid3 string `json:"buvid3,omitempty"`
	Buvid4 string `json:"buvid4,omitempty"`
	// Quality 是期望清晰度（B 站 qn 值，80 = 1080P）。
	Quality int `json:"quality,omitempty"`
	// Player 可指定播放器可执行文件路径（留空则自动探测 mpv → vlc → ffplay）。
	Player string `json:"player,omitempty"`
	// PageSize 是列表每页条数。
	PageSize int `json:"page_size,omitempty"`
	// TUIFPS 是色块播放的抽帧帧率。
	TUIFPS int `json:"tui_fps,omitempty"`
	// TUIMaxWidth 是色块画面的像素宽度上限。
	TUIMaxWidth int `json:"tui_width,omitempty"`
	// TUIColor 是色块渲染色彩模式：truecolor / 256。
	TUIColor string `json:"tui_color,omitempty"`
}

// Default 返回带默认值的配置。
func Default() *Config {
	return &Config{Quality: 80, PageSize: 20, TUIFPS: 10, TUIMaxWidth: 120, TUIColor: "truecolor"}
}

// Dir 返回配置目录（Windows 下通常是 %AppData%\biliterm）。
func Dir() (string, error) {
	if override := os.Getenv("BILITERM_HOME"); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "biliterm"), nil
}

// Path 返回配置文件完整路径。
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load 读取配置；文件不存在时返回默认配置，不视为错误。
func Load() (*Config, error) {
	cfg := Default()
	p, err := Path()
	if err != nil {
		return cfg, nil
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return cfg, fmt.Errorf("配置文件格式错误: %w", err)
	}
	if cfg.Quality == 0 {
		cfg.Quality = 80
	}
	if cfg.PageSize <= 0 {
		cfg.PageSize = 20
	}
	if cfg.TUIFPS < 4 || cfg.TUIFPS > 24 {
		cfg.TUIFPS = 10
	}
	if cfg.TUIMaxWidth < 40 || cfg.TUIMaxWidth > 240 {
		cfg.TUIMaxWidth = 120
	}
	if cfg.TUIColor != "256" {
		cfg.TUIColor = "truecolor"
	}
	// 环境变量优先级最高，方便临时覆盖。
	if s := os.Getenv("BILI_SESSDATA"); s != "" {
		cfg.SessData = s
	}
	return cfg, nil
}

// Save 原子写回配置文件。
func (c *Config) Save() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(dir, "config.json")
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
