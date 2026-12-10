package bankaccess

import "time"

// broadensEditor is deliberately conservative: if the proposed workspace
// and library permit an action for this editor, no affected hierarchy slice
// may newly admit them or extend their lease. A separate administrator can
// review a legitimate change to this editor's rights. This avoids relying on
// a finite sample of document/version combinations to prove no self-grant.
func broadensEditor(old, next Policy, editor Member, now time.Time) bool {
	for id, lib := range next.Libraries {
		prior := old.Libraries[id]
		cross := editor.Department != lib.Department
		for _, action := range [...]Action{Catalog, ReadDerived, ReadOriginal, Search, Cite, Download, Share, Print, Author, Review} {
			options := func(scope Scope, required bool) scopeFence {
				return scopeAt(scope, editor, cross, required, action, now)
			}
			space, library := options(next.Space, false), options(lib.Scope, true)
			next.applyDepartmentReading(&library, id, editor, action)
			if !space.allows() || !library.allows() {
				continue
			}
			priorLibrary := options(prior.Scope, true)
			old.applyDepartmentReading(&priorLibrary, id, editor, action)
			if expands(options(old.Space, false), space) || expands(priorLibrary, library) {
				return true
			}
			changed := func(from, to Scope) bool { return expands(options(from, false), options(to, false)) }
			if someChangedScope(prior.Folders, lib.Folders, changed) {
				return true
			}
			checkDoc := func(from, to DocumentPolicy) bool {
				return changed(from.Scope, to.Scope) || someChangedScope(from.Versions, to.Versions, changed)
			}
			if someChangedScope(prior.Documents, lib.Documents, checkDoc) {
				return true
			}
		}
	}
	return false
}

func expands(from, to scopeFence) bool {
	return to.allows() && (!from.allows() || (!from.expiresAt.IsZero() &&
		(to.expiresAt.IsZero() || to.expiresAt.After(from.expiresAt))))
}

func someChangedScope[K comparable, V any](from, to map[K]V, changed func(V, V) bool) bool {
	// A missing child/lease acts as the zero (unrestricted) slice.
	for k, v := range from {
		if changed(v, to[k]) {
			return true
		}
	}
	for k, v := range to {
		if _, exists := from[k]; !exists && changed(from[k], v) {
			return true
		}
	}
	return false
}
