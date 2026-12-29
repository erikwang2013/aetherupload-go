package aetherupload

import (
	"crypto/rand"
	"encoding/hex"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	safeComponentRe    = regexp.MustCompile(`^[a-zA-Z0-9_\-]+$`)
	safeComponentDotRe = regexp.MustCompile(`^[a-zA-Z0-9_\-][a-zA-Z0-9_\-\.]*$`)
	digitsRe           = regexp.MustCompile(`^[0-9]+$`)
)

// GenerateTempName returns 16 random hex characters (8 random bytes).
func GenerateTempName() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// GetFileName joins a base name and extension with a dot.
func GetFileName(baseName, ext string) string { return baseName + "." + ext }

// IsSafePathComponent reports whether value matches the safe path component
// whitelist. maxLength <= 0 means no length limit.
func IsSafePathComponent(value string, allowDot bool, maxLength int) bool {
	if value == "" {
		return false
	}
	re := safeComponentRe
	if allowDot {
		re = safeComponentDotRe
	}
	if !re.MatchString(value) {
		return false
	}
	return maxLength <= 0 || len(value) <= maxLength
}

// GenerateSubDirName returns the resource subdirectory for the given rule.
func GenerateSubDirName(rule string, now time.Time) string {
	switch rule {
	case "year":
		return now.Format("2006")
	case "month":
		return now.Format("200601")
	case "date":
		return now.Format("20060102")
	case "const":
		return "subdir"
	default:
		return now.Format("200601")
	}
}

// ExtensionOf mirrors PHP pathinfo($name, PATHINFO_EXTENSION).
func ExtensionOf(name string) string {
	base := path.Base(name)
	ext := path.Ext(base)
	if ext == "" {
		return ""
	}
	return ext[1:]
}

// FilenameWithoutExtension mirrors PHP pathinfo($name, PATHINFO_FILENAME).
func FilenameWithoutExtension(name string) string {
	base := path.Base(name)
	ext := path.Ext(base)
	if ext != "" && len(ext) < len(base) {
		return base[:len(base)-len(ext)]
	}
	return base
}

func containsString(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// phpEmpty mirrors PHP's empty() for string form values: "" and "0" are empty.
func phpEmpty(v string) bool { return v == "" || v == "0" }

// phpInt mirrors PHP's (int) cast for scalar strings well enough for sizes and
// chunk indexes, clamping on overflow instead of wrapping.
func phpInt(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		if f >= float64(math.MaxInt64) {
			return math.MaxInt64
		}
		if f <= float64(math.MinInt64) {
			return math.MinInt64
		}
		return int64(f)
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i = 1
	}
	start := i
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
	}
	if i == start {
		return 0
	}
	if n, err := strconv.ParseInt(s[:i], 10, 64); err == nil {
		return n
	}
	if s[0] == '-' {
		return math.MinInt64
	}
	return math.MaxInt64
}
