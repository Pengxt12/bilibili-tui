package bili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mixinKeyEncTab 是 B 站 WBI 签名使用的字符重排表。
var mixinKeyEncTab = []int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35, 27, 43, 5, 49,
	33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13, 37, 48, 7, 16, 24, 55, 40,
	61, 26, 17, 0, 1, 60, 51, 30, 4, 22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11,
	36, 20, 34, 44, 52,
}

type wbiKeys struct {
	img string
	sub string
}

// mixin 生成 32 位的 mixin key。
func (k wbiKeys) mixin() string {
	raw := k.img + k.sub
	var b strings.Builder
	for _, idx := range mixinKeyEncTab {
		if idx < len(raw) {
			b.WriteByte(raw[idx])
		}
	}
	s := b.String()
	if len(s) > 32 {
		s = s[:32]
	}
	return s
}

func (k wbiKeys) valid() bool { return k.img != "" && k.sub != "" }

// keys 获取并缓存 WBI 密钥，缓存 30 分钟。
func (c *Client) keys(ctx context.Context) (wbiKeys, error) {
	c.wkMu.Lock()
	if c.wk.valid() && time.Since(c.wkAt) < 30*time.Minute {
		k := c.wk
		c.wkMu.Unlock()
		return k, nil
	}
	c.wkMu.Unlock()

	var d struct {
		WbiImg struct {
			ImgURL string `json:"img_url"`
			SubURL string `json:"sub_url"`
		} `json:"wbi_img"`
	}
	// 未登录时 nav 会返回 code=-101，但 data 里的 wbi_img 依然可用，因此这里不看 code。
	env, err := c.request(ctx, "https://api.bilibili.com/x/web-interface/nav", nil)
	if err != nil {
		return wbiKeys{}, err
	}
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &d); err != nil {
			return wbiKeys{}, fmt.Errorf("解析 WBI 密钥失败: %w", err)
		}
	}
	k := wbiKeys{img: fileStem(d.WbiImg.ImgURL), sub: fileStem(d.WbiImg.SubURL)}
	if !k.valid() {
		return wbiKeys{}, fmt.Errorf("无法获取 WBI 密钥")
	}
	c.wkMu.Lock()
	c.wk, c.wkAt = k, time.Now()
	c.wkMu.Unlock()
	return k, nil
}

// fileStem 从 https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png 取文件名主干。
func fileStem(u string) string {
	if i := strings.LastIndexByte(u, '/'); i >= 0 {
		u = u[i+1:]
	}
	if i := strings.IndexByte(u, '.'); i >= 0 {
		u = u[:i]
	}
	return u
}

// sign 给参数追加 wts 与 w_rid，返回签名后的副本。
func (c *Client) sign(ctx context.Context, params url.Values) (url.Values, error) {
	k, err := c.keys(ctx)
	if err != nil {
		return nil, err
	}
	p := make(url.Values, len(params)+2)
	for key, v := range params {
		p[key] = append([]string(nil), v...)
	}
	p.Set("wts", strconv.FormatInt(time.Now().Unix(), 10))

	keys := make([]string, 0, len(p))
	for key := range p {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for _, key := range keys {
		val := sanitizeWBI(p.Get(key))
		if val == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(url.QueryEscape(key))
		sb.WriteByte('=')
		sb.WriteString(url.QueryEscape(val))
	}

	sum := md5.Sum([]byte(sb.String() + k.mixin()))
	p.Set("w_rid", hex.EncodeToString(sum[:]))
	return p, nil
}

// sanitizeWBI 过滤掉 B 站签名不接受的字符。
func sanitizeWBI(s string) string {
	return strings.NewReplacer("!", "", "'", "", "(", "", ")", "", "*", "").Replace(s)
}
