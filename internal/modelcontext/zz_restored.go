package modelcontext

func (t *HandleTable) Len() int {
	if t == nil {
		return 0
	}
	return t.table.size()
}
