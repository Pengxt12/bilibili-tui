package bili

import (
	"context"
	"fmt"
	"net/http/cookiejar"
	"net/url"
	"time"
)

// 扫码状态。
const (
	QRWaiting  = "等待扫码"
	QRScanned  = "已扫码，请在手机上确认"
	QRExpired  = "二维码已过期"
	QRSuccess  = "登录成功"
	QRRejected = "已取消登录"
)

// QRCode 是一次扫码登录会话。
type QRCode struct {
	URL string
	Key string
}

// GenerateQR 申请登录二维码。
func (c *Client) GenerateQR(ctx context.Context) (*QRCode, error) {
	var d struct {
		URL       string `json:"url"`
		QrcodeKey string `json:"qrcode_key"`
	}
	if err := c.get(ctx, "https://passport.bilibili.com/x/passport-login/web/qrcode/generate", nil, &d); err != nil {
		return nil, err
	}
	if d.URL == "" {
		return nil, fmt.Errorf("二维码生成失败")
	}
	return &QRCode{URL: d.URL, Key: d.QrcodeKey}, nil
}

// PollQR 轮询扫码状态。status 为中文提示；登录成功时返回凭据。
func (c *Client) PollQR(ctx context.Context, key string) (status, sessdata, biliJct string, err error) {
	q := url.Values{}
	q.Set("qrcode_key", key)
	q.Set("source", "main-fe-header")
	var d struct {
		Code int    `json:"code"`
		URL  string `json:"url"`
	}
	if err := c.get(ctx, "https://passport.bilibili.com/x/passport-login/web/qrcode/poll", q, &d); err != nil {
		return "", "", "", err
	}
	switch d.Code {
	case 86101:
		return QRWaiting, "", "", nil
	case 86090:
		return QRScanned, "", "", nil
	case 86038:
		return QRExpired, "", "", nil
	case 86100:
		return QRRejected, "", "", nil
	case 0:
		sess, jct := c.jarCookies()
		if sess == "" {
			sess, jct = cookiesFromURL(d.URL)
		}
		if sess == "" {
			return "", "", "", fmt.Errorf("登录成功但未能读取 Cookie")
		}
		return QRSuccess, sess, jct, nil
	}
	return QRWaiting, "", "", nil
}

// jarCookies 从 cookie jar 中取出登录凭据。
func (c *Client) jarCookies() (string, string) {
	if c.http.Jar == nil {
		return "", ""
	}
	u, _ := url.Parse("https://www.bilibili.com")
	sess, jct := "", ""
	for _, ck := range c.http.Jar.Cookies(u) {
		switch ck.Name {
		case "SESSDATA":
			sess = ck.Value
		case "bili_jct":
			jct = ck.Value
		}
	}
	return sess, jct
}

// cookiesFromURL 从登录成功返回的 url 查询串里取凭据（兜底方案）。
func cookiesFromURL(raw string) (string, string) {
	if raw == "" {
		return "", ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ""
	}
	q := u.Query()
	return q.Get("SESSDATA"), q.Get("bili_jct")
}

// EnsureJar 为客户端补上 cookie 容器，登录轮询需要它保存 Set-Cookie。
func (c *Client) EnsureJar() {
	if c.http.Jar == nil {
		jar, _ := cookiejar.New(nil)
		c.http.Jar = jar
	}
}

// SetHTTPTimeout 调整超时（扫码轮询用较长超时）。
func (c *Client) SetHTTPTimeout(d time.Duration) {
	c.http.Timeout = d
}
