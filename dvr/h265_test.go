package dvr

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/dlfarl2/dvr-viewer/internal/testcard"
)

// bitWriter builds parameter sets for the tests.
type bitWriter struct {
	b []byte
	n int
}

func (w *bitWriter) bits(v uint, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		w.b[w.n/8] |= byte(v>>uint(i)&1) << uint(7-w.n%8)
		w.n++
	}
}

func (w *bitWriter) ue(v uint) {
	n := 0
	for (v+1)>>uint(n+1) != 0 {
		n++
	}
	w.bits(0, n)
	w.bits(v+1, n+1)
}

// h265TestSPS makes an SPS for a w x h picture (coded 8 lines taller and cropped) with
// layers temporal layers, sub of them with a profile and level of their own.
func h265TestSPS(w, h uint, layers, sub int) []byte {
	b := &bitWriter{}
	b.bits(0, 4)
	b.bits(uint(layers-1), 3)
	b.bits(0, 1)
	b.bits(0x21, 8) // high tier, Main
	b.bits(0x60000000, 32)
	b.bits(0, 48)
	b.bits(123, 8)
	for i := 0; i < layers-1; i++ {
		f := uint(0)
		if i < sub {
			f = 1
		}
		b.bits(f, 1)
		b.bits(f, 1)
	}
	if layers > 1 {
		b.bits(0, 2*(9-layers))
	}
	for i := 0; i < sub; i++ {
		b.bits(0x21, 8)
		b.bits(0, 40)
		b.bits(0, 40)
		b.bits(93, 8)
	}
	b.ue(0)
	b.ue(1)
	b.ue(w)
	b.ue(h + 8)
	b.bits(1, 1)
	b.ue(0)
	b.ue(0)
	b.ue(0)
	b.ue(4)
	b.ue(0)
	b.ue(0)
	b.bits(1, 1)
	out, zeros := []byte{0x42, 0x01}, 0
	for _, c := range b.b { // with emulation prevention, as recorded
		if zeros >= 2 && c <= 3 {
			out, zeros = append(out, 3), 0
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

func TestH265SPS(t *testing.T) {
	for _, layers := range []int{1, 2, 3, 7} {
		for sub := 0; sub < min(layers, 3); sub++ {
			v, err := h265SPS(h265TestSPS(1920, 1080, layers, sub))
			if err != nil || v.w != 1920 || v.h != 1080 || v.layers != layers || v.chroma != 1 {
				t.Errorf("%d layers, %d described: %+v, %v", layers, sub, v, err)
			}
			if len(v.general) != 12 || v.general[0] != 0x21 || v.general[11] != 123 {
				t.Errorf("%d layers: profile and level %x", layers, v.general)
			}
		}
	}
	if _, err := h265SPS([]byte{0x42, 1, 1}); err == nil {
		t.Error("a cut-off SPS was read")
	}
}

// appFunction returns the source of one top-level function of the viewer's app.js.
func appFunction(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile("web/app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := strings.ReplaceAll(string(src), "\r\n", "\n") // as Windows checks it out
	i := strings.Index(js, "function "+name+"(")
	if i < 0 {
		t.Fatalf("%s not found in app.js", name)
	}
	n := strings.Index(js[i:], "\n}\n")
	if n < 0 {
		t.Fatalf("the end of %s not found in app.js", name)
	}
	return js[i : i+n+3]
}

// The viewer's own size reader (app.js) agrees.
func TestH265SizeInViewer(t *testing.T) {
	node := needTool(t, "node")
	fn := appFunction(t, "h265Size")
	for _, layers := range []int{1, 3} {
		var nums []string
		for _, b := range h265TestSPS(1280, 720, layers, layers-1) {
			nums = append(nums, itoa(int(b)))
		}
		out, err := exec.Command(node, "-e", fn+"const z=h265Size(new Uint8Array(["+strings.Join(nums, ",")+"]));console.log(z.w,z.h,z.chroma)").CombinedOutput()
		if got := strings.TrimSpace(string(out)); err != nil || got != "1280 720 1" {
			t.Errorf("%d layers: %s %v", layers, got, err)
		}
	}
}

// The recorder can be set to any rate from 1 frame a second up. Whatever it is, the time
// the player gives the frames must stay within a frame's rounding of the real time.
func TestFrameTimesInViewer(t *testing.T) {
	node := needTool(t, "node")
	fn := appFunction(t, "feedVideo")
	js := fn + `
for (let fps = 1; fps <= 30; fps++) {
  const tr = { kfCounter: 0, frameDuration: Math.floor(1000 / fps) };
  let total = 0, worst = 0;
  const p = { fps, fed: 0, jm: { remuxController: { tracks: { video: tr } }, feed({ video }) { tr.kfCounter += video; total += video * tr.frameDuration; } } };
  for (let i = 0; tr.kfCounter < fps * 600; i++) { // 10 minutes, 1 to 3 frames at a time
    feedVideo(p, 1 + i % 3);
    worst = Math.max(worst, Math.abs(total - tr.kfCounter * 1000 / fps));
  }
  if (worst > 5) console.log(fps + ' fps is up to ' + worst.toFixed(1) + ' ms out');
}`
	out, err := exec.Command(node, "-e", js).CombinedOutput()
	if err != nil || len(out) > 0 {
		t.Errorf("%s %v", out, err)
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func openH265(t *testing.T) (*Card, testIDs) {
	t.Helper()
	return mustCard(t, testcard.NewH265()), testcard.Recs()
}

func TestH265Stream(t *testing.T) {
	c, ids := openH265(t)
	start, first := map[int]string{}, map[int][]byte{}
	err := c.Stream(ids.C, []int{0, 1}, 60, 1, func(time.Time, int) error { return nil },
		func(kind byte, cam int, b []byte) error {
			switch {
			case kind == 'S':
				start[cam] = string(b)
			case kind == 'V' && first[cam] == nil:
				first[cam] = append([]byte(nil), b...)
			}
			if len(first) == 2 {
				return errStop{}
			}
			return nil
		})
	if err != (errStop{}) {
		t.Fatal(err)
	}
	if !strings.HasSuffix(start[0], "|25|H.265") || !strings.HasSuffix(start[1], "|25|H.264") {
		t.Errorf("starts: %v", start)
	}
	if !bytes.HasPrefix(first[0], []byte{0, 0, 0, 1, 0x40, 1}) || !bytes.HasPrefix(first[1], []byte{0, 0, 0, 1, 0x67}) {
		t.Errorf("video doesn't start at a keyframe: %x %x", first[0][:8], first[1][:8])
	}
	f := c.VideoFacts()
	for _, cam := range f.Cameras {
		want := CameraFacts{Camera: cam.Camera, Width: 1920, Height: 1080, Codec: codecH265}
		if cam.Camera == 1 {
			want = CameraFacts{Camera: 1, Width: 1280, Height: 720, Codec: codecH264}
		}
		if cam != want {
			t.Errorf("facts %+v, want %+v", cam, want)
		}
	}
	if len(f.Cameras) != 4 {
		t.Errorf("%d cameras", len(f.Cameras))
	}
}

// An H.265 clip is copied as recorded into a file other programs read, across recordings.
func TestH265Export(t *testing.T) {
	c, ids := openH265(t)
	p := func(s string) time.Time { v, _ := time.Parse(timeLayout, s); return v }
	seg := []timeRange{{p(recAt(t, c, ids.B, 280, 0)), p(recAt(t, c, ids.C, 5, 0))}}
	path := t.TempDir() + "/clip.mov"
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.exportCameras(context.Background(), seg, []int{0}, sound{On: true, Cam: -1, Own: true}, map[int]io.WriteSeeker{0: f}, func(float64) {})
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Codec != codecH265 || res[0].Frames < 320 || res[0].Frames > 360 {
		t.Errorf("%+v", res[0])
	}
	b, _ := os.ReadFile(path)
	if !bytes.Contains(b, []byte("hvc1")) || !bytes.Contains(b, []byte("hvcC")) || bytes.Contains(b, []byte("avc1")) {
		t.Error("not marked as H.265")
	}
	probe := needTool(t, "ffprobe")
	out, err := exec.Command(probe, "-v", "error", "-select_streams", "v:0", "-show_entries",
		"stream=codec_name,codec_tag_string,width,height", "-of", "csv=p=0", path).CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "hevc,hvc1,1920,1080" {
		t.Errorf("ffprobe: %s %v", got, err)
	}
	if out, err := exec.Command(needTool(t, "ffmpeg"), "-v", "error", "-xerror", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("decoding: %v %s", err, out)
	}
}

// halfH265 is H.265 up to byte at and H.264 after it: the setting changed in between.
type halfH265 struct {
	DiskReader
	old DiskReader
	at  int64
}

func (h halfH265) ReadAt(p []byte, off int64) (int, error) {
	if off < h.at {
		return h.DiskReader.ReadAt(p, off)
	}
	return h.old.ReadAt(p, off)
}

func TestH265MixedExport(t *testing.T) {
	ids := testcard.Recs()
	at := int64(mustCard(t, testcard.New()).byID[ids.C].StartSector) * sectorSize
	c := mustCard(t, halfH265{testcard.NewH265(), testcard.New(), at})
	p := func(s string) time.Time { v, _ := time.Parse(timeLayout, s); return v }
	seg := []timeRange{{p(recAt(t, c, ids.B, 280, 0)), p(recAt(t, c, ids.C, 5, 0))}}
	f, err := os.Create(t.TempDir() + "/clip.mov")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := c.exportCameras(context.Background(), seg, []int{0}, sound{}, map[int]io.WriteSeeker{0: f}, func(float64) {}); err != errMixedCodecs {
		t.Errorf("mixed formats: %v", err)
	}
}
