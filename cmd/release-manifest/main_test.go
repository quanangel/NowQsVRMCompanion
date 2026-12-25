package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nowqsvrmcompanion/internal/updatemeta"
)

func writeSimReleaseDir(t *testing.T, dir string, withArmhf bool) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for i, spec := range updatemeta.ReleaseAssetSpecs {
		body := []byte("release-asset-" + spec.FileName + "-" + string(rune('a'+i)))
		files[spec.FileName] = body
		if err := os.WriteFile(filepath.Join(dir, spec.FileName), body, 0o644); err != nil {
			t.Fatalf("write %s: %v", spec.FileName, err)
		}
	}
	if withArmhf {
		name := "NowQsVRMCompanion_0.112.0-1_armhf.deb"
		body := []byte("armhf-deb-payload")
		files[name] = body
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatalf("write armhf: %v", err)
		}
	}
	return files
}

func writeNotesFile(t *testing.T, dir, version, zh, en string) string {
	t.Helper()
	raw, err := json.Marshal(updatemeta.ReleaseNotesFile{
		Version: version,
		Notes:   updatemeta.Notes{Zh: zh, En: en},
	})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "notes.json")
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRunGeneratesManifestAndBodyFromSameNotes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := writeSimReleaseDir(t, dir, true)
	zh := "- 中文更新说明第一行\n- 中文更新说明第二行"
	en := "- English release note line 1\n- English release note line 2"
	notesPath := writeNotesFile(t, root, "0.112.0", zh, en)
	bodyOut := filepath.Join(root, "release-body.md")

	if err := run("v0.112.0", dir, notesPath, "", bodyOut, updatemeta.OfficialRepoURL, "2026-12-26T00:00:00Z"); err != nil {
		t.Fatalf("run: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "latest.json"))
	if err != nil {
		t.Fatalf("read latest.json: %v", err)
	}
	m, err := updatemeta.ParseManifest(raw, false)
	if err != nil {
		t.Fatalf("generated manifest rejected: %v", err)
	}
	if m.Version != "0.112.0" || m.PublishedAt != "2026-12-26T00:00:00Z" || m.Channel != updatemeta.ChannelStable {
		t.Fatalf("manifest header: %+v", m)
	}
	if m.Notes.Zh != zh || m.Notes.En != en {
		t.Fatalf("manifest notes differ from source: %+v", m.Notes)
	}
	if len(m.Assets) != len(updatemeta.ReleaseAssetSpecs)+1 {
		t.Fatalf("assets = %d, want %d", len(m.Assets), len(updatemeta.ReleaseAssetSpecs)+1)
	}
	for _, a := range m.Assets {
		wantURL := updatemeta.OfficialRepoURL + "/releases/download/v0.112.0/" + a.Name
		if a.URL != wantURL {
			t.Errorf("asset %s url = %q, want %q", a.Name, a.URL, wantURL)
		}
		data, ok := files[a.Name]
		if !ok {
			t.Errorf("unexpected asset %s", a.Name)
			continue
		}
		sum := sha256.Sum256(data)
		if a.Size != int64(len(data)) || a.SHA256 != hex.EncodeToString(sum[:]) {
			t.Errorf("asset %s size/hash mismatch", a.Name)
		}
	}

	bodyRaw, err := os.ReadFile(bodyOut)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	body := string(bodyRaw)
	wantBody := updatemeta.BuildReleaseBody("v0.112.0", updatemeta.Notes{Zh: zh, En: en})
	if body != wantBody {
		t.Fatalf("release body differs from same-source notes:\n%s", body)
	}
	if !strings.Contains(body, zh) || !strings.Contains(body, en) || !strings.Contains(body, "latest.json") {
		t.Fatalf("release body missing notes/downloads:\n%s", body)
	}
}

func TestRunRejectsInvalidInputs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSimReleaseDir(t, dir, false)
	notesPath := writeNotesFile(t, root, "0.112.0", "中文", "English")

	cases := []struct {
		name      string
		tag       string
		notesPath string
		dir       string
	}{
		{"empty tag", "", notesPath, dir},
		{"unstable tag", "v0.112.0-beta", notesPath, dir},
		{"missing notes", "v0.112.0", filepath.Join(root, "nope.json"), dir},
		{"mismatched notes version", "v0.113.0", notesPath, dir},
		{"missing asset dir", "v0.112.0", notesPath, filepath.Join(root, "missing")},
	}
	for _, tc := range cases {
		if err := run(tc.tag, tc.dir, tc.notesPath, "", filepath.Join(root, "body.md"), updatemeta.OfficialRepoURL, "2026-12-26T00:00:00Z"); err == nil {
			t.Errorf("case %s: expected error", tc.name)
		}
	}

	// 缺少必需资产时不得生成清单。
	if err := os.Remove(filepath.Join(dir, "NowQsVRMCompanion.deb")); err != nil {
		t.Fatal(err)
	}
	if err := run("v0.112.0", dir, notesPath, "", filepath.Join(root, "body.md"), updatemeta.OfficialRepoURL, "2026-12-26T00:00:00Z"); err == nil {
		t.Fatal("missing required asset should fail")
	}
}
