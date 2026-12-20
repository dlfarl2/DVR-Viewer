// updateinfo writes the signed update information for a release (see dvr/update.go) and
// SHA256SUMS.txt. Used by the release workflow:
//
//	go run ./release/updateinfo -version 0.1.0-beta.1 -assets DIR -base URL \
//	    -key update-signing.pem -out SITE/updates [-notes FILE]
//
// DIR holds the release files under their published names. testing.json is replaced when
// this version is newer than the one it names; stable.json too, for releases.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dlfarl2/dvr-viewer/dvr"
)

func main() {
	version := flag.String("version", "", "version being released")
	assets := flag.String("assets", "", "folder with the release files")
	base := flag.String("base", "", "download address of the release files")
	keyFile := flag.String("key", "", "Ed25519 private key (PEM)")
	out := flag.String("out", "", "folder for stable.json / testing.json")
	notesFile := flag.String("notes", "", "release notes (text)")
	page := flag.String("page", "", "release page")
	flag.Parse()
	if *version == "" || *assets == "" || *base == "" || *keyFile == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if dvr.CompareVersions(*version, "0.0.0") <= 0 {
		log.Fatalf("not a release version: %q", *version)
	}

	v := *version
	kinds := map[string]string{
		"mac":         "DVR-Viewer-" + v + "-mac.dmg",
		"windows":     "DVR-Viewer-" + v + "-windows-setup.exe",
		"deb-amd64":   "dvr-viewer_" + v + "_amd64.deb",
		"deb-arm64":   "dvr-viewer_" + v + "_arm64.deb",
		"rpm-x86_64":  "dvr-viewer-" + v + ".x86_64.rpm",
		"rpm-aarch64": "dvr-viewer-" + v + ".aarch64.rpm",
		"android":     "DVR-Viewer-" + v + "-android.apk",
	}
	type file struct {
		URL    string `json:"url"`
		SHA256 string `json:"sha256"`
		Size   int64  `json:"size"`
	}
	files := map[string]file{}
	for kind, name := range kinds {
		sum, size, err := hashFile(filepath.Join(*assets, name))
		if err != nil {
			log.Printf("no %s file (%s)", kind, name)
			continue
		}
		files[kind] = file{URL: strings.TrimSuffix(*base, "/") + "/" + name, SHA256: sum, Size: size}
	}
	if len(files) == 0 {
		log.Fatal("no release files found")
	}

	// SHA256SUMS.txt for everything in the folder.
	entries, _ := os.ReadDir(*assets)
	var sums []string
	for _, e := range entries {
		if e.IsDir() || e.Name() == "SHA256SUMS.txt" {
			continue
		}
		sum, _, err := hashFile(filepath.Join(*assets, e.Name()))
		if err != nil {
			log.Fatal(err)
		}
		sums = append(sums, sum+"  "+e.Name())
	}
	sort.Strings(sums)
	if err := os.WriteFile(filepath.Join(*assets, "SHA256SUMS.txt"), []byte(strings.Join(sums, "\n")+"\n"), 0o644); err != nil {
		log.Fatal(err)
	}

	notes := ""
	if *notesFile != "" {
		b, err := os.ReadFile(*notesFile)
		if err != nil {
			log.Fatal(err)
		}
		notes = strings.TrimSpace(string(b))
	}
	payload, err := json.MarshalIndent(map[string]any{
		"version": v, "date": time.Now().UTC().Format("2006-01-02"), "notes": notes, "page": *page, "files": files,
	}, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	key := readKey(*keyFile)
	signed, _ := json.MarshalIndent(map[string]string{
		"payload":   base64.StdEncoding.EncodeToString(payload),
		"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(key, payload)),
	}, "", "  ")

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	channels := []string{"testing"}
	if !dvr.IsTestVersion(v) {
		channels = append(channels, "stable")
	}
	for _, ch := range channels {
		path := filepath.Join(*out, ch+".json")
		if cur := currentVersion(path); cur != "" && dvr.CompareVersions(v, cur) <= 0 {
			log.Printf("%s stays at %s (newer than or equal to %s)", ch, cur, v)
			continue
		}
		if err := os.WriteFile(path, append(signed, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s.json -> %s\n", ch, v)
	}
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func readKey(path string) ed25519.PrivateKey {
	b, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		log.Fatal("key file isn't PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		log.Fatal(err)
	}
	ek, ok := k.(ed25519.PrivateKey)
	if !ok {
		log.Fatal("key isn't Ed25519")
	}
	return ek
}

// currentVersion is the version a channel file names now ("" if none).
func currentVersion(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var env struct{ Payload string }
	if json.Unmarshal(b, &env) != nil {
		return ""
	}
	p, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		return ""
	}
	var info struct{ Version string }
	json.Unmarshal(p, &info)
	return info.Version
}
