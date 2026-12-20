package main

import "testing"

func TestDesktopText(t *testing.T) {
	for en, tr := range desktopText {
		for i, s := range tr {
			if s == "" {
				t.Errorf("%q has no %s translation", en, langOrder[i])
			}
		}
	}
	if got := trIn("de", "Choose where to save the 3 exported videos"); got != "Speicherort für die 3 exportierten Videos wählen" {
		t.Errorf("numbered title: %q", got)
	}
	if got := trIn("en", "File"); got != "File" {
		t.Errorf("English: %q", got)
	}
	if got := trIn("xx", "File"); got != "File" {
		t.Errorf("unknown language: %q", got)
	}
	// From one language straight to another, and from the English Wails builds.
	m := menuLabels("es", "ja")
	if m["Archivo"] != "ファイル" || m["File"] != "ファイル" || m["Salir"] != "終了" {
		t.Errorf("es → ja: %q %q %q", m["Archivo"], m["File"], m["Salir"])
	}
	if validLang("../../etc") || !validLang("zh-Hant") {
		t.Error("validLang")
	}
}
