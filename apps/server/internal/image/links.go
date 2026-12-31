package image

import (
	"fmt"
	"strings"
)

// LinkSet is the four ready-to-paste formats.
type LinkSet struct {
	Raw      string `json:"raw"`
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
	BBCode   string `json:"bbcode"`
}

// BuildLinks composes the four formats from the delivery base URL. The base
// is the policy's custom domain when set, otherwise the configured public URL.
func BuildLinks(base, shortID, slug string) LinkSet {
	raw := fmt.Sprintf("%s/i/%s/%s", strings.TrimRight(base, "/"), shortID, slug)
	alt := strings.TrimSuffix(slug, "."+extAfter(slug))
	return LinkSet{
		Raw:      raw,
		Markdown: fmt.Sprintf("![%s](%s)", alt, raw),
		HTML:     fmt.Sprintf(`<img src="%s" alt="%s" />`, raw, alt),
		BBCode:   fmt.Sprintf("[img]%s[/img]", raw),
	}
}

func extAfter(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i+1:]
	}
	return ""
}
