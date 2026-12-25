package updater

import (
	"testing"

	"nowqsvrmcompanion/internal/updatemeta"
)

func TestPlanForTargetWindows(t *testing.T) {
	exe := `C:\Apps\NowQs\NowQsVRMCompanion.exe`
	p := planForTarget(Target{OS: "windows", Arch: "amd64", Executable: exe}, func(string) bool { return true })
	if p.AssetKind != updatemeta.KindExe || p.TargetPath != exe || !p.AutoInstall {
		t.Fatalf("windows portable plan: %+v", p)
	}
	p = planForTarget(Target{OS: "windows", Arch: "amd64", Executable: exe}, func(string) bool { return false })
	if p.AssetKind != updatemeta.KindExe || p.AutoInstall {
		t.Fatalf("non-writable windows plan should degrade to manual: %+v", p)
	}
	if p = planForTarget(Target{OS: "windows", Arch: "amd64"}, func(string) bool { return true }); p.AssetKind != "" {
		t.Fatalf("windows without executable should have no asset: %+v", p)
	}
}

func TestPlanForTargetLinux(t *testing.T) {
	// AppImage：目标路径取 APPIMAGE 环境变量指向的文件。
	p := planForTarget(Target{OS: "linux", Arch: "amd64", Executable: "/tmp/.mount_x/usr/bin/NowQsVRMCompanion", AppImage: "/home/u/Apps/NowQs.AppImage"}, func(string) bool { return true })
	if p.AssetKind != updatemeta.KindAppImage || p.TargetPath != "/home/u/Apps/NowQs.AppImage" || !p.AutoInstall {
		t.Fatalf("appimage plan: %+v", p)
	}
	p = planForTarget(Target{OS: "linux", Arch: "amd64", Executable: "/tmp/.mount_x/usr/bin/NowQsVRMCompanion", AppImage: "/opt/NowQs.AppImage"}, func(string) bool { return false })
	if p.AssetKind != updatemeta.KindAppImage || p.AutoInstall {
		t.Fatalf("read-only appimage plan: %+v", p)
	}

	// 系统路径按发行版选包类型，始终手动安装。
	cases := map[string]string{
		"ID=debian\nVERSION_ID=\"10\"\n":          updatemeta.KindDeb,
		"ID=ubuntu\nID_LIKE=debian\n":             updatemeta.KindDeb,
		"ID=fedora\n":                             updatemeta.KindRPM,
		"ID=\"rocky\"\nID_LIKE=\"rhel centos\"\n": updatemeta.KindRPM,
		"ID=arch\n":                               updatemeta.KindPkgZst,
		"ID=manjaro\nID_LIKE=arch\n":              updatemeta.KindPkgZst,
		"ID=alpine\n":                             "",
	}
	for osRelease, want := range cases {
		p = planForTarget(Target{OS: "linux", Arch: "amd64", Executable: "/usr/local/bin/NowQsVRMCompanion", OSRelease: osRelease}, func(string) bool { return true })
		if p.AssetKind != want || p.AutoInstall || p.TargetPath != "" {
			t.Errorf("system plan for %q = %+v, want kind %q manual", osRelease, p, want)
		}
	}

	// 用户目录下的裸二进制：可写则自动替换，否则下载后手动。
	p = planForTarget(Target{OS: "linux", Arch: "amd64", Executable: "/home/u/bin/NowQsVRMCompanion"}, func(string) bool { return true })
	if p.AssetKind != updatemeta.KindLinuxBinary || p.TargetPath != "/home/u/bin/NowQsVRMCompanion" || !p.AutoInstall {
		t.Fatalf("writable linux binary plan: %+v", p)
	}
	p = planForTarget(Target{OS: "linux", Arch: "amd64", Executable: "/home/u/bin/NowQsVRMCompanion"}, func(string) bool { return false })
	if p.AssetKind != updatemeta.KindLinuxBinary || p.AutoInstall {
		t.Fatalf("read-only linux binary plan: %+v", p)
	}
}

func TestPlanForTargetDarwin(t *testing.T) {
	exe := "/Applications/NowQsVRMCompanion.app/Contents/MacOS/NowQsVRMCompanion"
	p := planForTarget(Target{OS: "darwin", Arch: "arm64", Executable: exe}, func(string) bool { return true })
	if p.AssetKind != updatemeta.KindMacZip || p.TargetPath != "/Applications/NowQsVRMCompanion.app" || !p.AutoInstall {
		t.Fatalf("mac app plan: %+v", p)
	}
	p = planForTarget(Target{OS: "darwin", Arch: "amd64", Executable: "/Users/u/bin/NowQsVRMCompanion"}, func(string) bool { return true })
	if p.AssetKind != updatemeta.KindMacZip || p.AutoInstall || p.TargetPath != "" {
		t.Fatalf("non-bundle mac plan should not auto install: %+v", p)
	}
}

func TestSelectAssetArchAndKind(t *testing.T) {
	m := &updatemeta.Manifest{Assets: []updatemeta.Asset{
		{OS: "linux", Arch: "amd64", Kind: updatemeta.KindDeb, Name: "amd64.deb"},
		{OS: "linux", Arch: "arm", Kind: updatemeta.KindDeb, Name: "armhf.deb"},
		{OS: "darwin", Arch: "universal", Kind: updatemeta.KindMacZip, Name: "mac.zip"},
	}}
	if a := selectAsset(m, Target{OS: "linux", Arch: "amd64"}, updatemeta.KindDeb); a == nil || a.Name != "amd64.deb" {
		t.Fatalf("linux amd64 deb selection: %+v", a)
	}
	if a := selectAsset(m, Target{OS: "linux", Arch: "arm"}, updatemeta.KindDeb); a == nil || a.Name != "armhf.deb" {
		t.Fatalf("linux arm deb selection: %+v", a)
	}
	if a := selectAsset(m, Target{OS: "linux", Arch: "arm"}, updatemeta.KindAppImage); a != nil {
		t.Fatalf("missing kind should return nil, got %+v", a)
	}
	if a := selectAsset(m, Target{OS: "darwin", Arch: "arm64"}, updatemeta.KindMacZip); a == nil || a.Name != "mac.zip" {
		t.Fatalf("darwin universal selection: %+v", a)
	}
	if a := selectAsset(m, Target{OS: "darwin", Arch: "amd64"}, updatemeta.KindMacZip); a == nil {
		t.Fatalf("darwin amd64 universal selection failed")
	}
	if a := selectAsset(m, Target{OS: "windows", Arch: "amd64"}, updatemeta.KindExe); a != nil {
		t.Fatalf("os mismatch should return nil: %+v", a)
	}
}

func TestAppBundlePathAndSystemPath(t *testing.T) {
	cases := map[string]string{
		"/Applications/NowQsVRMCompanion.app":                                  "/Applications/NowQsVRMCompanion.app",
		"/Applications/NowQsVRMCompanion.app/Contents/MacOS/NowQsVRMCompanion": "/Applications/NowQsVRMCompanion.app",
		"/Users/u/My.App/Contents/MacOS/x":                                     "/Users/u/My.App",
		"/Users/u/bin/NowQsVRMCompanion":                                       "",
		"":                                                                     "",
	}
	for in, want := range cases {
		if got := appBundlePath(in); got != want {
			t.Errorf("appBundlePath(%q)=%q want %q", in, got, want)
		}
	}
	for _, p := range []string{"/usr/bin/x", "/usr/local/bin/x", "/opt/app/x", "/snap/x", "/nix/store/x", "/var/lib/flatpak/app/x"} {
		if !isSystemInstallPath(p) {
			t.Errorf("%q should be treated as system install", p)
		}
	}
	for _, p := range []string{"/home/u/bin/x", "/tmp/x", "/Applications/NowQs.app/Contents/MacOS/x", ""} {
		if isSystemInstallPath(p) {
			t.Errorf("%q should not be treated as system install", p)
		}
	}
}
