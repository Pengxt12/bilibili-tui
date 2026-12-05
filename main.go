// Command biliterm 是一个终端里的哔哩哔哩第三方客户端。
package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"biliterm/internal/bili"
	"biliterm/internal/config"
	"biliterm/internal/ui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	qrcode "github.com/skip2/go-qrcode"
)

const version = "0.3.0"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "login", "auth":
			must(runLogin())
			return
		case "config", "conf":
			runConfig()
			return
		case "snapshot":
			must(runSnapshot(os.Args[2:]))
			return
		case "version", "-v", "--version":
			fmt.Println("biliterm", version)
			return
		case "help", "-h", "--help":
			usage()
			return
		default:
			fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", os.Args[1])
			usage()
			os.Exit(2)
		}
	}
	must(runTUI())
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "×", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`biliterm - 终端哔哩哔哩客户端

用法:
  biliterm              启动 TUI
  biliterm login        扫码登录（解锁 1080P）
  biliterm config       显示配置路径与登录状态
  biliterm snapshot     渲染一屏静态界面（调试用）
  biliterm version      版本号

环境变量:
  BILI_SESSDATA         直接注入登录凭据
  BILITERM_HOME         覆盖配置目录
`)
}

// runTUI 启动交互界面。
func runTUI() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cli := bili.New(cfg.SessData, cfg.BiliJct, cfg.Buvid3, cfg.Buvid4)
	persistBuvid(cfg, cli)

	app := ui.NewApp(cfg, cli)
	p := tea.NewProgram(app, tea.WithAltScreen())
	app.SetSender(p.Send)
	_, err = p.Run()
	app.Close()
	return err
}

// persistBuvid 首次运行把设备指纹写入配置，避免每次重新申请。
func persistBuvid(cfg *config.Config, cli *bili.Client) {
	b3, b4 := cli.Buvid()
	if b3 == "" || (cfg.Buvid3 == b3 && cfg.Buvid4 == b4) {
		return
	}
	cfg.Buvid3, cfg.Buvid4 = b3, b4
	_ = cfg.Save()
}

// runLogin 扫码登录。
func runLogin() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cli := bili.New(cfg.SessData, cfg.BiliJct, cfg.Buvid3, cfg.Buvid4)
	cli.EnsureJar()
	ctx := context.Background()

	qr, err := cli.GenerateQR(ctx)
	if err != nil {
		return fmt.Errorf("获取登录二维码失败: %w", err)
	}

	code, err := qrcode.New(qr.URL, qrcode.Medium)
	if err != nil {
		return err
	}

	fmt.Println()
	fmt.Println("  " + lipgloss.NewStyle().Bold(true).Render("哔哩终端 · 扫码登录"))
	fmt.Println()
	fmt.Print(indent(code.ToSmallString(lipgloss.HasDarkBackground()), "  "))
	fmt.Println()
	fmt.Println(lipgloss.NewStyle().Faint(true).Render("  用「哔哩哔哩」手机客户端扫码，并在手机上确认登录"))
	fmt.Println()

	deadline := time.Now().Add(3 * time.Minute)
	lastStatus := ""
	for time.Now().Before(deadline) {
		status, sess, jct, err := cli.PollQR(ctx, qr.Key)
		if err != nil {
			return fmt.Errorf("轮询登录状态失败: %w", err)
		}
		if status != lastStatus {
			fmt.Printf("  %s\n", status)
			lastStatus = status
		}
		switch status {
		case bili.QRSuccess:
			cfg.SessData, cfg.BiliJct = sess, jct
			b3, b4 := cli.Buvid()
			if b3 != "" {
				cfg.Buvid3, cfg.Buvid4 = b3, b4
			}
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("保存凭据失败: %w", err)
			}
			cli.SetSession(sess, jct)
			name, _, _ := cli.Nav(ctx)
			if name == "" {
				name = "账号"
			}
			fmt.Printf("\n  ✓ 已登录 %s，凭据已保存\n", name)
			if p, err := config.Path(); err == nil {
				fmt.Printf("    配置：%s\n", p)
			}
			return nil
		case bili.QRExpired:
			return fmt.Errorf("二维码已过期，请重新运行 biliterm login")
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("等待超时，请重新运行 biliterm login")
}

// runConfig 打印配置信息。
func runConfig() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "×", err)
		return
	}
	p, _ := config.Path()
	fmt.Printf("配置文件  %s\n", p)
	fmt.Printf("登录状态  %s\n", map[bool]string{true: "已登录", false: "未登录"}[cfg.SessData != ""])
	cli := bili.New(cfg.SessData, cfg.BiliJct, cfg.Buvid3, cfg.Buvid4)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if name, ok, err := cli.Nav(ctx); err == nil && ok {
		fmt.Printf("用户名    %s\n", name)
	}
	fmt.Printf("清晰度    %d（%s）\n", cfg.Quality, bili.QualityName(cfg.Quality))
	fmt.Printf("每页条数  %d\n", cfg.PageSize)
	fmt.Printf("播放器    %s\n", map[bool]string{true: cfg.Player, false: "自动探测 mpv/vlc/ffplay"}[cfg.Player != ""])
}

// runSnapshot 渲染静态界面，便于在没有交互终端时检查排版。
func runSnapshot(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	screen, kw := "feed", ""
	w, h := 120, 34
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--screen":
			if i+1 < len(args) {
				screen = args[i+1]
				i++
			}
		case "--width":
			if i+1 < len(args) {
				if n, err := strconv.Atoi(args[i+1]); err == nil && n > 40 {
					w = n
				}
				i++
			}
		case "--height":
			if i+1 < len(args) {
				if n, err := strconv.Atoi(args[i+1]); err == nil && n > 12 {
					h = n
				}
				i++
			}
		case "--keyword":
			if i+1 < len(args) {
				kw = args[i+1]
				i++
			}
		}
	}
	cli := bili.New(cfg.SessData, cfg.BiliJct, cfg.Buvid3, cfg.Buvid4)
	out, err := ui.RenderSnapshot(cfg, cli, screen, kw, w, h)
	if err != nil {
		return err
	}
	fmt.Println(strings.TrimRight(out, "\n"))
	return nil
}

func indent(s, prefix string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n") + "\n"
}
