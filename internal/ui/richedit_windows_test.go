//go:build windows

package ui

import (
	"strconv"
	"testing"
	"unsafe"

	"github.com/nzai/MyNote/internal/config"
)

func TestRichEditCharacterFormatMapsEditorSettings(t *testing.T) {
	settings := config.EditorConfig{
		FontFamily:    "Cascadia Mono",
		FontPointSize: 18,
		LineSpacing:   125,
	}
	format := richEditCharacterFormat(settings)

	if format.CbSize != uint32(unsafe.Sizeof(format)) {
		t.Fatalf("cbSize = %d, want %d", format.CbSize, unsafe.Sizeof(format))
	}
	const wantMask = cfmFace | cfmSize | cfmColor | cfmWeight | cfmCharSet
	if format.DwMask != wantMask {
		t.Fatalf("mask = %#x, want %#x", format.DwMask, wantMask)
	}
	if format.YHeight != 18*20 {
		t.Fatalf("height = %d, want %d", format.YHeight, 18*20)
	}
	if format.WWeight != 400 {
		t.Fatalf("weight = %d, want 400", format.WWeight)
	}
	if got := faceNameFromRichEditFormat(&format); got != settings.FontFamily {
		t.Fatalf("face = %q, want %q", got, settings.FontFamily)
	}
}

func TestRichEditParagraphFormatUsesExactLineSpacing(t *testing.T) {
	tests := []struct {
		percent int
		height  int
		dpi     int
		twips   int32
	}{
		{percent: 100, height: 20, dpi: 96, twips: 300},
		{percent: 125, height: 20, dpi: 96, twips: 375},
		{percent: 150, height: 20, dpi: 96, twips: 450},
		{percent: 200, height: 20, dpi: 96, twips: 600},
		{percent: 100, height: 30, dpi: 144, twips: 300},
	}
	for _, test := range tests {
		name := strconv.Itoa(test.percent) + "pct-" + strconv.Itoa(test.dpi) + "dpi"
		t.Run(name, func(t *testing.T) {
			format := richEditParagraphFormat(test.percent, test.height, test.dpi)
			if format.CbSize != uint32(unsafe.Sizeof(format)) {
				t.Fatalf("cbSize = %d, want %d", format.CbSize, unsafe.Sizeof(format))
			}
			if format.DwMask != pfmLineSpacing {
				t.Fatalf("mask = %#x, want %#x", format.DwMask, pfmLineSpacing)
			}
			if format.BLineSpacingRule != lineSpacingExact {
				t.Fatalf(
					"line spacing rule = %d, want %d",
					format.BLineSpacingRule, lineSpacingExact,
				)
			}
			if format.DyLineSpacing != test.twips {
				t.Fatalf(
					"line spacing value for %d%% at %d dpi = %d twips, want %d",
					test.percent, test.dpi, format.DyLineSpacing, test.twips,
				)
			}
		})
	}
}
