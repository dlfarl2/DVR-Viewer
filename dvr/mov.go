package dvr

// Minimal QuickTime (.mov) writer: one H.264 or H.265 video track (copied as recorded) and an
// optional 16-bit PCM mono audio track. The media data is written as it arrives and the
// index ("moov") is appended at the end, so memory use stays small for long clips.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"time"
)

const movTimescale = 1000 // movie timescale (ms)

type movChunk struct {
	offset  int64
	samples int
}

type sttsRun struct{ count, delta uint32 }

const frameUnits = 1000 // one frame's duration at timescale fps*1000

type movWriter struct {
	w   io.WriteSeeker
	pos int64

	// video
	fps        int
	vTimescale int
	codec      string
	vps        []byte // H.265 only
	sps, pps   []byte
	width      int
	height     int
	vSizes     []uint32
	vRuns      []sttsRun // frame durations, run-length encoded (stts)
	vDur       uint64    // total video duration in vTimescale units
	vOffsets   []int64
	vKeys      []uint32 // 1-based sample numbers

	// audio (16-bit PCM, 8 kHz mono, little-endian "sowt")
	audio     bool
	aRate     int
	aSamples  int
	aChunks   []movChunk
	created   time.Time
	mdatStart int64
}

func newMovWriter(w io.WriteSeeker, codec string, fps int, withAudio bool, created time.Time) (*movWriter, error) {
	m := &movWriter{w: w, codec: codec, fps: fps, vTimescale: fps * 1000, audio: withAudio, aRate: 8000, created: created}
	// ftyp
	ftyp := box("ftyp", cat([]byte("qt  "), u32(0x20050300), []byte("qt  ")))
	if err := m.write(ftyp); err != nil {
		return nil, err
	}
	// mdat with 64-bit size, patched in Close
	m.mdatStart = m.pos
	if err := m.write(cat(u32(1), []byte("mdat"), u64(0))); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *movWriter) write(b []byte) error {
	n, err := m.w.Write(b)
	m.pos += int64(n)
	return err
}

// WriteFrame stores one video frame. Parameter sets and AUD NAL units are kept for the header only.
func (m *movWriter) WriteFrame(f *videoFrame) error {
	var buf bytes.Buffer
	for _, n := range f.nals {
		switch kindOf(m.codec, n) {
		case kindVPS:
			if m.vps == nil {
				m.vps = n
			}
			continue
		case kindSPS:
			if m.sps == nil {
				m.sps = n
				if m.codec == codecH265 {
					if v, err := h265SPS(n); err == nil {
						m.width, m.height = v.w, v.h
					}
				} else if w, h, err := spsSize(n); err == nil {
					m.width, m.height = w, h
				}
			}
			continue
		case kindPPS:
			if m.pps == nil {
				m.pps = n
			}
			continue
		case kindAUD:
			continue
		}
		buf.Write(u32(uint32(len(n))))
		buf.Write(n)
	}
	if buf.Len() == 0 {
		return nil
	}
	m.vOffsets = append(m.vOffsets, m.pos)
	m.vSizes = append(m.vSizes, uint32(buf.Len()))
	m.addFrameDuration(frameUnits)
	if f.key {
		m.vKeys = append(m.vKeys, uint32(len(m.vSizes)))
	}
	return m.write(buf.Bytes())
}

// WriteAudio stores A-law bytes as 16-bit PCM.
func (m *movWriter) WriteAudio(alaw []byte) error {
	if !m.audio || len(alaw) == 0 {
		return nil
	}
	pcm := make([]byte, len(alaw)*2)
	for i, c := range alaw {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(alawToPCM[c]))
	}
	m.aChunks = append(m.aChunks, movChunk{offset: m.pos, samples: len(alaw)})
	m.aSamples += len(alaw)
	return m.write(pcm)
}

func (m *movWriter) Frames() int { return len(m.vSizes) }

func (m *movWriter) addFrameDuration(units uint32) {
	if n := len(m.vRuns); n > 0 && m.vRuns[n-1].delta == units {
		m.vRuns[n-1].count++
	} else {
		m.vRuns = append(m.vRuns, sttsRun{1, units})
	}
	m.vDur += uint64(units)
}

// ExtendLastFrame shows the last frame for extra seconds (used to keep picture and sound
// lined up where clips are joined).
func (m *movWriter) ExtendLastFrame(sec float64) {
	units := uint32(math.Round(sec * float64(m.vTimescale)))
	n := len(m.vRuns)
	if n == 0 || units == 0 {
		return
	}
	last := m.vRuns[n-1]
	if last.count == 1 {
		m.vRuns[n-1].delta += units
	} else {
		m.vRuns[n-1].count--
		m.vRuns = append(m.vRuns, sttsRun{1, last.delta + units})
	}
	m.vDur += uint64(units)
}

// VideoSeconds and AudioSeconds return the durations written so far.
func (m *movWriter) VideoSeconds() float64 { return float64(m.vDur) / float64(m.vTimescale) }
func (m *movWriter) AudioSeconds() float64 { return float64(m.aSamples) / float64(m.aRate) }

// WriteSilence adds sec seconds of silence to the audio track.
func (m *movWriter) WriteSilence(sec float64) error {
	n := int(math.Round(sec * float64(m.aRate)))
	if !m.audio || n <= 0 {
		return nil
	}
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = 0xD5 // A-law zero
	}
	return m.WriteAudio(buf)
}

// AlignAV pads whichever of picture or sound is shorter so both end together.
func (m *movWriter) AlignAV() error {
	if !m.audio || len(m.vSizes) == 0 {
		return nil
	}
	d := m.AudioSeconds() - m.VideoSeconds()
	if d > 0 {
		m.ExtendLastFrame(d)
		return nil
	}
	return m.WriteSilence(-d)
}

// Close writes the index. The writer must have received at least one frame.
func (m *movWriter) Close() error {
	if len(m.vSizes) == 0 || m.sps == nil || m.pps == nil || (m.codec == codecH265 && m.vps == nil) {
		return errors.New("no video frames in the selected range")
	}
	end := m.pos
	if _, err := m.w.Seek(m.mdatStart+8, io.SeekStart); err != nil {
		return err
	}
	if _, err := m.w.Write(u64(uint64(end - m.mdatStart))); err != nil {
		return err
	}
	if _, err := m.w.Seek(end, io.SeekStart); err != nil {
		return err
	}
	return m.write(m.moov())
}

func (m *movWriter) moov() []byte {
	vDurMedia := m.vDur
	vDurMovie := vDurMedia * movTimescale / uint64(m.vTimescale)
	aDurMovie := uint64(m.aSamples) * movTimescale / uint64(m.aRate)
	movieDur := vDurMovie
	if m.audio && m.aSamples > 0 && aDurMovie > movieDur {
		movieDur = aDurMovie
	}
	ts := macTime(m.created)

	nextTrack := uint32(2)
	tracks := [][]byte{m.videoTrak(1, ts, vDurMedia, vDurMovie)}
	if m.audio && m.aSamples > 0 {
		tracks = append(tracks, m.audioTrak(2, ts, aDurMovie))
		nextTrack = 3
	}
	mvhd := fullBox("mvhd", 0, 0, cat(
		u32(ts), u32(ts), u32(movTimescale), u32(uint32(movieDur)),
		u32(0x00010000), u16(0x0100), make([]byte, 10), matrix(),
		make([]byte, 24), u32(nextTrack)))
	return box("moov", cat(append([][]byte{mvhd}, tracks...)...))
}

func (m *movWriter) videoTrak(id, ts uint32, mediaDur, movieDur uint64) []byte {
	tkhd := fullBox("tkhd", 0, 0x0f, cat(u32(ts), u32(ts), u32(id), u32(0), u32(uint32(movieDur)),
		make([]byte, 8), u16(0), u16(0), u16(0), u16(0), matrix(),
		u32(uint32(m.width)<<16), u32(uint32(m.height)<<16)))
	mdhd := fullBox("mdhd", 0, 0, cat(u32(ts), u32(ts), u32(uint32(m.vTimescale)), u32(uint32(mediaDur)), u16(0x55c4), u16(0)))
	hdlr := fullBox("hdlr", 0, 0, cat([]byte("mhlr"), []byte("vide"), make([]byte, 12), pstr("VideoHandler")))

	entry, conf := "avc1", []byte(nil)
	if m.codec == codecH265 {
		entry, conf = "hvc1", box("hvcC", m.hvcC())
	} else {
		conf = box("avcC", cat([]byte{1, m.sps[1], m.sps[2], m.sps[3], 0xff, 0xe1},
			u16(uint16(len(m.sps))), m.sps, []byte{1}, u16(uint16(len(m.pps))), m.pps))
	}
	name := make([]byte, 32)
	copy(name[1:], m.codec)
	name[0] = byte(len(m.codec))
	video := box(entry, cat(make([]byte, 6), u16(1), make([]byte, 16),
		u16(uint16(m.width)), u16(uint16(m.height)), u32(0x00480000), u32(0x00480000), u32(0), u16(1),
		name, u16(0x18), u16(0xffff), conf))
	stsd := fullBox("stsd", 0, 0, cat(u32(1), video))
	sttsBody := u32(uint32(len(m.vRuns)))
	for _, r := range m.vRuns {
		sttsBody = append(sttsBody, cat(u32(r.count), u32(r.delta))...)
	}
	stts := fullBox("stts", 0, 0, sttsBody)
	stssBody := u32(uint32(len(m.vKeys)))
	for _, k := range m.vKeys {
		stssBody = append(stssBody, u32(k)...)
	}
	stss := fullBox("stss", 0, 0, stssBody)
	stsc := fullBox("stsc", 0, 0, cat(u32(1), u32(1), u32(1), u32(1))) // one frame per chunk
	stszBody := cat(u32(0), u32(uint32(len(m.vSizes))))
	for _, s := range m.vSizes {
		stszBody = append(stszBody, u32(s)...)
	}
	stsz := fullBox("stsz", 0, 0, stszBody)
	stco := chunkOffsets(m.vOffsets)
	stbl := box("stbl", cat(stsd, stts, stss, stsc, stsz, stco))
	vmhd := fullBox("vmhd", 0, 1, make([]byte, 8))
	minf := box("minf", cat(vmhd, dataHandler(), dinf(), stbl))
	mdia := box("mdia", cat(mdhd, hdlr, minf))
	return box("trak", cat(tkhd, mdia))
}

// hvcC is the H.265 decoder configuration (ISO/IEC 14496-15): the profile, tier and level,
// and the parameter sets.
func (m *movWriter) hvcC() []byte {
	v, _ := h265SPS(m.sps)
	if len(v.general) != 12 {
		v.general = make([]byte, 12)
	}
	set := func(kind byte, nal []byte) []byte {
		return cat([]byte{0x80 | kind}, u16(1), u16(uint16(len(nal))), nal)
	}
	return cat([]byte{1}, v.general, u16(0xf000), []byte{0xfc, 0xfc | byte(v.chroma),
		0xf8 | byte(v.lumaBits), 0xf8 | byte(v.chBits)}, u16(0),
		[]byte{byte(v.layers)<<3 | v.nested<<2 | 3, 3}, // 4-byte lengths; three kinds of set
		set(32, m.vps), set(33, m.sps), set(34, m.pps))
}

func (m *movWriter) audioTrak(id, ts uint32, movieDur uint64) []byte {
	tkhd := fullBox("tkhd", 0, 0x0f, cat(u32(ts), u32(ts), u32(id), u32(0), u32(uint32(movieDur)),
		make([]byte, 8), u16(0), u16(1), u16(0x0100), u16(0), matrix(), u32(0), u32(0)))
	mdhd := fullBox("mdhd", 0, 0, cat(u32(ts), u32(ts), u32(uint32(m.aRate)), u32(uint32(m.aSamples)), u16(0x55c4), u16(0)))
	hdlr := fullBox("hdlr", 0, 0, cat([]byte("mhlr"), []byte("soun"), make([]byte, 12), pstr("SoundHandler")))
	sowt := box("sowt", cat(make([]byte, 6), u16(1),
		u16(0), u16(0), u32(0), // version, revision, vendor
		u16(1), u16(16), u16(0), u16(0), u32(uint32(m.aRate)<<16)))
	stsd := fullBox("stsd", 0, 0, cat(u32(1), sowt))
	stts := fullBox("stts", 0, 0, cat(u32(1), u32(uint32(m.aSamples)), u32(1)))
	// stsc: runs of chunks with the same number of samples
	var runs []byte
	nRuns := uint32(0)
	for i, c := range m.aChunks {
		if i == 0 || c.samples != m.aChunks[i-1].samples {
			runs = append(runs, cat(u32(uint32(i+1)), u32(uint32(c.samples)), u32(1))...)
			nRuns++
		}
	}
	stsc := fullBox("stsc", 0, 0, cat(u32(nRuns), runs))
	stsz := fullBox("stsz", 0, 0, cat(u32(2), u32(uint32(m.aSamples))))
	offs := make([]int64, len(m.aChunks))
	for i, c := range m.aChunks {
		offs[i] = c.offset
	}
	stbl := box("stbl", cat(stsd, stts, stsc, stsz, chunkOffsets(offs)))
	smhd := fullBox("smhd", 0, 0, make([]byte, 4))
	minf := box("minf", cat(smhd, dataHandler(), dinf(), stbl))
	mdia := box("mdia", cat(mdhd, hdlr, minf))
	return box("trak", cat(tkhd, mdia))
}

func chunkOffsets(offs []int64) []byte {
	big := len(offs) > 0 && offs[len(offs)-1] > 0xffffffff
	body := u32(uint32(len(offs)))
	for _, o := range offs {
		if big {
			body = append(body, u64(uint64(o))...)
		} else {
			body = append(body, u32(uint32(o))...)
		}
	}
	if big {
		return fullBox("co64", 0, 0, body)
	}
	return fullBox("stco", 0, 0, body)
}

func dataHandler() []byte {
	return fullBox("hdlr", 0, 0, cat([]byte("dhlr"), []byte("alis"), make([]byte, 12), pstr("DataHandler")))
}

func dinf() []byte {
	alis := fullBox("alis", 0, 1, nil) // data is in this file
	return box("dinf", fullBox("dref", 0, 0, cat(u32(1), alis)))
}

func matrix() []byte {
	return cat(u32(0x00010000), u32(0), u32(0), u32(0), u32(0x00010000), u32(0), u32(0), u32(0), u32(0x40000000))
}

func macTime(t time.Time) uint32 {
	return uint32(t.Unix() + 2082844800) // seconds since 1904-01-01
}

func pstr(s string) []byte { return append([]byte{byte(len(s))}, s...) }

func box(typ string, body []byte) []byte {
	return cat(u32(uint32(8+len(body))), []byte(typ), body)
}

func fullBox(typ string, version byte, flags uint32, body []byte) []byte {
	return box(typ, cat([]byte{version, byte(flags >> 16), byte(flags >> 8), byte(flags)}, body))
}

func cat(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func u16(v uint16) []byte { return binary.BigEndian.AppendUint16(nil, v) }
func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }
func u64(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

// G.711 A-law to 16-bit linear PCM.
var alawToPCM = func() [256]int16 {
	var t [256]int16
	for i := 0; i < 256; i++ {
		a := i ^ 0x55
		v := (a & 0x0f) << 4
		seg := (a & 0x70) >> 4
		switch seg {
		case 0:
			v += 8
		case 1:
			v += 0x108
		default:
			v = (v + 0x108) << (seg - 1)
		}
		if a&0x80 == 0 {
			v = -v
		}
		t[i] = int16(v)
	}
	return t
}()
