package dvr

import "testing"

func TestGlyphsWellFormed(t *testing.T) {
	for r, g := range glyphs {
		for i, row := range g {
			if len(row) != 5 {
				t.Errorf("glyph %q row %d has %d columns", r, i, len(row))
			}
		}
	}
}
