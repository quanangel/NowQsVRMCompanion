// Command release-manifest 由发布资产目录与同源发布说明生成 GitHub Release 正文和 latest.json。
// 用法见 .github/workflows/release.yml 的 publish job。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"nowqsvrmcompanion/internal/updatemeta"
)

func main() {
	tag := flag.String("tag", "", "release tag, e.g. v0.112.0")
	dir := flag.String("dir", "artifacts", "directory containing release assets")
	notesPath := flag.String("notes", "", "release notes JSON path, e.g. release-notes/v0.112.0.json")
	outPath := flag.String("out", "", "manifest output path (default <dir>/latest.json)")
	bodyOut := flag.String("body-out", "release-body.md", "release body Markdown output path")
	repo := flag.String("repo", updatemeta.OfficialRepoURL, "GitHub repository URL used in asset links")
	publishedAt := flag.String("published-at", "", "RFC3339 publish time (default now UTC)")
	flag.Parse()

	if err := run(strings.TrimSpace(*tag), *dir, *notesPath, *outPath, *bodyOut, *repo, *publishedAt); err != nil {
		fmt.Fprintln(os.Stderr, "release-manifest:", err)
		os.Exit(1)
	}
}

func run(tag, dir, notesPath, outPath, bodyOut, repo, publishedAt string) error {
	if tag == "" {
		return fmt.Errorf("-tag is required")
	}
	version := strings.TrimPrefix(tag, "v")
	if _, err := updatemeta.ParseStableVersion(version); err != nil {
		return fmt.Errorf("release tag must be a stable version: %w", err)
	}
	if notesPath == "" {
		notesPath = filepath.Join("release-notes", tag+".json")
	}
	rawNotes, err := os.ReadFile(notesPath)
	if err != nil {
		return fmt.Errorf("read release notes %s: %w", notesPath, err)
	}
	notesFile, err := updatemeta.ParseReleaseNotes(rawNotes)
	if err != nil {
		return fmt.Errorf("%s: %w", notesPath, err)
	}
	if notesFile.Version != version {
		return fmt.Errorf("%s version %s does not match tag %s", notesPath, notesFile.Version, tag)
	}
	if publishedAt == "" {
		publishedAt = time.Now().UTC().Format(time.RFC3339)
	}
	m, err := updatemeta.BuildManifestFromDir(tag, dir, repo, publishedAt, notesFile.Notes, false)
	if err != nil {
		return err
	}
	if outPath == "" {
		outPath = filepath.Join(dir, "latest.json")
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return err
	}
	body := updatemeta.BuildReleaseBody(tag, notesFile.Notes)
	if bodyOut != "" {
		if dir := filepath.Dir(bodyOut); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := os.WriteFile(bodyOut, []byte(body), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("generated %s (%d assets, version %s)\n", outPath, len(m.Assets), m.Version)
	if bodyOut != "" {
		fmt.Printf("generated %s\n", bodyOut)
	}
	return nil
}
