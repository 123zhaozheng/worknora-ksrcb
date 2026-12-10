package bankaccess

// An explicitly bootstrapped directory controls native creation for the whole
// workspace, before the first organization and regardless of the viewer's
// current employment status. An unconfigured legacy space is unaffected.
func nativeLibraryCreationBlocked(p Policy) bool {
	if len(p.Organizations) > 0 {
		return true
	}
	for _, admin := range p.Members {
		if admin.DirectoryAdmin {
			return true
		}
	}
	return false
}
