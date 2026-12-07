//go:build windows

package ui

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/nzai/MyNote/internal/core"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

// TestSaveWritesLatestEditorText guards against saves that silently write the
// text captured before the latest edits. RichEdit reports EN_UPDATE for typed
// characters but not always EN_CHANGE, so the save state has to follow the
// editor text without relying on that notification.
func TestSaveWritesLatestEditorText(t *testing.T) {
	if os.Getenv("CLIPNOTE_GUI_TEST") == "" {
		t.Skip("set CLIPNOTE_GUI_TEST=1 to exercise the real editor control")
	}
	lockGUIThread(t)

	const initial = "初始内容"
	saved := make([]string, 0, 2)
	var document *Document
	var err error
	document, err = NewDocument(DocumentOptions{
		Snapshot: core.Snapshot{
			CaptureID: "save-edit-test",
			Kind:      core.KindText,
			Text:      initial,
		},
		EditorSettings: typingTestSettings(),
		Save: func(_ win.HWND, _ bool) (DocumentSaveJob, error) {
			text := document.SaveState().Text()
			saved = append(saved, text)
			return DocumentSaveJob{
				Run: func(context.Context) (DocumentSaveResult, error) {
					return DocumentSaveResult{
						Path: `C:\Temp\save-edit-test.txt`,
						Text: text,
					}, nil
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = document.native.hwnd.DestroyWindow()
	})
	_ = document.native.hwnd.ShowWindow(co.SW_SHOW)
	_ = document.native.hwnd.SetForegroundWindow()
	activateTypingTestEditor(t, document)

	typeAtEnd := func(text string) {
		t.Helper()
		_, _ = document.edit.SendMessage(
			co.EM_SETSEL,
			win.WPARAM(^uintptr(0)),
			win.LPARAM(^uintptr(0)),
		)
		typeEditorText(t, document, text)
		pumpTestMessages(t, 200*time.Millisecond)
	}
	save := func(t *testing.T) string {
		t.Helper()
		if !document.saveDocument(false) {
			t.Fatal("save did not start")
		}
		waitForSaveResult(t, document)
		document.handleSaveCompletion()
		return saved[len(saved)-1]
	}

	typeAtEnd("-追加")
	if got := document.SaveState().Text(); got != initial+"-追加" {
		t.Fatalf("save state = %q, want the edited text", got)
	}
	if !document.SaveState().Dirty() {
		t.Fatal("edited document should be dirty")
	}
	if got := save(t); got != initial+"-追加" {
		t.Fatalf("first save wrote %q, want the edited text", got)
	}

	typeAtEnd("-第二段")
	if got := save(t); got != initial+"-追加-第二段" {
		t.Fatalf("second save wrote %q, want the latest text", got)
	}
}
