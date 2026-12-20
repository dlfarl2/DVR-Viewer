package dvr

// Drawing for combined exports: a small built-in bitmap font for the time/speed box and the
// map's credit line, simple shapes, and writing frames as Motion-JPEG for ffmpeg.
// Standard library only.

import (
	"bufio"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"strings"
)

// 5x7 glyphs, one string per row, '#' = on.
var glyphs = map[rune][7]string{
	'0': {" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "},
	'1': {"  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "},
	'2': {" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"},
	'3': {"#####", "   # ", "  #  ", "   # ", "    #", "#   #", " ### "},
	'4': {"   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "},
	'5': {"#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "},
	'6': {"  ## ", " #   ", "#    ", "#### ", "#   #", "#   #", " ### "},
	'7': {"#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "},
	'8': {" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "},
	'9': {" ### ", "#   #", "#   #", " ####", "    #", "   # ", " ##  "},
	'-': {"     ", "     ", "     ", "#####", "     ", "     ", "     "},
	':': {"     ", " ##  ", " ##  ", "     ", " ##  ", " ##  ", "     "},
	'.': {"     ", "     ", "     ", "     ", "     ", " ##  ", " ##  "},
	'/': {"    #", "    #", "   # ", "  #  ", " #   ", "#    ", "#    "},
	'(': {"   # ", "  #  ", " #   ", " #   ", " #   ", "  #  ", "   # "},
	')': {" #   ", "  #  ", "   # ", "   # ", "   # ", "  #  ", " #   "},
	'a': {"     ", "     ", " ### ", "    #", " ####", "#   #", " ####"},
	'b': {"#    ", "#    ", "#### ", "#   #", "#   #", "#   #", "#### "},
	'c': {"     ", "     ", " ### ", "#    ", "#    ", "#   #", " ### "},
	'd': {"    #", "    #", " ####", "#   #", "#   #", "#   #", " ####"},
	'e': {"     ", "     ", " ### ", "#   #", "#####", "#    ", " ### "},
	'f': {"  ## ", " #  #", " #   ", "###  ", " #   ", " #   ", " #   "},
	'g': {"     ", " ####", "#   #", "#   #", " ####", "    #", " ### "},
	'h': {"#    ", "#    ", "# ## ", "##  #", "#   #", "#   #", "#   #"},
	'i': {"  #  ", "     ", " ##  ", "  #  ", "  #  ", "  #  ", " ### "},
	'k': {"#    ", "#    ", "#  # ", "# #  ", "##   ", "# #  ", "#  # "},
	'l': {" ##  ", "  #  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "},
	'm': {"     ", "     ", "## # ", "# # #", "# # #", "#   #", "#   #"},
	'n': {"     ", "     ", "# ## ", "##  #", "#   #", "#   #", "#   #"},
	'o': {"     ", "     ", " ### ", "#   #", "#   #", "#   #", " ### "},
	'p': {"     ", "     ", "#### ", "#   #", "#### ", "#    ", "#    "},
	'r': {"     ", "     ", "# ## ", "##  #", "#    ", "#    ", "#    "},
	's': {"     ", "     ", " ####", "#    ", " ### ", "    #", "#### "},
	't': {" #   ", " #   ", "###  ", " #   ", " #   ", " #  #", "  ## "},
	'u': {"     ", "     ", "#   #", "#   #", "#   #", "#  ##", " ## #"},
	'v': {"     ", "     ", "#   #", "#   #", "#   #", " # # ", "  #  "},
	'w': {"     ", "     ", "#   #", "#   #", "# # #", "# # #", " # # "},
	'y': {"     ", "     ", "#   #", "#   #", " ####", "    #", " ### "},
	'j': {"   # ", "     ", "  ## ", "   # ", "   # ", "#  # ", " ##  "},
	'q': {"     ", "     ", " ####", "#   #", " ####", "    #", "    #"},
	'x': {"     ", "     ", "#   #", " # # ", "  #  ", " # # ", "#   #"},
	'z': {"     ", "     ", "#####", "   # ", "  #  ", " #   ", "#####"},
	',': {"     ", "     ", "     ", "     ", " ##  ", " ##  ", "  #  "},
	'E': {"#####", "#    ", "#    ", "#### ", "#    ", "#    ", "#####"},
	'G': {" ### ", "#   #", "#    ", "# ###", "#   #", "#   #", " ####"},
	'N': {"#   #", "##  #", "# # #", "#  ##", "#   #", "#   #", "#   #"},
	'T': {"#####", "  #  ", "  #  ", "  #  ", "  #  ", "  #  ", "  #  "},
	'U': {"#   #", "#   #", "#   #", "#   #", "#   #", "#   #", " ### "},
	'M': {"#   #", "## ##", "# # #", "# # #", "#   #", "#   #", "#   #"},
	'O': {" ### ", "#   #", "#   #", "#   #", "#   #", "#   #", " ### "},
	'S': {" ####", "#    ", "#    ", " ### ", "    #", "    #", "#### "},
}

// textWidth returns the pixel width of s at the given scale.
func textWidth(s string, scale int) int {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	return n*6*scale - scale
}

// drawText draws s with its top-left corner at (x, y). Unknown characters are left blank.
func drawText(img *image.RGBA, x, y int, s string, scale int, c color.RGBA) {
	for _, r := range s {
		if g, ok := glyphs[r]; ok {
			for row, line := range g {
				for col, ch := range line {
					if ch != '#' || col >= 5 {
						continue
					}
					fillRect(img, x+col*scale, y+row*scale, scale, scale, c)
				}
			}
		}
		x += 6 * scale
	}
}

func fillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	draw.Draw(img, image.Rect(x, y, x+w, y+h).Intersect(img.Bounds()), &image.Uniform{c}, image.Point{}, draw.Over)
}

// fillCircle draws an antialiased-edge filled circle.
func fillCircle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	b := img.Bounds()
	for y := int(cy - r - 1); y <= int(cy+r+1); y++ {
		for x := int(cx - r - 1); x <= int(cx+r+1); x++ {
			if !image.Pt(x, y).In(b) {
				continue
			}
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			if a := r + 0.5 - d; a > 0 {
				blend(img, x, y, c, math.Min(1, a))
			}
		}
	}
}

func blend(img *image.RGBA, x, y int, c color.RGBA, a float64) {
	a *= float64(c.A) / 255
	o := img.PixOffset(x, y)
	p := img.Pix[o : o+4]
	p[0] = uint8(float64(p[0])*(1-a) + float64(c.R)*a)
	p[1] = uint8(float64(p[1])*(1-a) + float64(c.G)*a)
	p[2] = uint8(float64(p[2])*(1-a) + float64(c.B)*a)
	p[3] = 255
}

// drawLine draws a thick line with round ends by stamping circles along it.
func drawLine(img *image.RGBA, x0, y0, x1, y1, width float64, c color.RGBA) {
	d := math.Hypot(x1-x0, y1-y0)
	steps := int(d/(width/3)) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		fillCircle(img, x0+(x1-x0)*t, y0+(y1-y0)*t, width/2, c)
	}
}

// fillPolygon fills a polygon (even-odd rule).
func fillPolygon(img *image.RGBA, pts [][2]float64, c color.RGBA) {
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	for y := int(minY); y <= int(maxY); y++ {
		fy := float64(y) + 0.5
		var xs []float64
		for i := range pts {
			a, b := pts[i], pts[(i+1)%len(pts)]
			if (a[1] <= fy) != (b[1] <= fy) {
				xs = append(xs, a[0]+(fy-a[1])/(b[1]-a[1])*(b[0]-a[0]))
			}
		}
		for i := 0; i+1 < len(xs); i += 2 {
			x0, x1 := math.Min(xs[i], xs[i+1]), math.Max(xs[i], xs[i+1])
			for x := int(x0); x < int(math.Ceil(x1)); x++ {
				if image.Pt(x, y).In(img.Bounds()) {
					blend(img, x, y, c, 1)
				}
			}
		}
	}
}

// drawArrow draws the vehicle marker: a filled circle with an arrow pointing along heading.
func drawArrow(img *image.RGBA, cx, cy float64, heading int, scale float64) {
	fillCircle(img, cx, cy, 13*scale, color.RGBA{255, 255, 255, 255})
	fillCircle(img, cx, cy, 11*scale, color.RGBA{79, 156, 247, 255})
	rad := float64(heading) * math.Pi / 180
	rot := func(x, y float64) [2]float64 {
		return [2]float64{cx + (x*math.Cos(rad)-y*math.Sin(rad))*scale, cy + (x*math.Sin(rad)+y*math.Cos(rad))*scale}
	}
	fillPolygon(img, [][2]float64{rot(0, -8), rot(6, 7), rot(0, 4), rot(-6, 7)}, color.RGBA{255, 255, 255, 255})
}

// labelBox draws white text in a dark box; returns the image.
func labelBox(text string, scale int) *image.RGBA {
	pad := 3 * scale
	w, h := textWidth(text, scale)+2*pad, 7*scale+2*pad
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{0, 0, 0, 255}}, image.Point{}, draw.Src)
	drawText(img, pad, pad, text, scale, color.RGBA{240, 240, 240, 255})
	return img
}

// mjpegWriter writes JPEG frames back to back, which ffmpeg reads with -f mjpeg.
type mjpegWriter struct {
	w *bufio.Writer
}

func newMJPEG(w io.Writer) *mjpegWriter { return &mjpegWriter{w: bufio.NewWriterSize(w, 1<<20)} }

func (m *mjpegWriter) frame(img image.Image) error {
	return jpeg.Encode(m.w, img, &jpeg.Options{Quality: 85})
}

func (m *mjpegWriter) flush() error { return m.w.Flush() }

// cleanLabel keeps only characters the built-in font can draw.
func cleanLabel(s string) string {
	return strings.Map(func(r rune) rune {
		if _, ok := glyphs[r]; ok || r == ' ' {
			return r
		}
		return -1
	}, s)
}
