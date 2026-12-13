package bankspace

import (
	"encoding/json"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type SensitiveResult struct {
	Status   string `json:"status"`
	Identity int    `json:"identity"`
	BankCard int    `json:"bank_card"`
}

const (
	sensitiveMaxFiles       = 100
	sensitiveMaxChunks      = 1024
	sensitiveMaxChunkRunes  = 16 << 10
	sensitiveMaxManualRunes = 256 << 10
	sensitiveMaxRunes       = 2 << 20
)

func scanSensitive(db *gorm.DB, kb kbRow, ids []string) map[string]SensitiveResult {
	results := make(map[string]SensitiveResult)
	var requested []string
	for _, id := range ids {
		if _, seen := results[id]; seen || id == "" {
			continue
		}
		if len(requested) == sensitiveMaxFiles {
			results[id] = SensitiveResult{Status: "partial"}
			continue
		}
		requested = append(requested, id)
		results[id] = SensitiveResult{Status: "failed"}
	}
	if len(requested) == 0 || db == nil || kb.ID == "" || kb.TenantID == 0 {
		return results
	}

	documents := db.Table("knowledges").
		Where("tenant_id=? AND knowledge_base_id=? AND deleted_at IS NULL", kb.TenantID, kb.ID).
		Where("id IN ? AND type IN ('file','file_url','url','manual') AND parse_status<>?", requested, types.ParseStatusDeleting)
	var files []struct{ ID, Type, ParseStatus string }
	if err := documents.Select("id,type,parse_status").Find(&files).Error; err != nil {
		return results
	}
	for _, id := range requested {
		delete(results, id)
	}
	var manuals, parsed []string
	for _, file := range files {
		status := "partial"
		switch {
		case file.Type == types.KnowledgeTypeManual:
			manuals = append(manuals, file.ID)
		case file.ParseStatus == types.ParseStatusCompleted:
			parsed = append(parsed, file.ID)
		case file.ParseStatus == types.ParseStatusFailed || file.ParseStatus == types.ParseStatusCancelled:
			status = "failed"
		default:
			status = "pending"
		}
		results[file.ID] = SensitiveResult{Status: status}
	}
	remaining := sensitiveMaxRunes
	if len(manuals) > 0 {
		var err error
		remaining, err = scanSensitiveManuals(db, kb, manuals, results, remaining)
		if err != nil {
			for _, id := range manuals {
				results[id] = SensitiveResult{Status: "failed"}
			}
		}
	}
	if len(parsed) > 0 && remaining > 0 {
		if err := scanSensitiveChunks(db, kb, parsed, results, remaining); err != nil {
			for _, id := range parsed {
				results[id] = SensitiveResult{Status: "failed"}
			}
		}
	}
	return results
}

func scanSensitiveManuals(db *gorm.DB, kb kbRow, ids []string, results map[string]SensitiveResult, remaining int) (int, error) {
	rows, err := db.Table("knowledges").Select("id,substr(CAST(metadata AS TEXT),1,?)", sensitiveMaxManualRunes+1).
		Where("tenant_id=? AND knowledge_base_id=? AND id IN ? AND deleted_at IS NULL", kb.TenantID, kb.ID, ids).
		Where("type='manual' AND parse_status<>?", types.ParseStatusDeleting).Order("id").Rows()
	if err != nil {
		return remaining, err
	}
	defer rows.Close()
	for remaining > 0 && rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return remaining, err
		}
		size := utf8.RuneCount(raw)
		if size > min(remaining, sensitiveMaxManualRunes) {
			remaining = max(0, remaining-size)
			continue
		}
		remaining -= size
		var manual struct {
			Content *string `json:"content"`
		}
		if json.Unmarshal(raw, &manual) != nil || manual.Content == nil {
			results[id] = SensitiveResult{Status: "failed"}
			continue
		}
		results[id] = countSensitive([]rune(*manual.Content), false)
	}
	return remaining, rows.Err()
}

func scanSensitiveChunks(db *gorm.DB, kb kbRow, ids []string, results map[string]SensitiveResult, remaining int) error {
	rows, err := db.Table("chunks").
		Select("knowledge_id,COALESCE(start_at,0),COALESCE(end_at,0),substr(content,1,?)", sensitiveMaxChunkRunes+1).
		Where("tenant_id=? AND knowledge_base_id=? AND knowledge_id IN ?", kb.TenantID, kb.ID, ids).
		Where("deleted_at IS NULL AND chunk_type=?", types.ChunkTypeText).
		Order("knowledge_id,chunk_index,id").Limit(sensitiveMaxChunks + 1).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	var current string
	var body sensitiveBody
	for index := 0; rows.Next(); index++ {
		var id, content string
		var start, end int
		if err := rows.Scan(&id, &start, &end, &content); err != nil {
			return err
		}
		if current != id {
			if current != "" {
				results[current] = countSensitive(body.text, body.partial)
			}
			current, body = id, sensitiveBody{}
		}
		if index == sensitiveMaxChunks || remaining == 0 {
			body.partial = true
			body.dropOpenNumber()
			break
		}
		part := []rune(content)
		limit := min(remaining, sensitiveMaxChunkRunes)
		remaining -= min(len(part), limit)
		if len(part) > limit {
			body.partial = true
			body.append(start, end, part[:limit])
			if sensitiveDigit(part[limit]) || part[limit] == 'X' || part[limit] == 'x' {
				body.dropOpenNumber()
			}
			continue
		}
		body.append(start, end, part)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if current != "" {
		results[current] = countSensitive(body.text, body.partial)
	}
	return nil
}

type sensitiveBody struct {
	text    []rune
	end     int
	partial bool
}

func sensitiveDigit(char rune) bool {
	return char >= '0' && char <= '9' || char >= '０' && char <= '９'
}

func sensitiveNumberContinues(size int, next []rune) bool {
	if size == 17 && len(next) > 0 && (next[0] == 'x' || next[0] == 'X') {
		return true
	}
	group := 0
	for group < min(13, len(next)) && sensitiveDigit(next[group]) {
		group++
	}
	return group > 0 && group < 13 && size+group <= 19
}

func (body *sensitiveBody) dropOpenNumber() {
	for len(body.text) > 0 && sensitiveDigit(body.text[len(body.text)-1]) {
		body.text = body.text[:len(body.text)-1]
	}
	body.end = 0
}

func (body *sensitiveBody) append(start, end int, part []rune) {
	if len(part) == 0 {
		body.partial = true
		return
	}
	if start < 0 || end <= start || end-start != len(part) {
		end = 0
	}
	if len(body.text) > 0 {
		if body.end > 0 && end > 0 && start > body.end {
			body.partial = true
		}
		if body.end > 0 && end > 0 && start <= body.end {
			offset := len(body.text) - (body.end - start)
			shared := min(body.end-start, len(part))
			if offset >= 0 && slices.Equal(body.text[offset:offset+shared], part[:shared]) {
				body.text = append(body.text, part[shared:]...)
				body.end = max(body.end, end)
				return
			}
			body.partial = true
		}
		if body.end == 0 || end == 0 || start < body.end {
			for size := min(400, len(body.text), len(part)); size >= 12; size-- {
				if slices.Equal(body.text[len(body.text)-size:], part[:size]) {
					body.text = append(body.text, part[size:]...)
					body.end = end
					return
				}
			}
		}
		body.text = append(body.text, '\n')
	}
	body.text = append(body.text, part...)
	body.end = end
}

func countSensitive(text []rune, partial bool) SensitiveResult {
	result := SensitiveResult{Status: "complete"}
	hasText := false
	var digits [20]byte
	size := 0
	flush := func() {
		number := digits[:size]
		switch {
		case len(number) == 18 && number[0] != '0' && sensitiveBirthDate(number[6:14]):
			if sensitiveIdentityChecksum(number) {
				result.Identity++
			}
		case sensitiveBankCard(number):
			result.BankCard++
		}
		size = 0
	}
	for index, char := range text {
		hasText = hasText || !unicode.IsSpace(char)
		if char >= '！' && char <= '～' {
			char -= '０' - '0'
		}
		switch {
		case char >= '0' && char <= '9':
			if size < len(digits) {
				digits[size] = byte(char)
				size++
			}
		case (char == 'x' || char == 'X') && size == 17:
			digits[size] = 'X'
			size++
		case size > 0 && (char == ' ' || char == '-' || char == '　') && sensitiveNumberContinues(size, text[index+1:]):
			continue
		case size > 0:
			flush()
		}
	}
	flush()
	if partial || !hasText {
		result.Status = "partial"
	}
	return result
}

func sensitiveBirthDate(date []byte) bool {
	birth, err := time.Parse("20060102", string(date))
	return err == nil && birth.Year() >= 1800 && !birth.After(time.Now())
}

func sensitiveIdentityChecksum(number []byte) bool {
	weights := [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for index, weight := range weights {
		sum += int(number[index]-'0') * weight
	}
	return number[17] == "10X98765432"[sum%11]
}

func sensitiveBankCard(number []byte) bool {
	if len(number) < 13 || len(number) > 19 || number[0] == '0' {
		return false
	}
	sum, varied := 0, false
	for index, digit := range number {
		if digit > '9' {
			return false
		}
		varied = varied || digit != number[0]
		value := int(digit - '0')
		if (len(number)-index)%2 == 0 {
			value *= 2
			if value > 9 {
				value -= 9
			}
		}
		sum += value
	}
	return varied && sum%10 == 0
}
