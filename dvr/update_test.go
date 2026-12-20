package dvr

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	order := []string{"dev", "1.1.9", "1.2.0-alpha", "1.2.0-alpha.1", "1.2.0-alpha.2", "1.2.0-alpha.10",
		"1.2.0-beta.1", "1.2.0-rc.1", "1.2.0", "1.2.1", "1.10.0", "2.0.0-alpha.1"}
	for i := range order {
		for j := range order {
			want := sign(i - j)
			if i != j && order[i] == "dev" {
				want = -1
			}
			if got := compareVersions(order[i], order[j]); got != want {
				t.Errorf("compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
	if !IsTestVersion("1.2.0-beta.1") || IsTestVersion("1.2.0") || !IsTestVersion("dev") {
		t.Error("IsTestVersion")
	}
}

func TestUpdateCheckAndInstall(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	file := []byte("new DVR Viewer")
	sum := sha256.Sum256(file)
	var srvURL string
	sign := func(info updateInfo, key ed25519.PrivateKey) []byte {
		p, _ := json.Marshal(info)
		b, _ := json.Marshal(map[string]string{"payload": base64.StdEncoding.EncodeToString(p),
			"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(key, p))})
		return b
	}
	_, otherKey, _ := ed25519.GenerateKey(rand.Reader)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := updateInfo{Version: "9.0.0-beta.1", Page: "https://example.org/r",
			Files: map[string]updateFile{"mac": {URL: srvURL + "/f/DVR.dmg", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(file))},
				"windows": {URL: srvURL + "/f/bad.exe", SHA256: hex.EncodeToString(sum[:]), Size: 3}}}
		switch r.URL.Path {
		case "/u/testing.json":
			w.Write(sign(info, priv))
		case "/u/stable.json": // signed with the wrong key
			w.Write(sign(info, otherKey))
		case "/f/DVR.dmg":
			w.Write(file)
		case "/f/bad.exe":
			w.Write([]byte("tampered"))
		}
	}))
	defer srv.Close()
	srvURL = srv.URL
	updateClient, downloadClient = srv.Client(), srv.Client()
	oldURL := UpdateURL
	UpdateURL = srv.URL + "/u"
	defer func() { UpdateURL = oldURL }()

	if _, err := fetchUpdateInfo("stable"); err == nil || !strings.Contains(err.Error(), "signed") {
		t.Fatalf("wrong key accepted: %v", err)
	}
	// Verify with the test key instead of the built-in one.
	beta := func() *updateInfo {
		resp, _ := srv.Client().Get(srv.URL + "/u/testing.json")
		var env struct{ Payload, Signature string }
		json.NewDecoder(resp.Body).Decode(&env)
		info, err := verifyUpdateInfo(env.Payload, env.Signature, base64.StdEncoding.EncodeToString(pub))
		if err != nil {
			t.Fatal(err)
		}
		return info
	}()
	if beta.Version != "9.0.0-beta.1" {
		t.Fatal(beta.Version)
	}

	for _, kind := range []string{"mac", "windows"} {
		var installed string
		done := make(chan struct{})
		s := NewServer(Options{Version: "1.2.0", UpdateFile: kind, Native: &NativeHooks{InstallUpdate: func(p string) error {
			b, _ := os.ReadFile(p)
			installed = string(b)
			close(done)
			return nil
		}}})
		s.update.info = beta
		h := s.Handler()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/api/update/install", strings.NewReader(`{"version":"9.0.0-beta.1"}`)))
		if w.Code != 200 {
			t.Fatalf("%s install: %d %s", kind, w.Code, w.Body)
		}
		var st updateState
		for i := 0; i < 100; i++ {
			w = httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", "/api/update/status", nil))
			json.Unmarshal(w.Body.Bytes(), &st)
			if st.State == "done" || st.State == "error" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if kind == "mac" && (st.State != "done" || installed != string(file)) {
			t.Fatalf("mac: %s %s %q", st.State, st.Message, installed)
		}
		if kind == "windows" && (st.State != "error" || !strings.Contains(st.Message, "checksum") || installed != "") {
			t.Fatalf("windows (tampered): %s %s %q", st.State, st.Message, installed)
		}
	}

	// Never back to an older (or the same) version, even one signed correctly.
	old := Version
	Version = "10.0.0"
	defer func() { Version = old }()
	s := NewServer(Options{Version: Version, UpdateFile: "mac", Native: &NativeHooks{InstallUpdate: func(string) error {
		t.Fatal("an older version was installed")
		return nil
	}}})
	s.update.info = beta
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/api/update/install", strings.NewReader(`{"version":"9.0.0-beta.1"}`)))
	if w.Code != 400 {
		t.Fatalf("older version: %d %s", w.Code, w.Body)
	}
}
