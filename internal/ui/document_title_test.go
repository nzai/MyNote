//go:build windows

package ui

import (
	"context"
	"strings"
	"testing"
)

func TestDocumentTitleShowsContentPreviewBeforeSave(t *testing.T) {
	document := newSaveTestDocument(func(context.Context) (DocumentSaveResult, error) {
		return DocumentSaveResult{}, nil
	})
	document.saveState.SetText("会议纪要第一段")

	title := document.title()
	if !strings.Contains(title, "会议纪要") {
		t.Fatalf("title = %q, want the content preview", title)
	}
}

func TestDocumentTitleShowsSavedFileName(t *testing.T) {
	const content = "会议纪要第一段"
	document := newSaveTestDocument(func(context.Context) (DocumentSaveResult, error) {
		return DocumentSaveResult{Path: `C:\Temp\会议纪要.txt`, Text: content}, nil
	})
	document.saveState.SetText(content)

	if !document.saveDocument(false) {
		t.Fatal("expected the save job to start")
	}
	waitForSaveResult(t, document)
	document.handleSaveCompletion()

	if got := document.title(); got != "会议纪要.txt" {
		t.Fatalf("title = %q, want the saved file name", got)
	}
}

func TestDocumentTitleKeepsSavedFileNameWhenDirty(t *testing.T) {
	const content = "会议纪要第一段"
	document := newSaveTestDocument(func(context.Context) (DocumentSaveResult, error) {
		return DocumentSaveResult{Path: `C:\Temp\会议纪要.txt`, Text: content}, nil
	})
	document.saveState.SetText(content)

	if !document.saveDocument(false) {
		t.Fatal("expected the save job to start")
	}
	waitForSaveResult(t, document)
	document.handleSaveCompletion()

	document.saveState.SetText(content + "，追加内容")
	if got := document.title(); got != "会议纪要.txt *" {
		t.Fatalf("title = %q, want the saved file name with a dirty marker", got)
	}
}
