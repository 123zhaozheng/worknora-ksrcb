package bankspace

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	groundAgentMaxCitations     = 12
	groundAgentExcerptRuneLimit = 100
	groundAgentGenericMissing   = "该问题"
	groundAgentLimitPrefix      = "据此无法认定"
	groundAgentDigitPattern     = `[0-9０-９]`
	groundAgentUnitPattern      = `个百分点|百分点|个工作日|个自然日|个?小时|个?月|工作日|自然日|周岁|平方米|立方米|平方公里|公里|千米|厘米|毫米|公斤|千克|毫克|毫升|亿元|万元|千元|百元|分钟|小时|元|角|分|亿|万|千|百|年|月|日|号|天|周|时|秒钟|毫秒|秒|期|档|级|层|页|行|字|名|位|户|人|笔|次|倍|项|个|份|张|条|家|台|套|件|双|对|组|批|股|手|折|成|岁|亩|度|℃|℉|%|％|‰|‱|GB|MB|KB|TB|kg|mg|km|cm|mm|ml|L`
)

const (
	groundAgentApprox uint16 = 1 << iota
	groundAgentPrinciple
	groundAgentForecast
	groundAgentUpper
	groundAgentLower
	groundAgentRestrictive
	groundAgentTarget
	groundAgentPossible
)

type groundAgentQualifierRule struct {
	bit     uint16
	pattern *regexp.Regexp
}

var (
	groundAgentSharedRE       = regexp.MustCompile(`共同|两者|二者|双方|各方|均|都|同样`)
	groundAgentPluralDocsRE   = regexp.MustCompile(`[两二三四五六七八九十多各2-9][篇份种](?:材料|资料|文档|文件|报告)`)
	groundAgentExternalRE     = regexp.MustCompile(`对外|向外|面向社会|面向公众|对公众|公开发布|公开展示|公开分享|公开提供`)
	groundAgentVersionRE      = regexp.MustCompile(`^([\p{Han}a-zA-Z][\p{Han}a-zA-Z -]{1,24})[0-9]+(?:\.[0-9]+)+`)
	groundAgentScopeRE        = regexp.MustCompile(`，(?:但)?(?:仅限|只限|仅适用|只适用|只对|仅对|仅供|只供|仅在|只在|仅可|只可|不适用|不含|不包括|除外)`)
	groundAgentTableHeadingRE = regexp.MustCompile(`(?m)^\s*\|[^\n]*(?:目标值|建议目标|建议值|目标指标)[^\n]*\|`)
	groundAgentAttributionRE  = regexp.MustCompile(`^(?:当前|已查到的|现有|所引)?(?:材料|摘录|资料|原文|文中|正文|文件|文档|表中|所引材料)(?:中)?(?:仅|只)(?:载明|记录|写明|介绍|给出|记载|说明|指出|列出|披露|提及|显示|提供)`)
	groundAgentMaskRE         = regexp.MustCompile(`【[\p{Han}]{0,12}已脱敏】`)
	groundAgentSensitiveRE    = sensitiveText
	groundAgentURLRE          = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|www\.|/api/|data:|mailto:|javascript:|vbscript:|tel:|file:)[^\s，。；、）]+`)
	groundAgentLinkRE         = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)|\[([^\]]*)\]\([^)]*\)|<[^>]*>`)
	groundAgentBareLinkRE     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9-])(?:[a-z0-9-]+\.)+(?:com|cn|net|org|gov|edu|io|co)(?:[^a-z0-9]|$)`)
	groundAgentHanRE          = regexp.MustCompile(`\p{Han}+`)
	groundAgentWordRE         = regexp.MustCompile(`(?i)[a-z0-9]+`)
	groundAgentSentenceRE     = regexp.MustCompile(`[^。！？!?；;\n\r]+(?:[。！？!?；;\n\r]+|$)`)
	groundAgentNumberRE       = regexp.MustCompile(
		`(?i)(?:` +
			groundAgentDigitPattern + `{4}年(?:` + groundAgentDigitPattern + `{1,2}月(?:` + groundAgentDigitPattern + `{1,2}[日号])?)?` +
			`|` + groundAgentDigitPattern + `{4}[-./／－．]` + groundAgentDigitPattern + `{1,2}[-./／－．]` + groundAgentDigitPattern + `{1,2}(?:[日号])?` +
			`|` + groundAgentDigitPattern + `{1,2}月` + groundAgentDigitPattern + `{1,2}[日号]` +
			`|` + groundAgentDigitPattern + `{1,2}月` +
			`|` + groundAgentDigitPattern + `{1,2}[日号]` +
			`|(?:[+＋\-−－]?[¥￥$€£]?|[¥￥$€£][+＋\-−－]?)(?:(?:` +
			groundAgentDigitPattern + `{1,3}(?:[,，]` + groundAgentDigitPattern + `{3})+|` + groundAgentDigitPattern +
			`+)(?:[.．]` + groundAgentDigitPattern + `+)?|[.．]` + groundAgentDigitPattern +
			`+)(?:[ 　]?(?:` + groundAgentUnitPattern + `))?` +
			`)`,
	)
	groundAgentDateCNRE     = regexp.MustCompile(`^(\d{4})年(\d{1,2})月(?:(\d{1,2})[日号])?$`)
	groundAgentDateOnlyCNRE = regexp.MustCompile(`^(\d{4})年$`)
	groundAgentDateSepRE    = regexp.MustCompile(`^(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})$`)
	groundAgentDateMDRE     = regexp.MustCompile(`^(\d{1,2})月(\d{1,2})[日号]$`)
	groundAgentDateMonthRE  = regexp.MustCompile(`^(\d{1,2})月$`)
	groundAgentDateDayRE    = regexp.MustCompile(`^(\d{1,2})[日号]$`)
	groundAgentPlainNumber  = regexp.MustCompile(`^([+-]?(?:\d+(?:\.\d+)?|\.\d+))(.*)$`)
	groundAgentNegationRE   = regexp.MustCompile(`并非|并未|不是|没有|不得|不能|不应|不可|不予|无需|无须|无权|不再|拒绝|禁止|否认|尚未|未能|从未|绝不|并不|不支持|不允许|不适用|不提供|不包括|不包含|不存在|未达到|未满|未授权|未经|未上线|未生效|未确定|未规定|未明确|未提及|无明确|暂无|暂未|毋须|免收|免除|免于|勿|[不未无没非]`)
	groundAgentNegationSkip = strings.NewReplacer(
		"除非", "", "不过", "", "未来", "", "非常", "", "无论", "", "不断", "",
		"不同", "", "不少于", "", "不低于", "", "不超过", "", "不高于", "", "不必要", "",
		"不仅", "", "不但", "", "不只", "", "不管", "", "不论", "", "不光", "", "无比", "",
	)
	groundAgentStandaloneApproxRE = regexp.MustCompile(`(?:^|[，,：:；;\s])约(?:$|[，,：:；;\s])`)
	groundAgentApproxSuffixRE     = regexp.MustCompile(`[0-9０-９%％年月日天周岁元万亿个项份次笔倍](?:左右|上下)`)
	groundAgentRestrictiveOnlyRE  = regexp.MustCompile(`仅限|只限|仅限于|只限于|仅适用|只适用|仅在|只在|仅有|唯一|除外`)
	groundAgentOnlyRestrictiveRE  = regexp.MustCompile(`只(?:能|可|对|按|提供|包含|支持|允许|针对|说明|作为|计入|算|报销|接收|面向|开放|出售|供)`)
	groundAgentUpperSuffixRE      = regexp.MustCompile(`[0-9０-９年月日天周岁元万亿个项份次笔倍](?:以内|以下)`)
	groundAgentLowerSuffixRE      = regexp.MustCompile(`[0-9０-９年月日天周岁元万亿个项份次笔倍]以上`)
	groundAgentSingleRestrictive  = strings.NewReplacer(
		"不仅", "", "不但", "", "不只", "", "至少", "", "最多", "", "至多", "",
		"只是", "", "只要", "", "只有", "",
	)
	groundAgentQualifierClean = strings.NewReplacer("不仅", "", "不但", "", "不只", "", "节约", "", "签约", "", "合约", "", "制约", "")
	groundAgentQualifierRules = []groundAgentQualifierRule{
		{groundAgentApprox, regexp.MustCompile(`约为|大约|约莫|约计|约合|约【|约已?脱敏|约若干|约一定|约…|约[0-9０-９一二三四五六七八九十百千万亿半]|大概|大致`)},
		{groundAgentPrinciple, regexp.MustCompile(`原则上|原则而言|按原则|一般原则`)},
		{groundAgentForecast, regexp.MustCompile(`预计|预期|预估|预测|初步预计|据预计|估计`)},
		{groundAgentUpper, regexp.MustCompile(`不超过|不高于|最多|至多|最高|上限|封顶`)},
		{groundAgentLower, regexp.MustCompile(`不低于|不少于|至少|最少|最低|下限`)},
		{groundAgentTarget, regexp.MustCompile(`力争|争取|目标值|目标为|目标达|建议值|建议目标|建议为|建议是|暂定|暂按|指导性`)},
		{groundAgentPossible, regexp.MustCompile(`可能|或许|也许`)},
	}
	groundAgentStopTokens = map[string]struct{}{
		"什么": {}, "多少": {}, "如何": {}, "怎么": {}, "是否": {}, "哪些": {}, "哪个": {},
		"请问": {}, "分别": {}, "以及": {}, "或者": {}, "其中": {}, "关于": {}, "这个": {},
		"那个": {}, "可以": {}, "需要": {}, "应当": {}, "怎样": {}, "多久": {}, "多长": {},
	}
)

type groundAgentModelOutput struct {
	claims  []groundAgentModelClaim
	missing []string
}

type groundAgentModelClaim struct {
	text     string
	evidence []string
}

// Only the claim position and a fixed validation category may be used to
// guide a retry. The rejected model text must not enter the next request.
type groundAgentClaimError struct {
	Index int
	cause error
}

func (e *groundAgentClaimError) Error() string { return e.cause.Error() }
func (e *groundAgentClaimError) Unwrap() error { return e.cause }

type groundAgentSegment struct {
	start int
	end   int
}

type groundAgentSignals struct {
	negated    bool
	qualifiers uint16
}

type groundAgentContext struct {
	words      map[string]struct{}
	numberKeys map[string]bool
	signals    groundAgentSignals
}

type groundAgentWindow struct {
	chunkID string
	start   int
	end     int
}

type groundAgentCitationState struct {
	citations    []Citation
	documents    []AnswerDocument
	documentSeen map[string]bool
	restricted   map[string]bool
	windows      map[string]groundAgentWindow
}

type groundAgentResolvedSpan struct {
	span     toolSpan
	citation Citation
	region   string
}

func groundAgentErr(format string, args ...any) error {
	return fmt.Errorf("ground agent answer: "+format, args...)
}

func groundAgentHasControl(text string) bool {
	return strings.IndexFunc(text, unicode.IsControl) >= 0 ||
		strings.ContainsRune(text, '\u2028') || strings.ContainsRune(text, '\u2029')
}

func groundAgentUnsafe(text string) bool {
	return groundAgentSensitiveRE.MatchString(text) ||
		groundAgentURLRE.MatchString(text) ||
		groundAgentLinkRE.MatchString(text) ||
		groundAgentBareLinkRE.MatchString(text)
}

func groundAgentExactKeys(object map[string]json.RawMessage, expected ...string) bool {
	if len(object) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, exists := object[key]; !exists {
			return false
		}
	}
	return true
}

func groundAgentStringArray(raw json.RawMessage) ([]string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed[0] != '[' {
		return nil, groundAgentErr("value must be an array")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, groundAgentErr("value must be an array")
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		trimmedItem := strings.TrimSpace(string(item))
		if trimmedItem == "" || trimmedItem[0] != '"' {
			return nil, groundAgentErr("array item must be a string")
		}
		var value string
		if err := json.Unmarshal([]byte(trimmedItem), &value); err != nil {
			return nil, groundAgentErr("array item must be a string")
		}
		values = append(values, value)
	}
	return values, nil
}

func groundAgentScanJSON(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil
	}
	if delimiter != '{' && delimiter != '[' {
		return groundAgentErr("response contains an unexpected JSON delimiter")
	}
	seen := make(map[string]bool)
	for decoder.More() {
		if delimiter == '{' {
			keyToken, keyErr := decoder.Token()
			if keyErr != nil {
				return keyErr
			}
			key, ok := keyToken.(string)
			if !ok || seen[key] {
				return groundAgentErr("response contains an invalid or duplicate JSON key")
			}
			seen[key] = true
		}
		if scanErr := groundAgentScanJSON(decoder); scanErr != nil {
			return scanErr
		}
	}
	closing, closeErr := decoder.Token()
	expected := json.Delim(']')
	if delimiter == '{' {
		expected = '}'
	}
	if closeErr != nil || closing != expected {
		return groundAgentErr("response contains an unterminated JSON container")
	}
	return nil
}

func groundAgentParseModelOutput(raw string) (groundAgentModelOutput, error) {
	if !utf8.ValidString(raw) {
		return groundAgentModelOutput{}, groundAgentErr("response is not valid UTF-8")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := groundAgentScanJSON(decoder); err != nil {
		return groundAgentModelOutput{}, groundAgentErr("response is not valid JSON")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return groundAgentModelOutput{}, groundAgentErr("response contains trailing data")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil || root == nil {
		return groundAgentModelOutput{}, groundAgentErr("response must be an object")
	}
	if groundAgentExactKeys(root, "claims") {
		root["missing"] = json.RawMessage("[]")
	}
	if !groundAgentExactKeys(root, "claims", "missing") {
		return groundAgentModelOutput{}, groundAgentErr("response must contain exactly claims and missing")
	}
	var claimsValue []json.RawMessage
	claimsRaw := strings.TrimSpace(string(root["claims"]))
	if claimsRaw == "" || claimsRaw[0] != '[' || json.Unmarshal(root["claims"], &claimsValue) != nil {
		return groundAgentModelOutput{}, groundAgentErr("claims and missing must be arrays")
	}
	missingValue, missingErr := groundAgentStringArray(root["missing"])
	if missingErr != nil {
		return groundAgentModelOutput{}, missingErr
	}
	output := groundAgentModelOutput{
		claims:  make([]groundAgentModelClaim, 0, len(claimsValue)),
		missing: make([]string, 0, len(missingValue)),
	}
	for claimIndex, claimValue := range claimsValue {
		var claimObject map[string]json.RawMessage
		if json.Unmarshal(claimValue, &claimObject) != nil || claimObject == nil {
			return groundAgentModelOutput{}, groundAgentErr("claim %d must be an object", claimIndex)
		}
		field := "text"
		if _, ok := claimObject["limit"]; ok {
			field = "limit"
		}
		if !groundAgentExactKeys(claimObject, field, "evidence") {
			return groundAgentModelOutput{}, groundAgentErr("claim %d must contain a statement and evidence", claimIndex)
		}
		var text string
		if json.Unmarshal(claimObject[field], &text) != nil {
			return groundAgentModelOutput{}, groundAgentErr("claim %d text must be a string", claimIndex)
		}
		text = strings.TrimSpace(text)
		hasContent := strings.IndexFunc(text, func(char rune) bool {
			return unicode.IsLetter(char) || unicode.IsNumber(char)
		}) >= 0
		if text == "" || !hasContent || strings.ContainsAny(groundAgentMaskRE.ReplaceAllString(text, ""), "[]【】") || groundAgentHasControl(text) || groundAgentUnsafe(text) {
			return groundAgentModelOutput{}, groundAgentErr("claim %d text is unsafe or empty", claimIndex)
		}
		if field == "limit" {
			text = groundAgentLimitPrefix + strings.TrimSuffix(strings.TrimPrefix(text, groundAgentLimitPrefix), "。") + "。"
		}
		evidence, evidenceErr := groundAgentStringArray(claimObject["evidence"])
		if evidenceErr != nil || len(evidence) == 0 {
			return groundAgentModelOutput{}, groundAgentErr("claim %d evidence must be a non-empty array", claimIndex)
		}
		for evidenceIndex, evidenceID := range evidence {
			if evidenceID == "" || strings.TrimSpace(evidenceID) != evidenceID || groundAgentHasControl(evidenceID) {
				return groundAgentModelOutput{}, groundAgentErr("claim %d evidence %d is invalid", claimIndex, evidenceIndex)
			}
		}
		output.claims = append(output.claims, groundAgentModelClaim{text: text, evidence: evidence})
	}
	for _, missingName := range missingValue {
		output.missing = append(output.missing, strings.TrimSpace(missingName))
	}
	return output, nil
}

func groundAgentIndexSpans(spans []toolSpan) (map[string]toolSpan, error) {
	indexed := make(map[string]toolSpan, len(spans))
	for _, span := range spans {
		if span.ID == "" {
			continue
		}
		if _, exists := indexed[span.ID]; exists {
			return nil, groundAgentErr("duplicate tool span ID %q", span.ID)
		}
		indexed[span.ID] = span
	}
	return indexed, nil
}

func groundAgentValidateSpan(span toolSpan) error {
	if span.ID == "" || strings.TrimSpace(span.Citation.Sentence) == "" || !utf8.ValidString(span.Citation.Sentence) {
		return groundAgentErr("tool span %q has no valid source sentence", span.ID)
	}
	if span.Citation.Start < 0 || span.Citation.End <= span.Citation.Start ||
		span.Citation.End-span.Citation.Start != utf8.RuneCountInString(span.Citation.Sentence) {
		return groundAgentErr("tool span %q has an invalid citation range", span.ID)
	}
	if span.Source.ID != "" && span.Citation.DocumentID != "" && span.Source.ID != span.Citation.DocumentID {
		return groundAgentErr("tool span %q document metadata disagrees", span.ID)
	}
	return nil
}

func groundAgentSearchOnly(span toolSpan) bool {
	return span.Restricted || (!span.Source.Readable && span.Action == "search_knowledge")
}

func groundAgentNormalizeFullwidth(text string) string {
	return strings.Map(func(char rune) rune {
		switch {
		case char >= '０' && char <= '９':
			return '0' + (char - '０')
		case char == '，':
			return ','
		case char == '．':
			return '.'
		case char == '％':
			return '%'
		case char == '＋':
			return '+'
		case char == '－' || char == '−':
			return '-'
		case char == '／':
			return '/'
		case char == '　':
			return ' '
		default:
			return char
		}
	}, text)
}

func groundAgentCanonicalDecimal(value string) string {
	sign := ""
	if value != "" && (value[0] == '+' || value[0] == '-') {
		sign = value[:1]
		value = value[1:]
	}
	integerPart, fractionPart, _ := strings.Cut(value, ".")
	integerPart = strings.TrimLeft(integerPart, "0")
	if integerPart == "" {
		integerPart = "0"
	}
	fractionPart = strings.TrimRight(fractionPart, "0")
	canonical := integerPart
	if fractionPart != "" {
		canonical += "." + fractionPart
	}
	if sign == "-" && canonical != "0" {
		return "-" + canonical
	}
	return canonical
}

func groundAgentDateKey(year, month, day string) string {
	return "date:" + year + "-" + strings.TrimPrefix(month, "0") + "-" + strings.TrimPrefix(day, "0")
}

func groundAgentNormalizeNumber(raw string) (string, bool) {
	normalized := strings.ReplaceAll(groundAgentNormalizeFullwidth(raw), " ", "")
	if matches := groundAgentDateCNRE.FindStringSubmatch(normalized); matches != nil {
		if matches[3] == "" {
			return groundAgentDateKey(matches[1], matches[2], ""), true
		}
		return groundAgentDateKey(matches[1], matches[2], matches[3]), true
	}
	if matches := groundAgentDateOnlyCNRE.FindStringSubmatch(normalized); matches != nil {
		return "year:" + matches[1], true
	}
	if matches := groundAgentDateSepRE.FindStringSubmatch(normalized); matches != nil {
		return groundAgentDateKey(matches[1], matches[2], matches[3]), true
	}
	if matches := groundAgentDateMDRE.FindStringSubmatch(normalized); matches != nil {
		return fmt.Sprintf("monthday:%s-%s", matches[1], matches[2]), true
	}
	if matches := groundAgentDateMonthRE.FindStringSubmatch(normalized); matches != nil {
		return "month:" + matches[1], true
	}
	if matches := groundAgentDateDayRE.FindStringSubmatch(normalized); matches != nil {
		return "day:" + matches[1], true
	}
	body := strings.ReplaceAll(normalized, ",", "")
	sign := ""
	if body != "" && (body[0] == '+' || body[0] == '-') {
		sign, body = body[:1], body[1:]
	}
	currency := ""
	if body != "" {
		first, width := utf8.DecodeRuneInString(body)
		if strings.ContainsRune("¥￥$€£", first) {
			currency = string(first)
			if first == '￥' {
				currency = "¥"
			}
			body = body[width:]
		}
	}
	plain := groundAgentPlainNumber.FindStringSubmatch(sign + body)
	if plain == nil {
		return "", false
	}
	return "number:" + groundAgentCanonicalDecimal(plain[1]) + ":" + currency + strings.ToLower(plain[2]), true
}

func groundAgentNumericKeys(text string) []string {
	matches := groundAgentNumberRE.FindAllStringIndex(text, -1)
	keys := make([]string, 0, len(matches))
	for _, match := range matches {
		key, ok := groundAgentNormalizeNumber(text[match[0]:match[1]])
		if !ok {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

func (signals *groundAgentSignals) merge(other groundAgentSignals) {
	signals.negated = signals.negated || other.negated
	signals.qualifiers |= other.qualifiers
}

func groundAgentSignalsFromText(text string) groundAgentSignals {
	text = groundAgentAttributionRE.ReplaceAllString(text, "")
	signals := groundAgentSignals{}
	if groundAgentNegationRE.MatchString(groundAgentNegationSkip.Replace(text)) {
		signals.negated = true
	}
	qualifierText := groundAgentQualifierClean.Replace(text)
	for _, rule := range groundAgentQualifierRules {
		if rule.pattern.MatchString(qualifierText) {
			signals.qualifiers |= rule.bit
		}
	}
	if groundAgentUpperSuffixRE.MatchString(qualifierText) {
		signals.qualifiers |= groundAgentUpper
	}
	if groundAgentLowerSuffixRE.MatchString(qualifierText) {
		signals.qualifiers |= groundAgentLower
	}
	if groundAgentApproxSuffixRE.MatchString(qualifierText) {
		signals.qualifiers |= groundAgentApprox
	}
	if groundAgentStandaloneApproxRE.MatchString(qualifierText) {
		signals.qualifiers |= groundAgentApprox
	}
	restrictiveText := groundAgentSingleRestrictive.Replace(qualifierText)
	if groundAgentRestrictiveOnlyRE.MatchString(restrictiveText) || strings.Contains(restrictiveText, "仅") ||
		groundAgentOnlyRestrictiveRE.MatchString(restrictiveText) {
		signals.qualifiers |= groundAgentRestrictive
	}
	return signals
}

func groundAgentSentenceSegments(runes []rune) []groundAgentSegment {
	text := string(runes)
	matches := groundAgentSentenceRE.FindAllStringIndex(text, -1)
	segments := make([]groundAgentSegment, 0, len(matches))
	for _, match := range matches {
		start := utf8.RuneCountInString(text[:match[0]])
		end := start + utf8.RuneCountInString(text[match[0]:match[1]])
		segments = append(segments, groundAgentSegment{start: start, end: end})
	}
	return segments
}

func groundAgentTrimSegment(runes []rune, segment groundAgentSegment) (groundAgentSegment, bool) {
	for segment.start < segment.end && unicode.IsSpace(runes[segment.start]) {
		segment.start++
	}
	for segment.end > segment.start && unicode.IsSpace(runes[segment.end-1]) {
		segment.end--
	}
	return segment, segment.start < segment.end
}

func groundAgentSentenceTexts(text string) []string {
	runes := []rune(text)
	sentences := make([]string, 0)
	for _, segment := range groundAgentSentenceSegments(runes) {
		if trimmed, ok := groundAgentTrimSegment(runes, segment); ok {
			sentences = append(sentences, string(runes[trimmed.start:trimmed.end]))
		}
	}
	return sentences
}

func groundAgentProse(sentence string) bool {
	if sentence == "" || strings.ContainsAny(sentence, "|#") || strings.HasPrefix(sentence, "*") || groundAgentUnsafe(sentence) {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(sentence)
	return strings.ContainsRune("。；;！!", last)
}

// A figure number can be numerically equal to a product version. Use
// the title only to recognize the name, then require the literal version
// in prose from the same revision. Only the name can support the claim,
// never unrelated values in the sentence that identifies the product.
func groundAgentVersionSource(doc AnswerDocument, name string, spans []toolSpan) (groundAgentResolvedSpan, error) {
	for _, span := range spans {
		if !doc.Readable || !span.Source.Readable || groundAgentSearchOnly(span) ||
			doc.ID == "" || doc.ID != span.Source.ID || doc.KBID != span.Source.KBID ||
			doc.Version != span.Source.Version || doc.Revision != span.Source.Revision {
			continue
		}
		if !strings.Contains(span.Citation.Sentence, name) || groundAgentValidateSpan(span) != nil {
			continue
		}
		runes := []rune(span.Citation.Sentence)
		for _, segment := range groundAgentSentenceSegments(runes) {
			trimmed, ok := groundAgentTrimSegment(runes, segment)
			if !ok {
				continue
			}
			sentence := string(runes[trimmed.start:trimmed.end])
			if !groundAgentProse(sentence) || !groundAgentHasVersion(sentence, name) {
				continue
			}
			citation := span.Citation
			citation.Start += trimmed.start
			citation.End = span.Citation.Start + trimmed.end
			citation.Sentence = sentence
			return groundAgentResolvedSpan{span: span, citation: citation, region: name}, nil
		}
	}
	return groundAgentResolvedSpan{}, groundAgentErr("unsupported number in versioned name")
}

func groundAgentHasVersion(text, name string) bool {
	_, tail, found := strings.Cut(text, name)
	return found && (tail == "" || !strings.ContainsRune("0123456789.", rune(tail[0])))
}

func groundAgentVersionRefs(text string, refs []groundAgentResolvedSpan, spans []toolSpan) ([]groundAgentResolvedSpan, error) {
	if !strings.Contains(text, ".") || strings.HasPrefix(text, groundAgentLimitPrefix) {
		return refs, nil
	}
	checked := make(map[string]bool)
	for _, item := range refs {
		doc := item.span.Source
		prefix := groundAgentVersionRE.FindStringSubmatch(doc.Title)
		if len(prefix) == 0 || checked[doc.ID] {
			continue
		}
		checked[doc.ID] = true
		start := strings.Index(text, prefix[1])
		if start < 0 {
			continue
		}
		version := groundAgentVersionRE.FindStringSubmatch(text[start:])
		if len(version) == 0 || version[1] != prefix[1] {
			continue
		}
		name := version[0]
		if slices.ContainsFunc(refs, func(ref groundAgentResolvedSpan) bool {
			if ref.span.Source.ID != doc.ID || ref.span.Source.Revision != doc.Revision {
				return false
			}
			for _, sentence := range groundAgentSentenceTexts(ref.region) {
				if groundAgentProse(sentence) && groundAgentHasVersion(sentence, name) {
					return true
				}
			}
			return false
		}) {
			continue
		}
		ref, err := groundAgentVersionSource(doc, name, spans)
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func groundAgentWordTokens(text string) map[string]struct{} {
	tokens := make(map[string]struct{})
	lower := strings.ToLower(text)
	for _, phrase := range groundAgentHanRE.FindAllString(lower, -1) {
		runes := []rune(phrase)
		for index := 0; index+1 < len(runes); index++ {
			pair := string(runes[index : index+2])
			if _, stopped := groundAgentStopTokens[pair]; !stopped {
				tokens[pair] = struct{}{}
			}
		}
	}
	for _, word := range groundAgentWordRE.FindAllString(lower, -1) {
		if len(word) >= 2 {
			tokens[word] = struct{}{}
		}
	}
	return tokens
}

func groundAgentWordOverlap(left, right map[string]struct{}) int {
	score := 0
	for token := range left {
		if _, exists := right[token]; exists {
			score++
		}
	}
	return score
}

func groundAgentSelectCitation(claim string, span toolSpan) (Citation, string, error) {
	runes := []rune(span.Citation.Sentence)
	if groundAgentSearchOnly(span) && len(runes) > groundAgentExcerptRuneLimit {
		runes = runes[:groundAgentExcerptRuneLimit]
	}
	if len(runes) == 0 {
		return Citation{}, "", groundAgentErr("tool span %q has no usable excerpt", span.ID)
	}
	claimNumbers := make(map[string]bool)
	for _, key := range groundAgentNumericKeys(claim) {
		claimNumbers[key] = true
	}
	claimWords := groundAgentWordTokens(claim)
	// A comparison can cite several sentences in one tool result. Keep their
	// original offsets, including a table's heading when a row is selected.
	selected := groundAgentSegment{start: len(runes)}
	type excerpt struct {
		groundAgentSegment
		words   map[string]struct{}
		numbers []string
		score   int
		table   bool
	}
	var choices []excerpt
	header := -1
	for _, sentence := range groundAgentSentenceSegments(runes) {
		trimmed, ok := groundAgentTrimSegment(runes, sentence)
		if !ok {
			continue
		}
		candidate := string(runes[trimmed.start:trimmed.end])
		if groundAgentUnsafe(candidate) || strings.HasPrefix(candidate, "# ") || strings.HasPrefix(candidate, "##") {
			continue
		}
		if !strings.HasPrefix(candidate, "|") {
			header = -1
		} else if header < 0 {
			header = trimmed.start
		}
		words := groundAgentWordTokens(candidate)
		numbers := groundAgentNumericKeys(candidate)
		score := groundAgentWordOverlap(claimWords, words)
		for _, key := range numbers {
			if claimNumbers[key] {
				score += 100
			}
		}
		if header >= 0 && claim != candidate {
			trimmed.start = header
		}
		choices = append(choices, excerpt{trimmed, words, numbers, score, header >= 0})
	}
	sort.SliceStable(choices, func(i, j int) bool { return choices[i].score > choices[j].score })
	for _, choice := range choices {
		// Repeated product names must not widen a price or date citation.
		addsNumber := false
		for _, key := range choice.numbers {
			if claimNumbers[key] {
				addsNumber = true
				delete(claimNumbers, key)
			}
		}
		added := groundAgentWordOverlap(claimWords, choice.words)
		if !addsNumber && added < 3 && !(choice.table && added >= 2) && selected.end > 0 {
			continue
		}
		if choice.score == 0 {
			break
		}
		for token := range choice.words {
			delete(claimWords, token)
		}
		selected.start = min(selected.start, choice.start)
		selected.end = max(selected.end, choice.end)
	}
	if selected.end == 0 {
		selected = groundAgentSegment{end: len(runes)}
	}
	if groundAgentUnsafe(string(runes[selected.start:selected.end])) {
		return Citation{}, "", groundAgentErr("tool span %q excerpt contains disallowed content", span.ID)
	}
	citation := span.Citation
	citation.Start = span.Citation.Start + selected.start
	citation.End = span.Citation.Start + selected.end
	citation.Sentence = string(runes[selected.start:selected.end])
	return citation, citation.Sentence, nil
}

// Keep a leading qualifier attached to the predicate that follows it.
// A negation on a different clause must not reverse that predicate.
func groundAgentClauses(text string) []string {
	var clauses []string
	for _, sentence := range groundAgentSentenceTexts(text) {
		if strings.Contains(sentence, "，") && groundAgentScopeRE.MatchString(sentence) {
			clauses = append(clauses, sentence)
			continue
		}
		var prefix string
		for _, part := range strings.FieldsFunc(sentence, func(r rune) bool { return r == '，' || r == '：' }) {
			part = prefix + strings.TrimSpace(part)
			prefix = ""
			if part == "原则上" || part == "预计" || part == "按原则" || part == "据预计" || part == "一般原则" {
				prefix = part + "，"
				continue
			}
			if part != "" {
				clauses = append(clauses, part)
			}
		}
		if prefix != "" {
			clauses = append(clauses, prefix)
		}
	}
	return clauses
}

func groundAgentSourceContexts(regions []string) []groundAgentContext {
	var contexts []groundAgentContext
	for _, region := range regions {
		for _, clause := range groundAgentClauses(region) {
			numberKeys := make(map[string]bool)
			for _, key := range groundAgentNumericKeys(clause) {
				numberKeys[key] = true
			}
			contexts = append(contexts, groundAgentContext{
				words:      groundAgentWordTokens(clause),
				numberKeys: numberKeys,
				signals:    groundAgentSignalsFromText(clause),
			})
		}
	}
	return contexts
}

// A boundary statement denies an inference from the cited material. It
// cannot introduce a second assertion or supply a value absent from both
// the question and the sources.
func groundAgentValidateBoundary(subject, question, source string) error {
	subject = strings.TrimSuffix(strings.TrimSpace(subject), "。")
	if subject == "" || strings.ContainsAny(subject, "。！？!?；;，,：:") || utf8.RuneCountInString(subject) > 80 {
		return groundAgentErr("unsupported inference boundary")
	}
	// The server supplies the negative prefix. A second negative modal
	// would reverse the inference unless that restriction was itself asked.
	for _, modal := range []string{"不能", "不可以", "不可视为", "不得", "无法认定", "无法确定"} {
		if strings.Contains(subject, modal) && !strings.Contains(question, modal) {
			return groundAgentErr("unsupported inference boundary")
		}
	}
	allowed := make(map[string]bool)
	for _, key := range groundAgentNumericKeys(question + " " + source) {
		allowed[key] = true
	}
	for _, key := range groundAgentNumericKeys(subject) {
		if !allowed[key] {
			return groundAgentErr("boundary contains an unsupported number or unit")
		}
	}
	return nil
}

// A cross-document summary cannot borrow one party's external audience
// for everyone. Independently attributed steps and limits are separate.
func groundAgentValidateSharedScope(text string, refs []groundAgentResolvedSpan) error {
	if strings.HasPrefix(text, groundAgentLimitPrefix) ||
		!groundAgentExternalRE.MatchString(text) || !groundAgentSharedRE.MatchString(text) {
		return nil
	}
	supported := make(map[string]bool)
	for _, ref := range refs {
		key := groundAgentDocumentKey(ref.span)
		supported[key] = supported[key] || groundAgentExternalRE.MatchString(ref.region)
	}
	if len(supported) < 2 && groundAgentPluralDocsRE.MatchString(text) {
		return groundAgentErr("unsupported shared scope")
	}
	for _, ok := range supported {
		if !ok {
			return groundAgentErr("unsupported shared scope")
		}
	}
	return nil
}

// Keep each measured value with its reporting date. A combined citation
// can contain the requested date and a value reported only on another date.
func groundAgentDatedMeasures(text string) map[string][]string {
	measures := make(map[string][]string)
	for _, sentence := range groundAgentSentenceTexts(text) {
		var dates, values []string
		for _, key := range groundAgentNumericKeys(sentence) {
			switch {
			case strings.HasPrefix(key, "date:"), strings.HasPrefix(key, "year:"), strings.HasPrefix(key, "monthday:"):
				dates = append(dates, key)
			// Bare numbers include version and figure identifiers.
			case strings.HasPrefix(key, "number:") && !strings.HasSuffix(key, ":"):
				values = append(values, key)
			}
		}
		// A single reporting date applies to the whole sentence, even
		// when it follows the amount. Parallel lists pair in source order.
		for i, value := range values {
			switch {
			case len(dates) == 1:
				measures[value] = append(measures[value], dates[0])
			case len(dates) == len(values):
				measures[value] = append(measures[value], dates[i])
			}
		}
	}
	return measures
}

func groundAgentValidateSupport(claim, question string, regions []string) error {
	source := strings.Join(regions, "\n")
	for _, mask := range groundAgentMaskRE.FindAllString(claim, -1) {
		if !strings.Contains(source, mask) {
			return groundAgentErr("unsupported redaction marker")
		}
	}
	if subject, boundary := strings.CutPrefix(claim, groundAgentLimitPrefix); boundary {
		return groundAgentValidateBoundary(subject, question, source)
	}
	if measures := groundAgentDatedMeasures(claim); len(measures) > 0 {
		reported := groundAgentDatedMeasures(source)
		for value, dates := range measures {
			for _, date := range dates {
				if len(reported[value]) > 0 && !slices.Contains(reported[value], date) {
					return groundAgentErr("claim contains an unsupported number for its date")
				}
			}
		}
	}
	contexts := groundAgentSourceContexts(regions)
	statement := groundAgentSignalsFromText(claim)
	for _, clause := range groundAgentClauses(claim) {
		actual := groundAgentSignalsFromText(clause)
		words := groundAgentWordTokens(clause)
		keys := groundAgentNumericKeys(clause)
		if len(keys) == 0 {
			keys = []string{""}
		}
		var expected groundAgentSignals
		for _, key := range keys {
			bestScore := -1
			var closest groundAgentSignals
			for _, context := range contexts {
				if key != "" && !context.numberKeys[key] {
					continue
				}
				score := groundAgentWordOverlap(words, context.words)
				if score > bestScore {
					bestScore = score
					closest = context.signals
				}
			}
			if key != "" && bestScore < 0 {
				return groundAgentErr("claim contains an unsupported number or unit")
			}
			if key != "" || bestScore > 0 {
				expected.merge(closest)
			}
		}
		// A column heading qualifies all rows underneath it. Bounds on a
		// redacted quantity do not describe an independent qualitative fact.
		if actual.qualifiers&groundAgentTarget != 0 && groundAgentTableHeadingRE.MatchString(source) {
			expected.qualifiers |= groundAgentTarget
		}
		if keys[0] == "" && groundAgentMaskRE.MatchString(source) &&
			!strings.Contains(clause, "脱敏") && actual.qualifiers&(groundAgentUpper|groundAgentLower) == 0 {
			expected.qualifiers &^= groundAgentUpper | groundAgentLower
		}
		// In a descriptive list a single goal or estimate may introduce
		// several clauses. Numeric assertions still carry their own limits.
		if keys[0] == "" && !strings.Contains(clause, "已") && !strings.Contains(clause, "实际") {
			shared := statement.qualifiers & (groundAgentTarget | groundAgentForecast | groundAgentApprox)
			actual.qualifiers |= expected.qualifiers & shared
		}
		if actual != expected {
			if keys[0] != "" {
				return groundAgentErr("claim changes a number's negation or qualifier")
			}
			return groundAgentErr("claim changes a related negation or qualifier")
		}
	}
	return nil
}

func groundAgentCloneDocument(document AnswerDocument) AnswerDocument {
	if document.Classification != nil {
		classification := *document.Classification
		document.Classification = &classification
	}
	return document
}

func groundAgentCloneDocuments(documents []AnswerDocument) []AnswerDocument {
	if documents == nil {
		return nil
	}
	cloned := make([]AnswerDocument, len(documents))
	for index, document := range documents {
		cloned[index] = groundAgentCloneDocument(document)
	}
	return cloned
}

func groundAgentCopyAnswer(base Answer) Answer {
	result := base
	result.Retrieved = groundAgentCloneDocuments(base.Retrieved)
	result.Documents = []AnswerDocument{}
	result.Citations = []Citation{}
	result.Parts = nil
	result.GeneratedAnswer = ""
	if base.RerankModel != nil {
		rerankModel := *base.RerankModel
		result.RerankModel = &rerankModel
	}
	if base.Retrieval != nil {
		retrieval := *base.Retrieval
		result.Retrieval = &retrieval
	}
	return result
}

func groundAgentDocumentKey(span toolSpan) string {
	if span.Source.ID != "" {
		return span.Source.ID
	}
	if span.Citation.DocumentID != "" {
		return span.Citation.DocumentID
	}
	return "span:" + span.ID
}

func newGroundAgentCitationState() *groundAgentCitationState {
	return &groundAgentCitationState{
		citations:    make([]Citation, 0),
		documents:    make([]AnswerDocument, 0),
		documentSeen: make(map[string]bool),
		restricted:   make(map[string]bool),
		windows:      make(map[string]groundAgentWindow),
	}
}

func (state *groundAgentCitationState) add(span toolSpan, citation Citation) (int, error) {
	docKey := groundAgentDocumentKey(span)
	if groundAgentSearchOnly(span) || state.restricted[docKey] {
		window := groundAgentWindow{chunkID: span.Citation.ChunkID, start: span.Citation.Start, end: span.Citation.End}
		if existing, exists := state.windows[docKey]; exists && existing != window {
			return 0, groundAgentErr("search-only document %q used more than one excerpt window", docKey)
		}
		state.restricted[docKey] = true
		state.windows[docKey] = window
	}
	for index, existing := range state.citations {
		if existing == citation {
			return index, nil
		}
	}
	if len(state.citations) >= groundAgentMaxCitations {
		return 0, groundAgentErr("citation limit exceeded")
	}
	state.citations = append(state.citations, citation)
	if !state.documentSeen[docKey] {
		state.documentSeen[docKey] = true
		state.documents = append(state.documents, groundAgentCloneDocument(span.Source))
	}
	return len(state.citations) - 1, nil
}

func groundAgentMissingLabel(question, missing string) string {
	if missing == "" || utf8.RuneCountInString(missing) > 40 || groundAgentHasControl(missing) ||
		groundAgentUnsafe(missing) || strings.ContainsAny(missing, "。！？!?；;，,") ||
		!strings.Contains(question, missing) {
		return groundAgentGenericMissing
	}
	return missing
}

func groundAgentUniqueSorted(indices []int) []int {
	seen := make(map[int]bool, len(indices))
	result := make([]int, 0, len(indices))
	for _, index := range indices {
		if !seen[index] {
			seen[index] = true
			result = append(result, index)
		}
	}
	sort.Ints(result)
	return result
}

func groundAgentCloneParts(parts []AnswerPart) []AnswerPart {
	if len(parts) == 0 {
		return nil
	}
	cloned := make([]AnswerPart, len(parts))
	for index, part := range parts {
		cloned[index] = AnswerPart{Field: part.Field, Citations: append([]int(nil), part.Citations...)}
		if cloned[index].Citations == nil {
			cloned[index].Citations = []int{}
		}
	}
	return cloned
}

// Preserve an explicit goal heading when the model summarizes a row as a
// bare fact. Only apply it to a single value column with label columns;
// mixed target/actual tables need the model to identify the correct column.
func groundAgentTableLabel(claim string, regions []string) string {
	if len(regions) != 1 || strings.HasPrefix(claim, groundAgentLimitPrefix) {
		return ""
	}
	header, rows, ok := strings.Cut(strings.TrimSpace(regions[0]), "\n")
	if !ok || !strings.HasPrefix(header, "|") || !strings.HasPrefix(strings.TrimSpace(rows), "|") || strings.Contains(rows, "\n\n") {
		return ""
	}
	label := ""
	for _, cell := range strings.Split(strings.Trim(header, "|"), "|") {
		switch name := strings.Trim(cell, "* \t\r"); name {
		case "序号", "项目", "指标", "类别", "名称", "指标类别", "指标名称":
		case "建议目标值", "建议值", "建议目标", "目标值", "目标指标":
			if label != "" {
				return ""
			}
			label = name
		default:
			return ""
		}
	}
	if label == "" || strings.Contains(claim, label) || strings.Contains(claim, "建议") || strings.Contains(claim, "表头") {
		return ""
	}
	return label
}

func groundAgentAnswer(base Answer, raw string, spans []toolSpan) ([]Answer, error) {
	modelOutput, err := groundAgentParseModelOutput(raw)
	if err != nil {
		return nil, err
	}
	if len(modelOutput.claims) == 0 {
		return nil, nil
	}
	indexedSpans, err := groundAgentIndexSpans(spans)
	if err != nil {
		return nil, err
	}
	missingParts := make([]AnswerPart, 0, len(modelOutput.missing))
	for _, missing := range modelOutput.missing {
		missingParts = append(missingParts, AnswerPart{
			Field:     groundAgentMissingLabel(base.Question, missing),
			Citations: []int{},
		})
	}
	state := newGroundAgentCitationState()
	claimParts := make([]AnswerPart, 0, len(modelOutput.claims))
	generatedSentences := make([]string, 0, len(modelOutput.claims))
	restrictedRunes := make(map[string]int)
	snapshots := make([]Answer, 0, len(modelOutput.claims))
	for claimIndex, claim := range modelOutput.claims {
		resolved := make([]groundAgentResolvedSpan, 0, len(claim.evidence))
		seenEvidence := make(map[string]bool, len(claim.evidence))
		for evidenceIndex, evidenceID := range claim.evidence {
			if seenEvidence[evidenceID] {
				continue
			}
			seenEvidence[evidenceID] = true
			span, exists := indexedSpans[evidenceID]
			if !exists {
				return nil, groundAgentErr("claim %d evidence %d references an unknown span", claimIndex, evidenceIndex)
			}
			if err := groundAgentValidateSpan(span); err != nil {
				return nil, err
			}
			if groundAgentSearchOnly(span) {
				key := groundAgentDocumentKey(span)
				restrictedRunes[key] += utf8.RuneCountInString(claim.text)
				if restrictedRunes[key] > groundAgentExcerptRuneLimit {
					return nil, groundAgentErr("search-only answer exceeds the excerpt limit")
				}
			}
			// A limit describes absent information. A shared conclusion
			// may paraphrase each party in different words. Locate these
			// claims by the facts attributed to this specific evidence ID.
			anchor := claim.text
			shared := len(claim.evidence) > 1 && groundAgentSharedRE.MatchString(claim.text)
			if strings.HasPrefix(claim.text, groundAgentLimitPrefix) || shared {
				var facts []string
				for i, other := range modelOutput.claims {
					if i == claimIndex || strings.HasPrefix(other.text, groundAgentLimitPrefix) || !slices.Contains(other.evidence, evidenceID) {
						continue
					}
					if !shared || len(other.evidence) == 1 || !groundAgentSharedRE.MatchString(other.text) {
						facts = append(facts, other.text)
					}
				}
				if len(facts) > 0 {
					if shared {
						facts = append(facts, groundAgentSharedRE.ReplaceAllString(claim.text, " "))
					}
					anchor = strings.Join(facts, " ")
				}
			}
			citation, region, selectErr := groundAgentSelectCitation(anchor, span)
			if selectErr != nil {
				return nil, selectErr
			}
			resolved = append(resolved, groundAgentResolvedSpan{span: span, citation: citation, region: region})
		}
		if err := groundAgentValidateSharedScope(claim.text, resolved); err != nil {
			return nil, &groundAgentClaimError{Index: claimIndex, cause: err}
		}
		resolved, err = groundAgentVersionRefs(claim.text, resolved, spans)
		if err != nil {
			return nil, &groundAgentClaimError{Index: claimIndex, cause: err}
		}
		regions := make([]string, len(resolved))
		for i, ref := range resolved {
			regions[i] = ref.region
		}
		if err := groundAgentValidateSupport(claim.text, base.Question, regions); err != nil {
			return nil, &groundAgentClaimError{Index: claimIndex, cause: err}
		}
		if label := groundAgentTableLabel(claim.text, regions); label != "" && !groundAgentSearchOnly(resolved[0].span) {
			claim.text = "（" + label + "）" + claim.text
		}
		claimCitationIndices := make([]int, 0, len(resolved))
		for _, item := range resolved {
			index, addErr := state.add(item.span, item.citation)
			if addErr != nil {
				return nil, addErr
			}
			claimCitationIndices = append(claimCitationIndices, index)
		}
		claimCitationIndices = groundAgentUniqueSorted(claimCitationIndices)
		var markers strings.Builder
		for _, index := range claimCitationIndices {
			fmt.Fprintf(&markers, "[%d]", index+1)
		}
		generatedSentences = append(generatedSentences, claim.text+markers.String())
		claimParts = append(claimParts, AnswerPart{Field: "", Citations: append([]int(nil), claimCitationIndices...)})
		snapshot := groundAgentCopyAnswer(base)
		snapshot.Outcome = "answer"
		snapshot.Partial = base.Partial || len(missingParts) > 0
		snapshot.GeneratedAnswer = strings.Join(generatedSentences, "\n")
		snapshot.Documents = groundAgentCloneDocuments(state.documents)
		snapshot.Citations = append([]Citation(nil), state.citations...)
		snapshot.Parts = append(groundAgentCloneParts(claimParts), groundAgentCloneParts(missingParts)...)
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, nil
}
