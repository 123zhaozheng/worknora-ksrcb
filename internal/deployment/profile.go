// Package deployment selects the process capabilities shipped in a distribution.
package deployment

import "os"

// KnowledgeOnly is set by the bank image/Compose. An unset profile preserves
// upstream binary and Lite behavior. Only an explicit "full" opts a configured
// deployment back in; a typo never starts the agent runtimes.
func KnowledgeOnly() bool {
	profile := os.Getenv("WEKNORA_DEPLOYMENT_PROFILE")
	return profile != "" && profile != "full"
}
