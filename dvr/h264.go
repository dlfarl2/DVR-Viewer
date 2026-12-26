package dvr

// Minimal H.264 and H.265 (Annex B) helpers for export: split the byte stream into NAL
// units, group them into frames (access units), and read the picture size from the SPS.

import "errors"

// nalSplitter turns a stream of Annex B bytes (fed in arbitrary chunks) into NAL units.
type nalSplitter struct {
	buf []byte
}

// feed appends data and returns the complete NAL units found so far (without start codes).
func (s *nalSplitter) feed(data []byte) [][]byte {
	s.buf = append(s.buf, data...)
	var out [][]byte
	start := -1 // index of current NAL payload start
	i := 0
	for i+2 < len(s.buf) {
		if s.buf[i] == 0 && s.buf[i+1] == 0 && s.buf[i+2] == 1 {
			if start >= 0 {
				end := i
				if end > start && s.buf[end-1] == 0 { // 4-byte start code
					end--
				}
				out = append(out, trimNAL(s.buf[start:end]))
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start < 0 {
		// No start code yet: keep only a small tail in case one is split across feeds.
		if len(s.buf) > 3 {
			s.buf = append([]byte(nil), s.buf[len(s.buf)-3:]...)
		}
		return out
	}
	// Keep the unfinished NAL (with a start code in front) for the next feed.
	rest := append([]byte{0, 0, 1}, s.buf[start:]...)
	s.buf = rest
	return out
}

// flush returns the final NAL unit.
func (s *nalSplitter) flush() []byte {
	if len(s.buf) > 3 && s.buf[0] == 0 && s.buf[1] == 0 && s.buf[2] == 1 {
		n := trimNAL(s.buf[3:])
		s.buf = nil
		return n
	}
	s.buf = nil
	return nil
}

func trimNAL(b []byte) []byte {
	for len(b) > 0 && b[len(b)-1] == 0 { // trailing_zero_8bits / padding
		b = b[:len(b)-1]
	}
	return append([]byte(nil), b...)
}

// nalKind is what a NAL unit is, in either format.
type nalKind int

const (
	kindOther nalKind = iota
	kindSlice
	kindKey // a slice of a keyframe
	kindVPS // H.265 only
	kindSPS
	kindPPS
	kindAUD
	kindSEI // before a picture (H.265's other kind, after one, is kindOther)
)

func kindOf(codec string, nal []byte) nalKind {
	if len(nal) == 0 {
		return kindOther
	}
	if codec == codecH265 {
		switch t := nal[0] >> 1 & 0x3f; {
		case t >= 16 && t <= 21: // BLA, IDR, CRA
			return kindKey
		case t < 16:
			return kindSlice
		case t == 32:
			return kindVPS
		case t == 33:
			return kindSPS
		case t == 34:
			return kindPPS
		case t == 35:
			return kindAUD
		case t == 39:
			return kindSEI
		}
		return kindOther
	}
	switch nal[0] & 0x1f {
	case 1:
		return kindSlice
	case 5:
		return kindKey
	case 6:
		return kindSEI
	case 7:
		return kindSPS
	case 8:
		return kindPPS
	case 9:
		return kindAUD
	}
	return kindOther
}

// firstSlice: a slice NAL unit starts a new picture. H.264: first_mb_in_slice is 0 (coded
// as a single 1 bit); H.265: first_slice_segment_in_pic_flag, after the 2-byte header.
func firstSlice(codec string, nal []byte) bool {
	at := 1
	if codec == codecH265 {
		at = 2
	}
	return len(nal) > at && nal[at]&0x80 != 0
}

// frameAssembler groups NAL units into frames.
type frameAssembler struct {
	codec    string
	cur      [][]byte
	hasSlice bool
}

type videoFrame struct {
	nals [][]byte
	key  bool
}

// add takes one NAL unit and returns a finished frame when this NAL starts a new one.
func (a *frameAssembler) add(nal []byte) *videoFrame {
	if len(nal) == 0 {
		return nil
	}
	k := kindOf(a.codec, nal)
	slice := k == kindSlice || k == kindKey
	var done *videoFrame
	if a.hasSlice && ((slice && firstSlice(a.codec, nal)) || (!slice && k != kindOther)) {
		done = a.take()
	}
	a.cur = append(a.cur, nal)
	a.hasSlice = a.hasSlice || slice
	return done
}

func (a *frameAssembler) take() *videoFrame {
	if !a.hasSlice {
		return nil
	}
	f := &videoFrame{nals: a.cur}
	for _, n := range a.cur {
		if kindOf(a.codec, n) == kindKey {
			f.key = true
		}
	}
	a.cur, a.hasSlice = nil, false
	return f
}

// --- SPS parsing (just enough for the picture size) ---

type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) bit() (uint, error) {
	if r.pos >= len(r.b)*8 {
		return 0, errors.New("sps: out of data")
	}
	v := (r.b[r.pos/8] >> (7 - uint(r.pos%8))) & 1
	r.pos++
	return uint(v), nil
}

func (r *bitReader) bits(n int) (uint, error) {
	var v uint
	for i := 0; i < n; i++ {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		v = v<<1 | b
	}
	return v, nil
}

func (r *bitReader) ue() (uint, error) {
	zeros := 0
	for {
		b, err := r.bit()
		if err != nil {
			return 0, err
		}
		if b == 1 {
			break
		}
		zeros++
		if zeros > 31 {
			return 0, errors.New("sps: bad exp-golomb")
		}
	}
	v, err := r.bits(zeros)
	return (1 << zeros) - 1 + v, err
}

func (r *bitReader) se() (int, error) {
	v, err := r.ue()
	if v&1 == 1 {
		return int((v + 1) / 2), err
	}
	return -int(v / 2), err
}

func unescapeRBSP(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// spsSize returns the display width and height coded in an SPS NAL unit.
func spsSize(sps []byte) (w, h int, err error) {
	if len(sps) < 4 {
		return 0, 0, errors.New("sps too short")
	}
	r := &bitReader{b: unescapeRBSP(sps[1:])}
	profile, _ := r.bits(8)
	r.bits(16) // constraint flags + level
	r.ue()     // seq_parameter_set_id
	chroma := uint(1)
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chroma, _ = r.ue()
		if chroma == 3 {
			r.bit() // separate_colour_plane_flag
		}
		r.ue()                       // bit_depth_luma_minus8
		r.ue()                       // bit_depth_chroma_minus8
		r.bit()                      // qpprime_y_zero_transform_bypass_flag
		if f, _ := r.bit(); f == 1 { // seq_scaling_matrix_present_flag
			n := 8
			if chroma == 3 {
				n = 12
			}
			for i := 0; i < n; i++ {
				if p, _ := r.bit(); p == 1 {
					size := 16
					if i >= 6 {
						size = 64
					}
					last, next := 8, 8
					for j := 0; j < size; j++ {
						if next != 0 {
							d, _ := r.se()
							next = (last + d + 256) % 256
						}
						if next != 0 {
							last = next
						}
					}
				}
			}
		}
	}
	r.ue() // log2_max_frame_num_minus4
	pocType, _ := r.ue()
	switch pocType {
	case 0:
		r.ue()
	case 1:
		r.bit()
		r.se()
		r.se()
		n, _ := r.ue()
		for i := uint(0); i < n; i++ {
			r.se()
		}
	}
	r.ue()  // max_num_ref_frames
	r.bit() // gaps_in_frame_num_value_allowed_flag
	wMbs, _ := r.ue()
	hMap, _ := r.ue()
	frameMbsOnly, _ := r.bit()
	if frameMbsOnly == 0 {
		r.bit() // mb_adaptive_frame_field_flag
	}
	r.bit() // direct_8x8_inference_flag
	var cl, cr, ct, cb uint
	crop, err := r.bit()
	if err != nil {
		return 0, 0, err
	}
	if crop == 1 {
		cl, _ = r.ue()
		cr, _ = r.ue()
		ct, _ = r.ue()
		cb, err = r.ue()
		if err != nil {
			return 0, 0, err
		}
	}
	cropX, cropY := uint(1), 2-frameMbsOnly
	if chroma == 1 || chroma == 2 {
		cropX = 2
	}
	if chroma == 1 {
		cropY *= 2
	}
	w = int((wMbs+1)*16 - (cl+cr)*cropX)
	h = int((2-frameMbsOnly)*(hMap+1)*16 - (ct+cb)*cropY)
	if w <= 0 || h <= 0 {
		return 0, 0, errors.New("sps: bad size")
	}
	return w, h, nil
}

// h265Info is what an H.265 SPS says that a file's header needs.
type h265Info struct {
	w, h             int
	general          []byte // general profile, tier and level: 12 bytes
	layers           int    // temporal layers
	nested           byte
	chroma           uint
	lumaBits, chBits uint // bit depths, less 8
}

// h265SPS reads an H.265 SPS NAL unit. The recorder's describe three temporal layers, whose
// flags come between the profile and the picture size.
func h265SPS(sps []byte) (h265Info, error) {
	var v h265Info
	if len(sps) < 16 {
		return v, errors.New("sps too short")
	}
	b := unescapeRBSP(sps[2:])
	if len(b) < 14 {
		return v, errors.New("sps too short")
	}
	r := &bitReader{b: b}
	r.bits(4) // VPS id
	sub, _ := r.bits(3)
	nested, _ := r.bit()
	v.layers, v.nested = int(sub)+1, byte(nested)
	v.general = append([]byte(nil), b[1:13]...)
	r.pos += 96
	var skip int
	for i := uint(0); i < sub; i++ {
		if p, _ := r.bit(); p == 1 {
			skip += 88
		}
		if l, _ := r.bit(); l == 1 {
			skip += 8
		}
	}
	if sub > 0 {
		r.pos += 2 * int(8-sub)
	}
	r.pos += skip
	r.ue() // SPS id
	v.chroma, _ = r.ue()
	if v.chroma == 3 {
		r.bit()
	}
	w, _ := r.ue()
	h, _ := r.ue()
	if crop, _ := r.bit(); crop == 1 {
		x, y := uint(1), uint(1)
		if v.chroma == 1 || v.chroma == 2 {
			x = 2
		}
		if v.chroma == 1 {
			y = 2
		}
		cl, _ := r.ue()
		cr, _ := r.ue()
		ct, _ := r.ue()
		cb, _ := r.ue()
		w, h = w-x*(cl+cr), h-y*(ct+cb)
	}
	v.lumaBits, _ = r.ue()
	var err error
	v.chBits, err = r.ue()
	v.w, v.h = int(w), int(h)
	if err != nil {
		return v, err
	}
	if v.w <= 0 || v.h <= 0 || v.w > 16384 || v.h > 16384 || v.chroma > 3 || v.lumaBits > 8 || v.chBits > 8 {
		return v, errors.New("sps: bad size")
	}
	return v, nil
}

// pictureSize gives the size from the SPS in a keyframe's data (Annex B, from its first
// start code), or 0, 0.
func pictureSize(codec string, data []byte) (w, h int) {
	var sp nalSplitter
	nals := sp.feed(data[:min(len(data), 4096)])
	for _, n := range append(nals, sp.flush()) {
		if kindOf(codec, n) != kindSPS {
			continue
		}
		if codec == codecH265 {
			v, err := h265SPS(n)
			if err != nil {
				return 0, 0
			}
			return v.w, v.h
		}
		w, h, _ = spsSize(n)
		return w, h
	}
	return 0, 0
}
