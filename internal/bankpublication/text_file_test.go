package bankpublication

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextFileReducesToNormalizedContentAndRawDigest(t *testing.T) {
	body := []byte("\xef\xbb\xbf# 对账例外流程\r\n\r\n- **第一步**：交接复查。\r\n")
	file, err := ValidateTextFile("窗口规则.MARKDOWN", "application/octet-stream", body)
	if err != nil {
		t.Fatal(err)
	}
	want := "# 对账例外流程\n\n- **第一步**：交接复查。"
	hash := sha256.Sum256(body)
	if file.content != want || file.origin.Kind != sourceMarkdown || file.origin.Name != "窗口规则.MARKDOWN" ||
		file.origin.Digest != hex.EncodeToString(hash[:]) {
		t.Fatalf("unexpected file reduction: %#v", file)
	}
	same, err := ValidateTextFile("窗口规则.MARKDOWN", "text/markdown; charset=utf-8", []byte(want))
	if err != nil || same.content != file.content || same.origin.Digest == file.origin.Digest {
		t.Fatalf("raw provenance lost despite equal normalized text: %#v %v", same, err)
	}
	if _, err := ValidateTextFile("memo.txt", "text/plain", []byte(strings.Repeat("x", MaxTextFileBytes))); err != nil {
		t.Fatalf("exact byte cap: %v", err)
	}
	if _, err := ValidateTextFile("memo.txt", "", []byte("金额 < 200 日本円")); err != nil {
		t.Fatalf("literal compare was mistaken for markup: %v", err)
	}
}

func TestTextFileRejectsUnsupportedAndInvalidInputs(t *testing.T) {
	tests := []struct {
		name, media string
		body        []byte
		want        error
	}{
		{"memo.txt", "text/plain", []byte("\xef\xbb\xbf" + strings.Repeat("x", MaxTextFileBytes-2)), ErrTextFileTooLarge},
		{"memo.txt", "text/plain", []byte("\r\n\t"), ErrInvalid},
		{"memo.txt", "text/plain", nil, ErrInvalid},
		{"memo.txt", "text/plain", []byte("\xe4\xb8"), ErrInvalid},
		{"memo.txt", "text/plain", []byte("left\rright"), ErrInvalid},
		{"memo.txt", "text/plain", []byte("inner \ufeff formatting"), ErrInvalid},
		{"memo.txt", "text/plain", []byte("a [reference](https://example.invalid)"), ErrInvalid},
		{"memo.md", "text/markdown", []byte("prose and <b>raw formatting</b>"), ErrInvalid},
		{"memo.md", "text/markdown", []byte("![an ordinary attachment](diagram.png)"), ErrInvalid},
		{"memo.md", "text/markdown", []byte("reference: https://example.invalid"), ErrInvalid},
		{"memo.md", "application/pdf", []byte("# notes"), ErrTextFileMedia},
		{"memo.md", "text/markdown", []byte("%PDF-1.7\ncontent"), ErrTextFileMedia},
		{"memo.pdf", "text/plain", []byte("# notes"), ErrTextFileMedia},
		{"memo.txt", "text/markdown", []byte("# notes"), ErrTextFileMedia},
		{"memo.txt", "text/plain; charset=utf-16", []byte("notes"), ErrTextFileMedia},
		{"directory/memo.txt", "text/plain", []byte("notes"), ErrInvalid},
	}
	for i, tc := range tests {
		if _, err := ValidateTextFile(tc.name, tc.media, tc.body); !errors.Is(err, tc.want) {
			t.Fatalf("fixture %d %s: got %v, want %v", i, tc.name, err, tc.want)
		}
	}
}

func TestChineseWorkflowFixturesAdmit(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "zh-workflows", "*.md"))
	if err != nil || len(files) != 7 {
		t.Fatalf("synthetic fixture manifest: %d documents, %v", len(files), err)
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			file, err := ValidateTextFile(filepath.Base(path), "text/markdown", body)
			if err != nil || !strings.Contains(file.content, "合成验收样本") {
				t.Fatalf("fixture did not admit as labelled synthetic text: %v", err)
			}
		})
	}
}
