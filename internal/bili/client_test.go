package bili

import (
	"context"
	"os"
	"testing"
	"time"
)

// 真实网络冒烟测试：BILI_LIVE=1 go test ./internal/bili -run TestLive -v
func TestLive(t *testing.T) {
	if os.Getenv("BILI_LIVE") != "1" {
		t.Skip("set BILI_LIVE=1 to run live API test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := New(os.Getenv("BILI_SESSDATA"), "", "", "")

	vids, more, err := c.Popular(ctx, 1, 5)
	if err != nil {
		t.Fatalf("popular: %v", err)
	}
	t.Logf("popular: %d items, more=%v, first=%q by %q view=%d", len(vids), more, vids[0].Title, vids[0].OwnerName, vids[0].Stat.View)

	rank, err := c.Ranking(ctx, 0)
	if err != nil {
		t.Fatalf("ranking: %v", err)
	}
	t.Logf("ranking: %d items, first=%q", len(rank), rank[0].Title)

	sres, pages, err := c.Search(ctx, "编程", 1)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	t.Logf("search: %d items, pages=%d, first=%q", len(sres), pages, sres[0].Title)

	d, err := c.View(ctx, vids[0].Bvid)
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	t.Logf("view: %q desc=%d bytes pages=%d cid=%d", d.Title, len(d.Desc), len(d.Pages), d.FirstCid())

	rel, err := c.Related(ctx, d.Bvid)
	if err != nil {
		t.Fatalf("related: %v", err)
	}
	t.Logf("related: %d items", len(rel))

	cs, total, err := c.Comments(ctx, d.Aid, 1)
	if err != nil {
		t.Fatalf("comments: %v", err)
	}
	t.Logf("comments: %d (total %d) first=%q", len(cs), total, cs[0].Message)

	pi, err := c.PlayURL(ctx, d.Bvid, d.FirstCid(), 80)
	if err != nil {
		t.Fatalf("playurl: %v", err)
	}
	t.Logf("playurl: qn=%d(%s) format=%s segs=%d url=%.60s", pi.Quality, QualityName(pi.Quality), pi.Format, len(pi.URLs), pi.URLs[0])
}
