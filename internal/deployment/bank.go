package deployment

import (
	"os"
	"strings"
)

// BankEnrollment enables authenticated bank identity policy even with the upstream server distribution.
func BankEnrollment() bool {
	return KnowledgeOnly() || strings.EqualFold(strings.TrimSpace(os.Getenv("WEKNORA_BANK_ENABLED")), "true")
}
