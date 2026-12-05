package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"biliterm/internal/bili"
	"biliterm/internal/config"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	headerHeight = 2
	footerHeight = 2
)

// App 是 TUI 根模型。
type App struct {
	cfg *config.Config
	cli *bili.Client

	w, h  int
	ready bool

	feeds [3]*Feed
	tab   int

	stack []*Detail

	status   string
	statusAt time.Time

	searching bool
	search    textinput.Model

	showHelp bool
	spinner  spinner.Model

	userName string
	loggedIn bool

	player   *VideoPlayer
	settings *Settings
	send     func(tea.Msg)
}

// NewApp 构造应用。
func NewApp(cfg *config.Config, cli *bili.Client) *App {
	a := &App{cfg: cfg, cli: cli, w: 100, h: 32, ready: true}
	a.feeds[0] = newFeed(FeedPopular)
	a.feeds[1] = newFeed(FeedRanking)
	a.feeds[2] = newFeed(FeedSearch)
	a.spinner = spinner.New(spinner.WithSpinner(spinner.Dot))
	a.spinner.Style = stAccent

	a.search = textinput.New()
	a.search.Placeholder = "输入关键词，回车搜索"
	a.search.Prompt = "▸ "
	a.search.CharLimit = 60
	a.search.PromptStyle = stAccent
	a.search.TextStyle = stText
	return a
}

// ---------------------------------------------------------------- 消息

type feedMsg struct {
	tab     int
	gen     int
	page    int
	items   []bili.Video
	hasMore bool
	err     error
}

type detailMsg struct {
	bvid    string
	data    *bili.Detail
	related []bili.Video
	err     error
}

type commentsMsg struct {
	bvid  string
	items []bili.Comment
	total int
	err   error
}

type navMsg struct {
	name string
	ok   bool
	err  error
}

type playMode int

const (
	playExternal playMode = iota
	playTUI
)

type playReadyMsg struct {
	info    *bili.PlayInfo
	title   string
	bvid    string
	cid     int64
	mode    playMode
	aspectW int
	aspectH int
	err     error
}

type playerDoneMsg struct{ err error }
type loginDoneMsg struct{ err error }
type statusClearMsg struct{ at time.Time }

// Init 实现 tea.Model。
func (a *App) Init() tea.Cmd {
	return tea.Batch(a.loadFeed(0, 1), a.fetchNav(), a.spinner.Tick)
}

// busy 表示是否有请求在飞行中。
func (a *App) busy() bool {
	for _, f := range a.feeds {
		if f.Loading {
			return true
		}
	}
	for _, d := range a.stack {
		if d.Loading || d.CommentsLoad {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- 命令

func (a *App) loadFeed(tab, page int) tea.Cmd {
	if tab < 0 || tab >= len(a.feeds) {
		return nil
	}
	f := a.feeds[tab]
	if f.Kind == FeedSearch && f.Keyword == "" {
		return nil
	}
	f.gen++
	f.Loading = true
	f.Err = ""

	gen := f.gen
	cli := a.cli
	ps := a.cfg.PageSize
	rid := bili.RankingRids[clamp(f.RidIdx, 0, len(bili.RankingRids)-1)].Rid
	kind := f.Kind
	kw := f.Keyword

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		switch kind {
		case FeedPopular:
			items, more, err := cli.Popular(ctx, page, ps)
			return feedMsg{tab: tab, gen: gen, page: page, items: items, hasMore: more, err: err}
		case FeedRanking:
			items, err := cli.Ranking(ctx, rid)
			return feedMsg{tab: tab, gen: gen, page: 1, items: items, err: err}
		default:
			items, pages, err := cli.Search(ctx, kw, page)
			return feedMsg{tab: tab, gen: gen, page: page, items: items, hasMore: page < pages, err: err}
		}
	}
}

func (a *App) fetchNav() tea.Cmd {
	cli := a.cli
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		name, ok, err := cli.Nav(ctx)
		return navMsg{name: name, ok: ok, err: err}
	}
}

func (a *App) openDetail(v bili.Video) tea.Cmd {
	d := newDetail(v.Bvid)
	d.TnameHint = v.Tname
	a.stack = append(a.stack, d)
	if len(a.stack) > 12 {
		a.stack = a.stack[len(a.stack)-12:]
	}
	cli := a.cli
	bvid := v.Bvid
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		det, err := cli.View(ctx, bvid)
		if err != nil {
			return detailMsg{bvid: bvid, err: err}
		}
		rel, _ := cli.Related(ctx, bvid)
		return detailMsg{bvid: bvid, data: det, related: rel}
	}
}

func (a *App) loadComments(d *Detail) tea.Cmd {
	if d == nil || d.Data == nil {
		return nil
	}
	d.CommentsLoad = true
	cli := a.cli
	aid := d.Data.Aid
	bvid := d.Bvid
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		items, total, err := cli.Comments(ctx, aid, 1)
		return commentsMsg{bvid: bvid, items: items, total: total, err: err}
	}
}

func (a *App) playCmd(bvid string, cid int64, title string, mode playMode) tea.Cmd {
	cli := a.cli
	qn := a.cfg.Quality
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var aw, ah int
		// 色块播放需要真实宽高比，顺带补齐标题与分P信息
		if cid == 0 || mode == playTUI {
			d, err := cli.View(ctx, bvid)
			if err != nil {
				return playReadyMsg{bvid: bvid, mode: mode, err: err}
			}
			if cid == 0 {
				cid = d.FirstCid()
			}
			if title == "" {
				title = d.Title
			}
			aw, ah = d.AspectFor(cid)
		}
		info, err := cli.PlayURL(ctx, bvid, cid, qn)
		return playReadyMsg{info: info, title: title, bvid: bvid, cid: cid, mode: mode,
			aspectW: aw, aspectH: ah, err: err}
	}
}

func (a *App) loginCmd() tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		return func() tea.Msg { return loginDoneMsg{err: err} }
	}
	cmd := exec.Command(exe, "login")
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return loginDoneMsg{err: err} })
}

func (a *App) setStatus(s string) tea.Cmd {
	a.status = s
	a.statusAt = time.Now()
	at := a.statusAt
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return statusClearMsg{at: at} })
}

// ---------------------------------------------------------------- 更新

// Update 实现 tea.Model。
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = msg.Width, msg.Height
		a.ready = true
		a.search.Width = clamp(a.w-40, 20, 60)
		if a.player != nil {
			a.player.Resize(a.w, a.h)
		}
		return a, nil

	case tea.KeyMsg:
		return a.handleKey(msg)

	case spinner.TickMsg:
		var cmd tea.Cmd
		a.spinner, cmd = a.spinner.Update(msg)
		if a.busy() {
			return a, cmd
		}
		return a, nil

	case statusClearMsg:
		if msg.at.Equal(a.statusAt) && time.Since(a.statusAt) >= 4*time.Second {
			a.status = ""
		}
		return a, nil

	case feedMsg:
		return a, a.applyFeed(msg)

	case detailMsg:
		top := a.top()
		if top == nil || top.Bvid != msg.bvid {
			return a, nil
		}
		top.Loading = false
		if msg.err != nil {
			top.Err = msg.err.Error()
			return a, nil
		}
		top.Err = ""
		top.Data = msg.data
		top.Related = msg.related
		if top.CommentTotal == 0 {
			top.CommentTotal = int(msg.data.Stat.Reply)
		}
		if top.Tab == 1 && !top.CommentsDone && !top.CommentsLoad {
			return a, a.loadComments(top)
		}
		return a, nil

	case commentsMsg:
		top := a.top()
		if top == nil || top.Bvid != msg.bvid {
			return a, nil
		}
		top.CommentsLoad = false
		top.CommentsDone = true
		if msg.total > 0 {
			top.CommentTotal = msg.total
		}
		if msg.err != nil {
			top.CommentErr = msg.err.Error()
			return a, nil
		}
		top.CommentErr = ""
		top.Comments = msg.items
		return a, nil

	case playerFrameMsg:
		if a.player != nil {
			a.player.applyFrame(msg)
		}
		return a, nil

	case playerEndMsg:
		if a.player != nil {
			a.player.end(msg)
		}
		return a, nil

	case navMsg:
		if msg.err == nil {
			a.userName = msg.name
			a.loggedIn = msg.ok
		}
		return a, nil

	case playReadyMsg:
		if msg.err != nil {
			return a, a.setStatus("播放失败：" + msg.err.Error())
		}
		if msg.mode == playTUI {
			if len(msg.info.URLs) == 0 {
				return a, a.setStatus("播放地址为空")
			}
			a.closePlayer() // 连按 P 时先收掉上一个解码进程
			player := newVideoPlayer(msg.info, msg.bvid, msg.cid, msg.title, a.playerOptions(msg.aspectW, msg.aspectH), a.w, a.h)
			player.SetSender(a.send)
			if err := player.Start(); err != nil {
				return a, a.setStatus("色块播放无法启动：" + err.Error())
			}
			a.player = player
			a.status = ""
			return a, nil
		}
		p := findPlayer(a.cfg.Player)
		if p == nil {
			if err := openBrowser(videoURL(msg.bvid)); err != nil {
				return a, a.setStatus("没有可用播放器，且打开浏览器失败")
			}
			return a, a.setStatus("未检测到 mpv / vlc / ffplay，已在浏览器打开")
		}
		cmd := p.command(msg.info, msg.title)
		if cmd == nil {
			return a, a.setStatus("播放地址为空")
		}
		a.status = fmt.Sprintf("正在用 %s 播放 · %s", p.Name, bili.QualityName(msg.info.Quality))
		a.statusAt = time.Now()
		return a, tea.ExecProcess(cmd, func(err error) tea.Msg { return playerDoneMsg{err: err} })

	case playerDoneMsg:
		return a, a.setStatus("播放器已退出")

	case loginDoneMsg:
		if msg.err != nil {
			return a, a.setStatus("登录失败：" + msg.err.Error())
		}
		cfg, err := config.Load()
		if err == nil {
			a.cfg = cfg
			a.cli.SetSession(cfg.SessData, cfg.BiliJct)
		}
		for _, f := range a.feeds {
			f.Loaded = false
			f.Items = nil
			f.Cursor, f.Offset = 0, 0
		}
		return a, tea.Batch(a.fetchNav(), a.loadFeed(a.tab, 1), a.setStatus("登录状态已更新"))
	}

	return a, nil
}

func (a *App) applyFeed(msg feedMsg) tea.Cmd {
	if msg.tab < 0 || msg.tab >= len(a.feeds) {
		return nil
	}
	f := a.feeds[msg.tab]
	if msg.gen != f.gen {
		return nil // 过期响应
	}
	f.Loading = false
	f.Loaded = true
	if msg.err != nil {
		f.Err = msg.err.Error()
		if f.Kind == FeedSearch {
			f.Err = "搜索失败：" + f.Err
		}
		return a.setStatus(f.Err)
	}
	f.Err = ""
	f.Items = msg.items
	f.Page = msg.page
	f.HasMore = msg.hasMore
	f.Cursor, f.Offset = 0, 0
	if len(f.Items) == 0 {
		f.Err = "没有找到内容"
	}
	return nil
}

// ---------------------------------------------------------------- 按键

func (a *App) handleKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := key.String()

	if a.player != nil {
		return a.handlePlayerKey(key)
	}

	if k == "ctrl+c" {
		return a, tea.Quit
	}

	if a.settings != nil {
		closed, cmd := a.settings.Update(key)
		if closed {
			a.settings = nil
		}
		return a, cmd
	}

	if a.showHelp {
		if k == "?" || k == "esc" || k == "q" {
			a.showHelp = false
			return a, nil
		}
		return a, nil
	}

	if a.searching {
		switch k {
		case "esc":
			a.searching = false
			a.search.Blur()
			return a, nil
		case "enter":
			kw := strings.TrimSpace(a.search.Value())
			a.searching = false
			a.search.Blur()
			if kw == "" {
				return a, nil
			}
			return a, a.startSearch(kw)
		}
		var cmd tea.Cmd
		a.search, cmd = a.search.Update(key)
		return a, cmd
	}

	switch k {
	case "ctrl+c":
		return a, tea.Quit
	case "?":
		a.showHelp = true
		return a, nil
	case ",":
		a.settings = newSettings(a.cfg)
		return a, nil
	case "/":
		if len(a.stack) == 0 {
			a.searching = true
			a.search.Focus()
			a.search.SetValue("")
			return a, textinput.Blink
		}
		return a, nil
	case "L":
		return a, a.loginCmd()
	}

	if len(a.stack) > 0 {
		return a.handleDetailKey(key)
	}
	return a.handleFeedKey(key)
}

func (a *App) handleFeedKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := a.feeds[a.tab]
	bodyH := a.bodyHeight()

	switch key.String() {
	case "q":
		return a, tea.Quit
	case "esc":
		a.status = ""
		f.Err = ""
		return a, nil
	case "tab":
		return a, a.switchTab((a.tab + 1) % 3)
	case "shift+tab":
		return a, a.switchTab((a.tab + 2) % 3)
	case "1", "2", "3":
		idx := int(key.String()[0] - '1')
		return a, a.switchTab(idx)
	case "j", "down":
		f.move(1, bodyH)
		return a, nil
	case "k", "up":
		f.move(-1, bodyH)
		return a, nil
	case "ctrl+d", "pgdown":
		f.move(f.rowCount(bodyH), bodyH)
		return a, nil
	case "ctrl+u", "pgup":
		f.move(-f.rowCount(bodyH), bodyH)
		return a, nil
	case "g", "home":
		f.move(-len(f.Items), bodyH)
		return a, nil
	case "G", "end":
		f.move(len(f.Items), bodyH)
		return a, nil
	case "enter":
		if v, ok := f.current(); ok {
			return a, a.openDetail(v)
		}
		return a, nil
	case "p":
		if v, ok := f.current(); ok {
			return a, tea.Batch(a.setStatus("正在解析播放地址…"), a.playCmd(v.Bvid, 0, v.Title, playExternal))
		}
		return a, nil
	case "P":
		if v, ok := f.current(); ok {
			return a, tea.Batch(a.setStatus("正在解析播放地址…"), a.playCmd(v.Bvid, 0, v.Title, playTUI))
		}
		return a, nil
	case "o":
		if v, ok := f.current(); ok {
			if err := openBrowser(videoURL(v.Bvid)); err != nil {
				return a, a.setStatus("打开浏览器失败")
			}
			return a, a.setStatus("已在浏览器打开")
		}
		return a, nil
	case "r":
		if f.Kind == FeedSearch && f.Keyword == "" {
			return a, a.setStatus("先按 / 输入搜索关键词")
		}
		return a, a.loadFeed(a.tab, 1)
	case "n":
		if f.HasMore && f.Kind != FeedRanking {
			return a, a.loadFeed(a.tab, f.Page+1)
		}
		return a, a.setStatus("已经是最后一页了")
	case "N":
		if f.Page > 1 {
			return a, a.loadFeed(a.tab, f.Page-1)
		}
		return a, nil
	case "[", "]":
		if f.Kind == FeedRanking {
			step := 1
			if key.String() == "[" {
				step = -1
			}
			f.RidIdx = (f.RidIdx + step + len(bili.RankingRids)) % len(bili.RankingRids)
			return a, a.loadFeed(a.tab, 1)
		}
		return a, nil
	}
	return a, nil
}

func (a *App) handleDetailKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	d := a.top()
	bodyH := a.bodyHeight()
	w := a.w

	switch key.String() {
	case "q":
		return a, tea.Quit
	case "esc":
		a.stack = a.stack[:len(a.stack)-1]
		return a, nil
	case "j", "down":
		d.move(1, w, bodyH)
		return a, nil
	case "k", "up":
		d.move(-1, w, bodyH)
		return a, nil
	case "ctrl+d", "pgdown":
		d.move(bodyH/2, w, bodyH)
		return a, nil
	case "ctrl+u", "pgup":
		d.move(-bodyH/2, w, bodyH)
		return a, nil
	case "g", "home":
		if d.Tab == 2 {
			d.move(-len(d.Related), w, bodyH)
		} else {
			d.Scroll = 0
		}
		return a, nil
	case "G", "end":
		if d.Tab == 2 {
			d.move(len(d.Related), w, bodyH)
		} else if d.Data != nil {
			d.Scroll = d.maxScroll(w, bodyH)
		}
		return a, nil
	case "tab":
		return a, a.switchDetailTab((d.Tab + 1) % detailTabCount)
	case "shift+tab":
		return a, a.switchDetailTab((d.Tab + detailTabCount - 1) % detailTabCount)
	case "1", "2", "3":
		return a, a.switchDetailTab(int(key.String()[0] - '1'))
	case "enter":
		if v, ok := d.currentRelated(); ok {
			return a, a.openDetail(v)
		}
		return a, nil
	case "p":
		if d.Data == nil {
			return a, a.setStatus("信息还没加载完")
		}
		return a, tea.Batch(a.setStatus("正在解析播放地址…"), a.playCmd(d.Bvid, d.pageCid(), d.Data.Title, playExternal))
	case "P":
		if d.Data == nil {
			return a, a.setStatus("信息还没加载完")
		}
		return a, tea.Batch(a.setStatus("正在解析播放地址…"), a.playCmd(d.Bvid, d.pageCid(), d.Data.Title, playTUI))
	case "o":
		if err := openBrowser(videoURL(d.Bvid)); err != nil {
			return a, a.setStatus("打开浏览器失败")
		}
		return a, a.setStatus("已在浏览器打开")
	case "r":
		if d.Data == nil {
			return a, a.openDetailRetry(d)
		}
		return a, a.openDetailRetry(d)
	case "[", "]":
		if d.Data != nil && len(d.Data.Pages) > 1 {
			step := 1
			if key.String() == "[" {
				step = -1
			}
			d.PageIdx = clamp(d.PageIdx+step, 0, len(d.Data.Pages)-1)
			return a, a.setStatus(fmt.Sprintf("已选择 P%d %s", d.Data.Pages[d.PageIdx].Page, d.Data.Pages[d.PageIdx].Part))
		}
		return a, nil
	}
	return a, nil
}

func (a *App) openDetailRetry(d *Detail) tea.Cmd {
	cli := a.cli
	bvid := d.Bvid
	d.Loading = true
	d.Err = ""
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		det, err := cli.View(ctx, bvid)
		if err != nil {
			return detailMsg{bvid: bvid, err: err}
		}
		rel, _ := cli.Related(ctx, bvid)
		return detailMsg{bvid: bvid, data: det, related: rel}
	}
}

func (a *App) switchTab(i int) tea.Cmd {
	a.tab = clamp(i, 0, 2)
	f := a.feeds[a.tab]
	if f.Kind == FeedSearch && f.Keyword == "" {
		return nil
	}
	if !f.Loaded && !f.Loading {
		return a.loadFeed(a.tab, 1)
	}
	return nil
}

func (a *App) switchDetailTab(i int) tea.Cmd {
	d := a.top()
	if d == nil {
		return nil
	}
	d.Tab = clamp(i, 0, detailTabCount-1)
	d.Scroll = 0
	if d.Tab == 1 && !d.CommentsDone && !d.CommentsLoad && d.Data != nil {
		return a.loadComments(d)
	}
	return nil
}

func (a *App) startSearch(kw string) tea.Cmd {
	f := a.feeds[2]
	f.Kind = FeedSearch
	f.Keyword = kw
	f.Items = nil
	f.Loaded = false
	f.Cursor, f.Offset = 0, 0
	a.tab = 2
	return a.loadFeed(2, 1)
}

// playerOptions 把设置页里的参数打包给播放器。
func (a *App) playerOptions(aw, ah int) playerOptions {
	return playerOptions{
		FPS:      a.cfg.TUIFPS,
		MaxWidth: a.cfg.TUIMaxWidth,
		Color:    a.cfg.TUIColor,
		AspectW:  aw,
		AspectH:  ah,
	}
}

// SetSender 注入向 UI 线程投递消息的函数（播放器解码协程需要）。
func (a *App) SetSender(f func(tea.Msg)) {
	a.send = f
	if a.player != nil {
		a.player.SetSender(f)
	}
}

// Close 释放后台解码进程。
func (a *App) Close() {
	a.closePlayer()
}

func (a *App) closePlayer() {
	if a.player != nil {
		a.player.Close()
		a.player = nil
	}
	a.status = ""
}

// handlePlayerKey 处理色块播放页的按键。
func (a *App) handlePlayerKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := a.player
	switch key.String() {
	case "ctrl+c":
		a.closePlayer()
		return a, tea.Quit
	case "esc", "q":
		a.closePlayer()
		return a, nil
	case " ", "space":
		p.TogglePause()
		return a, nil
	case "left", "h":
		p.Seek(-10)
		return a, nil
	case "right", "l":
		p.Seek(10)
		return a, nil
	case "p", "P":
		bvid, cid, title := p.Bvid, p.Cid, p.Title
		a.closePlayer()
		return a, tea.Batch(a.setStatus("正在切换外部播放器…"), a.playCmd(bvid, cid, title, playExternal))
	case "r":
		p.Seek(0)
		return a, nil
	}
	return a, nil
}

func (a *App) top() *Detail {
	if len(a.stack) == 0 {
		return nil
	}
	return a.stack[len(a.stack)-1]
}

func (a *App) bodyHeight() int {
	h := a.h - headerHeight - footerHeight
	if h < 4 {
		h = 4
	}
	return h
}

func videoURL(bvid string) string {
	return "https://www.bilibili.com/video/" + bvid
}

// ---------------------------------------------------------------- 渲染

// View 实现 tea.Model。
func (a *App) View() string {
	if !a.ready {
		return "正在启动…"
	}
	if a.player != nil {
		return a.player.View(a.w, a.h)
	}
	if a.settings != nil {
		return a.settings.View(a.w, a.h)
	}
	var b strings.Builder
	b.WriteString(a.header())
	b.WriteString("\n")
	b.WriteString(a.body())
	b.WriteString("\n")
	b.WriteString(a.footer())
	return b.String()
}

func (a *App) header() string {
	tabs := make([]string, 0, 3)
	for i, f := range a.feeds {
		label := f.label()
		if width(label) > 12 {
			label = truncWidth(label, 12)
		}
		if i == a.tab {
			tabs = append(tabs, stTabOn.Render(label))
		} else {
			tabs = append(tabs, stTabOff.Render(label))
		}
	}

	left := stBadge.Render("BiliTerm")
	if a.w >= 70 {
		left += " " + stBrand.Render("哔哩终端")
	}
	left += "  " + strings.Join(tabs, "")

	var right string
	if a.loggedIn {
		name := a.userName
		if name == "" {
			name = "已登录"
		}
		right = stOK.Render("● ") + stDim.Render(truncWidth(name, 16))
	} else {
		right = stDim.Render("未登录 · L 扫码登录")
	}

	line := joinSides(left, right, a.w)
	return line + "\n" + sepLine(a.w)
}

func (a *App) body() string {
	h := a.bodyHeight()
	if a.showHelp {
		return a.helpView(h)
	}
	if d := a.top(); d != nil {
		return d.View(a.w, h)
	}
	f := a.feeds[a.tab]

	if a.w < 92 {
		return f.view(a.w, h)
	}

	leftW := int(float64(a.w) * 0.58)
	leftW = clamp(leftW, 50, a.w-32)
	gap := 2
	previewW := a.w - leftW - gap
	left := f.view(leftW, h)
	right := a.preview(previewW, h)
	return joinColumns(left, right, leftW, gap)
}

func (a *App) preview(w, h int) string {
	inner := w - 4
	var lines []string

	f := a.feeds[a.tab]
	v, ok := f.current()
	if !ok {
		placeholder := []string{
			"",
			stDim.Render("选中一条视频查看详情"),
			"",
			stFaint.Render("enter 打开 · p 播放"),
		}
		return stPanel.Width(inner + 2).Height(h - 2).Render(fitLines(placeholder, h-2))
	}

	for _, l := range wrapText(cleanText(v.Title), inner) {
		lines = append(lines, stTitle.Render(l))
	}
	lines = append(lines, "", sepLine(inner), "")

	kv := func(k, val string) {
		lines = append(lines, stDim.Render(padRight(k, 6))+stText.Render(truncWidth(val, inner-6)))
	}
	kv("UP主", v.OwnerName)
	if v.Tname != "" {
		kv("分区", v.Tname)
	}
	if v.Tag != "" {
		kv("标签", v.Tag)
	}
	kv("时长", humanDuration(v.Duration))
	kv("播放", humanCount(v.Stat.View))
	if v.Stat.Like > 0 {
		kv("点赞", humanCount(v.Stat.Like))
	}
	if v.Stat.Favorite > 0 {
		kv("收藏", humanCount(v.Stat.Favorite))
	}
	kv("发布", humanAgo(v.Pubdate))

	if desc := cleanText(v.Desc); desc != "" {
		lines = append(lines, "", stHead.Render("简介"))
		descLines := wrapText(desc, inner)
		if len(descLines) > 7 {
			descLines = descLines[:7]
			descLines[6] = truncWidth(descLines[6], inner)
		}
		for _, l := range descLines {
			lines = append(lines, stDim.Render(l))
		}
	}

	lines = append(lines, "", stFaint.Render("enter 详情 · p 播放 · o 浏览器"))
	return stPanel.Width(inner + 2).Height(h - 2).Render(fitLines(lines, h-2))
}

func (a *App) footer() string {
	var hints string
	switch {
	case a.showHelp:
		hints = stDim.Render("? / esc 关闭帮助")
	case a.searching:
		hints = stAccent.Render("搜索 ") + a.search.View()
	case a.top() != nil:
		hints = hintLine([][2]string{
			{"j/k", "滚动"}, {"tab", "子页"}, {"p", "播放"}, {"P", "色块"}, {"[ ]", "分P"},
			{",", "设置"}, {"esc", "返回"}, {"?", "帮助"}, {"q", "退出"},
		})
	default:
		hints = hintLine([][2]string{
			{"j/k", "移动"}, {"enter", "详情"}, {"p", "播放"}, {"P", "色块"},
			{"/", "搜索"}, {",", "设置"}, {"?", "帮助"}, {"q", "退出"},
		})
	}

	var right string
	if a.busy() {
		right += a.spinner.View() + " "
	}
	if a.status != "" {
		right += stToast.Render(a.status)
	} else if a.top() != nil {
		d := a.top()
		if d.Data != nil && len(d.Data.Pages) > 1 {
			right += stDim.Render(fmt.Sprintf("P%d/%d", d.PageIdx+1, len(d.Data.Pages)))
		} else if d.Bvid != "" {
			right += stDim.Render(d.Bvid)
		}
	} else {
		f := a.feeds[a.tab]
		if f.Loaded {
			info := fmt.Sprintf("%d 条", len(f.Items))
			if f.Kind != FeedRanking {
				info = fmt.Sprintf("第 %d 页 · %s", f.Page, info)
			}
			right += stDim.Render(info)
		}
	}

	line := joinSides(hints, right, a.w)
	line = ansi.Truncate(line, a.w, "…")
	return sepLine(a.w) + "\n" + line
}

func hintLine(pairs [][2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, stKey.Render(p[0])+" "+stDim.Render(p[1]))
	}
	return strings.Join(parts, "  ")
}

func (a *App) helpView(h int) string {
	type group struct {
		title string
		items [][2]string
	}
	groups := []group{
		{"浏览", [][2]string{
			{"j / k", "上下移动"},
			{"ctrl+d / u", "翻半页"},
			{"g / G", "跳到首尾"},
			{"enter", "打开详情"},
			{"esc", "返回上级"},
		}},
		{"功能", [][2]string{
			{"/", "搜索视频"},
			{"tab / 1 2 3", "切换标签页"},
			{"n / N", "翻页"},
			{"[ / ]", "分区 / 分P"},
			{"r", "刷新列表"},
			{",", "设置页"},
			{"L", "扫码登录"},
			{"p / P", "外部播放 / 色块播放"},
			{"?", "帮助"},
		}},
		{"色块播放", [][2]string{
			{"space", "暂停 / 继续"},
			{"← / →", "快退 / 快进 10s"},
			{"p", "切回外部播放器"},
			{"esc", "退出播放"},
		}},
	}

	var lines []string
	lines = append(lines, stAccentB.Render("键盘操作"), "")
	for _, g := range groups {
		lines = append(lines, stHead.Render(g.title))
		for _, it := range g.items {
			lines = append(lines, "  "+stKey.Render(padRight(it[0], 13))+stText.Render(it[1]))
		}
		lines = append(lines, "")
	}
	lines = append(lines, stDim.Render("播放需安装 mpv / vlc / ffplay，否则打开浏览器"))

	// 终端过矮时不画边框，避免内容溢出。
	if h < len(lines)+4 {
		return fitLines(lines, h)
	}
	box := stHelpBox.Render(strings.Join(lines, "\n"))
	return lipgloss.Place(a.w, h, lipgloss.Center, lipgloss.Center, box)
}

// joinSides 把左右两段内容分别贴到行首和行尾。
func joinSides(left, right string, w int) string {
	if w <= 0 {
		return left
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// joinColumns 左右分栏，按行拼接。
func joinColumns(left, right string, leftW, gap int) string {
	ls := strings.Split(left, "\n")
	rs := strings.Split(right, "\n")
	n := maxInt(len(ls), len(rs))
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var l, r string
		if i < len(ls) {
			l = ls[i]
		}
		if i < len(rs) {
			r = rs[i]
		}
		pad := leftW - lipgloss.Width(l)
		if pad < 0 {
			pad = 0
		}
		out = append(out, l+strings.Repeat(" ", pad+gap)+r)
	}
	return strings.Join(out, "\n")
}
