package updatemeta

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validTestManifest() Manifest {
	return Manifest{
		SchemaVersion: SchemaVersion,
		Version:       "0.112.0",
		PublishedAt:   "2026-12-26T00:00:00Z",
		Channel:       ChannelStable,
		PageURL:       OfficialRepoURL + "/releases/tag/v0.112.0",
		Notes:         Notes{Zh: "更新内容", En: "What's new"},
		Assets: []Asset{
			{
				OS:     "windows",
				Arch:   "amd64",
				Kind:   KindExe,
				Name:   "NowQsVRMCompanion.exe",
				URL:    OfficialRepoURL + "/releases/download/v0.112.0/NowQsVRMCompanion.exe",
				Size:   1234,
				SHA256: testSHA,
			},
			{
				OS:     "linux",
				Arch:   "amd64",
				Kind:   KindAppImage,
				Name:   "nowqsvrmcompanion-x86_64.AppImage",
				URL:    OfficialRepoURL + "/releases/download/v0.112.0/nowqsvrmcompanion-x86_64.AppImage",
				Size:   5678,
				SHA256: testSHA,
			},
		},
	}
}

func TestParseStableVersionAndCompare(t *testing.T) {
	valid := []string{"0.111.0", "v0.111.0", " 1.2.3 ", "10.20.30"}
	for _, raw := range valid {
		if _, err := ParseStableVersion(raw); err != nil {
			t.Errorf("ParseStableVersion(%q) unexpected error: %v", raw, err)
		}
	}
	invalid := []string{"", "0.111", "0.111.0.1", "0.111.0-beta", "0.111.0+meta", "v", "abc", "1.2.x"}
	for _, raw := range invalid {
		if _, err := ParseStableVersion(raw); err == nil {
			t.Errorf("ParseStableVersion(%q) expected error", raw)
		}
	}

	cases := []struct {
		a, b string
		want int
	}{
		{"0.111.0", "0.111.0", 0},
		{"v0.111.0", "0.111.0", 0},
		{"0.111.1", "0.111.0", 1},
		{"0.111.0", "0.111.1", -1},
		{"0.112.0", "0.111.9", 1},
		{"1.0.0", "0.999.999", 1},
		{"0.9.9", "0.10.0", -1},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q,%q): %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Errorf("CompareVersions(%q,%q)=%d want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := CompareVersions("0.111.0", "bad"); err == nil {
		t.Fatal("invalid version should error")
	}
}

func TestParseManifestValidAndInvalid(t *testing.T) {
	m := validTestManifest()
	data, _ := json.Marshal(&m)
	parsed, err := ParseManifest(data, false)
	if err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	if parsed.Version != "0.112.0" || len(parsed.Assets) != 2 {
		t.Fatalf("unexpected parsed manifest: %+v", parsed)
	}

	mutate := []struct {
		name string
		fn   func(*Manifest)
	}{
		{"schema", func(x *Manifest) { x.SchemaVersion = 2 }},
		{"version", func(x *Manifest) { x.Version = "0.112.0-beta" }},
		{"channel", func(x *Manifest) { x.Channel = "beta" }},
		{"publishedAt", func(x *Manifest) { x.PublishedAt = " " }},
		{"notesZh", func(x *Manifest) { x.Notes.Zh = "" }},
		{"notesEn", func(x *Manifest) { x.Notes.En = "" }},
		{"minAppVersion", func(x *Manifest) { x.MinAppVersion = "latest" }},
		{"pageURLHost", func(x *Manifest) { x.PageURL = "https://example.com/releases/tag/v0.112.0" }},
		{"pageURLScheme", func(x *Manifest) { x.PageURL = "http://github.com/quanangel/NowQsVRMCompanion/releases" }},
		{"pageURLPath", func(x *Manifest) { x.PageURL = "https://github.com/other/repo/releases" }},
		{"pageURLQuery", func(x *Manifest) { x.PageURL += "?x=1" }},
		{"noAssets", func(x *Manifest) { x.Assets = nil }},
		{"assetNameSlash", func(x *Manifest) { x.Assets[0].Name = "../evil.exe" }},
		{"assetURLPath", func(x *Manifest) {
			x.Assets[0].URL = "https://github.com/quanangel/NowQsVRMCompanion/releases/tag/v0.112.0"
		}},
		{"assetSize", func(x *Manifest) { x.Assets[0].Size = 0 }},
		{"assetSHA", func(x *Manifest) { x.Assets[0].SHA256 = strings.ToUpper(testSHA) }},
		{"duplicate", func(x *Manifest) { x.Assets[1] = x.Assets[0] }},
	}
	for _, tc := range mutate {
		m := validTestManifest()
		tc.fn(&m)
		if err := ValidateManifest(&m, false); err == nil {
			t.Errorf("case %s: expected validation error", tc.name)
		}
	}
	if err := ValidateManifest(nil, false); err == nil {
		t.Fatal("nil manifest should error")
	}
	if _, err := ParseManifest([]byte("{"), false); err == nil {
		t.Fatal("malformed JSON should error")
	}
}

func TestManifestLoopbackRestriction(t *testing.T) {
	m := validTestManifest()
	m.PageURL = "http://127.0.0.1:8080/releases/tag/v0.112.0"
	m.Assets[0].URL = "http://127.0.0.1:8080/assets/NowQsVRMCompanion.exe"
	if err := ValidateManifest(&m, false); err == nil {
		t.Fatal("loopback URL must be rejected in production mode")
	}
	if err := ValidateManifest(&m, true); err != nil {
		t.Fatalf("loopback URL should be allowed in test mode: %v", err)
	}
	m.Assets[0].URL = "ftp://127.0.0.1/asset"
	if err := ValidateManifest(&m, true); err == nil {
		t.Fatal("non-http loopback scheme must be rejected")
	}
}

func TestParseReleaseNotes(t *testing.T) {
	ok := []byte(`{"version":"0.112.0","notes":{"zh":"中文说明","en":"English notes"}}`)
	f, err := ParseReleaseNotes(ok)
	if err != nil {
		t.Fatalf("valid notes rejected: %v", err)
	}
	if f.Version != "0.112.0" || f.Notes.En != "English notes" {
		t.Fatalf("unexpected notes: %+v", f)
	}
	for _, raw := range []string{
		`{"version":"bad","notes":{"zh":"a","en":"b"}}`,
		`{"version":"0.112.0","notes":{"zh":"a"}}`,
		`{"version":"0.112.0","notes":{"zh":" ","en":"b"}}`,
		`not json`,
	} {
		if _, err := ParseReleaseNotes([]byte(raw)); err == nil {
			t.Errorf("expected error for %s", raw)
		}
	}
}

func TestBuildReleaseBodySameSource(t *testing.T) {
	notes := Notes{Zh: "  - 中文条目  \n", En: "  - English item\n"}
	body := BuildReleaseBody("v0.112.0", notes)
	for _, want := range []string{
		"## NowQsVRMCompanion v0.112.0",
		"- 中文条目",
		"- English item",
		"### 下载 / Downloads",
		"latest.json",
		"NowQsVRMCompanion-macos-universal.zip",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("release body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "  - 中文条目  ") {
		t.Errorf("notes should be trimmed in body")
	}
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func writeReleaseDir(t *testing.T, dir string, withArmhf bool) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for i, spec := range ReleaseAssetSpecs {
		body := []byte("asset-" + spec.FileName + "-" + string(rune('a'+i)))
		files[spec.FileName] = body
		if err := os.WriteFile(filepath.Join(dir, spec.FileName), body, 0o644); err != nil {
			t.Fatalf("write %s: %v", spec.FileName, err)
		}
	}
	if withArmhf {
		name := "NowQsVRMCompanion_0.112.0-1_armhf.deb"
		body := []byte("armhf-deb")
		files[name] = body
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatalf("write armhf: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("ignore me"), 0o644); err != nil {
		t.Fatalf("write unrelated: %v", err)
	}
	return files
}

func TestBuildManifestFromDir(t *testing.T) {
	dir := t.TempDir()
	files := writeReleaseDir(t, dir, true)
	notes := Notes{Zh: "更新内容", En: "What's new"}
	m, err := BuildManifestFromDir("v0.112.0", dir, OfficialRepoURL, "2026-12-26T00:00:00Z", notes, false)
	if err != nil {
		t.Fatalf("BuildManifestFromDir: %v", err)
	}
	if m.Version != "0.112.0" || m.PageURL != OfficialRepoURL+"/releases/tag/v0.112.0" {
		t.Fatalf("manifest header: %+v", m)
	}
	if len(m.Assets) != len(ReleaseAssetSpecs)+1 {
		t.Fatalf("expected %d assets, got %d: %+v", len(ReleaseAssetSpecs)+1, len(m.Assets), m.Assets)
	}
	byName := map[string]Asset{}
	for _, a := range m.Assets {
		byName[a.Name] = a
		if a.URL != OfficialRepoURL+"/releases/download/v0.112.0/"+a.Name {
			t.Errorf("asset URL mismatch: %s", a.URL)
		}
		if a.Size != int64(len(files[a.Name])) || a.SHA256 != sha256Hex(files[a.Name]) {
			t.Errorf("asset size/hash mismatch for %s", a.Name)
		}
	}
	arm := byName["NowQsVRMCompanion_0.112.0-1_armhf.deb"]
	if arm.OS != "linux" || arm.Arch != "arm" || arm.Kind != KindDeb {
		t.Fatalf("armhf asset metadata: %+v", arm)
	}
	if _, ok := byName["unrelated.txt"]; ok {
		t.Fatal("unrelated file must not be included")
	}
	if _, ok := byName["latest.json"]; ok {
		t.Fatal("latest.json must not include itself")
	}
	if m.Notes.Zh != "更新内容" || m.Notes.En != "What's new" {
		t.Fatalf("notes not preserved: %+v", m.Notes)
	}
}

func TestBuildManifestFromDirMissingRequired(t *testing.T) {
	dir := t.TempDir()
	writeReleaseDir(t, dir, false)
	if err := os.Remove(filepath.Join(dir, "NowQsVRMCompanion.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildManifestFromDir("v0.112.0", dir, OfficialRepoURL, "2026-12-26T00:00:00Z", Notes{Zh: "a", En: "b"}, false); err == nil {
		t.Fatal("missing required asset should error")
	}
	if _, err := BuildManifestFromDir("latest", dir, OfficialRepoURL, "2026-12-26T00:00:00Z", Notes{Zh: "a", En: "b"}, false); err == nil {
		t.Fatal("invalid tag should error")
	}
	if _, err := BuildManifestFromDir("v0.112.0", dir, "", "2026-12-26T00:00:00Z", Notes{Zh: "a", En: "b"}, false); err == nil {
		t.Fatal("empty repo URL should error")
	}
}

func TestBuildManifestFromDirOptionalArmhf(t *testing.T) {
	dir := t.TempDir()
	writeReleaseDir(t, dir, false)
	m, err := BuildManifestFromDir("v0.112.0", dir, OfficialRepoURL, "2026-12-26T00:00:00Z", Notes{Zh: "a", En: "b"}, false)
	if err != nil {
		t.Fatalf("BuildManifestFromDir: %v", err)
	}
	if len(m.Assets) != len(ReleaseAssetSpecs) {
		t.Fatalf("expected %d assets, got %d", len(ReleaseAssetSpecs), len(m.Assets))
	}
}
