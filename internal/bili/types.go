package bili

import (
	"html"
	"strconv"
	"strings"
)

// Stat 是视频的数据统计。
type Stat struct {
	View     int64 `json:"view"`
	Danmaku  int64 `json:"danmaku"`
	Reply    int64 `json:"reply"`
	Like     int64 `json:"like"`
	Coin     int64 `json:"coin"`
	Favorite int64 `json:"favorite"`
	Share    int64 `json:"share"`
}

// Video 是列表页展示的视频摘要。
type Video struct {
	Bvid      string
	Aid       int64
	Title     string
	Pic       string
	Desc      string
	Tname     string
	Tag       string
	Duration  int // 秒
	Pubdate   int64
	OwnerName string
	OwnerMid  int64
	Stat      Stat
	Videos    int // 分P数量
}

// Dimension 是视频画面尺寸。
type Dimension struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	Rotate int `json:"rotate"`
}

// Page 是视频分 P 信息。
type Page struct {
	Cid       int64     `json:"cid"`
	Page      int       `json:"page"`
	Part      string    `json:"part"`
	Duration  int       `json:"duration"`
	Dimension Dimension `json:"dimension"`
}

// Detail 是视频详情。
type Detail struct {
	Bvid      string
	Aid       int64
	Cid       int64
	Title     string
	Desc      string
	Pic       string
	Tname     string
	Tid       int
	Duration  int
	Pubdate   int64
	OwnerName string
	OwnerMid  int64
	OwnerFace string
	Stat      Stat
	Pages     []Page
}

// AspectFor 返回指定分 P 的画面宽高（已处理旋转），未知时返回 0,0。
func (d *Detail) AspectFor(cid int64) (int, int) {
	pick := func(p Page) (int, int) {
		w, h := p.Dimension.Width, p.Dimension.Height
		if p.Dimension.Rotate == 1 || p.Dimension.Rotate == 3 {
			w, h = h, w
		}
		if w > 0 && h > 0 {
			return w, h
		}
		return 0, 0
	}
	for _, p := range d.Pages {
		if p.Cid == cid {
			if w, h := pick(p); w > 0 {
				return w, h
			}
		}
	}
	for _, p := range d.Pages {
		if w, h := pick(p); w > 0 {
			return w, h
		}
	}
	return 0, 0
}

// FirstCid 返回第一个分 P 的 cid。
func (d *Detail) FirstCid() int64 {
	if len(d.Pages) > 0 {
		return d.Pages[0].Cid
	}
	return d.Cid
}

// Comment 是一条热门评论。
type Comment struct {
	Uname      string
	Message    string
	Like       int64
	Ctime      int64
	ReplyCount int64
}

// PlayInfo 是解析后的可播放地址。
type PlayInfo struct {
	URLs    []string // 通常只有一段；老视频可能被切片
	Quality int      // 实际清晰度 qn
	Format  string
	Length  int // 毫秒
}

// QualityName 把 qn 映射为可读清晰度名称。
func QualityName(qn int) string {
	switch qn {
	case 127:
		return "8K 超高清"
	case 126:
		return "杜比视界"
	case 125:
		return "HDR 真彩"
	case 120:
		return "4K 超清"
	case 116:
		return "1080P60"
	case 112:
		return "1080P+"
	case 80:
		return "1080P 高清"
	case 74:
		return "720P60"
	case 64:
		return "720P 高清"
	case 32:
		return "480P 清晰"
	case 16:
		return "360P 流畅"
	}
	return strconv.Itoa(qn)
}

// ---------------------------------------------------------------- 接口原始结构

type archiveItem struct {
	Aid      int64  `json:"aid"`
	Bvid     string `json:"bvid"`
	Title    string `json:"title"`
	Pic      string `json:"pic"`
	Desc     string `json:"desc"`
	Tname    string `json:"tname"`
	TnameV2  string `json:"tname_v2"`
	Duration int    `json:"duration"`
	Pubdate  int64  `json:"pubdate"`
	Videos   int    `json:"videos"`
	Owner    struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
	} `json:"owner"`
	Stat Stat `json:"stat"`
}

func (a archiveItem) toVideo() Video {
	return Video{
		Bvid:      a.Bvid,
		Aid:       a.Aid,
		Title:     strings.TrimSpace(a.Title),
		Pic:       httpsURL(a.Pic),
		Desc:      a.Desc,
		Tname:     a.Tname,
		Duration:  a.Duration,
		Pubdate:   a.Pubdate,
		OwnerName: a.Owner.Name,
		OwnerMid:  a.Owner.Mid,
		Stat:      a.Stat,
		Videos:    a.Videos,
	}
}

type searchItem struct {
	Type        string `json:"type"`
	Aid         int64  `json:"aid"`
	Bvid        string `json:"bvid"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Mid         int64  `json:"mid"`
	Play        int64  `json:"play"`
	VideoReview int64  `json:"video_review"`
	Duration    string `json:"duration"`
	Pic         string `json:"pic"`
	Pubdate     int64  `json:"pubdate"`
	Description string `json:"description"`
	Tag         string `json:"tag"`
}

func (s searchItem) toVideo() Video {
	return Video{
		Bvid:      s.Bvid,
		Aid:       s.Aid,
		Title:     stripTags(s.Title),
		Pic:       httpsURL(s.Pic),
		Desc:      s.Description,
		Tag:       firstTag(s.Tag),
		Duration:  parseDurationString(s.Duration),
		Pubdate:   s.Pubdate,
		OwnerName: s.Author,
		OwnerMid:  s.Mid,
		Stat:      Stat{View: s.Play, Danmaku: s.VideoReview},
	}
}

type viewData struct {
	Bvid     string `json:"bvid"`
	Aid      int64  `json:"aid"`
	Cid      int64  `json:"cid"`
	Tid      int    `json:"tid"`
	Title    string `json:"title"`
	Desc     string `json:"desc"`
	Pic      string `json:"pic"`
	Tname    string `json:"tname"`
	TnameV2  string `json:"tname_v2"`
	Duration int    `json:"duration"`
	Pubdate  int64  `json:"pubdate"`
	Videos   int    `json:"videos"`
	Owner    struct {
		Mid  int64  `json:"mid"`
		Name string `json:"name"`
		Face string `json:"face"`
	} `json:"owner"`
	Stat  Stat   `json:"stat"`
	Pages []Page `json:"pages"`
}

type replyItem struct {
	Member struct {
		Uname string `json:"uname"`
	} `json:"member"`
	Content struct {
		Message string `json:"message"`
	} `json:"content"`
	Like   int64 `json:"like"`
	Ctime  int64 `json:"ctime"`
	Rcount int64 `json:"rcount"`
}

// ---------------------------------------------------------------- 小工具

func httpsURL(u string) string {
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	if strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

// stripTags 去掉搜索结果标题里的 <em class="keyword"> 高亮标签。
func stripTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return html.UnescapeString(b.String())
}

func firstTag(tag string) string {
	if i := strings.IndexByte(tag, ','); i >= 0 {
		return tag[:i]
	}
	return tag
}

// parseDurationString 解析 "12:34" / "1:02:03" 形式的时长。
func parseDurationString(s string) int {
	parts := strings.Split(strings.TrimSpace(s), ":")
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

// zoneNames 是常用分区 tid 对照表（新版详情接口不再返回 tname）。
var zoneNames = map[int]string{
	1: "动画", 13: "番剧", 167: "国创", 24: "动画杂谈", 25: "动画短片", 27: "综合",
	3: "音乐", 28: "原创音乐", 29: "音乐现场", 30: "翻唱", 31: "VOCALOID", 59: "演奏",
	193: "MV", 130: "音乐综合", 253: "动漫杂谈", 199: "明星舞蹈", 251: "电视剧相关",
	4: "游戏", 17: "单机游戏", 65: "网络游戏", 19: "手机游戏", 20: "电竞", 136: "音游",
	21: "日常", 22: "鬼畜调教", 26: "音MAD",
	5: "娱乐", 71: "综艺", 137: "明星综合", 131: "谈娱",
	11: "电视剧", 23: "电影", 181: "影视", 182: "影视杂谈", 183: "影视剪辑", 85: "短片",
	138: "搞笑", 160: "生活", 239: "生活杂谈", 161: "手工", 162: "绘画", 163: "运动",
	76: "美食", 211: "美食", 212: "美食制作", 217: "动物", 218: "动物综合",
	234: "运动", 235: "篮球", 223: "汽车", 226: "汽车生活",
	188: "数码", 95: "科技", 36: "科技", 189: "数码", 190: "科技生活",
	119: "鬼畜", 129: "舞蹈", 155: "时尚", 156: "美妆", 157: "服饰",
	201: "知识", 202: "科普", 203: "社科·法律·心理", 124: "社科人文",
	207: "财经", 208: "商业", 209: "房产", 210: "职场",
}

// ZoneName 返回分区名称，未知时返回空串。
func ZoneName(tid int) string { return zoneNames[tid] }
