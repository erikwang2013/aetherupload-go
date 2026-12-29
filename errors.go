package aetherupload

import "errors"

// aetherError carries a translation key. The exported API maps it to the
// localized message just like the reference implementation.
type aetherError struct{ key string }

func (e *aetherError) Error() string { return e.key }

func newErr(key string) error { return &aetherError{key: key} }

var (
	errInvalidOperation    = newErr("invalid_operation")
	errUploadError         = newErr("upload_error")
	errInvalidResourceSize = newErr("invalid_resource_size")
	errInvalidResourceType = newErr("invalid_resource_type")
	errMissingMimetype     = newErr("missing_mimetype")
	errWriteResourceFail   = newErr("write_resource_fail")
	errDeleteResourceFail  = newErr("delete_resource_fail")
	errRenameResourceFail  = newErr("rename_resource_fail")
	errWriteHeaderFail     = newErr("write_header_fail")
	errReadHeaderFail      = newErr("read_header_fail")
	errDeleteHeaderFail    = newErr("delete_header_fail")
	errCreateSubfolderFail = newErr("create_subfolder_fail")
	errCreateResourceFail  = newErr("create_resource_fail")
)

var knownErrorKeys = map[string]bool{
	"invalid_operation":     true,
	"upload_error":          true,
	"invalid_resource_size": true,
	"invalid_resource_type": true,
	"missing_mimetype":      true,
	"write_resource_fail":   true,
	"delete_resource_fail":  true,
	"write_header_fail":     true,
	"read_header_fail":      true,
	"delete_header_fail":    true,
	"create_subfolder_fail": true,
	"create_resource_fail":  true,
	"rename_resource_fail":  true,
}

func keyOf(err error) string {
	var ae *aetherError
	if errors.As(err, &ae) {
		return ae.key
	}
	return ""
}

func isKnownError(key string) bool { return knownErrorKeys[key] }
