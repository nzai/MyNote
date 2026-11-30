//go:build windows

package ui

import (
	"os"
	"testing"
	"time"
	"unsafe"

	"github.com/nzai/MyNote/internal/config"
	"github.com/nzai/MyNote/internal/core"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

const emGetCharFormatQuery co.WM = co.WM_USER + 58

func typingTestSettings() config.EditorConfig {
	return config.EditorConfig{
		FontFamily:      "Microsoft YaHei UI",
		FontPointSize:   11,
		LineSpacing:     100,
		ShowLineNumbers: true,
	}
}

// TestEditorTypedTextUsesConfiguredFont guards against RichEdit rebuilding its
// typing format from the stock font when the editor is activated: typed text
// must keep the configured face, otherwise lines that only hold ASCII digits
// and symbols are shorter than lines with Chinese text.
func TestEditorTypedTextUsesConfiguredFont(t *testing.T) {
	settings := typingTestSettings()
	document := newTypingTestDocument(t, settings)
	activateTypingTestEditor(t, document)

	typeEditorText(t, document, "1234567890+-*/")
	pressEditorEnter(t, document)
	typeEditorText(t, document, "中文测试行")

	count := editorLineCount(t, document)
	if count != 2 {
		t.Fatalf("line count = %d, want 2", count)
	}
	for line := 0; line < count; line++ {
		format := editorLineFormat(t, document, line)
		if face := faceNameFromRichEditFormat(&format); face != settings.FontFamily {
			t.Fatalf(
				"line %d uses face %q, want %q; typed text fell back to the stock font",
				line, face, settings.FontFamily,
			)
		}
		if size := int(format.YHeight / 20); size != settings.FontPointSize {
			t.Fatalf(
				"line %d uses %d pt, want %d pt",
				line, size, settings.FontPointSize,
			)
		}
	}
}

// TestEditorTypedLineHeightsStayUniform covers the reported mismatch between an
// empty line created with Enter and a line holding a single space.
func TestEditorTypedLineHeightsStayUniform(t *testing.T) {
	settings := typingTestSettings()
	document := newTypingTestDocument(t, settings)
	activateTypingTestEditor(t, document)

	lines := []string{
		"1234567890+-*/",
		"中文测试行",
		"",
		" ",
		"abc",
	}
	for index, line := range lines {
		if index > 0 {
			pressEditorEnter(t, document)
		}
		typeEditorText(t, document, line)
	}
	if count := editorLineCount(t, document); count != len(lines) {
		t.Fatalf("line count = %d, want %d", count, len(lines))
	}
	heights := editorLineHeights(t, document)
	want := heights[0]
	if want <= 0 {
		t.Fatalf("first line height = %d, want a positive height", want)
	}
	for line, height := range heights {
		if height != want {
			t.Fatalf(
				"line %d height = %d, want %d; heights = %v",
				line, height, want, heights,
			)
		}
	}
}

func newTypingTestDocument(t *testing.T, settings config.EditorConfig) *Document {
	t.Helper()
	if os.Getenv("CLIPNOTE_GUI_TEST") == "" {
		t.Skip("set CLIPNOTE_GUI_TEST=1 to exercise the real editor control")
	}
	lockGUIThread(t)
	document, err := NewDocument(DocumentOptions{
		Snapshot: core.Snapshot{
			CaptureID: "typing-format-test",
			Kind:      core.KindText,
		},
		EditorSettings: settings,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = document.native.hwnd.DestroyWindow()
	})
	return document
}

func activateTypingTestEditor(t *testing.T, document *Document) {
	t.Helper()
	_ = document.native.hwnd.ShowWindow(co.SW_SHOW)
	_ = document.native.hwnd.SetForegroundWindow()
	time.Sleep(200 * time.Millisecond)
	if _, err := document.edit.SetFocus(); err != nil {
		t.Fatal(err)
	}
	// The typing-format repair is posted from WM_SETFOCUS; dispatch queued
	// messages like the application message loop would.
	pumpTestMessages(t, 150*time.Millisecond)
	if win.GetFocus() != document.edit {
		t.Skip("cannot activate the editor in this environment")
	}
}

func pumpTestMessages(t *testing.T, duration time.Duration) {
	t.Helper()
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		var msg win.MSG
		if win.PeekMessage(&msg, 0, 0, 0, co.PM_REMOVE) {
			_ = win.TranslateMessage(&msg)
			win.DispatchMessage(&msg)
			continue
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func typeEditorText(t *testing.T, document *Document, text string) {
	t.Helper()
	for _, r := range text {
		if _, err := document.edit.SendMessage(co.WM_CHAR, win.WPARAM(r), 0); err != nil {
			t.Fatal(err)
		}
	}
}

func pressEditorEnter(t *testing.T, document *Document) {
	t.Helper()
	_, _ = document.edit.SendMessage(co.WM_KEYDOWN, win.WPARAM(co.VK_RETURN), 0x001C0001)
	_, _ = document.edit.SendMessage(co.WM_CHAR, win.WPARAM('\r'), 0x001C0001)
	_, _ = document.edit.SendMessage(co.WM_KEYUP, win.WPARAM(co.VK_RETURN), 0xC01C0001)
}

func editorLineCount(t *testing.T, document *Document) int {
	t.Helper()
	count, err := document.edit.SendMessage(co.EM_GETLINECOUNT, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return int(count)
}

func editorLineStart(t *testing.T, document *Document, line int) int {
	t.Helper()
	index, err := document.edit.SendMessage(co.EM_LINEINDEX, win.WPARAM(line), 0)
	if err != nil {
		t.Fatal(err)
	}
	return int(index)
}

func editorCharY(t *testing.T, document *Document, index int) int {
	t.Helper()
	_, _ = document.edit.SendMessage(co.EM_SETSEL, win.WPARAM(index), win.LPARAM(index))
	position, err := document.edit.SendMessage(co.EM_POSFROMCHAR, win.WPARAM(index), 0)
	if err != nil {
		t.Fatal(err)
	}
	x, y := decodeMousePosition(uintptr(position))
	if x == -1 && y == -1 {
		t.Fatalf("no screen position for character %d", index)
	}
	return y
}

func editorLineHeights(t *testing.T, document *Document) []int {
	t.Helper()
	count := editorLineCount(t, document)
	ys := make([]int, count)
	for line := 0; line < count; line++ {
		ys[line] = editorCharY(t, document, editorLineStart(t, document, line))
	}
	heights := make([]int, count)
	for line := 0; line < count; line++ {
		switch {
		case line+1 < count:
			heights[line] = ys[line+1] - ys[line]
		case line > 0:
			heights[line] = ys[line] - ys[line-1]
		}
	}
	return heights
}

func editorLineFormat(t *testing.T, document *Document, line int) richEditCharFormat {
	t.Helper()
	index := editorLineStart(t, document, line)
	_, _ = document.edit.SendMessage(co.EM_SETSEL, win.WPARAM(index), win.LPARAM(index))
	var format richEditCharFormat
	format.CbSize = uint32(richEditCharFormatSize())
	format.DwMask = cfmFace | cfmSize
	if _, err := document.edit.SendMessage(
		emGetCharFormatQuery,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&format))),
	); err != nil {
		t.Fatal(err)
	}
	return format
}
