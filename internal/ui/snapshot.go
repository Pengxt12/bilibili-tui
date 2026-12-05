package ui

import (
	"context"
	"fmt"
	"time"

	"biliterm/internal/bili"
	"biliterm/internal/config"

	tea "github.com/charmbracelet/bubbletea"
)

// RenderSnapshot 同步拉取真实数据并渲染一屏，用于无终端环境下检查排版。
func RenderSnapshot(cfg *config.Config, cli *bili.Client, screen, keyword string, w, h int) (string, error) {
	a := NewApp(cfg, cli)
	a.w, a.h = w, h
	a.ready = true

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if name, ok, err := cli.Nav(ctx); err == nil {
		a.userName, a.loggedIn = name, ok
	}

	if keyword != "" {
		a.feeds[2].Kind = FeedSearch
		a.feeds[2].Keyword = keyword
	}

	load := func(tab int) error {
		f := a.feeds[tab]
		switch f.Kind {
		case FeedPopular:
			items, more, err := cli.Popular(ctx, 1, cfg.PageSize)
			if err != nil {
				return err
			}
			f.Items, f.HasMore, f.Loaded = items, more, true
		case FeedRanking:
			items, err := cli.Ranking(ctx, bili.RankingRids[f.RidIdx].Rid)
			if err != nil {
				return err
			}
			f.Items, f.Loaded = items, true
		case FeedSearch:
			items, pages, err := cli.Search(ctx, f.Keyword, 1)
			if err != nil {
				return err
			}
			f.Items, f.HasMore, f.Loaded = items, pages > 1, true
		}
		return nil
	}

	if screen == "settings" {
		a.settings = newSettings(cfg)
		return a.View(), nil
	}

	if screen == "player" {
		if err := load(0); err != nil {
			return "", err
		}
		items := a.feeds[0].Items
		if len(items) == 0 {
			return "", fmt.Errorf("热门列表为空")
		}
		v := items[0]
		data, err := cli.View(ctx, v.Bvid)
		if err != nil {
			return "", err
		}
		info, err := cli.PlayURL(ctx, data.Bvid, data.FirstCid(), cfg.Quality)
		if err != nil {
			return "", err
		}
		aw, ah := data.AspectFor(data.FirstCid())
		opts := playerOptions{FPS: cfg.TUIFPS, MaxWidth: cfg.TUIMaxWidth, Color: cfg.TUIColor, AspectW: aw, AspectH: ah}
		player := newVideoPlayer(info, data.Bvid, data.FirstCid(), data.Title, opts, w, h)
		frames := make(chan playerFrameMsg, 8)
		player.SetSender(func(m tea.Msg) {
			if f, ok := m.(playerFrameMsg); ok {
				select {
				case frames <- f:
				default:
				}
			}
		})
		if err := player.Start(); err != nil {
			return "", err
		}
		defer player.Close()
		select {
		case f := <-frames:
			player.applyFrame(f)
		case <-time.After(15 * time.Second):
			return "", fmt.Errorf("等待解码超时: %s", player.Err)
		}
		return player.View(w, h), nil
	}

	switch screen {
	case "ranking":
		a.tab = 1
		if err := load(1); err != nil {
			return "", err
		}
		a.feeds[1].Cursor = 1
	case "search":
		a.tab = 2
		if a.feeds[2].Keyword == "" {
			a.feeds[2].Keyword = "编程"
		}
		if err := load(2); err != nil {
			return "", err
		}
		a.feeds[2].Cursor = 1
	case "detail", "comments", "related", "help":
		if err := load(0); err != nil {
			return "", err
		}
		if len(a.feeds[0].Items) == 0 {
			return "", fmt.Errorf("热门列表为空")
		}
		v := a.feeds[0].Items[0]
		if len(a.feeds[0].Items) > 2 {
			v = a.feeds[0].Items[2]
		}
		d := newDetail(v.Bvid)
		d.TnameHint = v.Tname
		data, err := cli.View(ctx, v.Bvid)
		if err != nil {
			return "", err
		}
		d.Loading = false
		d.Data = data
		d.Related, _ = cli.Related(ctx, v.Bvid)
		comments, total, _ := cli.Comments(ctx, data.Aid, 1)
		if total == 0 {
			total = int(data.Stat.Reply)
		}
		d.Comments, d.CommentTotal, d.CommentsDone = comments, total, true
		switch screen {
		case "comments":
			d.Tab = 1
		case "related":
			d.Tab = 2
			d.RelCursor = 1
		}
		a.stack = append(a.stack, d)
		a.showHelp = screen == "help"
	default:
		if err := load(0); err != nil {
			return "", err
		}
		a.feeds[0].Cursor = 1
	}
	return a.View(), nil
}
