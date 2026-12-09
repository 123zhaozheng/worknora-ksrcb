package bankpublication

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"mime"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

// MaxTextFileBytes measures uploaded bytes, including BOM and newline overhead.
const MaxTextFileBytes = MaxTextBytes

var (
	ErrTextFileTooLarge = errors.New("publication text file is too large")
	ErrTextFileMedia    = errors.New("unsupported publication text file")
)

// TextFile is an admitted file reduced to literal normalized text and minimal
// provenance. It retains no original bytes or locator. Its zero value cannot
// be submitted, and public JSON cannot construct a valid one.
type TextFile struct {
	content string
	origin  textOrigin
}

type textOrigin struct {
	Kind   string
	Name   string
	Digest string
}

const (
	sourceManual   = "manual"
	sourceTXT      = "txt"
	sourceMarkdown = "markdown"
)

// ValidateTextFile admits only bounded UTF-8 TXT/Markdown without live links,
// HTML, media or attachments. It never interprets the file as a path, invokes
// a document converter, follows a resource, or stores bytes.
func ValidateTextFile(name, declaredType string, raw []byte) (TextFile, error) {
	if len(raw) > MaxTextFileBytes {
		return TextFile{}, ErrTextFileTooLarge
	}
	if !boundedText(name, 255, false) || strings.TrimSpace(name) != name ||
		strings.ContainsAny(name, "/\\:<>|\"?*") || strings.HasPrefix(name, ".") {
		return TextFile{}, ErrInvalid
	}
	for _, r := range name {
		if unicode.Is(unicode.Cf, r) {
			return TextFile{}, ErrInvalid
		}
	}
	kind := sourceTXT
	switch strings.ToLower(path.Ext(name)) {
	case ".txt":
	case ".md", ".markdown":
		kind = sourceMarkdown
	default:
		return TextFile{}, ErrTextFileMedia
	}

	// Browser/OS mappings may supply octet-stream (or no type) for a
	// UTF-8 text file. Independently inspect its actual bytes below.
	if declaredType != "" {
		mediaType, p, err := mime.ParseMediaType(declaredType)
		if err != nil {
			return TextFile{}, ErrTextFileMedia
		}
		if charset := p["charset"]; charset != "" && !strings.EqualFold(charset, "utf-8") {
			return TextFile{}, ErrTextFileMedia
		}
		switch mediaType {
		case "text/plain", "application/octet-stream":
		case "text/markdown", "text/x-markdown":
			if kind != sourceMarkdown {
				return TextFile{}, ErrTextFileMedia
			}
		default:
			return TextFile{}, ErrTextFileMedia
		}
	}

	digest := sha256.Sum256(raw)
	body := bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	if len(body) == 0 {
		return TextFile{}, ErrInvalid
	}
	sniffed, _, err := mime.ParseMediaType(http.DetectContentType(body))
	if err != nil || sniffed != "text/plain" {
		return TextFile{}, ErrTextFileMedia
	}
	if !utf8.Valid(body) {
		return TextFile{}, ErrInvalid
	}
	normalized := strings.ReplaceAll(string(body), "\r\n", "\n")
	if !boundedText(normalized, MaxTextFileBytes, true) {
		return TextFile{}, ErrInvalid
	}
	for _, r := range normalized {
		if unicode.Is(unicode.Cf, r) {
			return TextFile{}, ErrInvalid
		}
	}
	normalized = strings.TrimSpace(normalized)
	if normalized == "" || !literalMarkdown(normalized) {
		return TextFile{}, ErrInvalid
	}

	return TextFile{
		content: normalized,
		origin:  textOrigin{Kind: kind, Name: name, Digest: hex.EncodeToString(digest[:])},
	}, nil
}

func literalMarkdown(s string) bool {
	parser := goldmark.New(goldmark.WithExtensions(extension.Linkify)).Parser()
	root := parser.Parse(text.NewReader([]byte(s)))
	allowed := true
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch node.Kind() {
			case ast.KindLink, ast.KindAutoLink, ast.KindImage, ast.KindRawHTML, ast.KindHTMLBlock:
				allowed = false
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	return allowed
}
