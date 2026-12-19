package server

import "testing"

// TestMinPositiveInterval 是定时器下限的回归测试：配置间隔为 0 或负数时
// time.NewTicker / time.NewTimer 会对非正 Duration panic，必须钳制为至少 1；
// 正常正数原样透传。
func TestMinPositiveInterval(t *testing.T) {
	cases := []struct {
		name string
		in   int
		want int
	}{
		{"zero clamps to 1", 0, 1},
		{"negative clamps to 1", -1, 1},
		{"large negative clamps to 1", -999, 1},
		{"one passes through", 1, 1},
		{"positive passes through", 5, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := minPositiveInterval(tc.in); got != tc.want {
				t.Errorf("minPositiveInterval(%d) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}
