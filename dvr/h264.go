package dvr

// Minimal H.264 (Annex B) helpers for export: split the byte stream into NAL units,
// group them into frames (access units), and read the picture size from the SPS.

import "errors"

const (
	nalSlice = 1
	nalIDR   = 5
	nalSEI   = 6
	nalSPS   = 7
	nalPPS   = 8
	nalAUD   = 9
)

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

// frameAssembler groups NAL units into frames.
type frameAssembler struct {
	cur      [][]byte
	hasSlice bool
}

type h264Frame struct {
	nals [][]byte
	key  bool
}

// add takes one NAL unit and returns a finished frame when this NAL starts a new one.
func (a *frameAssembler) add(nal []byte) *h264Frame {
	if len(nal) == 0 {
		return nil
	}
	t := nal[0] & 0x1f
	startsNew := false
	switch {
	case t == nalSlice || t == nalIDR:
		// first_mb_in_slice == 0 (ue(v) coded as a single '1' bit) means a new picture.
		if a.hasSlice && len(nal) > 1 && nal[1]&0x80 != 0 {
			startsNew = true
		}
	case t == nalSEI || t == nalSPS || t == nalPPS || t == nalAUD:
		startsNew = a.hasSlice
	}
	var done *h264Frame
	if startsNew {
		done = a.take()
	}
	a.cur = append(a.cur, nal)
	if t == nalSlice || t == nalIDR {
		a.hasSlice = true
	}
	return done
}

func (a *frameAssembler) take() *h264Frame {
	if !a.hasSlice {
		return nil
	}
	f := &h264Frame{nals: a.cur}
	for _, n := range a.cur {
		if n[0]&0x1f == nalIDR {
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
