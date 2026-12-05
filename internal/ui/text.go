package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// width 返回字符串的终端显示宽度（中文/emoji 记 2 列）。
// 与 lipgloss 内部使用同一套测量（ansi.StringWidth），保证布局与渲染一致。
func width(s string) int { return ansi.StringWidth(s) }

// truncWidth 按显示宽度截断，超出时补省略号。
func truncWidth(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if width(s) <= w {
		return s
	}
	var b strings.Builder
	cur := 0
	for _, r := range s {
		rw := ansi.StringWidth(string(r))
		if cur+rw > w-1 {
			break
		}
		b.WriteRune(r)
		cur += rw
	}
	b.WriteString("…")
	return b.String()
}

// ansiTruncate 按显示宽度截断带 ANSI 的字符串。
func ansiTruncate(s string, w int) string {
	return ansi.Truncate(s, w, "…")
}

// fitWidth 把（可能带 ANSI 的）行补齐或截断到精确宽度。
func fitWidth(s string, w int) string {
	cur := ansi.StringWidth(s)
	if cur < w {
		return s + strings.Repeat(" ", w-cur)
	}
	if cur > w {
		return ansi.Truncate(s, w, "")
	}
	return s
}

// padRight 右侧补空格到指定显示宽度。
func padRight(s string, w int) string {
	gap := w - width(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

// wrapText 按显示宽度折行，保留原文中的换行。
func wrapText(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		para = strings.TrimRight(para, " \t")
		if para == "" {
			out = append(out, "")
			continue
		}
		line := ""
		cur := 0
		for _, r := range para {
			rw := ansi.StringWidth(string(r))
			if cur+rw > w {
				out = append(out, line)
				line = ""
				cur = 0
			}
			line += string(r)
			cur += rw
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// humanCount 把数字格式化成 1.2万 / 3.4亿。
func humanCount(n int64) string {
	switch {
	case n < 0:
		return "0"
	case n < 10000:
		return strconv.FormatInt(n, 10)
	case n < 100000000:
		return trimZero(float64(n)/1e4) + "万"
	default:
		return trimZero(float64(n)/1e8) + "亿"
	}
}

func trimZero(f float64) string {
	s := strconv.FormatFloat(f, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

// humanDuration 把秒格式化成 12:34 / 1:02:03。
func humanDuration(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

// humanDate 格式化为 2026-12-05。
func humanDate(unix int64) string {
	if unix <= 0 {
		return "-"
	}
	return time.Unix(unix, 0).Format("2006-01-02")
}

// humanAgo 格式化为「3 天前」。
func humanAgo(unix int64) string {
	if unix <= 0 {
		return "-"
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " 分钟前"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " 小时前"
	case d < 30*24*time.Hour:
		return strconv.Itoa(int(d.Hours()/24)) + " 天前"
	case d < 365*24*time.Hour:
		return strconv.Itoa(int(d.Hours()/24/30)) + " 个月前"
	default:
		return strconv.Itoa(int(d.Hours()/24/365)) + " 年前"
	}
}

// cleanText 压掉多余空白，供单行展示用。
func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimFunc(s, unicode.IsSpace)
}

// clamp 把 v 限制在 [lo, hi]。
func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// fitLines 保证输出恰好 h 行，不足补空行。
func fitLines(lines []string, h int) string {
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
