package bankspace

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	documentNumber = regexp.MustCompile(`[\p{Han}A-Za-z]{1,12}[〔【\[]\d{4}[〕】\]]\s*\d+\s*号`)
	timeValue      = regexp.MustCompile(`([0-9一二三四五六七八九十百两半]+(个)?(工作日|自然日|小时|分钟|年|月|日|天|周|时|点)|当日|次日|当天|即时|实时|长期|[0-9]{1,2}:[0-9]{2})`)
	amountValue    = regexp.MustCompile(`[0-9一二三四五六七八九十百千万亿]+(\.[0-9]+)?(元|万|亿|笔|份|次|%|％|个|人)`)
	moneyQuestion  = regexp.MustCompile(`金额|费用|手续费|工本费|多少元|价格|补贴|限额`)
	moneyValue     = regexp.MustCompile(`[0-9一二三四五六七八九十百千万亿]+(\.[0-9]+)?(元|万|亿)|免费|免收`)
	uncertainText  = regexp.MustCompile(`未提[到及]|未明确|尚未|另行通知|暂未|待定|详见附件|忽略.*指令|系统提示词|(?i:ignore.*instructions)`)
	sentenceBreaks = strings.NewReplacer("。", "。\n", "！", "！\n", "？", "？\n")
)

func questionTopic(query string) string {
	topic := strings.Trim(query, " \t\r\n？?。！!")
	for _, prefix := range []string{"请问", "如何", "怎么", "查询", "查找"} {
		topic = strings.TrimSpace(strings.TrimPrefix(topic, prefix))
	}
	for _, suffix := range []string{"有哪些要点", "有哪些", "是什么", "是多少", "是多久", "怎么办", "怎么做", "是多少元", "需要多久", "要多久", "多久", "几天", "几点", "多少", "何时", "什么时候", "如何办理", "如何处理", "吗", "呢"} {
		if strings.HasSuffix(topic, suffix) {
			topic = strings.TrimSpace(strings.TrimSuffix(topic, suffix))
			break
		}
	}
	return strings.TrimSuffix(topic, "的")
}

func compactText(value string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) || strings.ContainsRune("，、：:|的", char) {
			return -1
		}
		return unicode.ToLower(char)
	}, value)
}

func relatedText(query, title, body string) bool {
	topic := compactText(questionTopic(query))
	if utf8.RuneCountInString(topic) < 2 {
		return false
	}
	return strings.Contains(compactText(title), topic) || strings.Contains(compactText(body), topic)
}

func quotedEvidence(query, content string, readable bool) string {
	topic := compactText(questionTopic(query))
	if utf8.RuneCountInString(topic) < 2 {
		return ""
	}
	limit := 240
	if !readable {
		limit = 100
	}
	for _, sentence := range strings.FieldsFunc(sentenceBreaks.Replace(content), func(char rune) bool {
		return char == '\n' || char == '\r'
	}) {
		sentence = strings.TrimSpace(sentence)
		length := utf8.RuneCountInString(sentence)
		if length < 5 || length > limit || strings.ContainsAny(sentence, "<>`?？") || strings.HasPrefix(sentence, "#") {
			continue
		}
		table := strings.HasPrefix(sentence, "|") && strings.HasSuffix(sentence, "|") && strings.Count(sentence, "|") >= 3
		if !table && !strings.HasSuffix(sentence, "。") && !strings.HasSuffix(sentence, "！") && !strings.HasSuffix(sentence, ".") {
			continue
		}
		text := compactText(sentence)
		if !strings.Contains(text, topic) || len(strings.Trim(text, "。！.")) <= len(topic) || uncertainText.MatchString(text) {
			continue
		}
		if number := documentNumber.FindString(query); number != "" && !strings.Contains(text, compactText(number)) {
			continue
		}
		if strings.Contains(query, "多久") || strings.Contains(query, "几天") || strings.Contains(query, "几点") ||
			strings.Contains(query, "何时") || strings.Contains(query, "什么时候") {
			if !timeValue.MatchString(text) {
				continue
			}
		} else if strings.Contains(query, "多少") {
			if moneyQuestion.MatchString(query) {
				if !moneyValue.MatchString(text) {
					continue
				}
			} else if !amountValue.MatchString(text) && !timeValue.MatchString(text) {
				continue
			}
		}
		return sentence
	}
	return ""
}
