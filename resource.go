package aetherupload

import "path/filepath"

// Resource is a completed, published file. It is the payload of the
// aetherupload.upload_complete event.
type Resource struct {
	Name        string
	Group       string
	GroupDir    string
	GroupSubDir string
	Path        string
	RealPath    string

	g *groupSettings
}

func newResource(g *groupSettings, groupSubDir, name string) *Resource {
	r := &Resource{
		Name:        name,
		Group:       g.name,
		GroupDir:    g.groupDir,
		GroupSubDir: groupSubDir,
		g:           g,
	}
	r.Path = filepath.Join(g.rootDir, r.GroupDir, groupSubDir, name)
	r.RealPath = filepath.Join(g.basePath, r.Path)
	return r
}

// Exists reports whether the resource exists in the configured storage.
func (r *Resource) Exists() (bool, error) {
	st, err := r.g.svc.storage()
	if err != nil {
		return false, err
	}
	return st.Exists(r.GroupDir, r.GroupSubDir, r.Name)
}

// Delete removes the resource from the configured storage.
func (r *Resource) Delete() error {
	st, err := r.g.svc.storage()
	if err != nil {
		return err
	}
	return st.Delete(r.GroupDir, r.GroupSubDir, r.Name)
}
