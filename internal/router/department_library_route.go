package router

import "net/http"

func isDepartmentLibraryRoute(method, path string) bool {
	const base = "/api/v1/bank/libraries"
	switch path {
	case base:
		return method == http.MethodGet || method == http.MethodPost
	case base + "/:id":
		return method == http.MethodPatch
	case base + "/:id/members", base + "/:id/reviewers":
		return method == http.MethodGet
	case base + "/:id/members/:user":
		return method == http.MethodPut
	}
	return false
}
