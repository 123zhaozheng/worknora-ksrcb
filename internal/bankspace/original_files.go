package bankspace

import (
	"context"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

func originalLocations(physical, localRoot string) ([]string, string) {
	paths := []string{physical}
	backend, inner, scoped := types.ParseStorageBackendPath(physical)
	if !scoped {
		inner = physical
	}
	if relative, local := strings.CutPrefix(inner, "local:"); local {
		relative = strings.TrimPrefix(path.Clean("/"+filepath.ToSlash(relative)), "/")
		inner = "local://" + relative
		if relative != "" {
			paths = append(paths, filepath.Join(localRoot, filepath.FromSlash(relative)), relative)
		}
		if scoped {
			paths = append(paths, types.BuildStorageBackendPath(backend, inner))
		}
	}
	paths = append(paths, inner)
	if scoped && !strings.HasPrefix(inner, "local://") {
		return paths, ""
	}
	return paths, "/" + inner
}

func (service *Service) CheckOriginalFile(ctx context.Context, tenantID uint64, reference, physical, localRoot string, public bool) (bool, error) {
	if tenantID == 0 || physical == "" {
		return false, ErrForbidden
	}
	db := service.db.WithContext(ctx)
	locations, suffix := originalLocations(physical, localRoot)
	query := db.Table("bank_kb_governance AS config").
		Joins("JOIN knowledge_bases AS kb ON kb.id=config.kb_id AND kb.tenant_id=config.tenant_id").
		Joins("JOIN knowledges AS doc ON doc.knowledge_base_id=kb.id AND doc.tenant_id=kb.tenant_id").
		Joins("LEFT JOIN resource_bindings AS binding ON binding.tenant_id=doc.tenant_id AND binding.owner_id=doc.id AND binding.owner_type=? AND binding.relation=?", types.ResourceOwnerKnowledge, types.ResourceRelationSourceFile).
		Joins("LEFT JOIN resources AS bound ON bound.id=binding.resource_id AND bound.tenant_id=doc.tenant_id AND bound.deleted_at IS NULL").
		Joins("LEFT JOIN resources AS linked ON linked.handle=substr(doc.file_path, ?) AND linked.tenant_id=doc.tenant_id AND linked.deleted_at IS NULL AND doc.file_path LIKE 'resource://%'", len(types.ResourceScheme)+1).
		Where("config.tenant_id=? AND config.output AND config.restrict_download", tenantID).
		Where("kb.deleted_at IS NULL AND COALESCE(kb.type,'') IN ? AND doc.deleted_at IS NULL", []string{"", types.KnowledgeBaseTypeDocument})
	match := db.Where("doc.file_path=?", reference)
	if handle, valid := types.ParseResourcePath(reference); valid {
		match = match.Or("bound.handle=?", handle)
	}
	fold := runtime.GOOS == "windows" && strings.HasPrefix(suffix, "/local://")
	if fold {
		for index := range locations {
			locations[index] = strings.ToLower(locations[index])
		}
		suffix = strings.ToLower(suffix)
	}
	for _, column := range []string{"doc.file_path", "bound.physical_path", "linked.physical_path"} {
		if fold {
			column = "lower(" + column + ")"
		}
		match = match.Or(column+" IN ?", locations)
		if suffix != "" {
			match = match.Or(column+" LIKE 'storage://%' AND substr("+column+", length("+column+")-length(?)+1)=?", suffix, suffix)
		}
	}
	var libraries []string
	if err := query.Where(match).Distinct().Pluck("config.kb_id", &libraries).Error; err != nil {
		return false, err
	}
	if len(libraries) == 0 {
		return false, nil
	}
	actor, web := WebActor(ctx)
	if public || !web {
		return true, ErrForbidden
	}
	for _, library := range libraries {
		if _, err := service.documentScope(db, actor, library, LevelManage); err != nil {
			return true, err
		}
	}
	return true, nil
}
