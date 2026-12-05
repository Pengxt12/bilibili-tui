package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// 配色：跟随终端明暗背景自动切换，主色取自 B 站粉。
var (
	colAccent = lipgloss.AdaptiveColor{Light: "#D6336C", Dark: "#FB7299"}
	colText   = lipgloss.AdaptiveColor{Light: "#24292F", Dark: "#DEDEDE"}
	colDim    = lipgloss.AdaptiveColor{Light: "#6E7781", Dark: "#8B8B8B"}
	colFaint  = lipgloss.AdaptiveColor{Light: "#B4BCC4", Dark: "#4E4E4E"}
	colSelBg  = lipgloss.AdaptiveColor{Light: "#FCE4EC", Dark: "#3A2A31"}
	colBar    = lipgloss.AdaptiveColor{Light: "#D8DEE4", Dark: "#3A3A3A"}
	colOK     = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#7EE787"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#E3B341"}
	colHead   = lipgloss.AdaptiveColor{Light: "#57606A", Dark: "#7A7A7A"}
)

var (
	stBadge   = lipgloss.NewStyle().Background(colAccent).Foreground(lipgloss.Color("#FFFFFF")).Bold(true).Padding(0, 1)
	stBrand   = lipgloss.NewStyle().Foreground(colText).Bold(true)
	stTitle   = lipgloss.NewStyle().Foreground(colText).Bold(true)
	stText    = lipgloss.NewStyle().Foreground(colText)
	stDim     = lipgloss.NewStyle().Foreground(colDim)
	stFaint   = lipgloss.NewStyle().Foreground(colFaint)
	stAccent  = lipgloss.NewStyle().Foreground(colAccent)
	stAccentB = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	stOK      = lipgloss.NewStyle().Foreground(colOK)
	stWarn    = lipgloss.NewStyle().Foreground(colWarn)
	stHead    = lipgloss.NewStyle().Foreground(colHead).Bold(true)
	stKey     = lipgloss.NewStyle().Foreground(colAccent).Bold(true)

	stTabOn  = lipgloss.NewStyle().Background(colSelBg).Foreground(colAccent).Bold(true).Padding(0, 1)
	stTabOff = lipgloss.NewStyle().Foreground(colDim).Padding(0, 1)

	stRowSelBg  = lipgloss.NewStyle().Background(colSelBg)
	stRowSelTxt = lipgloss.NewStyle().Background(colSelBg).Foreground(colText).Bold(true)
	stRowSelDim = lipgloss.NewStyle().Background(colSelBg).Foreground(colDim)

	stBarOn  = lipgloss.NewStyle().Background(colSelBg).Foreground(colAccent)
	stBarOff = lipgloss.NewStyle().Foreground(colFaint)

	stPanel = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colBar).
		Padding(0, 1)

	stHelpBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colAccent).
			Padding(1, 3)

	stToast = lipgloss.NewStyle().Foreground(colAccent)
)

// sepLine 生成一条贯穿整行的细分隔线。
func sepLine(w int) string {
	if w <= 0 {
		return ""
	}
	return stFaint.Render(strings.Repeat("─", w))
}
