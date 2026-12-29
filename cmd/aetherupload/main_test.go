package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, base string) string {
	t.Helper()
	path := filepath.Join(base, "aetherupload.json")
	cfg := `{
  "groups": {
    "file": {"group_dir": "file", "resource_maxsize": 1048576, "resource_extensions": ["gif"]}
  }
}`
	if err := os.WriteFile(path, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCLICommands(t *testing.T) {
	base := t.TempDir()
	cfgPath := writeTestConfig(t, base)

	var out, errOut bytes.Buffer
	if code := run([]string{"-config", cfgPath, "-base", base, "groups"}, &out, &errOut); code != 0 {
		t.Fatalf("groups code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(filepath.Join(base, "storage/app/aetherupload/_header")); err != nil {
		t.Fatalf("_header not created: %v", err)
	}
	if !strings.Contains(out.String(), "file - ") {
		t.Fatalf("groups output = %q", out.String())
	}

	out.Reset()
	if code := run([]string{"-config", cfgPath, "-base", base, "publish"}, &out, &errOut); code != 0 {
		t.Fatalf("publish code=%d err=%q", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(base, "public/vendor/aetherupload/js/aetherupload-core.js")); err != nil {
		t.Fatalf("asset not published: %v", err)
	}

	out.Reset()
	if code := run([]string{"-config", cfgPath, "-base", base, "clean", "2"}, &out, &errOut); code != 0 {
		t.Fatalf("clean code=%d out=%q", code, out.String())
	}
	if !strings.Contains(out.String(), "Done.") {
		t.Fatalf("clean output = %q", out.String())
	}

	errOut.Reset()
	if code := run([]string{"-config", cfgPath, "-base", base, "clean", "0"}, &out, &errOut); code != 1 {
		t.Fatalf("clean 0 code=%d", code)
	}
	if !strings.Contains(out.String(), "invalid param 'days'") {
		t.Fatalf("clean 0 output = %q", out.String())
	}
}

func TestCLIUsageAndConfigErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	missingBase := t.TempDir()
	missingCfg := filepath.Join(missingBase, "missing.json")
	if code := run([]string{"-config", missingCfg, "-base", missingBase, "groups"}, &out, &errOut); code != 0 {
		t.Fatalf("missing config should fall back to defaults: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "not found") {
		t.Fatalf("missing config warning = %q", errOut.String())
	}

	errOut.Reset()
	if code := run([]string{}, &out, &errOut); code != 2 {
		t.Fatalf("no args code=%d", code)
	}
	if !strings.Contains(errOut.String(), "usage:") {
		t.Fatalf("usage not printed: %q", errOut.String())
	}

	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := run([]string{"-config", bad, "groups"}, &out, &errOut); code != 1 {
		t.Fatalf("bad config code=%d", code)
	}
	if !strings.Contains(errOut.String(), "invalid config") {
		t.Fatalf("bad config stderr = %q", errOut.String())
	}

	if code := run([]string{"-config", bad, "bogus"}, &out, &errOut); code != 1 {
		t.Fatalf("bad config before bogus command code=%d", code)
	}

	base := t.TempDir()
	cfgPath := writeTestConfig(t, base)
	errOut.Reset()
	if code := run([]string{"-config", cfgPath, "-base", base, "clean", "x"}, &out, &errOut); code != 1 {
		t.Fatalf("invalid days code=%d", code)
	}
	errOut.Reset()
	if code := run([]string{"-config", cfgPath, "-base", base, "bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("bogus command code=%d", code)
	}
}
