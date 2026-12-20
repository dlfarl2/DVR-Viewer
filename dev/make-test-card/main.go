// make-test-card writes a test DVR card from a partial card image folder (pieces copied off
// a real card plus dvr-manifest.txt). The pieces are packed together right after the card's
// header (which must stay at sector 20480000) and the recording list is corrected to the new
// positions, so the result fits on a 16 GB or larger card.
//
// Write to an image file (no special rights needed):
//
//	go run ./dev/make-test-card ~/dvr-sample ~/test-card.img
//
// Write to a spare SD card (ERASES IT; macOS shown):
//
//	diskutil list                      # find the spare card, e.g. /dev/disk6
//	diskutil unmountDisk /dev/disk6
//	sudo go run ./dev/make-test-card ~/dvr-sample /dev/rdisk6
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const (
	sectorSize   = 512
	headerSector = 20480000
	align        = 128 // keep pieces on 64 KiB boundaries
)

type piece struct {
	name     string
	path     string
	oldStart int64 // sector on the original card
	sectors  int64
	newStart int64
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: make-test-card <partial image folder> <output image file or SD card device>")
		os.Exit(2)
	}
	src, dst := os.Args[1], os.Args[2]
	if err := run(src, dst); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(src, dst string) error {
	pieces, err := readManifest(src)
	if err != nil {
		return err
	}
	// The piece holding the header stays put; everything after it is packed behind it.
	sort.Slice(pieces, func(i, j int) bool { return pieces[i].oldStart < pieces[j].oldStart })
	var hdr *piece
	next := int64(-1)
	for i := range pieces {
		p := &pieces[i]
		if p.oldStart <= headerSector && headerSector < p.oldStart+p.sectors {
			hdr = p
			p.newStart = p.oldStart
		} else if hdr == nil {
			return fmt.Errorf("%s starts before the header piece; only pieces after the header are supported", p.name)
		} else {
			p.newStart = next
		}
		next = (p.newStart + p.sectors + align - 1) / align * align
	}
	if hdr == nil {
		return errors.New("no piece contains the card header (sector 20480000)")
	}
	total := next
	fmt.Printf("Test card needs %.1f GB (%d sectors).\n", float64(total*sectorSize)/1e9, total)
	for _, p := range pieces {
		fmt.Printf("  %-16s card sector %10d -> %10d (%d MB)\n", p.name, p.oldStart, p.newStart, p.sectors*sectorSize>>20)
	}

	headerData, err := os.ReadFile(hdr.path)
	if err != nil {
		return err
	}
	moved, kept, err := patchTable(headerData, hdr, pieces)
	if err != nil {
		return err
	}
	fmt.Printf("Recording list: %d entries moved to their new place, %d left pointing at data that isn't included.\n", moved, kept)

	out, err := openOutput(dst, total)
	if err != nil {
		return err
	}
	defer out.Close()
	for _, p := range pieces {
		var r io.Reader
		if p.name == hdr.name {
			r = strings.NewReader(string(headerData))
		} else {
			f, err := os.Open(p.path)
			if err != nil {
				return err
			}
			defer f.Close()
			r = f
		}
		fmt.Printf("Writing %s...\n", p.name)
		if err := copyAt(out, r, p.newStart*sectorSize, p.sectors*sectorSize); err != nil {
			return fmt.Errorf("writing %s: %w", p.name, err)
		}
	}
	if f, ok := out.(*os.File); ok {
		f.Sync()
	}
	fmt.Println("Done. The test card holds the same recording list as the original card; recordings")
	fmt.Println("whose video was copied play, the rest show \"no data\".")
	return nil
}

func readManifest(dir string) ([]piece, error) {
	f, err := os.Open(filepath.Join(dir, "dvr-manifest.txt"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []piece
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		fl := strings.Fields(t)
		if len(fl) != 2 {
			return nil, fmt.Errorf("bad manifest line: %q", t)
		}
		sec, err := strconv.ParseInt(fl[1], 10, 64)
		if err != nil {
			return nil, err
		}
		p := filepath.Join(dir, fl[0])
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if st.Size()%sectorSize != 0 {
			return nil, fmt.Errorf("%s isn't a whole number of sectors", fl[0])
		}
		out = append(out, piece{name: fl[0], path: p, oldStart: sec, sectors: st.Size() / sectorSize})
	}
	return out, sc.Err()
}

// patchTable rewrites the start/end sectors of recordings that lie in moved pieces.
func patchTable(data []byte, hdr *piece, pieces []piece) (moved, kept int, err error) {
	at := func(sector int64) []byte {
		off := (sector - hdr.oldStart) * sectorSize
		if off < 0 || off+sectorSize > int64(len(data)) {
			return nil
		}
		return data[off:]
	}
	h := at(headerSector)
	if h == nil || string(h[:7]) != "Teswell" {
		return 0, 0, errors.New("the header piece doesn't contain a Teswell header")
	}
	var tableSector uint32
	var count int
	switch h[511] {
	case 1:
		tableSector, count = binary.LittleEndian.Uint32(h[36:]), int(binary.LittleEndian.Uint16(h[44:]))
	case 2:
		tableSector, count = binary.LittleEndian.Uint32(h[64:]), int(binary.LittleEndian.Uint16(h[80:]))
	default:
		return 0, 0, fmt.Errorf("unsupported storage mode %d", h[511])
	}
	table := at(int64(tableSector))
	if table == nil {
		return 0, 0, errors.New("the recording list isn't inside the header piece")
	}
	// The viewer tells the current pass's recordings from older ones by position: older
	// entries must start after every current one. Packing the pieces together changes the
	// positions, so current-pass entries whose data isn't included are pointed at the
	// header area (they show as "no data" either way).
	parked := uint32(headerSector + 1)
	for i := 0; (i+1)*32 <= len(table); i++ {
		e := table[i*32 : i*32+32]
		valid := e[6] >= 100 && e[7] >= 1 && e[7] <= 12 && e[8] >= 1 && e[8] <= 31
		if !valid {
			if i < count {
				continue
			}
			break // end of the previous pass's entries
		}
		start := int64(binary.LittleEndian.Uint32(e[12:]))
		end := int64(binary.LittleEndian.Uint32(e[16:]))
		p := containing(pieces, start)
		if p == nil {
			if i < count {
				binary.LittleEndian.PutUint32(e[12:], parked)
				binary.LittleEndian.PutUint32(e[16:], parked)
			}
			kept++
			continue
		}
		delta := p.newStart - p.oldStart
		binary.LittleEndian.PutUint32(e[12:], uint32(start+delta))
		if end != 0 {
			// Clamp to the copied data (pieces that were adjacent on the card stay adjacent)
			// so the viewer doesn't scan past it.
			if last := contiguousEnd(pieces, p); end > last {
				end = last
			}
			binary.LittleEndian.PutUint32(e[16:], uint32(end+delta))
		}
		moved++
	}
	return moved, kept, nil
}

// contiguousEnd returns the last original sector of the run of pieces starting at p that
// were adjacent on the card and are still adjacent on the test card.
func contiguousEnd(pieces []piece, p *piece) int64 {
	end := p.oldStart + p.sectors
	shift := p.newStart - p.oldStart
	for changed := true; changed; {
		changed = false
		for _, q := range pieces {
			if q.oldStart == end && q.newStart-q.oldStart == shift {
				end += q.sectors
				changed = true
			}
		}
	}
	return end - 1
}

func containing(pieces []piece, sector int64) *piece {
	for i := range pieces {
		p := &pieces[i]
		if sector >= p.oldStart && sector < p.oldStart+p.sectors {
			return p
		}
	}
	return nil
}

type writerAtCloser interface {
	io.WriterAt
	io.Closer
}

var rawDisk = regexp.MustCompile(`^/dev/(r?disk\d+|sd[a-z]+|mmcblk\d+)$`)

func openOutput(dst string, sectors int64) (writerAtCloser, error) {
	if !strings.HasPrefix(dst, "/dev/") {
		if _, err := os.Stat(dst); err == nil {
			return nil, fmt.Errorf("%s already exists; choose a new file name", dst)
		}
		f, err := os.Create(dst)
		if err != nil {
			return nil, err
		}
		return f, f.Truncate(sectors * sectorSize) // sparse: only the pieces take space
	}
	if !rawDisk.MatchString(dst) {
		return nil, fmt.Errorf("%s doesn't look like a whole SD card device", dst)
	}
	if err := checkRemovable(dst); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(dst, os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%w (run with sudo, and unmount the card first)", err)
	}
	size, _ := f.Seek(0, io.SeekEnd)
	if size > 0 && size < sectors*sectorSize {
		f.Close()
		return nil, fmt.Errorf("the card is too small: %.1f GB, needs %.1f GB", float64(size)/1e9, float64(sectors*sectorSize)/1e9)
	}
	fmt.Printf("\nThis ERASES the card at %s", dst)
	if size > 0 {
		fmt.Printf(" (%.1f GB)", float64(size)/1e9)
	}
	fmt.Printf(". Type the device name (%s) to continue: ", filepath.Base(dst))
	var answer string
	fmt.Scanln(&answer)
	if answer != filepath.Base(dst) {
		f.Close()
		return nil, errors.New("cancelled")
	}
	return f, nil
}

// checkRemovable refuses internal disks (macOS: asks diskutil).
func checkRemovable(dev string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	disk := strings.Replace(dev, "/dev/rdisk", "/dev/disk", 1)
	out, err := exec.Command("diskutil", "info", disk).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("couldn't check %s with diskutil: %s\nRun 'diskutil list external' to see which disk number the SD card has", disk, msg)
	}
	info := string(out)
	internal := regexp.MustCompile(`(?m)^\s*Device Location:\s*Internal`).MatchString(info) ||
		regexp.MustCompile(`(?m)^\s*Internal:\s*Yes`).MatchString(info)
	removable := regexp.MustCompile(`(?m)^\s*(Removable Media|Protocol):\s*(Removable|USB|Secure Digital)`).MatchString(info)
	if internal && !removable {
		return fmt.Errorf("%s is an internal disk; refusing to write to it", disk)
	}
	if regexp.MustCompile(`(?m)^\s*Mounted:\s*Yes`).MatchString(info) {
		return fmt.Errorf("%s is mounted; run 'diskutil unmountDisk %s' first", disk, disk)
	}
	return nil
}

func copyAt(w io.WriterAt, r io.Reader, off, n int64) error {
	buf := make([]byte, 4<<20)
	var done int64
	for done < n {
		k, err := io.ReadFull(r, buf[:min(int64(len(buf)), n-done)])
		if k > 0 {
			if _, werr := w.WriteAt(buf[:k], off+done); werr != nil {
				return werr
			}
			done += int64(k)
		}
		if err != nil {
			if done == n {
				return nil
			}
			return err
		}
	}
	return nil
}
