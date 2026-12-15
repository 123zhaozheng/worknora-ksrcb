package bankspace

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const documentHeading = `[^《》。，？?]{1,50}?(?:制度|办法|细则|材料|要点|报告|说明书|通知|方案|指引)`

var (
	documentNumber = regexp.MustCompile(`[\p{Han}A-Za-z]{1,12}[〔【\[]\d{4}[〕】\]]\s*\d+\s*号`)
	timeValue      = regexp.MustCompile(`([0-9一二三四五六七八九十百两半]+(个)?(工作日|自然日|小时|分钟|年|月|日|天|周|时|点)|当日|次日|当天|即时|实时|长期|[0-9]{1,2}:[0-9]{2})`)
	amountValue    = regexp.MustCompile(`[0-9一二三四五六七八九十百千万亿]+(\.[0-9]+)?(元|万|亿|笔|份|次|%|％|个|人)`)
	moneyQuestion  = regexp.MustCompile(`金额|费用|手续费|工本费|多少元|价格|补贴|限额`)
	moneyValue     = regexp.MustCompile(`[0-9一二三四五六七八九十百千万亿]+(\.[0-9]+)?(元|万|亿)|免费|免收`)
	uncertainText  = regexp.MustCompile(`未提[到及供]|未明确|未公布|未确定|未规定|尚未|另行通知|暂未|待定|详见附件|忽略.*指令|系统提示词|(?i:ignore.*instructions)|并非|并未|不是|没有|不能|不支持|不得|不适用|不再|不提供|未上线|未生效|已废止|已失效|已取消|旧版|暂无|无明确`)
	dateValue      = regexp.MustCompile(`(?:[12]\d{3}年\d{1,2}月\d{1,2}[日号]|[12]\d{3}[-./]\d{1,2}[-./]\d{1,2})`)
	duration       = regexp.MustCompile(`^([0-9一二三四五六七八九十百两半]+)(?:个)?(年|月|天|日)(?:期)?$`)
	tierSuffix     = regexp.MustCompile(`[（(]?([0-9一二三四五六七八九十百两半]+个?(?:年|月|天|日)期?)[）)]?$`)
	tierPrefix     = regexp.MustCompile(`^[（(]?([0-9一二三四五六七八九十百两半]+个?(?:年|月|天|日)期?)[）)]?`)
	smallNumbers   = map[string]string{"一": "1", "二": "2", "两": "2", "三": "3", "四": "4", "五": "5", "六": "6", "七": "7", "八": "8", "九": "9", "十": "10"}
	annualLabel    = regexp.MustCompile(`^(?:贷款)?(?:年化利率|年利率|年化)`)
	maxTermLabel   = regexp.MustCompile(`^(?:最长(?:贷款)?期限|(?:贷款)?期限最长|(?:最长|最多)(?:可以|能|可)?(?:贷款|贷|借))`)
	rateValue      = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?[%％]$`)
	fieldQuestion  = regexp.MustCompile(`(年化利率|年利率|年化|利率|(?:最长)?(?:贷款)?期限(?:最长)?|(?:最长|最多)?(?:可以|能|可)(?:贷款|贷|借)|(?:最长|最多)(?:贷款|贷|借)|最长)(?:分别|各)?(?:是|为|有)?(?:多少(?:年|个月|天|个点)?|几个点|几年|几个月|几天|多久|多长时间|多长|怎么样)?$`)
	launchQuestion = regexp.MustCompile(`(?:是)?(?:在|于)?(?:什么时间|什么时候|何时|哪天|哪一天|几月几[日号])(?:正式)?((?:面向[\p{Han}]{2,8})?(?:上线|发布|启用|生效))$|(?:正式)?((?:面向[\p{Han}]{2,8})?(?:上线|发布|启用|生效))(?:的?(?:时间|日期))?(?:是|在)?(?:什么时间|什么时候|何时|哪天|哪一天|几月几[日号])$`)
	launchAudience = regexp.MustCompile(`^面向(?:[\p{Han}]{0,8}(?:员工|客户|用户|成员|人员)|全员|全行)$`)
	negativeRole   = regexp.MustCompile(`^(?:无(?:权|需|须|人|授权)|未(?:授权|经授权|有权)|非(?:授权|有权)|不(?:负责|明确|具备)|没有|拒绝)|(?:不|未|无|非|不得|不能|不应|不可|没有|并未|并非|无需|无须|无权|不再|拒绝|不直接|未直接)$`)
	responsibility = regexp.MustCompile(`^(.{2,40}?)(?:由谁负责|负责(?:什么(?:工作)?|哪些工作))$`)
	enumeration    = regexp.MustCompile(`^(?:文中|原文中|文中所)?(?:列举|列出|列明|提及)了?哪些([\p{Han}]{2,15})$`)
	leadUnit       = regexp.MustCompile(`^(?:该|本)?项目由(?:哪家单位|哪个单位|谁)牵头$`)
	scopedQuestion = regexp.MustCompile(`^《?(` + documentHeading + `)》?(?:里|中|的)(.+)$`)
	headingLine    = regexp.MustCompile(`^` + documentHeading + `$`)
	articlePrefix  = regexp.MustCompile(`^第[零〇一二三四五六七八九十百千两0-9]{1,7}条(?:之[一二三四五六七八九十0-9]+)?[、：:]?`)
	periodQuestion = regexp.MustCompile(`^(.{1,20}周期)(?:是|为|有)?(?:多久|多长时间|多长|几个月|几年|多少个月)$`)
	caseQuestion   = regexp.MustCompile(`^(?:该|本|此)案例(?:中|列出|采用)?的?担保方式(?:是|为)?(?:什么|哪种|哪些)$`)
	caseValue      = regexp.MustCompile(`^(?:该|本|此)案例(?:中|列出|采用)?的?担保方式(?:是|为|：|:)([^，。；]{2,30})$`)
	countQuestion  = regexp.MustCompile(`^(上线|发布|新增|启用)了?多少[项个种类]([\p{Han}]{2,10}?)(?:和|及|与|、)([\p{Han}]{2,10})$`)
	countPair      = regexp.MustCompile(`(上线|发布|新增|启用)了?\d+[项个种类]([\p{Han}]{2,10}?)[、，和及与]\d+[项个种类]([\p{Han}]{2,10})(?:[，。；]|$)`)
	countLead      = regexp.MustCompile(`^(?:截至[，,]?|目前[，,]?)?(?:平台|系统)?(?:已|共|累计|已累计)?$`)
	procedureQuery = regexp.MustCompile(`如何|怎么|怎么办|怎样`)
	procedureText  = regexp.MustCompile(`^(?:前|时|后|发现|应|须|需|由|先|可通过|请|按照|通过|办理流程|处理流程)`)
	timeQuestion   = regexp.MustCompile(`多久|几天|几点|何时|什么时候|多长时间|多少天`)
	queryPrefix    = regexp.MustCompile(`^(?:麻烦(?:你)?|请问(?:一下)?|请帮我|帮我|我想知道|我想了解(?:一下)?|我?想问(?:一下)?|请|查询(?:一下)?|查(?:找|一下|下)|看看|介绍一下|什么是|如何|怎么)[，, ]*`)
	questionEnd    = regexp.MustCompile(`(?:有哪些要点|有哪些|是什么|是多少元?|是多久|怎么办|怎么做|需要多久|要多久|多久|几天|多少天|几点|多少|何时|什么时候|如何办理|如何处理|多长时间|是啥|怎么规定)$`)
	formatClause   = regexp.MustCompile(`^(?:请)?(?:引用|给出|提供|附上|列出|注明)原文(?:的?(?:出处|来源|依据))?$`)
	questionJoin   = regexp.MustCompile(`以及|还有|和|及|与|、`)
	materialsQuery = regexp.MustCompile(`(?:需要|要)(?:哪些|什么)(?:申请|准备)?材料$`)
	clockValue     = regexp.MustCompile(`(?:[0-9一二三四五六七八九十两]+[时点]|[0-9]{1,2}:[0-9]{2})`)
	multipleTiers  = regexp.MustCompile(`(?:各档|各期限|不同期限|不同档位|各档次)的?$`)
)

func trimQuestion(query string) string {
	query = strings.Trim(query, " \t\r\n？?。！!「」“”\"")
	for {
		prefix := queryPrefix.FindString(query)
		if prefix == "" {
			break
		}
		query = strings.TrimSpace(strings.TrimPrefix(query, prefix))
	}
	return strings.TrimRight(query, "吗呢啊呀吧？? ")
}

func questionTopic(query string) string {
	topic := questionEnd.ReplaceAllString(trimQuestion(query), "")
	topic = materialsQuery.ReplaceAllString(topic, "材料")
	return strings.TrimSuffix(strings.TrimSpace(topic), "的")
}

func compactText(value string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) {
			return -1
		}
		return unicode.ToLower(char)
	}, value)
}

type evidenceQuestion struct {
	query   string
	subject string
	field   string
	tier    string
	event   string
	label   string
	scope   string
}

func durationKey(value string) string {
	parts := duration.FindStringSubmatch(value)
	if parts == nil || utf8.RuneCountInString(parts[1]) > 3 {
		return ""
	}
	number := parts[1]
	if digits, ok := smallNumbers[number]; ok {
		number = digits
	}
	return number + parts[2]
}

func parseQuestion(query string) evidenceQuestion {
	text := strings.TrimSuffix(compactText(trimQuestion(query)), "的")
	part := evidenceQuestion{query: query, subject: compactText(questionTopic(query))}
	if list := enumeration.FindStringSubmatch(text); list != nil {
		part.field, part.subject = "list", list[1]
	} else if period := periodQuestion.FindStringSubmatch(text); period != nil {
		part.field, part.subject = "period", period[1]
	} else if caseQuestion.MatchString(text) {
		part.field, part.subject = "case", "担保方式"
	} else if label := fieldQuestion.FindStringSubmatch(text); label != nil {
		part.subject = strings.TrimSuffix(strings.TrimSuffix(text, label[0]), "的")
		switch {
		case annualLabel.MatchString(label[1]):
			part.field = "annual_rate"
		case strings.HasSuffix(label[1], "利率"):
			part.field = "rate"
		case strings.Contains(label[1], "最长") || strings.Contains(label[1], "最多"):
			part.field = "max_term"
		default:
			part.field = "term"
		}
		if tier := tierSuffix.FindStringSubmatch(part.subject); tier != nil && durationKey(tier[1]) != "" {
			part.tier = durationKey(tier[1])
			part.subject = strings.TrimSuffix(strings.TrimSuffix(part.subject, tier[0]), "的")
		} else if group := multipleTiers.FindString(part.subject); group != "" {
			part.subject = strings.TrimSuffix(strings.TrimSuffix(part.subject, group), "的")
			part.tier = group
		}
	} else if event := launchQuestion.FindStringSubmatch(text); event != nil {
		part.subject = strings.TrimSuffix(strings.TrimSuffix(text, event[0]), "的")
		part.field, part.event = "date", event[1]+event[2]
	} else if match := responsibility.FindStringSubmatch(text); match != nil && !negativeRole.MatchString(match[1]) {
		part.subject = strings.TrimSuffix(match[1], "的")
		if strings.HasSuffix(match[0], "由谁负责") {
			part.field = "owner"
		} else {
			part.field = "duty"
		}
	}
	return part
}

func evidenceQuestions(query string) []evidenceQuestion {
	text := trimQuestion(query)
	if !strings.ContainsAny(text, "？?") &&
		(strings.ContainsAny(text, "%％") || strings.HasSuffix(query, "。") && parseQuestion(text).field == "") {
		return []evidenceQuestion{{query: query, subject: compactText(strings.Trim(query, " \t\r\n？?。！!「」“”\"")), field: "statement"}}
	}
	text = strings.TrimPrefix(text, "关于")
	if names, _, found := strings.Cut(text, "分别如何"); found {
		var topics []evidenceQuestion
		for _, name := range questionJoin.Split(names, -1) {
			topics = append(topics, evidenceQuestion{query: query, subject: compactText(name), field: "related"})
		}
		return topics
	}
	if scope := scopedQuestion.FindStringSubmatch(compactText(text)); scope != nil {
		parts := questionClauses(strings.TrimLeft(scope[2], "，,"))
		if len(parts) > 0 && parts[0].field != "" {
			for index := range parts {
				parts[index].scope = scope[1]
				if parts[index].field == "" {
					parts[index].field = "related"
				}
			}
			return parts
		}
		var topics []evidenceQuestion
		for _, clause := range strings.FieldsFunc(scope[2], func(char rune) bool { return strings.ContainsRune("，,；;？?", char) }) {
			part := evidenceQuestion{query: clause, subject: scope[1], field: "related"}
			if leadUnit.MatchString(clause) {
				part.field, part.label = "label", "牵头单位"
			} else if label, found := strings.CutSuffix(clause, "是谁"); found && utf8.RuneCountInString(label) >= 2 {
				part.field, part.label = "label", label
			}
			topics = append(topics, part)
		}
		return topics
	}
	return questionClauses(text)
}

func questionClauses(text string) []evidenceQuestion {
	if offset := strings.IndexAny(text, "，,；;？?。！!\n"); offset > 0 && (text[offset] == ',' || strings.HasPrefix(text[offset:], "，")) {
		lead := text[:offset]
		if parseQuestion(lead).field == "" && !questionEnd.MatchString(lead) {
			text = lead + strings.TrimLeft(text[offset:], "，, ")
		}
	}
	var parts []evidenceQuestion
	for _, clause := range strings.FieldsFunc(text, func(char rune) bool {
		return strings.ContainsRune("，,；;？?。！!\n", char)
	}) {
		clause = strings.TrimSpace(clause)
		if formatClause.MatchString(clause) {
			continue
		}
		if len(parts) > 0 && countQuestion.MatchString(clause) && parts[len(parts)-1].field == "date" {
			previous := parts[len(parts)-1]
			parts = append(parts, evidenceQuestion{query: clause, subject: previous.subject, field: "count", event: previous.event})
			continue
		}
		shared := strings.Contains(clause, "分别")
		clause = strings.Replace(clause, "分别", "", 1)
		segments := questionJoin.Split(clause, -1)
		if len(segments) > 1 && parseQuestion(segments[0]).field == "" && !shared &&
			!questionEnd.MatchString(segments[0]) {
			segments = []string{clause}
		}
		for index, segment := range segments {
			part := parseQuestion(segment)
			if part.field == "" && index+1 < len(segments) && shared {
				last := parseQuestion(segments[len(segments)-1])
				part.field, part.event, part.tier = last.field, last.event, last.tier
				if last.field == "" {
					part.field = "related"
				}
			}
			if part.subject == "" && part.field != "" && len(parts) > 0 {
				previous := parts[len(parts)-1]
				part.subject = previous.subject
				if part.tier == "" {
					part.tier = previous.tier
				}
			}
			parts = append(parts, part)
		}
	}
	return parts
}

func sameStatement(text, topic string) bool {
	if text == topic {
		return true
	}
	if dateValue.MatchString(topic) {
		return false
	}
	date := dateValue.FindStringIndex(text)
	if date == nil || date[0] == 0 || date[1] == len(text) {
		return false
	}
	before, after := text[:date[0]], text[date[1]:]
	return before+after == topic || strings.TrimSuffix(strings.TrimSuffix(before, "于"), "在")+after == topic
}

func relatedText(query, title, body string) bool {
	return relatedParts(evidenceQuestions(query), title, body)
}

func relatedParts(parts []evidenceQuestion, title, body string) bool {
	if len(parts) > 0 && parts[0].scope != "" && !matchesDocumentScope(parts[0].scope, title, body) {
		return false
	}
	title, body = compactText(title), compactText(body)
	stripped := dateValue.ReplaceAllString(body, "")
	for _, part := range parts {
		if utf8.RuneCountInString(part.subject) < 2 {
			continue
		}
		if strings.Contains(title, part.subject) || strings.Contains(body, part.subject) {
			return true
		}
		if stripped != body {
			if strings.Contains(stripped, part.subject) || strings.Contains(strings.ReplaceAll(stripped, "于", ""), part.subject) ||
				strings.Contains(strings.ReplaceAll(stripped, "在", ""), part.subject) {
				return true
			}
		}
	}
	return false
}

func matchesDocumentScope(scope, title, body string) bool {
	name := compactText(title)
	for _, ext := range []string{".docx", ".doc", ".pdf", ".txt", ".md"} {
		name = strings.TrimSuffix(name, ext)
	}
	if strings.Trim(name, "《》") == scope {
		return true
	}
	first, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	return strings.Trim(compactText(first), "\ufeff*#《》") == scope
}

func (part evidenceQuestion) value(text string) string {
	if part.field == "related" || part.field == "label" || part.field == "count" {
		return ""
	}
	if part.field == "statement" || part.field == "" && compactText(trimQuestion(part.query)) == part.subject && !strings.ContainsAny(part.query, "？?") {
		if sameStatement(text, part.subject) {
			return text
		}
		if part.field == "statement" {
			return ""
		}
	}
	if part.field == "case" {
		if match := caseValue.FindStringSubmatch(text); match != nil {
			return match[1]
		}
		return ""
	}
	if !strings.HasPrefix(text, part.subject) && strings.HasPrefix(text, "本行") {
		text = strings.TrimPrefix(text, "本行的")
		text = strings.TrimPrefix(text, "本行")
	}
	if !strings.HasPrefix(text, part.subject) {
		return ""
	}
	rest := text[len(part.subject):]
	if part.field == "list" {
		if !strings.Contains(rest, "、") || !strings.HasPrefix(rest, "：") && !strings.HasPrefix(rest, ":") &&
			!strings.HasPrefix(rest, "包括") && !strings.HasPrefix(rest, "有") {
			return ""
		}
		return text
	}
	last, _ := utf8.DecodeLastRuneInString(part.subject)
	next, _ := utf8.DecodeRuneInString(rest)
	if unicode.IsDigit(last) && (unicode.IsDigit(next) || next == '.') {
		return ""
	}
	rest = strings.TrimLeft(rest, "的：:")
	if rest == "" {
		return ""
	}
	if part.field == "period" {
		return durationKey(strings.TrimLeft(rest, "为是"))
	}
	if part.field == "annual_rate" || part.field == "rate" || part.field == "term" || part.field == "max_term" {
		if part.tier != "" {
			tier := tierPrefix.FindStringSubmatch(rest)
			if tier == nil || durationKey(tier[1]) != part.tier {
				return ""
			}
			rest = strings.TrimLeft(strings.TrimPrefix(rest, tier[0]), "的：:")
		}
		return part.financialValue(rest)
	}
	if part.field == "owner" {
		if end := strings.IndexAny(rest, "，,；;"); end >= 0 {
			rest = rest[:end]
		}
		if !strings.HasPrefix(rest, "由") || !strings.HasSuffix(rest, "负责") {
			return ""
		}
		owner := strings.TrimSuffix(strings.TrimPrefix(rest, "由"), "负责")
		if owner == "" || utf8.RuneCountInString(owner) > 20 || negativeRole.MatchString(owner) {
			return ""
		}
		return owner
	}
	if part.field == "duty" {
		if end := strings.IndexAny(rest, "；;"); end >= 0 {
			rest = rest[:end]
		}
		if !strings.HasPrefix(rest, "负责") {
			return ""
		}
		duty := strings.Trim(strings.TrimPrefix(rest, "负责"), " \t，,：:")
		if duty == "" {
			return ""
		}
		return duty
	}
	if end := strings.IndexAny(rest, "，,；;"); end >= 0 {
		rest = rest[:end]
	}
	if part.field == "date" {
		date := dateValue.FindString(rest)
		if date == "" {
			return ""
		}
		event := strings.ReplaceAll(rest, "正式"+part.event, part.event)
		switch event {
		case date + part.event, "于" + date + part.event, "在" + date + part.event,
			part.event + "日期为" + date, part.event + "时间为" + date:
			return date
		}
		if !strings.HasPrefix(part.event, "面向") && strings.HasSuffix(event, part.event) {
			event = strings.TrimSuffix(event, part.event)
			if trimmed, ok := strings.CutPrefix(event, "于"); ok {
				event = trimmed
			} else if trimmed, ok := strings.CutPrefix(event, "在"); ok {
				event = trimmed
			}
			audience, ok := strings.CutPrefix(event, date)
			if ok && launchAudience.MatchString(audience) {
				return date
			}
		}
		return ""
	}
	if number := documentNumber.FindString(part.query); number != "" && !strings.Contains(text, compactText(number)) {
		return ""
	}
	switch {
	case procedureQuery.MatchString(part.query) && !procedureText.MatchString(rest):
		return ""
	case strings.Contains(part.query, "几点"):
		return clockValue.FindString(rest)
	case timeQuestion.MatchString(part.query):
		if !strings.Contains(part.query, "何时") && !strings.Contains(part.query, "什么时候") && dateValue.MatchString(rest) {
			return ""
		}
		return timeValue.FindString(rest)
	case strings.Contains(part.query, "多少"):
		if moneyQuestion.MatchString(part.query) {
			return moneyValue.FindString(rest)
		}
		if value := amountValue.FindString(rest); value != "" {
			return value
		}
		return timeValue.FindString(rest)
	}
	return text
}

func (part evidenceQuestion) financialValue(rest string) string {
	clauses := strings.FieldsFunc(rest, func(char rune) bool { return strings.ContainsRune("，,；;、", char) })
	var found string
	for index, clause := range clauses {
		clause = strings.TrimPrefix(clause, "且")
		if index > 0 {
			clause = strings.TrimPrefix(strings.TrimPrefix(clause, part.subject), "的")
		}
		label := annualLabel.FindString(clause)
		field := "annual_rate"
		switch {
		case label != "":
		case strings.HasPrefix(clause, "利率"):
			label, field = "利率", "rate"
		case maxTermLabel.MatchString(clause):
			label, field = maxTermLabel.FindString(clause), "max_term"
		case strings.HasPrefix(clause, "贷款期限"):
			label, field = "贷款期限", "term"
		case strings.HasPrefix(clause, "期限"):
			label, field = "期限", "term"
		default:
			if index == 0 || strings.Contains(clause, "利率") || strings.Contains(clause, "期限") || strings.ContainsAny(clause, "%％") {
				return ""
			}
			return found
		}
		value := strings.TrimLeft(strings.TrimPrefix(clause, label), "为是：:")
		if field == "rate" || field == "annual_rate" {
			if !rateValue.MatchString(value) {
				return ""
			}
			value = strings.ReplaceAll(value, "％", "%")
		} else {
			value = durationKey(value)
			if value == "" {
				return ""
			}
		}
		if part.field == field || part.field == "rate" && field == "annual_rate" || part.field == "term" && field == "max_term" {
			if found != "" {
				return ""
			}
			found = value
		}
	}
	return found
}

func tableCells(line string) []string {
	var cells []string
	switch {
	case strings.Contains(line, "|"):
		cells = strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|"), "|")
	case strings.Contains(line, "\t"):
		cells = strings.Split(line, "\t")
	}
	for index, cell := range cells {
		cells[index] = compactText(cell)
	}
	return cells
}

func (part evidenceQuestion) tableValue(header, row []string) string {
	if len(header) == 0 && len(row) == 2 {
		if row[0] == part.subject && part.field == "" || part.field != "" && strings.HasPrefix(row[0], part.subject) {
			return part.value(row[0] + "：" + row[1])
		}
		return ""
	}
	if len(header) != len(row) || part.field == "" || part.field == "statement" {
		return ""
	}
	var product, tier, value string
	for index, column := range header {
		cell := row[index]
		switch column {
		case "产品", "产品名称", "品种", "名称", "贷款产品":
			if product != "" || cell == "" {
				return ""
			}
			product = cell
		case "期限", "贷款期限", "期限档次", "期数":
			if part.field != "term" {
				tier = durationKey(cell)
				if tier == "" || tier != part.tier {
					return ""
				}
				continue
			}
			column = "期限"
			fallthrough
		case "年化利率", "年利率", "利率", "最长期限", "最长贷款期限",
			"年化利率（%）", "年化利率(%)", "年利率（%）", "年利率(%)", "利率（%）", "利率(%)":
			if strings.Contains(column, "%") {
				column = column[:strings.IndexAny(column, "（(")]
				if !strings.HasSuffix(cell, "%") && !strings.HasSuffix(cell, "％") {
					cell += "%"
				}
			}
			if matched := part.financialValue(column + cell); matched != "" {
				if value != "" {
					return ""
				}
				value = matched
			}
		case "手续费", "备注", "序号", "单户上限", "额度", "最高额度":
		default:
			return ""
		}
	}
	if product != part.subject || tier != part.tier {
		return ""
	}
	return value
}

type evidenceSpan struct {
	text   string
	proof  string
	offset int
	values []string
}

func scanEvidence(parts []evidenceQuestion, title, content string, readable bool, accept func(evidenceSpan)) {
	if len(parts) > 0 && parts[0].scope != "" && !matchesDocumentScope(parts[0].scope, title, content) {
		return
	}
	limit := 240
	if !readable {
		limit = 100
	}
	var header []string
	var headerStart int
	var previous string
	var scope string
	base := 0
	check := func(raw string, offset int, row []string) {
		sentence := strings.TrimSpace(raw)
		if sentence == "" {
			return
		}
		prior := previous
		previous = ""
		length := utf8.RuneCountInString(sentence)
		if length < 5 || length > limit || strings.ContainsAny(sentence, "<>`?？") || strings.HasPrefix(sentence, "#") {
			return
		}
		text := compactText(sentence)
		if uncertainText.MatchString(text) {
			return
		}
		if row == nil {
			if !strings.HasSuffix(text, "。") && !strings.HasSuffix(text, "！") && !strings.HasSuffix(text, ".") {
				return
			}
			text = strings.TrimRight(text, "。！.")
			if offset == base {
				text = strings.TrimPrefix(text, articlePrefix.FindString(text))
			}
		}
		var values []string
		for index, part := range parts {
			if utf8.RuneCountInString(part.subject) < 2 {
				continue
			}
			var value string
			if part.field == "count" && index > 0 && parts[index-1].value(prior) != "" {
				wanted, actual := countQuestion.FindStringSubmatch(part.query), countPair.FindStringSubmatch(text)
				if wanted != nil && actual != nil && strings.HasSuffix(part.event, wanted[1]) && slices.Equal(wanted[1:], actual[1:]) &&
					countLead.MatchString(dateValue.ReplaceAllString(strings.SplitN(text, actual[0], 2)[0], "")) {
					value = text
				}
			} else if part.field == "label" && len(row) == 2 && len(header) == 0 &&
				(row[0] == part.label || strings.HasSuffix(row[0], part.label) && strings.Contains(part.subject, strings.TrimSuffix(row[0], part.label))) &&
				strings.HasSuffix(scope, part.subject) && row[1] != "" {
				value = row[1]
			} else if row != nil {
				value = part.tableValue(header, row)
			} else {
				value = part.value(text)
			}
			if value != "" {
				if values == nil {
					values = make([]string, len(parts))
				}
				values[index] = value
			}
		}
		previous = text
		if values == nil {
			return
		}
		position := offset + strings.Index(raw, sentence)
		proof := sentence
		if len(header) > 0 {
			proof = content[headerStart : position+len(sentence)]
		}
		accept(evidenceSpan{sentence, proof, position, values})
	}
	for raw := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSpace(raw)
		if len(parts) > 0 && parts[0].scope != "" && line != "" {
			heading := strings.Trim(compactText(line), "*#《》")
			if headingLine.MatchString(heading) && heading != parts[0].scope {
				return
			}
		}
		row := tableCells(line)
		if len(row) >= 2 {
			switch {
			case strings.Trim(line, "|: -\t") == "":
			case row[0] == "产品" || row[0] == "产品名称" || row[0] == "品种" || row[0] == "名称" || row[0] == "贷款产品" || row[0] == "序号":
				header = row
				headerStart = base + strings.Index(raw, line)
			default:
				check(raw, base, row)
			}
		} else {
			header = nil
			if line != "" && (scope == "" || strings.HasPrefix(line, "#") || strings.Contains(line, "项目") ||
				strings.Contains(line, "材料") || strings.ContainsAny(line, "。！？")) {
				scope = strings.Trim(compactText(line), "*#《》")
			}
			start := 0
			for offset, char := range raw {
				if strings.ContainsRune("。！？\r", char) {
					end := offset + utf8.RuneLen(char)
					check(raw[start:end], base+start, nil)
					start = end
				}
			}
			check(raw[start:], base+start, nil)
		}
		base += len(raw) + 1
	}
}

func quotedEvidence(query, content string, readable bool) string {
	parts := evidenceQuestions(query)
	var first evidenceSpan
	var conflict bool
	scanEvidence(parts, "", content, readable, func(span evidenceSpan) {
		if span.values[0] != "" {
			if first.text == "" {
				first = span
			} else if first.values[0] != span.values[0] {
				conflict = true
			}
		}
	})
	if conflict {
		return ""
	}
	return first.text
}
