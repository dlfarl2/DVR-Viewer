package dvr

import (
	"os/exec"
	"testing"
)

// The translations match English (same messages, same blanks to fill in, plural forms) and
// the Chinese and Japanese fonts that come with the app have every character they use.
// The check itself is dev/check-i18n.js, run with Node.js where it's installed.
func TestTranslations(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js not installed")
	}
	out, err := exec.Command(node, "../dev/check-i18n.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(string(out))
}

// The page's scripts share one global scope, so a name defined in two of them would
// silently replace the first (as the calendar's setView once replaced the player's).
// The check is dev/check-web.js.
func TestWebScriptNames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js not installed")
	}
	out, err := exec.Command(node, "../dev/check-web.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(string(out))
}
