package schemasvc

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aidanlsb/raven/internal/atomicfile"
	"github.com/aidanlsb/raven/internal/codes"
	"github.com/aidanlsb/raven/internal/commandexec"
	"github.com/aidanlsb/raven/internal/index"
	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/objectsvc"
	"github.com/aidanlsb/raven/internal/parser"
	"github.com/aidanlsb/raven/internal/paths"
	"github.com/aidanlsb/raven/internal/schema"
	"github.com/aidanlsb/raven/internal/schemadoc"
	"github.com/aidanlsb/raven/internal/svcerr"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

type typeInstance struct {
	ObjectID string
	RelPath  string
	AbsPath  string
}

// RemoveTypeResult is the service result for schema remove type.
type RemoveTypeResult struct {
	Preview          bool
	Name             string
	Files            []RemoveTypeFileChange
	RemovedDirectory string
	Hint             string
	Warnings         []commandexec.Warning
}

func (r *RemoveTypeResult) Payload() any {
	files := r.Files
	if files == nil {
		files = []RemoveTypeFileChange{}
	}
	if r.Preview {
		return RemoveTypePreviewResult{
			Preview: true,
			Removed: "type",
			Name:    r.Name,
			Files:   files,
			Hint:    r.Hint,
		}
	}
	return RemoveTypeAppliedResult{
		Removed:          "type",
		Name:             r.Name,
		Files:            files,
		RemovedDirectory: r.RemovedDirectory,
	}
}

func RemoveType(rt *vaultruntime.Runtime, req RemoveTypeRequest) (*RemoveTypeResult, error) {
	typeName := strings.TrimSpace(req.TypeName)
	if typeName == "" {
		return nil, svcerr.New(codes.ErrInvalidInput, "type name cannot be empty")
	}
	if schema.IsBuiltinType(typeName) {
		return nil, svcerr.New(codes.ErrInvalidInput, fmt.Sprintf("'%s' is a built-in type and cannot be removed", typeName))
	}
	if rt.VaultCfg == nil {
		return nil, svcerr.New(codes.ErrConfigInvalid, "failed to load raven.yaml").WithSuggestion("Fix raven.yaml and try again")
	}

	sch, err := runtimeSchema(rt, "Run 'rvn init' first")
	if err != nil {
		return nil, err
	}
	typeDef, exists := sch.Types[typeName]
	if !exists {
		return nil, svcerr.New(codes.ErrTypeNotFound, fmt.Sprintf("type '%s' not found", typeName))
	}

	instances, err := collectTypeInstances(rt, typeName, typeDef)
	if err != nil {
		return nil, err
	}

	if err := validatePageDestinations(rt, typeName, instances); err != nil {
		return nil, err
	}

	preview := !req.Force && len(instances) > 0
	changes, convErr := convertTypeInstancesToPages(rt, instances, preview)
	if convErr != nil {
		return nil, convErr
	}
	if preview {
		return &RemoveTypeResult{
			Preview: true,
			Name:    typeName,
			Files:   changes,
			Hint:    "Run with --force to rewrite these files as pages, move them to the page directory, and remove the type",
		}, nil
	}

	removedDir := ""
	if dirRel := typeDirectoryRel(rt, typeDef); dirRel != "" {
		if pruneErr := pruneEmptyDirs(rt.VaultPath, dirRel, shouldRemoveTypeDirRoot(rt, dirRel)); pruneErr != nil {
			return nil, pruneErr
		}
		abs := filepath.Join(rt.VaultPath, filepath.FromSlash(dirRel))
		if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
			removedDir = strings.TrimSuffix(dirRel, "/") + "/"
		}
	}

	warnings, err := editRuntimeSchema(rt, "Run 'rvn init' first", func(doc *schemadoc.Document) error {
		if _, stillExists := doc.Schema().Types[typeName]; !stillExists {
			return svcerr.New(codes.ErrTypeNotFound, fmt.Sprintf("type '%s' not found", typeName))
		}
		typesNode, ok := doc.Root()["types"].(map[string]interface{})
		if !ok {
			return svcerr.New(codes.ErrSchemaInvalid, "types section not found")
		}
		delete(typesNode, typeName)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &RemoveTypeResult{
		Name:             typeName,
		Files:            changes,
		RemovedDirectory: removedDir,
		Warnings:         warnings,
	}, nil
}

func convertTypeInstancesToPages(rt *vaultruntime.Runtime, instances []typeInstance, preview bool) ([]RemoveTypeFileChange, error) {
	changes := make([]RemoveTypeFileChange, 0, len(instances))
	prior := make([]mutation.Move, 0, len(instances))
	for _, inst := range instances {
		result, convErr := objectsvc.ConvertToPage(rt, objectsvc.ConvertToPageRequest{
			ObjectID:   inst.ObjectID,
			FilePath:   inst.AbsPath,
			Preview:    preview,
			PriorMoves: prior,
		})
		if convErr != nil {
			return nil, convErr
		}
		change := fileChangeFromReclassify(inst.RelPath, result)
		changes = append(changes, change)
		if change.Moved {
			prior = append(prior, mutation.Move{From: change.OldPath, To: change.NewPath})
		}
	}
	return changes, nil
}

func fileChangeFromReclassify(sourceRel string, result *objectsvc.ReclassifyResult) RemoveTypeFileChange {
	change := RemoveTypeFileChange{
		ObjectID:      result.ObjectID,
		OldPath:       result.OldPath,
		NewPath:       result.NewPath,
		Moved:         result.Moved,
		DroppedFields: result.DroppedFields,
		UpdatedRefs:   result.UpdatedRefs,
	}
	if change.OldPath == "" {
		change.OldPath = sourceRel
	}
	if change.NewPath == "" {
		if result.File != "" {
			change.NewPath = result.File
		} else {
			change.NewPath = sourceRel
		}
	}
	if result.Moved && result.ObjectID != "" {
		change.ObjectID = result.ObjectID
	}
	return change
}

func collectTypeInstances(rt *vaultruntime.Runtime, typeName string, typeDef *schema.TypeDefinition) ([]typeInstance, error) {
	seen := make(map[string]struct{})
	var out []typeInstance

	add := func(objectID, relPath string) {
		relPath = paths.NormalizeVaultRelPath(relPath)
		if relPath == "" {
			return
		}
		if _, ok := seen[relPath]; ok {
			return
		}
		seen[relPath] = struct{}{}
		if objectID == "" && rt.VaultCfg != nil {
			objectID = rt.VaultCfg.FilePathToObjectID(relPath)
		}
		out = append(out, typeInstance{
			ObjectID: objectID,
			RelPath:  relPath,
			AbsPath:  filepath.Join(rt.VaultPath, filepath.FromSlash(relPath)),
		})
	}

	dbErr := rt.OpenDB()
	if errors.Is(dbErr, index.ErrIndexRebuildRequired) {
		return nil, indexRebuildRequiredError(dbErr)
	}
	if dbErr == nil && rt.DB != nil {
		objects, objectsErr := objectsByType(rt.DB, typeName)
		if objectsErr == nil {
			for _, obj := range objects {
				add(obj.ID, obj.FilePath)
			}
		}
	}

	if dirRel := typeDirectoryRel(rt, typeDef); dirRel != "" {
		dirAbs := filepath.Join(rt.VaultPath, filepath.FromSlash(dirRel))
		walkErr := filepath.WalkDir(dirAbs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, os.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			if !paths.HasMDExtension(path) {
				return nil
			}
			content, readErr := atomicfile.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			if !frontmatterHasType(string(content), typeName) {
				return nil
			}
			rel, relErr := filepath.Rel(rt.VaultPath, path)
			if relErr != nil {
				return relErr
			}
			add("", filepath.ToSlash(rel))
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, os.ErrNotExist) {
			return nil, svcerr.Wrap(codes.ErrFileRead, "failed to scan type directory", walkErr)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

func validatePageDestinations(rt *vaultruntime.Runtime, typeName string, instances []typeInstance) error {
	destToSource := make(map[string]string, len(instances))
	sources := make(map[string]struct{}, len(instances))
	for _, inst := range instances {
		sources[inst.RelPath] = struct{}{}
	}
	conflicts := make([]string, 0)
	for _, inst := range instances {
		_, destRel := objectsvc.PageDestination(rt, inst.ObjectID, typeName)
		destRel = paths.EnsureMDExtension(destRel)
		if other, ok := destToSource[destRel]; ok && other != inst.RelPath {
			conflicts = append(conflicts, fmt.Sprintf("%s and %s both map to %s", other, inst.RelPath, destRel))
			continue
		}
		destToSource[destRel] = inst.RelPath
		if destRel == inst.RelPath {
			continue
		}
		if _, isSource := sources[destRel]; isSource {
			continue
		}
		destAbs := filepath.Join(rt.VaultPath, filepath.FromSlash(destRel))
		if _, err := os.Stat(destAbs); err == nil {
			conflicts = append(conflicts, fmt.Sprintf("%s would overwrite existing file %s", inst.RelPath, destRel))
		}
	}
	if len(conflicts) == 0 {
		return nil
	}
	sort.Strings(conflicts)
	return svcerr.New(codes.ErrDataIntegrityBlock, fmt.Sprintf("cannot convert type '%s' to page: %d destination conflicts", typeName, len(conflicts))).
		WithSuggestion("Resolve the conflicting page paths, then retry").
		WithDetails(map[string]interface{}{
			"type":      typeName,
			"conflicts": conflicts,
		})
}

func typeDirectoryRel(rt *vaultruntime.Runtime, typeDef *schema.TypeDefinition) string {
	if typeDef == nil {
		return ""
	}
	defaultPath := paths.NormalizeDirRoot(typeDef.DefaultPath)
	if defaultPath == "" {
		return ""
	}
	objectsRoot := ""
	if rt.VaultCfg != nil {
		objectsRoot = paths.NormalizeDirRoot(rt.VaultCfg.GetObjectsRoot())
	}
	if objectsRoot != "" && strings.HasPrefix(defaultPath, objectsRoot) {
		return defaultPath
	}
	return objectsRoot + defaultPath
}

func shouldRemoveTypeDirRoot(rt *vaultruntime.Runtime, dirRel string) bool {
	dirRel = paths.NormalizeDirRoot(dirRel)
	if dirRel == "" {
		return false
	}
	if rt.VaultCfg == nil {
		return true
	}
	objectsRoot := paths.NormalizeDirRoot(rt.VaultCfg.GetObjectsRoot())
	pagesRoot := paths.NormalizeDirRoot(rt.VaultCfg.GetPagesRoot())
	if objectsRoot != "" && dirRel == objectsRoot {
		return false
	}
	if pagesRoot != "" && dirRel == pagesRoot {
		return false
	}
	return true
}

func pruneEmptyDirs(vaultPath, relDir string, removeRoot bool) error {
	relDir = paths.NormalizeVaultRelPath(strings.TrimSuffix(relDir, "/"))
	if relDir == "" || relDir == "." {
		return nil
	}
	abs := filepath.Join(vaultPath, filepath.FromSlash(relDir))
	if err := paths.ValidateWithinVault(vaultPath, abs); err != nil {
		return svcerr.Wrap(codes.ErrFileOutsideVault, "type directory is outside the vault", err)
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return svcerr.Wrap(codes.ErrFileWrite, "failed to inspect type directory", err)
	}
	if !info.IsDir() {
		return nil
	}

	var dirs []string
	walkErr := filepath.WalkDir(abs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == abs || !entry.IsDir() {
			return nil
		}
		dirs = append(dirs, path)
		return nil
	})
	if walkErr != nil {
		return svcerr.Wrap(codes.ErrFileWrite, "failed to inspect type directory", walkErr)
	}
	sort.Slice(dirs, func(i, j int) bool {
		di := strings.Count(dirs[i], string(filepath.Separator))
		dj := strings.Count(dirs[j], string(filepath.Separator))
		if di != dj {
			return di > dj
		}
		return dirs[i] > dirs[j]
	})
	for _, dir := range dirs {
		if err := removeDirIfEmpty(vaultPath, dir); err != nil {
			return err
		}
	}
	if removeRoot {
		return removeDirIfEmpty(vaultPath, abs)
	}
	return nil
}

func frontmatterHasType(content, typeName string) bool {
	fm, err := parser.ParseFrontmatter(content)
	return err == nil && fm != nil && fm.ObjectType == typeName
}

func removeDirIfEmpty(vaultPath, abs string) error {
	if err := paths.ValidateWithinVault(vaultPath, abs); err != nil {
		return svcerr.Wrap(codes.ErrFileOutsideVault, "type directory is outside the vault", err)
	}
	children, err := os.ReadDir(abs)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return svcerr.Wrap(codes.ErrFileWrite, "failed to inspect type directory", err)
	}
	if len(children) > 0 {
		return nil
	}
	if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return svcerr.Wrap(codes.ErrFileWrite, "failed to remove empty type directory", err)
	}
	return nil
}
