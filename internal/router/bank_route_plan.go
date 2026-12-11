package router

import (
	"net/http"
	"strings"
)

// bankRoutePlan is classification only. A governed match requires native
// authentication, a request-local interactive bank actor, and a resource
// decision at the actual handler; it never acts as a grant by itself.
type bankRoutePlan uint8

const (
	bankLegacyScoped bankRoutePlan = iota
	bankInteractive
	bankUnprovenTenantWide
	bankUnprovenDeploymentWide
	bankNativeOrdinaryCopy
)

const (
	bankReadingPrefix          = "/api/v1/bank/reading"
	bankPublicationPath        = "/api/v1/knowledge-bases/:id/bank-publication"
	bankPublicationVersionPath = bankPublicationPath + "/:record/versions/:version"
)

const bankOrdinaryScopedSearchPath = "/api/v1/bank/ordinary/search"

type bankRouteKey struct {
	method   string
	template string
}

// These are Gin route templates after routing, never client-supplied URL
// prefixes, request bodies, or storage paths.
const departmentLibrariesPath = "/api/v1/bank/access/department/libraries"

const enrolledLibrariesPath = "/api/v1/bank/access/enrolled-libraries"

var bankInteractiveRoutes = map[bankRouteKey]struct{}{
	{http.MethodGet, "/api/v1/bank/connector-grants/eligible-libraries"}:                  {},
	{http.MethodGet, enrolledLibrariesPath}:                                               {},
	{http.MethodPost, enrolledLibrariesPath}:                                              {},
	{http.MethodGet, enrolledLibrariesPath + "/:id/readers"}:                              {},
	{http.MethodPut, enrolledLibrariesPath + "/:id/readers"}:                              {},
	{http.MethodGet, "/api/v1/bank/connector-grants"}:                                     {},
	{http.MethodPost, "/api/v1/bank/connector-grants"}:                                    {},
	{http.MethodDelete, "/api/v1/bank/connector-grants/:id"}:                              {},
	{http.MethodGet, "/api/v1/bank/connector-grants/libraries"}:                           {},
	{http.MethodGet, "/api/v1/bank/connector-grants/connections"}:                         {},
	{http.MethodPost, "/api/v1/bank/connector-grants/connections"}:                        {},
	{http.MethodDelete, "/api/v1/bank/connector-grants/connections/:id"}:                  {},
	{http.MethodGet, departmentLibrariesPath}:                                             {},
	{http.MethodPost, departmentLibrariesPath}:                                            {},
	{http.MethodPatch, departmentLibrariesPath + "/:id"}:                                  {},
	{http.MethodGet, departmentLibrariesPath + "/:id/readers"}:                            {},
	{http.MethodPut, departmentLibrariesPath + "/:id/readers"}:                            {},
	{http.MethodPost, bankOrdinaryScopedSearchPath}:                                       {},
	{http.MethodGet, "/api/v1/bank/access/whoami"}:                                        {},
	{http.MethodGet, "/api/v1/bank/access/workspaces"}:                                    {},
	{http.MethodGet, "/api/v1/bank/access/policy"}:                                        {},
	{http.MethodPut, "/api/v1/bank/access/policy"}:                                        {},
	{http.MethodGet, "/api/v1/bank/access/audit"}:                                         {},
	{http.MethodGet, bankReadingPrefix + "/catalog"}:                                      {},
	{http.MethodGet, bankReadingPrefix + "/:id"}:                                          {},
	{http.MethodGet, bankReadingPrefix + "/:id/sources"}:                                  {},
	{http.MethodGet, bankReadingPrefix + "/:id/sources/:document_id"}:                     {},
	{http.MethodGet, bankReadingPrefix + "/:id/sources/:document_id/citations/:chunk_id"}: {},
	{http.MethodPost, bankReadingPrefix + "/:id/search"}:                                  {},
	{http.MethodGet, bankPublicationPath}:                                                 {},
	{http.MethodGet, bankPublicationPath + "/reviewers"}:                                  {},
	{http.MethodPost, bankPublicationPath}:                                                {},
	{http.MethodPost, bankPublicationVersionPath + "/submit"}:                             {},
	{http.MethodPost, bankPublicationVersionPath + "/approve"}:                            {},
	{http.MethodPost, bankPublicationVersionPath + "/return"}:                             {},
	{http.MethodPost, bankPublicationVersionPath + "/withdraw"}:                           {},
	{http.MethodPost, bankPublicationVersionPath + "/reconcile"}:                          {},
}

// Routes without a proven per-resource projection remain unsupported for a
// marked scope. Ordinary per-resource routes still go through their native
// checks and any resolved controlled-library guard.
var bankTenantWideRoutes = map[bankRouteKey]struct{}{
	{http.MethodPost, "/api/v1/knowledge-chat/:session_id"}:              {},
	{http.MethodPost, "/api/v1/agent-chat/:session_id"}:                  {},
	{http.MethodPost, "/api/v1/knowledge-search"}:                        {},
	{http.MethodPost, "/api/v1/wiki-search"}:                             {},
	{http.MethodGet, "/api/v1/knowledge/batch"}:                          {},
	{http.MethodPost, "/api/v1/knowledge/batch-reparse"}:                 {},
	{http.MethodPost, "/api/v1/knowledge/batch-delete"}:                  {},
	{http.MethodPut, "/api/v1/knowledge/tags"}:                           {},
	{http.MethodPost, "/api/v1/knowledge/folder"}:                        {},
	{http.MethodPost, "/api/v1/knowledge/move"}:                          {},
	{http.MethodGet, "/api/v1/shared-knowledge-bases"}:                   {},
	{http.MethodGet, "/api/v1/organizations/:id/shared-knowledge-bases"}: {},
	{http.MethodGet, "/api/v1/organizations/:id/shares"}:                 {},
	{http.MethodGet, "/api/v1/sessions/:id/messages/:message_id/files"}:  {},
	{http.MethodGet, "/api/v1/files/presigned-preview"}:                  {},
	{http.MethodGet, "/files"}:                                           {},
}

// These aliases can enter before the native Web auth guard. GET and HEAD
// must agree: neither can use a caller-supplied tenant guess as an authority.
func bankCapabilityAlias(method, template string) bool {
	return (method == http.MethodGet || method == http.MethodHead) &&
		(template == "/api/v1/files/presigned" || template == "/r/:token")
}

func classifyBankRoute(method, template string) bankRoutePlan {
	// The body-scoped native route must use two authoritative ordinary IDs
	// at admission and again in the shared worker/service copy path.
	if method == http.MethodPost && template == "/api/v1/knowledge-bases/copy" {
		return bankNativeOrdinaryCopy
	}
	key := bankRouteKey{method, template}
	if _, ok := bankInteractiveRoutes[key]; ok {
		return bankInteractive
	}
	if bankCapabilityAlias(method, template) || strings.HasPrefix(template, "/mcp/") ||
		strings.HasPrefix(template, "/api/v1/embed/:channel_id/") {
		return bankUnprovenDeploymentWide
	}
	if _, ok := bankTenantWideRoutes[key]; ok {
		return bankUnprovenTenantWide
	}
	return bankLegacyScoped
}
