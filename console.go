package aetherupload

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func writeLine(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, format+"\n", args...)
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// ListGroups lists groups and creates missing directories (aetherupload:groups).
func (s *Service) ListGroups(w io.Writer) int {
	rootDir := s.rootPath()
	fail := func(err error) int {
		writeLine(w, "Error: %s", err.Error())
		return 1
	}

	headerDir := filepath.Join(rootDir, "_header")
	if !isDir(rootDir) {
		if err := os.MkdirAll(headerDir, 0755); err != nil {
			return fail(err)
		}
		writeLine(w, "Root directory \"%s\" has been created.", rootDir)
	}
	if !isDir(headerDir) {
		if err := os.Mkdir(headerDir, 0755); err != nil && !isDir(headerDir) {
			return fail(fmt.Errorf("Fail to create directory \"%s\".", headerDir))
		}
	}

	entries, _ := os.ReadDir(rootDir)
	existing := map[string]bool{}
	for _, e := range entries {
		if isDir(filepath.Join(rootDir, e.Name())) {
			existing[e.Name()] = true
		}
	}

	groupNames := make([]string, 0, len(s.cfg.Groups))
	for name := range s.cfg.Groups {
		groupNames = append(groupNames, name)
	}
	sort.Strings(groupNames)

	for _, name := range groupNames {
		groupDir := s.cfg.Groups[name].GroupDir
		if existing[groupDir] {
			continue
		}
		path := filepath.Join(rootDir, groupDir)
		if err := os.Mkdir(path, 0755); err != nil {
			return fail(fmt.Errorf("Fail to create directory \"%s\".", path))
		}
		writeLine(w, "Directory \"%s\" has been created.", path)
		existing[groupDir] = true
	}

	writeLine(w, "Group-Directory List:")
	for _, name := range groupNames {
		if strings.Contains(name, "_") {
			writeLine(w, "Invalid group name \"%s\": underscore is not allowed, rename the group.", name)
			continue
		}
		path := filepath.Join(rootDir, s.cfg.Groups[name].GroupDir)
		if isDir(path) {
			writeLine(w, "%s - %s", name, path)
		}
	}
	return 0
}

// BuildRedisHashes rebuilds the instant-completion index from disk
// (aetherupload:build).
func (s *Service) BuildRedisHashes(w io.Writer) int {
	writeLine(w, "Start rebuilding the correlations...")
	fail := func(err error) int {
		writeLine(w, "Error: %s", err.Error())
		return 1
	}
	rootDir := s.rootPath()
	if !isDir(rootDir) {
		return fail(fmt.Errorf("Root directory \"%s\" does not exist.", rootDir))
	}
	if s.cfg.Redis == nil {
		return fail(errors.New("Redis is not configured"))
	}
	if err := RedisSavedPathDeleteAll(s.cfg.Redis); err != nil {
		return fail(err)
	}

	groupNames := s.sortedGroupNames()
	saved := map[string]string{}
	total := 0
	flush := func() error {
		if len(saved) == 0 {
			return nil
		}
		err := RedisSavedPathSetMulti(s.cfg.Redis, saved, s.redisTTL())
		saved = map[string]string{}
		return err
	}

	for _, groupName := range groupNames {
		if strings.Contains(groupName, "_") {
			writeLine(w, "Invalid group name \"%s\": underscore is not allowed, skipped.", groupName)
			continue
		}
		groupPath := filepath.Join(rootDir, s.cfg.Groups[groupName].GroupDir)
		if !isDir(groupPath) {
			writeLine(w, "Directory \"%s\" does not exist, skipped.", groupPath)
			continue
		}
		for _, subDirName := range listDirNames(groupPath) {
			subPath := filepath.Join(groupPath, subDirName)
			for _, fileName := range listFileNames(subPath) {
				if ExtensionOf(fileName) == "part" {
					continue
				}
				hash := FilenameWithoutExtension(fileName)
				if !IsSafePathComponent(hash, false, 64) {
					continue
				}
				key, err := RedisSavedPathGetKey(groupName, hash)
				if err != nil {
					continue
				}
				saved[key] = EncodeSavedPath(groupName, filepath.Base(subDirName), filepath.Base(fileName))
				total++
				if len(saved) >= 1000 {
					if err := flush(); err != nil {
						return fail(err)
					}
				}
			}
		}
	}
	if err := flush(); err != nil {
		return fail(err)
	}
	writeLine(w, "%d items have been set in Redis.", total)
	writeLine(w, "Done.")
	return 0
}

// CleanUpDirectory removes stale partial files and headers older than days
// days (aetherupload:clean).
func (s *Service) CleanUpDirectory(w io.Writer, days int) int {
	fail := func(err error) int {
		writeLine(w, "Error: %s", err.Error())
		return 1
	}
	if days <= 0 {
		return fail(errors.New("invalid param 'days', should be greater than 0 ."))
	}
	writeLine(w, "Start deleting partial files created %d days ago...", days)
	dueTime := time.Now().AddDate(0, 0, -days)
	rootDir := s.rootPath()

	var invalidHeaders []string
	for _, path := range listFilePaths(filepath.Join(rootDir, "_header")) {
		if ExtensionOf(path) != "" {
			continue
		}
		if fi, err := os.Stat(path); err == nil && fi.ModTime().Before(dueTime) {
			invalidHeaders = append(invalidHeaders, path)
		}
	}
	if err := deleteFiles(invalidHeaders); err != nil {
		return fail(err)
	}
	writeLine(w, "%d invalid headers have been deleted.", len(invalidHeaders))

	var invalidFiles []string
	for _, groupName := range s.sortedGroupNames() {
		groupPath := filepath.Join(rootDir, s.cfg.Groups[groupName].GroupDir)
		for _, subDir := range listDirPaths(groupPath) {
			for _, file := range listFilePaths(subDir) {
				if ExtensionOf(file) != "part" {
					continue
				}
				if fi, err := os.Stat(file); err == nil && fi.ModTime().Before(dueTime) {
					invalidFiles = append(invalidFiles, file)
				}
			}
		}
	}
	if err := deleteFiles(invalidFiles); err != nil {
		return fail(err)
	}
	writeLine(w, "%d invalid files have been deleted.", len(invalidFiles))
	writeLine(w, "Done.")
	return 0
}

func (s *Service) sortedGroupNames() []string {
	names := make([]string, 0, len(s.cfg.Groups))
	for name := range s.cfg.Groups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func listDirNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if isDir(filepath.Join(dir, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

func listFileNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if fi, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && !fi.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func listDirPaths(dir string) []string {
	names := listDirNames(dir)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(dir, n)
	}
	return out
}

func listFilePaths(dir string) []string {
	names := listFileNames(dir)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(dir, n)
	}
	return out
}

func deleteFiles(paths []string) error {
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("fail to delete %s", path)
		}
	}
	return nil
}
