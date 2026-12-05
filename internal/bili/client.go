package bili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	referer   = "https://www.bilibili.com/"
	apiBase   = "https://api.bilibili.com"
)

// Error 是 B 站接口返回的业务错误。
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string {
	hint := ""
	switch e.Code {
	case -352, -412:
		hint = "（触发风控，请按 L 登录后重试）"
	case -403, -404:
		hint = "（内容不存在或无权访问）"
	case -400:
		hint = "（请求参数有误）"
	}
	return fmt.Sprintf("%s [%d]%s", e.Msg, e.Code, hint)
}

// IsAuthError 判断是否为需要登录/风控类错误。
func IsAuthError(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Code == -352 || e.Code == -412 || e.Code == -101
	}
	return false
}

// Client 是访问 B 站 web 接口的轻量客户端。
type Client struct {
	http *http.Client

	mu       sync.RWMutex
	sessdata string
	biliJct  string
	buvid3   string
	buvid4   string

	wkMu sync.Mutex
	wk   wbiKeys
	wkAt time.Time
}

// New 创建客户端。buvid 为空时会自动向 B 站申请一份设备指纹。
func New(sessdata, biliJct, buvid3, buvid4 string) *Client {
	c := &Client{
		http:     &http.Client{Timeout: 20 * time.Second},
		sessdata: sessdata,
		biliJct:  biliJct,
		buvid3:   buvid3,
		buvid4:   buvid4,
	}
	jar, _ := cookiejar.New(nil)
	c.http.Jar = jar
	if c.buvid3 == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = c.ensureBuvid(ctx)
	}
	return c
}

// Buvid 返回当前设备指纹，便于持久化。
func (c *Client) Buvid() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.buvid3, c.buvid4
}

// SetSession 更新登录凭据（扫码登录后调用）。
func (c *Client) SetSession(sessdata, biliJct string) {
	c.mu.Lock()
	c.sessdata, c.biliJct = sessdata, biliJct
	c.mu.Unlock()
}

// LoggedIn 表示是否配置了 SESSDATA。
func (c *Client) LoggedIn() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sessdata != ""
}

func (c *Client) cookieString() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	parts := make([]string, 0, 4)
	if c.buvid3 != "" {
		parts = append(parts, "buvid3="+c.buvid3)
	}
	if c.buvid4 != "" {
		parts = append(parts, "buvid4="+c.buvid4)
	}
	if c.sessdata != "" {
		parts = append(parts, "SESSDATA="+c.sessdata)
	}
	if c.biliJct != "" {
		parts = append(parts, "bili_jct="+c.biliJct)
	}
	return strings.Join(parts, "; ")
}

func (c *Client) ensureBuvid(ctx context.Context) error {
	var d struct {
		B3 string `json:"b_3"`
		B4 string `json:"b_4"`
	}
	if err := c.get(ctx, apiBase+"/x/frontend/finger/spi", nil, &d); err != nil {
		return err
	}
	if d.B3 == "" {
		return fmt.Errorf("获取 buvid 失败")
	}
	c.mu.Lock()
	if c.buvid3 == "" {
		c.buvid3 = d.B3
	}
	if c.buvid4 == "" {
		c.buvid4 = d.B4
	}
	c.mu.Unlock()
	return nil
}

// envelope 是 B 站接口的统一响应外壳。
type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// request 发起一次 GET 请求，只处理网络层面错误，业务错误由调用方判断。
func (c *Client) request(ctx context.Context, endpoint string, params url.Values) (*envelope, error) {
	if params == nil {
		params = url.Values{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", "https://www.bilibili.com")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if ck := c.cookieString(); ck != "" {
		req.Header.Set("Cookie", ck)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("网络请求失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("接口返回 HTTP %d", resp.StatusCode)
	}

	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("响应解析失败（可能触发了风控页）: %w", err)
	}
	return &env, nil
}

// get 发起一次 GET 请求并解析 data 字段，业务错误转为 *Error。
func (c *Client) get(ctx context.Context, endpoint string, params url.Values, out any) error {
	env, err := c.request(ctx, endpoint, params)
	if err != nil {
		return err
	}
	if env.Code != 0 {
		return &Error{Code: env.Code, Msg: env.Message}
	}
	if out == nil || len(env.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return fmt.Errorf("数据解析失败: %w", err)
	}
	return nil
}

// getSigned 发起带 WBI 签名的 GET 请求。
func (c *Client) getSigned(ctx context.Context, endpoint string, params url.Values, out any) error {
	signed, err := c.sign(ctx, params)
	if err != nil {
		return err
	}
	return c.get(ctx, endpoint, signed, out)
}

// ---------------------------------------------------------------- 业务接口

// Nav 返回登录状态与用户名。未登录不算错误。
func (c *Client) Nav(ctx context.Context) (name string, loggedIn bool, err error) {
	env, err := c.request(ctx, apiBase+"/x/web-interface/nav", nil)
	if err != nil {
		return "", false, err
	}
	var d struct {
		IsLogin bool   `json:"isLogin"`
		Uname   string `json:"uname"`
	}
	if len(env.Data) > 0 {
		_ = json.Unmarshal(env.Data, &d)
	}
	return d.Uname, d.IsLogin, nil
}

// Popular 拉取综合热门。
func (c *Client) Popular(ctx context.Context, page, ps int) ([]Video, bool, error) {
	q := url.Values{}
	q.Set("ps", strconv.Itoa(ps))
	q.Set("pn", strconv.Itoa(page))
	q.Set("web_location", "333.934")
	var d struct {
		List   []archiveItem `json:"list"`
		NoMore bool          `json:"no_more"`
	}
	if err := c.get(ctx, apiBase+"/x/web-interface/popular", q, &d); err != nil {
		return nil, false, err
	}
	out := make([]Video, 0, len(d.List))
	for _, it := range d.List {
		out = append(out, it.toVideo())
	}
	return out, !d.NoMore, nil
}

// Ranking 拉取排行榜（rid=0 为全站）。
func (c *Client) Ranking(ctx context.Context, rid int) ([]Video, error) {
	q := url.Values{}
	q.Set("rid", strconv.Itoa(rid))
	q.Set("type", "all")
	var d struct {
		List []archiveItem `json:"list"`
	}
	if err := c.get(ctx, apiBase+"/x/web-interface/ranking/v2", q, &d); err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(d.List))
	for _, it := range d.List {
		out = append(out, it.toVideo())
	}
	return out, nil
}

// RankingRids 是可选的排行榜分区。
var RankingRids = []struct {
	Name string
	Rid  int
}{
	{"全站", 0}, {"动画", 1}, {"番剧", 13}, {"音乐", 3}, {"舞蹈", 129},
	{"游戏", 4}, {"知识", 36}, {"科技", 188}, {"运动", 234}, {"生活", 160},
	{"美食", 211}, {"动物", 217}, {"鬼畜", 119}, {"时尚", 155}, {"影视", 181},
}

// Search 搜索视频，返回结果与总页数。
func (c *Client) Search(ctx context.Context, keyword string, page int) ([]Video, int, error) {
	q := url.Values{}
	q.Set("search_type", "video")
	q.Set("keyword", keyword)
	q.Set("page", strconv.Itoa(page))
	q.Set("page_size", "20")
	var d struct {
		Result   []searchItem `json:"result"`
		NumPages int          `json:"numPages"`
	}
	// 未签名接口对未登录用户即可用；签名接口容易触发风控（返回 v_voucher）。
	if err := c.get(ctx, apiBase+"/x/web-interface/search/type", q, &d); err != nil {
		if err2 := c.getSigned(ctx, apiBase+"/x/web-interface/wbi/search/type", q, &d); err2 != nil {
			return nil, 0, err
		}
	}
	out := make([]Video, 0, len(d.Result))
	for _, it := range d.Result {
		if it.Type != "" && it.Type != "video" {
			continue
		}
		out = append(out, it.toVideo())
	}
	return out, d.NumPages, nil
}

// View 拉取视频详情。
func (c *Client) View(ctx context.Context, bvid string) (*Detail, error) {
	q := url.Values{}
	q.Set("bvid", bvid)
	var d viewData
	if err := c.getSigned(ctx, apiBase+"/x/web-interface/wbi/view", q, &d); err != nil {
		// 签名接口偶发风控时退回旧接口。
		if err2 := c.get(ctx, apiBase+"/x/web-interface/view", q, &d); err2 != nil {
			return nil, err
		}
	}
	det := &Detail{
		Bvid:      d.Bvid,
		Aid:       d.Aid,
		Cid:       d.Cid,
		Title:     d.Title,
		Desc:      d.Desc,
		Pic:       httpsURL(d.Pic),
		Tname:     fallbackStr(d.Tname, d.TnameV2, ZoneName(d.Tid)),
		Tid:       d.Tid,
		Duration:  d.Duration,
		Pubdate:   d.Pubdate,
		OwnerName: d.Owner.Name,
		OwnerMid:  d.Owner.Mid,
		OwnerFace: httpsURL(d.Owner.Face),
		Stat:      d.Stat,
		Pages:     d.Pages,
	}
	return det, nil
}

// Related 拉取相关推荐。
func (c *Client) Related(ctx context.Context, bvid string) ([]Video, error) {
	q := url.Values{}
	q.Set("bvid", bvid)
	var list []archiveItem
	if err := c.get(ctx, apiBase+"/x/web-interface/archive/related", q, &list); err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(list))
	for _, it := range list {
		out = append(out, it.toVideo())
	}
	return out, nil
}

// Comments 拉取热门评论（按热度排序）。
func (c *Client) Comments(ctx context.Context, aid int64, page int) ([]Comment, int, error) {
	// 新版游标接口，能拿到完整的热门评论。
	q := url.Values{}
	q.Set("oid", strconv.FormatInt(aid, 10))
	q.Set("type", "1")
	q.Set("mode", "3")
	q.Set("pagination_str", `{"offset":""}`)
	q.Set("plat", "1")
	q.Set("web_location", "1315875")

	var d struct {
		Replies    []replyItem `json:"replies"`
		TopReplies []replyItem `json:"top_replies"`
		Upper      struct {
			Top []replyItem `json:"top"`
		} `json:"upper"`
	}
	if err := c.getSigned(ctx, apiBase+"/x/v2/reply/wbi/main", q, &d); err == nil {
		items := append([]replyItem{}, d.TopReplies...)
		items = append(items, d.Replies...)
		if len(items) > 0 {
			out := make([]Comment, 0, len(items))
			for _, r := range items {
				out = append(out, toComment(r))
			}
			return out, 0, nil
		}
	}

	// 旧接口兜底（部分视频只在这里有数据）。
	q = url.Values{}
	q.Set("type", "1")
	q.Set("oid", strconv.FormatInt(aid, 10))
	q.Set("sort", "2")
	q.Set("ps", "20")
	q.Set("pn", strconv.Itoa(page))
	var old struct {
		Page struct {
			Count int `json:"count"`
		} `json:"page"`
		Replies []replyItem `json:"replies"`
	}
	if err := c.get(ctx, apiBase+"/x/v2/reply", q, &old); err != nil {
		return nil, 0, err
	}
	out := make([]Comment, 0, len(old.Replies))
	for _, r := range old.Replies {
		out = append(out, toComment(r))
	}
	return out, old.Page.Count, nil
}

func toComment(r replyItem) Comment {
	return Comment{
		Uname:      r.Member.Uname,
		Message:    r.Content.Message,
		Like:       r.Like,
		Ctime:      r.Ctime,
		ReplyCount: r.Rcount,
	}
}

// PlayURL 解析播放地址。使用 fnval=1 拿到音视频一体的 mp4/flv，便于外部播放器直接播放。
func (c *Client) PlayURL(ctx context.Context, bvid string, cid int64, qn int) (*PlayInfo, error) {
	q := url.Values{}
	q.Set("bvid", bvid)
	q.Set("cid", strconv.FormatInt(cid, 10))
	q.Set("qn", strconv.Itoa(qn))
	q.Set("fnval", "1")
	q.Set("fnver", "0")
	q.Set("fourk", "1")

	type durlItem struct {
		URL  string `json:"url"`
		Size int64  `json:"size"`
	}
	var d struct {
		Quality    int        `json:"quality"`
		Format     string     `json:"format"`
		Timelength int        `json:"timelength"`
		Durl       []durlItem `json:"durl"`
	}

	err := c.getSigned(ctx, apiBase+"/x/player/wbi/playurl", q, &d)
	if err != nil {
		// 部分视频签名接口不可用，退回未签名版本。
		var plain struct {
			Quality int        `json:"quality"`
			Format  string     `json:"format"`
			Durl    []durlItem `json:"durl"`
		}
		if err2 := c.get(ctx, apiBase+"/x/player/playurl", q, &plain); err2 != nil {
			return nil, err
		}
		d.Quality, d.Format, d.Durl = plain.Quality, plain.Format, plain.Durl
	}
	if len(d.Durl) == 0 {
		return nil, fmt.Errorf("该视频没有可用的播放地址（可能是付费/充电专属内容）")
	}
	info := &PlayInfo{Quality: d.Quality, Format: d.Format, Length: d.Timelength}
	for _, u := range d.Durl {
		info.URLs = append(info.URLs, httpsURL(u.URL))
	}
	return info, nil
}

func fallbackStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
