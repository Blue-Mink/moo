package pipeline

import "testing"

// 0.6.591（用户实报「上面的下载进度百分比不精准」）：
// 下载段刻度必须是 5→35；旧式 5+ratio*0.3 全程只爬 5.00→5.30，
// 再被 «>0.5 才回报» 的节流挡住 = UI 永远停在 5%。
func TestDownloadPct_0591(t *testing.T) {
	cases := []struct {
		done, size int64
		want       float64
	}{
		{0, 100, 5},
		{50, 100, 20},
		{100, 100, 35},
		{150, 100, 35}, // 超量钳制，不得 >35
		{10, 0, 5},     // 总量未知：停在起点
	}
	for _, c := range cases {
		if got := downloadPct(c.done, c.size); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Fatalf("downloadPct(%d,%d)=%v want %v", c.done, c.size, got, c.want)
		}
	}
	// 单调 + 覆盖完整区间（回归断言：旧实现最大只到 5.3）
	prev := -1.0
	for i := 0; i <= 100; i++ {
		p := downloadPct(int64(i), 100)
		if p < prev {
			t.Fatalf("进度不单调：i=%d p=%v prev=%v", i, p, prev)
		}
		prev = p
	}
	if prev < 34.9 {
		t.Fatalf("下载段区间过小：max=%v（期望 ~35）", prev)
	}
}
