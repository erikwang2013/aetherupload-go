package aetherupload

import (
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type preprocessResult struct {
	Error                any    `json:"error"`
	ChunkSize            int64  `json:"chunkSize"`
	GroupSubDir          string `json:"groupSubDir"`
	ResourceTempBaseName string `json:"resourceTempBaseName"`
	ResourceExt          string `json:"resourceExt"`
	SavedPath            string `json:"savedPath"`
}

type uploadResult struct {
	Error     any    `json:"error"`
	SavedPath string `json:"savedPath"`
}

func parseRequestForm(r *http.Request) url.Values {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		_ = r.ParseMultipartForm(32 << 20)
	} else {
		_ = r.ParseForm()
	}
	if r.Form == nil {
		return url.Values{}
	}
	return r.Form
}

func formValue(vals url.Values, key, def string) string {
	if list, ok := vals[key]; ok && len(list) > 0 {
		return list[0]
	}
	return def
}

// Preprocess handles the preprocess endpoint (validation, instant completion
// check, creation of the empty .part file and the header).
func (s *Service) Preprocess(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.doPreprocess(r))
}

func (s *Service) doPreprocess(r *http.Request) preprocessResult {
	vals := parseRequestForm(r)
	locale := formValue(vals, "locale", "en")
	res := preprocessResult{Error: 0}

	required := func(key string) bool {
		v, ok := vals[key]
		return !ok || len(v) == 0 || phpEmpty(v[0])
	}
	if required("resource_name") || required("resource_size") || required("group") {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}
	if _, ok := vals["resource_hash"]; !ok {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}

	resourceName := formValue(vals, "resource_name", "")
	resourceSize := formValue(vals, "resource_size", "")
	resourceHash := formValue(vals, "resource_hash", "")
	group := formValue(vals, "group", "")

	var partial *PartialResource
	fail := func(err error) preprocessResult {
		if partial != nil {
			partial.Cleanup()
		}
		res.Error = s.failMessage(locale, err)
		return res
	}

	g, err := s.resolveGroup(group)
	if err != nil {
		return fail(err)
	}

	tempBaseName, err := GenerateTempName()
	if err != nil {
		return fail(err)
	}
	resourceExt := strings.ToLower(ExtensionOf(resourceName))
	groupSubDir := GenerateSubDirName(g.subdirRule, time.Now())

	res.ResourceTempBaseName = tempBaseName
	res.ResourceExt = resourceExt
	res.GroupSubDir = groupSubDir
	res.ChunkSize = g.chunkSize

	partial = newPartialResource(g, tempBaseName, resourceExt, groupSubDir)

	if err := partial.FilterBySize(phpInt(resourceSize)); err != nil {
		return fail(err)
	}
	if err := partial.FilterByExtension(resourceExt); err != nil {
		return fail(err)
	}

	if g.instantCompletion && !phpEmpty(resourceHash) && s.cfg.Redis != nil {
		if key, keyErr := RedisSavedPathGetKey(group, resourceHash); keyErr == nil {
			if savedPath, getErr := RedisSavedPathGet(s.cfg.Redis, key); getErr == nil && savedPath != "" {
				res.SavedPath = savedPath
				return res
			}
		}
	}

	if err := partial.Create(); err != nil {
		return fail(err)
	}
	if err := partial.SetChunkIndex(0); err != nil {
		return fail(err)
	}
	return res
}

// SaveChunk handles the uploading endpoint (one chunk per request).
func (s *Service) SaveChunk(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.doSaveChunk(r))
}

func (s *Service) doSaveChunk(r *http.Request) uploadResult {
	vals := parseRequestForm(r)
	locale := formValue(vals, "locale", "en")
	res := uploadResult{Error: 0, SavedPath: ""}

	required := func(key string) bool {
		v, ok := vals[key]
		return !ok || len(v) == 0 || phpEmpty(v[0])
	}
	if required("chunk_total") || required("chunk_index") || required("resource_temp_basename") ||
		required("resource_ext") || required("group_subdir") || required("group") {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}
	if _, ok := vals["resource_hash"]; !ok {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}

	chunkTotal := formValue(vals, "chunk_total", "")
	chunkIndexRaw := formValue(vals, "chunk_index", "")
	resourceTempBaseName := formValue(vals, "resource_temp_basename", "")
	resourceExt := formValue(vals, "resource_ext", "")
	groupSubDir := formValue(vals, "group_subdir", "")
	resourceHash := formValue(vals, "resource_hash", "")
	group := formValue(vals, "group", "")

	for _, component := range []string{groupSubDir, resourceTempBaseName, resourceExt} {
		if !IsSafePathComponent(component, false, 64) {
			res.Error = translate(locale, "invalid_resource_params")
			return res
		}
	}
	if strings.Contains(groupSubDir, "_") {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}
	if !digitsRe.MatchString(chunkIndexRaw) || !digitsRe.MatchString(chunkTotal) {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}
	chunkIndex, _ := strconv.Atoi(chunkIndexRaw)
	chunkTotalCount, _ := strconv.Atoi(chunkTotal)
	if chunkIndex < 1 || chunkTotalCount < 1 || chunkTotalCount > 10000 {
		res.Error = translate(locale, "invalid_resource_params")
		return res
	}

	var chunkFile *multipart.FileHeader
	if r.MultipartForm != nil {
		if files := r.MultipartForm.File["resource_chunk"]; len(files) > 0 {
			chunkFile = files[0]
		}
	}

	var partial *PartialResource
	fail := func(err error) uploadResult {
		if partial != nil {
			partial.Cleanup()
		}
		res.Error = s.failMessage(locale, err)
		return res
	}

	g, err := s.resolveGroup(group)
	if err != nil {
		return fail(err)
	}
	eventBefore := g.eventBeforeUploadComplete
	eventComplete := g.eventUploadComplete
	resourceExtensions := g.allowedExtensions

	if !phpEmpty(resourceHash) && !IsSafePathComponent(resourceHash, false, 64) {
		return fail(errInvalidOperation)
	}

	partial = newPartialResource(g, resourceTempBaseName, resourceExt, groupSubDir)

	if err := partial.FilterByExtension(resourceExt); err != nil {
		return fail(err)
	}
	if len(resourceExtensions) == 0 && containsString([]string{
		"php", "phtml", "php3", "php4", "php5", "phps", "pht", "shtml", "shtm", "jsp", "asp", "aspx", "cgi", "sh",
	}, resourceExt) {
		return fail(errInvalidResourceType)
	}

	if g.instantCompletion && !phpEmpty(resourceHash) && s.cfg.Redis != nil {
		if key, keyErr := RedisSavedPathGetKey(group, resourceHash); keyErr == nil {
			if savedPath, getErr := RedisSavedPathGet(s.cfg.Redis, key); getErr == nil && savedPath != "" {
				if partial.Exists() {
					partial.Cleanup()
				}
				res.SavedPath = savedPath
				return res
			}
		}
	}

	if !partial.Exists() {
		return fail(errInvalidOperation)
	}
	if chunkFile == nil {
		res.Error = translate(locale, "upload_error")
		return res
	}

	lastChunkIndex, err := partial.ChunkIndex()
	if err != nil {
		return fail(err)
	}
	if chunkIndex <= lastChunkIndex {
		return res
	}
	if chunkIndex > lastChunkIndex+1 {
		res.Error = translate(locale, "upload_error")
		return res
	}

	partSize := int64(0)
	if fi, statErr := os.Stat(partial.RealPath); statErr == nil {
		partSize = fi.Size()
	}
	if err := partial.FilterBySize(partSize + chunkFile.Size); err != nil {
		return fail(err)
	}

	opened, err := chunkFile.Open()
	if err != nil {
		return fail(errUploadError)
	}
	appendErr := partial.AppendReader(opened)
	opened.Close()
	if appendErr != nil {
		return fail(appendErr)
	}

	if err := partial.SetChunkIndex(chunkIndex); err != nil {
		return fail(err)
	}

	if chunkIndex == chunkTotalCount {
		if err := partial.CheckSize(); err != nil {
			return fail(err)
		}
		if err := partial.CheckMimeType(); err != nil {
			return fail(err)
		}

		if eventBefore {
			s.emit(EventBeforeUploadComplete, partial)
		}

		actualHash, err := partial.CalculateHash()
		if err != nil {
			return fail(err)
		}
		if !g.laxMode && resourceHash != actualHash {
			return fail(errUploadError)
		}

		completeName := GetFileName(actualHash, resourceExt)
		if err := partial.Rename(completeName); err != nil {
			return fail(err)
		}

		savedPath := EncodeSavedPath(group, groupSubDir, completeName)

		if g.instantCompletion && !phpEmpty(resourceHash) && s.cfg.Redis != nil {
			key, keyErr := RedisSavedPathGetKey(group, resourceHash)
			if keyErr != nil {
				return fail(keyErr)
			}
			if err := RedisSavedPathSet(s.cfg.Redis, key, savedPath, s.redisTTL()); err != nil {
				return fail(err)
			}
		}

		if err := partial.DeleteChunkIndex(); err != nil {
			return fail(err)
		}

		if eventComplete {
			s.emit(EventUploadComplete, newResource(g, groupSubDir, completeName))
		}

		res.SavedPath = savedPath
	}
	return res
}

func (s *Service) failMessage(locale string, err error) string {
	key := keyOf(err)
	if key == "" || !isKnownError(key) {
		key = "upload_error"
	}
	return translate(locale, key)
}
