package dvr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The JavaScript libraries copied into web/ are listed in third_party/web/package.json so
// Dependabot and npm audit (the weekly Security checks) can watch them for
// vulnerabilities. This keeps the list honest: each copy must be exactly the file that
// npm publishes for the listed version. When updating a library, copy its dist file here,
// change the version in package.json (and run npm install --package-lock-only there),
// and put the new file's SHA-256 below.
func TestBundledWebLibraries(t *testing.T) {
	files := []struct{ file, pkg, version, sha256 string }{
		{"web/leaflet.js", "leaflet", "1.9.4", "db49d009c841f5ca34a888c96511ae936fd9f5533e90d8b2c4d57596f4e5641a"},
		{"web/leaflet.css", "leaflet", "1.9.4", "a7837102824184820dfa198d1ebcd109ff6d0ff9a2672a074b9a1b4d147d04c6"},
		{"web/jmuxer.min.js", "jmuxer", "2.1.4", "1875ee9588b0a51b5ed3fbc679c50cc57324b9d202c8601473ac48e2526d6fca"},
	}
	b, err := os.ReadFile(filepath.Join("..", "third_party", "web", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct{ Dependencies map[string]string }
	if err := json.Unmarshal(b, &pkg); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if got := pkg.Dependencies[f.pkg]; got != f.version {
			t.Errorf("third_party/web/package.json lists %s %q, but %s is %s", f.pkg, got, f.file, f.version)
		}
		data, err := os.ReadFile(f.file)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if h := hex.EncodeToString(sum[:]); h != f.sha256 {
			t.Errorf("%s changed (SHA-256 %s): update its version in third_party/web/package.json and in this test", f.file, h)
		}
	}
	for name := range pkg.Dependencies {
		found := false
		for _, f := range files {
			found = found || f.pkg == name
		}
		if !found {
			t.Errorf("third_party/web/package.json lists %s, which isn't bundled in web/", name)
		}
	}
}
