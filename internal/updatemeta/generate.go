package updatemeta

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ReleaseAssetSpec 描述 CI 产物目录中的固定发布文件如何映射到清单资产。
type ReleaseAssetSpec struct {
	FileName string
	OS       string
	Arch     string
	Kind     string
	Required bool
}

// ReleaseAssetSpecs 与 .github/workflows/release.yml 的产物文件名保持一致。
var ReleaseAssetSpecs = []ReleaseAssetSpec{
	{FileName: "NowQsVRMCompanion.exe", OS: "windows", Arch: "amd64", Kind: KindExe, Required: true},
	{FileName: "NowQsVRMCompanion-portable.zip", OS: "windows", Arch: "amd64", Kind: KindPortableZip, Required: true},
	{FileName: "NowQsVRMCompanion-linux-amd64", OS: "linux", Arch: "amd64", Kind: KindLinuxBinary, Required: true},
	{FileName: "NowQsVRMCompanion.deb", OS: "linux", Arch: "amd64", Kind: KindDeb, Required: true},
	{FileName: "NowQsVRMCompanion.rpm", OS: "linux", Arch: "amd64", Kind: KindRPM, Required: true},
	{FileName: "NowQsVRMCompanion.pkg.tar.zst", OS: "linux", Arch: "amd64", Kind: KindPkgZst, Required: true},
	{FileName: "nowqsvrmcompanion-x86_64.AppImage", OS: "linux", Arch: "amd64", Kind: KindAppImage, Required: true},
	{FileName: "NowQsVRMCompanion-macos-universal.zip", OS: "darwin", Arch: "universal", Kind: KindMacZip, Required: true},
}

// BuildManifestFromDir 扫描发布资产目录，生成 latest.json 清单（不包含 latest.json 自身）。
// 额外支持可选的 armhf .deb（TinkerBoard 本地构建后手动放入同一目录）。
func BuildManifestFromDir(tag, dir, repoURL, publishedAt string, notes Notes, allowLoopback bool) (*Manifest, error) {
	version := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	if _, err := ParseStableVersion(version); err != nil {
		return nil, err
	}
	repoURL = strings.TrimRight(strings.TrimSpace(repoURL), "/")
	if repoURL == "" {
		return nil, fmt.Errorf("empty repo url")
	}
	m := &Manifest{
		SchemaVersion: SchemaVersion,
		Version:       version,
		PublishedAt:   strings.TrimSpace(publishedAt),
		Channel:       ChannelStable,
		PageURL:       repoURL + "/releases/tag/" + tag,
		Notes:         Notes{Zh: strings.TrimSpace(notes.Zh), En: strings.TrimSpace(notes.En)},
	}
	add := func(name, goos, arch, kind string) error {
		full := filepath.Join(dir, name)
		st, err := os.Stat(full)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Size() <= 0 {
			return fmt.Errorf("asset %s is not a non-empty regular file", name)
		}
		sum, err := fileSHA256(full)
		if err != nil {
			return err
		}
		m.Assets = append(m.Assets, Asset{
			OS:     goos,
			Arch:   arch,
			Kind:   kind,
			Name:   name,
			URL:    repoURL + "/releases/download/" + tag + "/" + name,
			Size:   st.Size(),
			SHA256: sum,
		})
		return nil
	}
	for _, spec := range ReleaseAssetSpecs {
		if err := add(spec.FileName, spec.OS, spec.Arch, spec.Kind); err != nil {
			if os.IsNotExist(err) && !spec.Required {
				continue
			}
			return nil, fmt.Errorf("release asset %s: %w", spec.FileName, err)
		}
	}
	// 可选 armhf 包：文件名形如 NowQsVRMCompanion_0.112.0-1_armhf.deb。
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var armhf []string
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() && strings.HasPrefix(name, "NowQsVRMCompanion_") && strings.HasSuffix(name, "_armhf.deb") {
			armhf = append(armhf, name)
		}
	}
	sort.Strings(armhf)
	for _, name := range armhf {
		if err := add(name, "linux", "arm", KindDeb); err != nil {
			return nil, err
		}
	}
	if err := ValidateManifest(m, allowLoopback); err != nil {
		return nil, err
	}
	return m, nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
