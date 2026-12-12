// Package document extracts reviewable candidates, never publishing them.
package document

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const MaxTextBytes = 8 << 20

type Suggestion struct {
	TooLarge bool     `json:"too_large,omitempty"`
	From     string   `json:"from,omitempty"`
	Through  string   `json:"through,omitempty"`
	Number   string   `json:"number,omitempty"`
	Issuer   string   `json:"issuer,omitempty"`
	Version  string   `json:"version,omitempty"`
	Evidence []string `json:"evidence,omitempty"`
	Conflict bool     `json:"conflict,omitempty"`
	LongTerm bool     `json:"long_term,omitempty"`
}

const dateRE = `((?:19|20)[0-9]{2})[年./-]([0-9]{1,2})[月./-]([0-9]{1,2})日?`

var (
	start   = regexp.MustCompile(`(?:生效日期|施行日期|执行日期|有效起始日|有效期(?:限)?(?:自)?|自|从)[:：为]?` + dateRE + `(起?施行|起?实施|起?执行|起?生效|开始|起|至|到|—|~|～|-)?`)
	end     = regexp.MustCompile(`(?:失效日期?|有效(?:期(?:限)?)?(?:截止|截至|至|到)(?:日期?)?|有效(?:期(?:限)?)?[^，。；]{0,22}(?:至|到|—|~|～|-)|^截止日期|(?:自|从)\d{4}[年./-]\d{1,2}[月./-]\d{1,2}日?起?(?:至|到))[:：为]?` + dateRE)
	serial  = regexp.MustCompile(`[一-龥]{1,12}[〔【\[]((?:19|20)\d\d)[〕】\]]\d{1,6}号`)
	issuer  = regexp.MustCompile(`(?:发文部门|发布部门|发文单位|制定部门)[:：]([^，。;；、|]{2,30})`)
	version = regexp.MustCompile(`(?i)(?:v\d+(?:\.\d+){0,3}|20\d\d年?(?:修订|修正)?版|第[一二三四五六七八九十0-9]+版)`)
	split   = regexp.MustCompile(`[。；;\n\r]+`)
	space   = regexp.MustCompile(`[\s　*]+`)
)

func calendar(m []string) string {
	if len(m) < 4 {
		return ""
	}
	month, _ := strconv.Atoi(m[2])
	day, _ := strconv.Atoi(m[3])
	s := fmt.Sprintf("%s-%02d-%02d", m[1], month, day)
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return ""
	}
	return s
}

func Extract(title, content string) Suggestion {
	out := Suggestion{Version: version.FindString(title)}
	if len(content) > MaxTextBytes {
		out.TooLarge = true
		return out
	}
	seen := map[string]bool{}
	set := func(slot *string, value string) {
		if value == "" || (*slot != "" && *slot != value) {
			out.Conflict = true
			return
		}
		*slot = value
	}
	for _, line := range split.Split(content, -1) {
		clean := space.ReplaceAllString(line, "")
		if clean == "" {
			continue
		}
		matched := false
		if out.Number == "" && !strings.Contains(clean, "废止") {
			out.Number = strings.TrimPrefix(serial.FindString(clean), "发文字号")
			matched = out.Number != ""
		}
		if m := issuer.FindStringSubmatch(clean); len(m) > 1 {
			out.Issuer = m[1]
			matched = true
		}
		if out.Version == "" && strings.Contains(clean, "版本") {
			out.Version = version.FindString(clean)
		}
		for _, m := range start.FindAllStringSubmatch(clean, -1) {
			if m[4] == "" && !(strings.HasPrefix(m[0], "生效日期") || strings.HasPrefix(m[0], "施行日期") || strings.HasPrefix(m[0], "执行日期") || strings.HasPrefix(m[0], "有效起始日")) {
				continue
			}
			set(&out.From, calendar(m))
			matched = true
		}
		for _, m := range end.FindAllStringSubmatch(clean, -1) {
			set(&out.Through, calendar(m))
			matched = true
		}
		if (strings.Contains(clean, "长期有效") && !strings.Contains(clean, "非长期有效") && !strings.Contains(clean, "不再长期有效")) || strings.Contains(clean, "有效期：长期") {
			out.LongTerm = true
			matched = true
		}
		if matched || strings.Contains(clean, "废止") || strings.Contains(clean, "有效期") || strings.Contains(clean, "日起施行") {
			text := strings.TrimSpace(line)
			if r := []rune(text); len(r) > 240 {
				text = string(r[:240]) + "…"
			}
			if !seen[text] && len(out.Evidence) < 10 {
				out.Evidence = append(out.Evidence, text)
				seen[text] = true
			}
		}
	}
	if out.Through != "" && (out.LongTerm || out.Through < out.From) {
		out.Conflict = true
	}
	if out.Conflict {
		out.From = ""
		out.Through = ""
		out.LongTerm = false
	}
	return out
}
