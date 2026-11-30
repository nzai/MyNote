//go:build windows

package ui

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

const (
	editorTypingFormatSubclassID = 2

	emExGetSel co.WM = co.WM_USER + 52
	emExSetSel co.WM = co.WM_USER + 55

	imeResultString = 0x0800
)

type editorCharRange struct {
	cpMin int32
	cpMax int32
}

var editorTypingFormatSubclass = struct {
	sync.Once
	proc uintptr
}{}

// installEditorTypingFormatHook keeps the configured font and line spacing on
// text the user inserts after opening the window. RichEdit derives its typing
// format from the stock control font while the editor is being activated, so
// the first inserted characters silently fall back to Calibri, and paragraphs
// created with Enter fall back to single line spacing. Both make a line of
// ASCII digits shorter than a line with CJK characters, and an empty paragraph
// shorter than one holding a space.
func (d *Document) installEditorTypingFormatHook() error {
	if d.edit == 0 {
		return nil
	}
	win.InitCommonControls()
	editorTypingFormatSubclass.Do(func() {
		editorTypingFormatSubclass.proc = syscall.NewCallback(
			editorTypingFormatSubclassWindowProc,
		)
	})
	if err := d.edit.SetWindowSubclass(
		editorTypingFormatSubclass.proc,
		editorTypingFormatSubclassID,
		nil,
	); err != nil {
		return fmt.Errorf("install editor typing format hook: %w", err)
	}
	return nil
}

func editorTypingFormatSubclassWindowProc(
	hwnd win.HWND,
	msg co.WM,
	wParam win.WPARAM,
	lParam win.LPARAM,
	subclassID uintptr,
	_ uintptr,
) uintptr {
	if msg == co.WM_NCDESTROY {
		_ = hwnd.RemoveWindowSubclass(
			editorTypingFormatSubclass.proc,
			uint32(subclassID),
		)
	}
	document := documentForEditor(hwnd)
	if msg == co.WM_SETFOCUS && document != nil {
		document.typingFormatStale = true
	}
	if document == nil || !editorInputMessage(msg, lParam) {
		return hwnd.DefSubclassProc(msg, wParam, lParam)
	}

	before := document.editorSelection()
	result := hwnd.DefSubclassProc(msg, wParam, lParam)
	after := document.editorSelection()
	inserted := after.cpMax > before.cpMin
	if document.typingFormatStale && inserted {
		document.formatEditorInsertion(before.cpMin, after.cpMax)
		document.typingFormatStale = false
	} else if inserted && msg == co.WM_PASTE {
		document.applyParagraphFormatToRange(before.cpMin, after.cpMax)
	}
	if paragraphBreakMessage(msg, wParam) {
		document.applyParagraphFormatAroundCaret()
	}
	return result
}

func editorInputMessage(msg co.WM, lParam win.LPARAM) bool {
	switch msg {
	case co.WM_KEYDOWN, co.WM_CHAR, co.WM_PASTE:
		return true
	case co.WM_IME_COMPOSITION:
		return uintptr(lParam)&imeResultString != 0
	default:
		return false
	}
}

func paragraphBreakMessage(msg co.WM, wParam win.WPARAM) bool {
	switch msg {
	case co.WM_KEYDOWN:
		return wParam == win.WPARAM(co.VK_RETURN)
	case co.WM_CHAR:
		return wParam == win.WPARAM('\r')
	default:
		return false
	}
}

func (d *Document) editorSelection() editorCharRange {
	var selection editorCharRange
	_, _ = d.edit.SendMessage(
		emExGetSel,
		0,
		win.LPARAM(uintptr(unsafe.Pointer(&selection))),
	)
	return selection
}

func (d *Document) selectEditorRange(selection editorCharRange) {
	_, _ = d.edit.SendMessage(
		emExSetSel,
		0,
		win.LPARAM(uintptr(unsafe.Pointer(&selection))),
	)
}

func (d *Document) applyEditorCharacterFormat() {
	if d.edit == 0 {
		return
	}
	format := richEditCharacterFormat(d.editorSettings)
	_, _ = d.edit.SendMessage(
		emSetCharFormat,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&format))),
	)
}

func (d *Document) exactEditorParagraphFormat() (richEditParaFormat, bool) {
	if d.edit == 0 || d.editorLineHeightPx <= 0 {
		return richEditParaFormat{}, false
	}
	return richEditParagraphFormat(
		d.editorSettings.LineSpacing,
		d.editorLineHeightPx,
		dpiFor(d.native.hwnd),
	), true
}

func (d *Document) applyParagraphFormatToRange(start, end int32) {
	if d.edit == 0 || end <= start {
		return
	}
	format, ok := d.exactEditorParagraphFormat()
	if !ok {
		return
	}
	d.selectEditorRange(editorCharRange{cpMin: start, cpMax: end})
	_, _ = d.edit.SendMessage(
		emSetParaFormat,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&format))),
	)
}

// formatEditorInsertion applies the configured character and paragraph format
// to the range the user just inserted and leaves the caret after it.
func (d *Document) formatEditorInsertion(start, end int32) {
	if d.edit == 0 || end <= start {
		return
	}
	d.selectEditorRange(editorCharRange{cpMin: start, cpMax: end})
	d.applyEditorCharacterFormat()
	d.applyParagraphFormatToRange(start, end)
	d.selectEditorRange(editorCharRange{cpMin: end, cpMax: end})
}

// applyParagraphFormatAroundCaret restores exact line spacing on the paragraph
// created by Enter; it also covers the previous paragraph because the line break
// can leave the empty paragraph before the caret.
func (d *Document) applyParagraphFormatAroundCaret() {
	if d.edit == 0 {
		return
	}
	selection := d.editorSelection()
	line, err := d.edit.SendMessage(co.EM_LINEFROMCHAR, win.WPARAM(selection.cpMax), 0)
	if err != nil {
		return
	}
	lineStart, err := d.edit.SendMessage(co.EM_LINEINDEX, win.WPARAM(line), 0)
	if err != nil {
		return
	}
	lineLength, err := d.edit.SendMessage(co.EM_LINELENGTH, win.WPARAM(lineStart), 0)
	if err != nil {
		return
	}
	firstLine := line
	if firstLine > 0 {
		firstLine--
	}
	firstStart, err := d.edit.SendMessage(co.EM_LINEINDEX, win.WPARAM(firstLine), 0)
	if err != nil {
		return
	}
	d.applyParagraphFormatToRange(
		int32(firstStart),
		int32(lineStart)+int32(lineLength)+1,
	)
	d.selectEditorRange(selection)
}
