package objectsvc

import (
	"strings"

	"github.com/aidanlsb/raven/internal/mutation"
	"github.com/aidanlsb/raven/internal/paths"
	"github.com/aidanlsb/raven/internal/vaultruntime"
)

// ConvertToPageRequest rewrites one object as a page and moves it to the page
// directory. Schema remove type uses this so live files stay consistent after
// the type definition is deleted.
type ConvertToPageRequest struct {
	ObjectID   string
	FilePath   string
	Preview    bool
	PriorMoves []mutation.Move
}

// ConvertToPage rewrites an object's type to page, drops keys page does not
// define (keeping reserved keys such as alias), and moves the file into the
// page directory. Inbound refs are updated the same way as rvn move.
func ConvertToPage(rt *vaultruntime.Runtime, req ConvertToPageRequest) (*ReclassifyResult, error) {
	return reclassify(rt, reclassifyRequest{
		ObjectID:    req.ObjectID,
		FilePath:    req.FilePath,
		NewTypeName: "page",
		UpdateRefs:  true,
		Force:       true,
		Preview:     req.Preview,
		PriorMoves:  req.PriorMoves,
		allowPage:   true,
	})
}

// PageDestination returns the object ID and vault-relative file path for an
// object after it becomes a page. When the old type has a default_path and the
// object lives under it, the suffix after that path is kept so nested files
// stay nested under the page root. Otherwise the short name is used.
func PageDestination(rt *vaultruntime.Runtime, objectID, oldType string) (destID, destRelPath string) {
	destID = pageDestinationID(rt, objectID, oldType)
	if rt == nil || rt.VaultCfg == nil {
		return destID, paths.EnsureMDExtension(destID)
	}
	return destID, paths.EnsureMDExtension(rt.VaultCfg.ObjectIDToFilePath(destID, "page"))
}

func pageDestinationID(rt *vaultruntime.Runtime, objectID, oldType string) string {
	objectID = paths.NormalizeVaultRelPath(paths.TrimMDExtension(objectID))
	destID := paths.ShortNameFromID(objectID)
	if rt == nil || rt.Schema == nil || strings.TrimSpace(oldType) == "" {
		return destID
	}
	typeDef, ok := rt.Schema.Types[oldType]
	if !ok || typeDef == nil {
		return destID
	}
	defaultDir := paths.NormalizeDirRoot(typeDef.DefaultPath)
	if defaultDir == "" {
		return destID
	}
	if objectID == strings.TrimSuffix(defaultDir, "/") {
		return destID
	}
	if strings.HasPrefix(objectID, defaultDir) {
		suffix := strings.TrimPrefix(objectID, defaultDir)
		if suffix != "" {
			return suffix
		}
	}
	return destID
}
