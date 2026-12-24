package css

import (
	"math"
	"testing"
)

func TestParseGridTracks(t *testing.T) {
	tracks := ParseGridTracks("100px 1fr repeat(2, 2fr) minmax(60px, 1fr) 20%")
	if len(tracks) != 6 {
		t.Fatalf("轨道数量错误: %d (%+v)", len(tracks), tracks)
	}
	if tracks[0].Kind != "fixed" || tracks[0].Val != 100 {
		t.Fatalf("固定轨道错误: %+v", tracks[0])
	}
	if tracks[1].Kind != "fr" || tracks[1].Val != 1 {
		t.Fatalf("fr 轨道错误: %+v", tracks[1])
	}
	if tracks[2].Val != 2 || tracks[3].Val != 2 {
		t.Fatalf("repeat 展开错误: %+v %+v", tracks[2], tracks[3])
	}
	if tracks[4].Kind != "minmax" || tracks[4].FrWeight() != 1 {
		t.Fatalf("minmax 错误: %+v", tracks[4])
	}
	if tracks[5].Kind != "percent" || math.Abs(tracks[5].Val-0.2) > 1e-9 {
		t.Fatalf("百分比轨道错误: %+v", tracks[5])
	}
}

func TestParseGridPlacement(t *testing.T) {
	cases := []struct {
		in          string
		start, span int
	}{
		{"auto", 0, 1},
		{"2", 1, 1},
		{"span 3", 0, 3},
		{"1 / 4", 0, 3},
		{"2 / span 2", 1, 2},
	}
	for _, tc := range cases {
		p := ParseGridPlacement(tc.in)
		start, span := p.Start-1, p.Span
		if start < 0 {
			start = 0
		}
		if span <= 0 && p.Start > 0 && p.End > p.Start {
			span = p.End - p.Start
		}
		if span <= 0 {
			span = 1
		}
		if start != tc.start || span != tc.span {
			t.Fatalf("%q → start=%d span=%d, want %d %d", tc.in, start, span, tc.start, tc.span)
		}
	}
}

func TestApplyGridProperties(t *testing.T) {
	st := DefaultStyle()
	st.Apply(ParseDeclarations(`
		display: grid;
		grid-template-columns: 120px 1fr;
		grid-template-rows: 40px auto;
		grid-gap: 10px 16px;
		justify-items: center;
		grid-auto-flow: column;
	`))
	if st.Display != "grid" || st.GridTemplateColumns != "120px 1fr" || st.JustifyItems != "center" ||
		st.GridAutoFlow != "column" || st.ColumnGap.Val != 16 {
		t.Fatalf("Grid 属性解析错误: %+v", st)
	}
}
