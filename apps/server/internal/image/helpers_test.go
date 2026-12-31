package image

import (
	"strings"
	"testing"
)

func TestKeyAndLinkHelpers(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	if got := PreviewKey(sha); got != "blobs/ab/ab/"+sha+"_preview_1200.webp" {
		t.Fatalf("PreviewKey = %q", got)
	}
	cases := map[string]string{
		"jpeg": "jpg", "png": "png", "webp": "webp", "gif": "gif",
		"avif": "avif", "heic": "heic", "other": "bin",
	}
	for in, want := range cases {
		if got := extFor(in); got != want {
			t.Fatalf("extFor(%s) = %s, want %s", in, got, want)
		}
	}
	links := BuildLinks("https://img.example.com/", "abc123", "holiday.jpg")
	if links.Raw != "https://img.example.com/i/abc123/holiday.jpg" {
		t.Fatalf("raw link = %q", links.Raw)
	}
	if !strings.Contains(links.Markdown, "![holiday](") {
		t.Fatalf("markdown = %q", links.Markdown)
	}
	noExt := BuildLinks("http://x", "s", "plain")
	if !strings.Contains(noExt.Markdown, "![plain](") {
		t.Fatalf("markdown without ext = %q", noExt.Markdown)
	}
	if got := normalizeDomain("https://already.example.com"); got != "https://already.example.com" {
		t.Fatalf("normalize https = %q", got)
	}
	if got := normalizeDomain("http://plain.example.com"); got != "http://plain.example.com" {
		t.Fatalf("normalize http = %q", got)
	}
	if got := normalizeDomain("cdn.example.com"); got != "https://cdn.example.com" {
		t.Fatalf("normalize bare = %q", got)
	}
}

func TestViewHelpers(t *testing.T) {
	pairs := map[string]string{
		"image/jpeg": "jpeg", "image/png": "png", "image/webp": "webp",
		"image/gif": "gif", "image/avif": "avif", "image/heic": "heic",
		"application/octet-stream": "bin",
	}
	for in, want := range pairs {
		if got := mimeToFormat(in); got != want {
			t.Fatalf("mimeToFormat(%s) = %s, want %s", in, got, want)
		}
	}
	if nilIfEmpty("") != nil || nilIfEmpty("x") == nil || *nilIfEmpty("x") != "x" {
		t.Fatal("nilIfEmpty behaviour changed")
	}
	if deref(nil) != "" || deref(strPtr("v")) != "v" {
		t.Fatal("deref behaviour changed")
	}
	if got := NewShortID(); len(got) != 10 {
		t.Fatalf("NewShortID length = %d", len(got))
	}
	if got := SlugFilename("../../No Name!.JPG", "jpeg"); strings.ContainsAny(got, "/\\ ") || !strings.HasSuffix(got, ".jpg") {
		t.Fatalf("SlugFilename = %q", got)
	}
	if got := sanitizeName("a\\b/c.jpg"); strings.ContainsAny(got, "\\/") {
		t.Fatalf("sanitizeName = %q", got)
	}
	if got := titleFromFilename("holiday photo.jpg"); got != "holiday photo" {
		t.Fatalf("titleFromFilename = %q", got)
	}
}

func strPtr(s string) *string { return &s }
