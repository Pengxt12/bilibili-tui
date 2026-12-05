package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// 色块播放依赖 ffmpeg 解码成一帧帧 RGB24，再画到终端里。
var (
	ffmpegOnce sync.Once
	ffmpegPath string
	ffmpegErr  error
)

// ffmpegExecutable 找到第一个「能接受 -hide_banner」的 ffmpeg。
// Windows 上常见多个版本共存，PATH 里的可能是十几年前的构建，必须校验。
func ffmpegExecutable() (string, error) {
	ffmpegOnce.Do(func() {
		candidates := make([]string, 0, 8)
		if p := os.Getenv("FFMPEG"); p != "" {
			candidates = append(candidates, p)
		}
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			candidates = append(candidates, p)
		}
		candidates = append(candidates, commonFFmpegPaths()...)

		for _, c := range candidates {
			cmd := exec.Command(c, "-hide_banner", "-version")
			cmd.Stdout = nil
			cmd.Stderr = nil
			if err := cmd.Run(); err == nil {
				ffmpegPath = c
				return
			}
		}
		ffmpegErr = fmt.Errorf("没有找到可用的 ffmpeg（需要 3.0 以上版本）")
	})
	return ffmpegPath, ffmpegErr
}

func commonFFmpegPaths() []string {
	home, _ := os.UserHomeDir()
	var patterns []string

	switch runtime.GOOS {
	case "windows":
		local := os.Getenv("LOCALAPPDATA")
		programData := os.Getenv("PROGRAMDATA")
		patterns = []string{
			filepath.Join(home, "ffmpeg", "*", "bin", "ffmpeg.exe"),
			filepath.Join(home, "ffmpeg", "bin", "ffmpeg.exe"),
			filepath.Join(home, "scoop", "shims", "ffmpeg.exe"),
			filepath.Join(local, "Microsoft", "WinGet", "Links", "ffmpeg.exe"),
			filepath.Join(local, "Microsoft", "WinGet", "Packages", "*", "ffmpeg-*", "bin", "ffmpeg.exe"),
			filepath.Join(home, "AppData", "Local", "Microsoft", "WinGet", "Links", "ffmpeg.exe"),
			`C:\ffmpeg\bin\ffmpeg.exe`,
			filepath.Join(programData, "chocolatey", "bin", "ffmpeg.exe"),
		}
	case "darwin":
		patterns = []string{
			"/opt/homebrew/bin/ffmpeg",
			"/usr/local/bin/ffmpeg",
			"/Applications/ffmpeg",
		}
	default:
		patterns = []string{
			"/usr/bin/ffmpeg",
			"/usr/local/bin/ffmpeg",
			"/snap/bin/ffmpeg",
		}
	}

	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if strings.Contains(p, "*") {
			matches, _ := filepath.Glob(p)
			out = append(out, matches...)
			continue
		}
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// frameCommand 构造「从网络地址按固定尺寸抽帧」的 ffmpeg 命令。
func frameCommand(ffmpeg, rawURL string, pw, ph, fps int, offset float64) *exec.Cmd {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}

	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		args = append(args,
			"-headers", "Referer: "+playReferer+"\r\nUser-Agent: "+playUA+"\r\n",
			"-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "3",
		)
	}
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset, 'f', 3, 64))
	}
	args = append(args,
		// -re 让 ffmpeg 按原始时间轴出帧，否则网络流会被一口气解码完
		"-re",
		"-i", rawURL,
		"-an",
		"-vf", fmt.Sprintf("fps=%d,scale=%d:%d:flags=lanczos,setsar=1", fps, pw, ph),
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-",
	)
	return exec.Command(ffmpeg, args...)
}
