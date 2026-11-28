package viewport

import "testing"

func TestFit(t *testing.T) {
	cases := []struct {
		name      string
		pic, view Size
		ratio     float64
		want      float64
	}{
		{"wide photo in a window", Size{6000, 4000}, Size{1200, 800}, 2, 0.2},
		{"tall photo is bound by height", Size{3000, 4000}, Size{1200, 800}, 2, 0.2},
		{"small picture keeps one pixel per screen pixel", Size{400, 300}, Size{1200, 800}, 2, 0.5},
		{"small picture at 1x", Size{400, 300}, Size{1200, 800}, 1, 1},
		{"no size yet", Size{0, 0}, Size{1200, 800}, 2, 0},
		{"no view yet", Size{400, 300}, Size{}, 2, 0},
	}
	for _, c := range cases {
		if got := Fit(c.pic, c.view, c.ratio); got != c.want {
			t.Errorf("%s: Fit = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCentered(t *testing.T) {
	got := Centered(Size{6000, 4000}, Size{1200, 1000}, 0.2)
	if want := (Rect{X: 0, Y: 100, W: 1200, H: 800}); got != want {
		t.Fatalf("Centered = %+v, want %+v", got, want)
	}
}
