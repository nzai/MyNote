//go:build windows

package ui

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/nzai/MyNote/internal/config"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/wstr"
)

const (
	richEditClassName = "RICHEDIT50W"

	emSetCharFormat co.WM = co.WM_USER + 68
	emSetParaFormat co.WM = co.WM_USER + 71
	emGetParaFormat co.WM = co.WM_USER + 61
	emSetEventMask  co.WM = co.WM_USER + 69
	emSetOptions    co.WM = co.WM_USER + 77
	emSetLimitText  co.WM = 0x00c5
	emExGetSel      co.WM = co.WM_USER + 52
	emExSetSel      co.WM = co.WM_USER + 55

	// editorTextLimit lifts the RichEdit default of 32,767 characters. A larger
	// clip would otherwise leave the control unable to accept further input.
	editorTextLimit = 0x7ffffffe

	scfDefault   = 0x0000
	scfSelection = 0x0001
	scfAll       = 0x0004

	cfmBold      uint32 = 0x00000001
	cfmItalic    uint32 = 0x00000002
	cfmUnderline uint32 = 0x00000004
	cfmStrikeout uint32 = 0x00000008
	cfmFace      uint32 = 0x20000000
	cfmSize      uint32 = 0x80000000
	cfmColor     uint32 = 0x40000000
	cfmWeight    uint32 = 0x00400000
	cfmCharSet   uint32 = 0x08000000

	pfmLineSpacing uint32 = 0x00000100

	// lineSpacingExact makes every line the same height. The multiple rule
	// scales each line by its own content metrics, so a line of ASCII digits
	// ends up shorter than a line with CJK characters, and an empty paragraph
	// shorter than one holding a space.
	lineSpacingExact = 3

	enmChange = 0x00000001
	enmScroll = 0x00000008

	ecoAutoWordSelection = 0x00000001
	ecoOpOr              = 0x0002
)

var (
	richEditLibraryOnce sync.Once
	richEditLibraryErr  error
)

type richEditCharFormat struct {
	CbSize        uint32
	DwMask        uint32
	DwEffects     uint32
	YHeight       int32
	YOffset       int32
	CrTextColor   uint32
	BCharSet      uint8
	BPitchAndFam  uint8
	SzFaceName    [32]uint16
	WWeight       uint16
	SSpacing      int16
	CrBackColor   uint32
	Lcid          uint32
	DwReserved    uint32
	SStyle        int16
	WKerning      uint16
	BUnderlineTyp uint8
	BAnimation    uint8
	BRevAuthor    uint8
	BReserved1    uint8
}

type richEditCharRange struct {
	cpMin int32
	cpMax int32
}

type richEditParaFormat struct {
	CbSize           uint32
	DwMask           uint32
	WNumbering       uint16
	WReserved        uint16
	DxStartIndent    int32
	DxRightIndent    int32
	DxOffset         int32
	WAlignment       uint16
	CTabCount        int16
	RgxTabs          [32]int32
	DySpaceBefore    int32
	DySpaceAfter     int32
	DyLineSpacing    int32
	SStyle           int16
	BLineSpacingRule uint8
	BOutlineLevel    uint8
	WShadingWeight   uint16
	WShadingStyle    uint16
	WNumberingStart  uint16
	WNumberingStyle  uint16
	WNumberingTab    uint16
	WBorderSpace     uint16
	WBorderWidth     uint16
	WBorders         uint16
}

func ensureRichEditLibrary() error {
	richEditLibraryOnce.Do(func() {
		// Msftedit.dll registers RICHEDIT50W. Keeping the library loaded for the
		// process lifetime avoids invalidating the class while windows still exist.
		if _, err := win.LoadLibrary("Msftedit.dll"); err != nil {
			richEditLibraryErr = fmt.Errorf("load Msftedit.dll: %w", err)
		}
	})
	return richEditLibraryErr
}

func richEditCharacterFormat(settings config.EditorConfig) richEditCharFormat {
	format := richEditCharFormat{
		CbSize:      uint32(richEditCharFormatSize()),
		DwMask:      cfmFace | cfmSize | cfmColor | cfmWeight | cfmCharSet,
		YHeight:     int32(settings.FontPointSize * 20),
		CrTextColor: uint32(colorTextPrimary),
		BCharSet:    uint8(co.CHARSET_DEFAULT),
		WWeight:     400,
	}
	wstr.EncodeToBuf(format.SzFaceName[:], settings.FontFamily)
	return format
}

// richEditParagraphFormat requests an exact line height: the configured font's
// single-line height scaled by the line-spacing percentage, expressed in twips.
func richEditParagraphFormat(lineSpacing, singleLineHeightPx, dpi int) richEditParaFormat {
	heightPx := (singleLineHeightPx*lineSpacing + 50) / 100
	if heightPx < 1 {
		heightPx = 1
	}
	twips := (heightPx*1440 + dpi/2) / dpi
	format := richEditParaFormat{
		CbSize:           uint32(richEditParaFormatSize()),
		DwMask:           pfmLineSpacing,
		BLineSpacingRule: lineSpacingExact,
		DyLineSpacing:    int32(twips),
	}
	return format
}

// measureSingleLineHeightPx reports the line height of the configured editor
// font so exact line spacing matches what the font itself needs.
func measureSingleLineHeightPx(font win.HFONT, dpi int) (int, error) {
	if font == 0 {
		return 0, errors.New("measure editor font: font is nil")
	}
	dc, err := win.HWND(0).GetDC()
	if err != nil {
		return 0, fmt.Errorf("measure editor font: %w", err)
	}
	defer func() {
		_ = win.HWND(0).ReleaseDC(dc)
	}()
	if _, err := dc.SelectObjectFont(font); err != nil {
		return 0, fmt.Errorf("measure editor font: %w", err)
	}
	metrics, err := dc.GetTextMetrics()
	if err != nil {
		return 0, fmt.Errorf("measure editor font: %w", err)
	}
	height := int(metrics.Height + metrics.ExternalLeading)
	if height <= 0 {
		return 0, fmt.Errorf("measure editor font: height %d at %d dpi", height, dpi)
	}
	return height, nil
}

// measureRichEditLineHeightPx reports the line height RichEdit uses for CJK
// text with the configured font. RichEdit lays CJK runs out with a taller
// fallback face than the configured one, so a line of ASCII digits ends up
// shorter than a line with Chinese text. Exact line spacing has to use this
// height so every line shares one height.
func measureRichEditLineHeightPx(
	settings config.EditorConfig,
	font win.HFONT,
	parent win.HWND,
) (int, error) {
	if err := ensureRichEditLibrary(); err != nil {
		return 0, err
	}
	probe, err := win.CreateWindowEx(
		0,
		win.ClassNameStr(richEditClassName),
		"",
		co.WS_CHILD|co.WS(co.ES_MULTILINE),
		win.POINT{},
		win.SIZE{Cx: 200, Cy: 100},
		parent,
		win.HMENU(0),
		win.HINSTANCE(0),
		win.LPARAM(0),
	)
	if err != nil {
		return 0, fmt.Errorf("measure editor line height: %w", err)
	}
	defer func() {
		_ = probe.DestroyWindow()
	}()
	if font != 0 {
		// SendMessage can report a stale ERROR_ACCESS_DENIED; the probe control
		// still receives the message, so failures are ignored here.
		_, _ = probe.SendMessage(co.WM_SETFONT, win.WPARAM(font), 1)
	}
	charFormat := richEditCharacterFormat(settings)
	for _, mask := range []uintptr{scfAll, scfDefault} {
		_, _ = probe.SendMessage(
			emSetCharFormat,
			win.WPARAM(mask),
			win.LPARAM(uintptr(unsafe.Pointer(&charFormat))),
		)
	}
	if err := probe.SetWindowText("国\r\n国"); err != nil {
		return 0, fmt.Errorf("measure editor line height: %w", err)
	}
	secondLine, err := probe.SendMessage(co.EM_LINEINDEX, 1, 0)
	if err != nil {
		return 0, fmt.Errorf("measure editor line height: %w", err)
	}
	first, err := probe.SendMessage(co.EM_POSFROMCHAR, 0, 0)
	if err != nil {
		return 0, fmt.Errorf("measure editor line height: %w", err)
	}
	second, err := probe.SendMessage(
		co.EM_POSFROMCHAR,
		win.WPARAM(secondLine),
		0,
	)
	if err != nil {
		return 0, fmt.Errorf("measure editor line height: %w", err)
	}
	_, firstY := decodeMousePosition(uintptr(first))
	_, secondY := decodeMousePosition(uintptr(second))
	if secondY <= firstY {
		return 0, errors.New("measure editor line height: probe text has no layout")
	}
	return secondY - firstY, nil
}

type editorLineHeightKey struct {
	face      string
	pointSize int
	dpi       int
}

var (
	editorLineHeightCacheMu sync.Mutex
	editorLineHeightCache   = make(map[editorLineHeightKey]int)
)

// editorLineHeightPx returns the height every editor line should use: the
// taller of the configured face metrics and the height RichEdit gives CJK
// text. Results are cached per face/size/DPI because measuring creates a probe
// control.
func editorLineHeightPx(
	settings config.EditorConfig,
	font win.HFONT,
	dpi int,
	parent win.HWND,
) int {
	key := editorLineHeightKey{
		face:      settings.FontFamily,
		pointSize: settings.FontPointSize,
		dpi:       dpi,
	}
	editorLineHeightCacheMu.Lock()
	cached, ok := editorLineHeightCache[key]
	editorLineHeightCacheMu.Unlock()
	if ok {
		return cached
	}
	height := 0
	if faceHeight, err := measureSingleLineHeightPx(font, dpi); err == nil {
		height = faceHeight
	}
	if richEditHeight, err := measureRichEditLineHeightPx(settings, font, parent); err == nil &&
		richEditHeight > height {
		height = richEditHeight
	}
	if height <= 0 {
		height = (settings.FontPointSize*dpi + 36) / 72
	}
	editorLineHeightCacheMu.Lock()
	editorLineHeightCache[key] = height
	editorLineHeightCacheMu.Unlock()
	return height
}

// syncEditorLineHeight makes sure the editor uses the configured document
// defaults: it measures the CJK layout height of the configured font (cached
// per face/size/DPI) and re-applies the character and paragraph formats only
// when the current paragraph does not already match them.
func (d *Document) syncEditorLineHeight() {
	d.applyEditorDocumentFormats(false)
}

// applyEditorDocumentFormats measures the layout height and applies the
// configured character and paragraph formats. With force set, matching
// documents are reformatted anyway, which is needed right after WM_SETTEXT
// replaced the control defaults.
func (d *Document) applyEditorDocumentFormats(force bool) {
	if d.edit == 0 || d.editorFont == 0 {
		return
	}
	if measured, err := measureRichEditLineHeightPx(
		d.editorSettings,
		d.editorFont,
		d.native.hwnd,
	); err == nil && measured > 0 {
		d.editorLineHeightPx = measured
	}
	if d.editorLineHeightPx <= 0 {
		return
	}
	dpi := dpiFor(d.native.hwnd)
	if !force && editorDocumentFormatMatches(
		d.edit,
		d.editorSettings,
		d.editorLineHeightPx,
		dpi,
	) {
		return
	}
	_ = configureRichEdit(d.edit, d.editorSettings, d.editorLineHeightPx, dpi)
}

func editorDocumentFormatMatches(
	hwnd win.HWND,
	settings config.EditorConfig,
	lineHeightPx int,
	dpi int,
) bool {
	var current richEditParaFormat
	current.CbSize = uint32(richEditParaFormatSize())
	current.DwMask = pfmLineSpacing
	_, _ = hwnd.SendMessage(
		emGetParaFormat,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&current))),
	)
	expected := richEditParagraphFormat(settings.LineSpacing, lineHeightPx, dpi)
	return current.BLineSpacingRule == expected.BLineSpacingRule &&
		current.DyLineSpacing == expected.DyLineSpacing
}

func richEditCharFormatSize() uintptr {
	return unsafe.Sizeof(richEditCharFormat{})
}

func richEditParaFormatSize() uintptr {
	return unsafe.Sizeof(richEditParaFormat{})
}

func faceNameFromRichEditFormat(format *richEditCharFormat) string {
	return wstr.DecodeSlice(format.SzFaceName[:])
}

// raiseEditorTextLimit lifts the control's default 32,767-character limit so a
// large pasted or cached text stays fully editable.
func raiseEditorTextLimit(hwnd win.HWND) error {
	if hwnd == 0 {
		return errors.New("raise RichEdit text limit: window is nil")
	}
	if _, err := hwnd.SendMessage(
		emSetLimitText,
		win.WPARAM(editorTextLimit),
		0,
	); err != nil {
		return fmt.Errorf("raise RichEdit text limit: %w", err)
	}
	return nil
}

func configureRichEdit(
	hwnd win.HWND,
	settings config.EditorConfig,
	lineHeightPx int,
	dpi int,
) error {
	if hwnd == 0 {
		return errors.New("configure RichEdit: window is nil")
	}
	if err := settings.Validate(); err != nil {
		return fmt.Errorf("configure RichEdit: %w", err)
	}

	if _, err := hwnd.SendMessage(
		emSetEventMask,
		win.WPARAM(enmChange|enmScroll),
		0,
	); err != nil {
		return fmt.Errorf("configure RichEdit event mask: %w", err)
	}
	if _, err := hwnd.SendMessage(
		emSetOptions,
		win.WPARAM(ecoOpOr),
		win.LPARAM(ecoAutoWordSelection),
	); err != nil {
		return fmt.Errorf("configure RichEdit options: %w", err)
	}

	charFormat := richEditCharacterFormat(settings)
	paraFormat := richEditParagraphFormat(
		settings.LineSpacing,
		lineHeightPx,
		dpi,
	)
	// Apply both formats through a selection that covers the whole document,
	// including its final paragraph mark. Formats set on that selection become
	// the defaults new text and paragraphs inherit, so the editor does not need
	// to repair every keystroke.
	var previous richEditCharRange
	_, _ = hwnd.SendMessage(
		emExGetSel,
		0,
		win.LPARAM(uintptr(unsafe.Pointer(&previous))),
	)
	defer func() {
		_, _ = hwnd.SendMessage(
			emExSetSel,
			0,
			win.LPARAM(uintptr(unsafe.Pointer(&previous))),
		)
	}()
	// These editor messages do not report failures through GetLastError, and
	// SendMessage surfaces a stale ERROR_ACCESS_DENIED for them, so their
	// results are not inspected.
	_, _ = hwnd.SendMessage(
		co.EM_SETSEL,
		0,
		win.LPARAM(^uintptr(0)),
	)
	var selected richEditCharRange
	_, _ = hwnd.SendMessage(
		emExGetSel,
		0,
		win.LPARAM(uintptr(unsafe.Pointer(&selected))),
	)
	if selected.cpMin == selected.cpMax {
		// An empty document still has a final paragraph mark; selecting it lets
		// the paragraph format reach the first paragraph the user types into.
		_, _ = hwnd.SendMessage(co.EM_SETSEL, 0, win.LPARAM(1))
	}
	_, _ = hwnd.SendMessage(
		emSetCharFormat,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&charFormat))),
	)
	_, _ = hwnd.SendMessage(
		emSetParaFormat,
		win.WPARAM(scfSelection),
		win.LPARAM(uintptr(unsafe.Pointer(&paraFormat))),
	)
	return nil
}
