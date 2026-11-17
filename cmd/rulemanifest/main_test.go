package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestManifestIgnoresBackendAndPinsRules(t *testing.T) {
	root := t.TempDir()
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"rules/riichi", "rules/tiles", "pkg/engineapi"} {
		write(dir+"/rule.go", "package rule\n")
	}
	before, err := manifest(root, "riichi")
	if err != nil {
		t.Fatal(err)
	}
	write("internal/backend/service.go", "backend v2")
	write("rules/riichi/test_test.go", "tests changed")
	write("rules/riichi/v2/new.go", "package v2")
	after, err := manifest(root, "riichi")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("backend or tests changed rule identity")
	}
	write("rules/riichi/rule.go", "package rule\n// new rules\n")
	changed, err := manifest(root, "riichi")
	if err != nil || bytes.Equal(before, changed) {
		t.Fatal("rule change did not change identity")
	}
}

func TestSeparateImplementationManifests(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"rules/riichi", "rules/leping", "rules/tiles", "pkg/engineapi"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "rule.go"), []byte("package rule\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := manifest(root, "riichi")
	if err != nil {
		t.Fatal(err)
	}
	lp, err := manifest(root, "leping")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rules/leping/rule.go"), []byte("package rule\n// changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := manifest(root, "riichi")
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("leping changed riichi identity")
	}
	changed, err := manifest(root, "leping")
	if err != nil || bytes.Equal(lp, changed) {
		t.Fatal("leping digest did not change")
	}
}
