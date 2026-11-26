package web

import (
	"io/fs"
	"strings"
	"testing"
)

func TestEmbeddedIndexHTML(t *testing.T) {
	data, err := fs.ReadFile(Static, "static/index.html")
	if err != nil {
		t.Fatalf("read embedded index.html: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("embedded index.html is empty")
	}
	for _, want := range []string{"<!doctype html>", "<title>", "/js/app.js", "/app.css"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("index.html missing %q", want)
		}
	}
}

func TestEmbeddedAssetsPresent(t *testing.T) {
	required := []string{
		"static/index.html",
		"static/app.css",
		"static/js/app.js",
		"static/js/router.js",
		"static/js/theme-init.js",
		"static/vendor/echarts/echarts.min.js",
	}
	for _, name := range required {
		info, err := fs.Stat(Static, name)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.IsDir() || info.Size() == 0 {
			t.Fatalf("%s: dir=%v size=%d, want non-empty file", name, info.IsDir(), info.Size())
		}
	}
}

func TestEmbeddedAssetsReadable(t *testing.T) {
	files := 0
	err := fs.WalkDir(Static, "static", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		files++
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() == 0 {
			t.Errorf("%s is empty", path)
		}
		file, err := Static.Open(path)
		if err != nil {
			t.Errorf("open %s: %v", path, err)
			return nil
		}
		defer file.Close()
		buf := make([]byte, 64)
		n, err := file.Read(buf)
		if err != nil || n == 0 {
			t.Errorf("read %s: n=%d err=%v", path, n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded assets: %v", err)
	}
	if files < 10 {
		t.Fatalf("embedded assets = %d files, want at least 10", files)
	}
}
