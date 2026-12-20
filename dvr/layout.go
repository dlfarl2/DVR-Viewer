package dvr

// Picture layouts for re-encoded exports: where each camera, the map and the date/time and
// speed box go.
//
//	grid    all cameras the same size (2×1, 2×2, 3×2, 3×3)
//	stacked cameras one above the other
//	side    one camera large, the others in a column on the right, and a band underneath
//	        for the date/time and speed (1920×1080; 1920×810 without them)
//	bottom  one camera large, the others in a row underneath (1920×1440)
//	pip     one camera full size, the others small along its bottom edge
//
// The map is a tile like a camera ("beside"), drawn over the corner of the large camera
// ("corner"; only with one camera, large + side and large + bottom), or a column the full
// height on the right of the whole picture ("right", like the viewer's map panel; the
// column is 8/9 as wide as the picture is high, and the result is scaled to 1920 wide:
// one camera or a 2×2 grid with the map is 1920×720). Sizes are worked out
// for a 1080p picture, then scaled: "720" to two thirds, "full" so that the large camera (or
// every grid cell) keeps the cameras' full 1920 width.

type rect struct{ x, y, w, h int }

type videoPlan struct {
	W, H     int
	cams     []rect // in the order of the cameras given
	mapRect  rect
	hasMap   bool
	mapInset bool // drawn over the picture with a frame
	insets   []bool
	// The date/time and speed box: in the band under the cameras (side layout), else at the
	// top right of the picture.
	band      rect
	hasBand   bool
	labelSize int // text scale
	textRight int // the right edge for the top-right box (left of a map column)
}

// Layouts offered for a number of cameras (the first is the default).
func layoutsFor(nCams int) []string {
	switch {
	case nCams <= 1:
		return []string{"single"}
	case nCams == 2:
		return []string{"grid", "stacked", "side", "pip"}
	default:
		return []string{"grid", "side", "bottom", "pip"}
	}
}

func validLayout(nCams int, layout string) string {
	for _, l := range layoutsFor(nCams) {
		if l == layout {
			return layout
		}
	}
	return layoutsFor(nCams)[0]
}

// planVideo lays out nCams cameras (main: index of the large one) and the map
// (mapMode "", "corner", "beside" or "right"); overlay: the date/time and speed are drawn in.
func planVideo(nCams, main int, layout, size, mapMode string, overlay bool) videoPlan {
	layout = validLayout(nCams, layout)
	if main < 0 || main >= nCams {
		main = 0
	}
	// In grids and stacks a corner map would cover a camera, and in picture in picture
	// the map is one of the small pictures: there it always gets its own tile.
	if mapMode == "corner" && (layout == "grid" || layout == "stacked" || layout == "pip") {
		mapMode = "beside"
	}
	right := mapMode == "right"
	beside := mapMode == "beside"
	// One camera with the map beside it: the camera large, the map on the right.
	if layout == "single" && beside {
		layout = "side"
	}
	var p videoPlan
	p.cams = make([]rect, nCams)
	p.insets = make([]bool, nCams)
	// The small tiles: the other cameras in order, then the map if beside.
	var small []int // camera index, or -1 for the map
	for i := 0; i < nCams; i++ {
		if i != main {
			small = append(small, i)
		}
	}
	if beside {
		small = append(small, -1)
	}
	place := func(i int, r rect) {
		if i < 0 {
			p.mapRect, p.hasMap = r, true
		} else {
			p.cams[i] = r
		}
	}
	mainRect := rect{0, 0, 1920, 1080}
	switch layout {
	case "single":
		p.W, p.H = 1920, 1080
		p.cams[0] = mainRect
	case "grid", "stacked":
		var order []int
		for i := 0; i < nCams; i++ {
			order = append(order, i)
		}
		if beside {
			order = append(order, -1)
		}
		g := baseLayout(len(order))
		if layout == "stacked" {
			g = gridLayout{1, len(order), 960, 540}
		}
		for k, i := range order {
			r := rect{(k % g.cols) * g.cw, (k / g.cols) * g.ch, g.cw, g.ch}
			if i < 0 && k == len(order)-1 {
				r.w = (g.cols - k%g.cols) * g.cw // the map fills the rest of its row
			}
			place(i, r)
		}
		p.W, p.H = g.cols*g.cw, g.rows*g.ch
		mainRect = rect{0, 0, p.W, p.H}

	case "side":
		p.W, p.H = 1920, 1080
		mainRect = rect{0, 0, 1440, 810}
		p.cams[main] = mainRect
		k := max(1, len(small))
		h := 810 / k &^ 1
		for n, i := range small {
			place(i, rect{1440, n * h, 480, h})
		}
		if overlay {
			p.band, p.hasBand = rect{0, 810, 1920, 270}, true
		} else {
			p.H = 810 // no band without the date/time and speed
		}
	case "bottom":
		p.W, p.H = 1920, 1440
		mainRect = rect{0, 0, 1920, 1080}
		p.cams[main] = mainRect
		k := max(1, len(small))
		w := 1920 / k &^ 1
		for n, i := range small {
			place(i, rect{n * w, 1080, w, 360})
		}
	case "pip":
		p.W, p.H = 1920, 1080
		p.cams[main] = mainRect
		const w, h, m, gap = 422, 238, 24, 16
		x := m
		for _, i := range small {
			r := rect{x, 1080 - h - m, w, h}
			if i < 0 {
				r.x = 1920 - w - m // the map at the right
			} else {
				x += w + gap
				p.insets[i] = true
			}
			place(i, r)
		}
		p.mapInset = p.hasMap
	}
	if mapMode == "corner" {
		w := even(float64(mainRect.w) * 0.28)
		h := even(float64(w) * 9 / 16)
		m := 24
		p.mapRect = rect{mainRect.x + mainRect.w - w - m, mainRect.y + mainRect.h - h - m, w, h}
		p.hasMap, p.mapInset = true, true
	}

	p.textRight = p.W
	if right { // the map as a column the full height, on the right of everything
		w := even(float64(p.H) * 8 / 9)
		p.mapRect, p.hasMap = rect{p.W, 0, w, p.H}, true
		p.W += w
	}
	// Scale for the chosen size.
	f := 1.0
	switch {
	case right: // 1920 wide; 1280 at 720p; full size 3840
		f = map[string]float64{"720": 1280, "full": 3840}[size]
		if f == 0 {
			f = 1920
		}
		f /= float64(p.W)
	case size == "720":
		f = 2.0 / 3
	case size == "full":
		switch layout {
		case "grid", "stacked":
			if g := len(p.cams) + boolInt(beside); g > 1 {
				cw := p.cams[0].w
				if p.W/cw > 2 {
					f = 1280 / float64(cw) // 3 columns: 3840 wide
				} else {
					f = 1920 / float64(cw)
				}
			}
		case "side":
			f = 1920.0 / 1440
		}
	}
	if f != 1 {
		sc := func(r rect) rect {
			x0, y0 := even(float64(r.x)*f), even(float64(r.y)*f)
			x1, y1 := even(float64(r.x+r.w)*f), even(float64(r.y+r.h)*f)
			return rect{x0, y0, x1 - x0, y1 - y0}
		}
		for i := range p.cams {
			p.cams[i] = sc(p.cams[i])
		}
		p.mapRect, p.band = sc(p.mapRect), sc(p.band)
		p.textRight = even(float64(p.textRight) * f)
		p.W, p.H = even(float64(p.W)*f), even(float64(p.H)*f)
	}
	p.labelSize = max(2, p.W/640)
	if p.hasBand {
		p.labelSize++ // a little larger than the usual top-right box, in the band
	}
	return p
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
