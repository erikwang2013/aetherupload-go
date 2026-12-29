package aetherupload

import "strings"

// SavedPathParts is the decoded three-part storage path: group_subdir_name.
type SavedPathParts struct {
	Group        string
	GroupSubDir  string
	ResourceName string
}

// EncodeSavedPath joins group, subdirectory and resource name with underscores.
func EncodeSavedPath(group, groupSubDir, name string) string {
	return group + "_" + groupSubDir + "_" + name
}

// DecodeSavedPath splits the stored path into its three parts and validates
// each part against path traversal.
func DecodeSavedPath(savedPath string) (*SavedPathParts, error) {
	parts := strings.SplitN(savedPath, "_", 3)
	if len(parts) != 3 {
		return nil, errInvalidOperation
	}
	for _, field := range parts {
		if !IsSafePathComponent(field, true, 0) {
			return nil, errInvalidOperation
		}
	}
	return &SavedPathParts{
		Group:        parts[0],
		GroupSubDir:  parts[1],
		ResourceName: parts[2],
	}, nil
}
