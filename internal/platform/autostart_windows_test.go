//go:build windows

package platform

import "testing"

func TestAutoStartCommandQuotesExecutablePath(t *testing.T) {
	got := autoStartCommand(`C:\Program Files\ClipNote\clipnote.exe`)
	want := `"C:\Program Files\ClipNote\clipnote.exe"`
	if got != want {
		t.Fatalf("autoStartCommand() = %q, want %q", got, want)
	}
}

func TestAutoStartCommandRejectsUnsafePath(t *testing.T) {
	for _, path := range []string{"", ` `, "clipnote.exe", `C:\bad"path\clipnote.exe`} {
		if got, err := safeAutoStartCommand(path); err == nil {
			t.Fatalf("safeAutoStartCommand(%q) = %q, want error", path, got)
		}
	}
}

func TestAutoStartCommandMatchesHandEditedEntries(t *testing.T) {
	canonical := autoStartCommand(`D:\Tools\clipnote.exe`)
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "quoted", value: `"D:\Tools\clipnote.exe"`, want: true},
		{name: "unquoted", value: `D:\Tools\clipnote.exe`, want: true},
		{name: "lowercase drive and path", value: `d:\tools\clipnote.exe`, want: true},
		{name: "surrounding spaces", value: `  "D:\Tools\clipnote.exe"  `, want: true},
		{name: "with arguments", value: `"D:\Tools\clipnote.exe" --tray`, want: true},
		{name: "other executable", value: `D:\Tools\other.exe`, want: false},
		{name: "empty value", value: ``, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := autoStartCommandMatches(test.value, canonical); got != test.want {
				t.Fatalf(
					"autoStartCommandMatches(%q) = %v, want %v",
					test.value, got, test.want,
				)
			}
		})
	}
}

func TestNormalizeAutoStartCommand(t *testing.T) {
	got := normalizeAutoStartCommand(`  "C:\Tools\ClipNote.exe"  `)
	want := `c:\tools\clipnote.exe`
	if got != want {
		t.Fatalf("normalizeAutoStartCommand() = %q, want %q", got, want)
	}
}
