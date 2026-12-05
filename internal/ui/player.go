package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"biliterm/internal/bili"
)

const (
	playReferer = "https://www.bilibili.com/"
	playUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

// Player 是外部播放器。
type Player struct {
	Name string
	Path string
}

// findPlayer 依次探测 mpv / vlc / ffplay，找不到返回 nil。
func findPlayer(prefer string) *Player {
	candidates := []string{}
	if prefer != "" {
		candidates = append(candidates, prefer)
	}
	candidates = append(candidates, "mpv", "vlc", "ffplay")

	for _, name := range candidates {
		if p, err := exec.LookPath(name); err == nil {
			return &Player{Name: filepath.Base(p), Path: p}
		}
		if _, err := os.Stat(name); err == nil {
			return &Player{Name: filepath.Base(name), Path: name}
		}
	}

	if runtime.GOOS == "windows" {
		for _, p := range []string{
			`C:\Program Files\mpv\mpv.exe`,
			`C:\Program Files (x86)\mpv\mpv.exe`,
			`C:\Program Files\VideoLAN\VLC\vlc.exe`,
			`C:\Program Files (x86)\VideoLAN\VLC\vlc.exe`,
		} {
			if _, err := os.Stat(p); err == nil {
				return &Player{Name: filepath.Base(p), Path: p}
			}
		}
	}
	return nil
}

// command 构造播放命令，带上 Referer/UA 头避免 403。
func (p *Player) command(info *bili.PlayInfo, title string) *exec.Cmd {
	if len(info.URLs) == 0 {
		return nil
	}
	urls := info.URLs
	exe := strings.ToLower(filepath.Base(p.Path))

	switch {
	case strings.HasPrefix(exe, "mpv"):
		args := []string{
			"--force-media-title=" + title,
			"--http-header-fields=Referer: " + playReferer + ",User-Agent: " + playUA,
			"--geometry=80%",
		}
		args = append(args, urls...)
		return exec.Command(p.Path, args...)

	case strings.HasPrefix(exe, "vlc"):
		args := []string{
			"--http-referrer=" + playReferer,
			"--http-user-agent=" + playUA,
		}
		args = append(args, urls...)
		return exec.Command(p.Path, args...)

	case strings.HasPrefix(exe, "ffplay"):
		args := []string{
			"-headers", "Referer: " + playReferer + "\r\nUser-Agent: " + playUA + "\r\n",
			"-autoexit",
			"-window_title", title,
		}
		args = append(args, urls...)
		return exec.Command(p.Path, args...)

	default:
		args := append([]string{}, urls...)
		return exec.Command(p.Path, args...)
	}
}

// openBrowser 在系统默认浏览器中打开链接。
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
