package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/appmeta"
	"nowqsvrmcompanion/internal/updatemeta"
)

const (
	downloadedFilePerm = 0o755
	downloadedPartPerm = 0o600
)

// DownloadUpdate 下载并校验新版本资产（大小 + SHA-256），成功后进入 staged 状态。
// 校验失败或中断会删除 .part 临时文件并进入 error 状态，不影响当前运行版本。
func (s *Service) DownloadUpdate() error {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	s.mu.Lock()
	st := s.st
	asset := s.asset
	manifest := s.manifest
	staged := s.stagedPath
	s.mu.Unlock()

	if asset == nil || manifest == nil || st.ManualOnly {
		err := i18n.E("err.updateNoDownload")
		s.updateState(func(x *State) {
			x.Status = StatusError
			x.Error = err.Error()
		})
		return err
	}
	if st.Status == StatusStaged && staged != "" {
		if info, err := os.Stat(staged); err == nil && info.Mode().IsRegular() && info.Size() == asset.Size {
			return nil
		}
	}
	if st.Status != StatusAvailable && st.Status != StatusError {
		err := i18n.E("err.updateNoDownload")
		return err
	}

	dir := filepath.Join(s.configDir, updatesDirName, manifest.Version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s.failDownload(i18n.E("err.updateStage", err))
	}
	finalPath := filepath.Join(dir, asset.Name)
	partPath := finalPath + ".part"
	_ = os.Remove(partPath)

	s.updateState(func(x *State) {
		x.Status = StatusDownloading
		x.Error = ""
		x.DownloadedBytes = 0
		x.Progress = 0
		x.InstallCommand = ""
		x.DownloadDir = dir
	})

	req, err := http.NewRequest(http.MethodGet, asset.URL, nil)
	if err != nil {
		return s.failDownload(i18n.E("err.updateDownload", err))
	}
	req.Header.Set("User-Agent", userAgentPrefix+appmeta.Version)
	resp, err := s.downloadHTTP.Do(req)
	if err != nil {
		return s.failDownload(i18n.E("err.updateDownload", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return s.failDownload(i18n.E("err.updateDownloadStatus", resp.StatusCode))
	}
	if resp.ContentLength > asset.Size {
		return s.failDownload(i18n.E("err.updateTooLarge"))
	}

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, downloadedPartPerm)
	if err != nil {
		return s.failDownload(i18n.E("err.updateStage", err))
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(partPath)
	}()

	hasher := sha256.New()
	pw := &progressWriter{
		total: asset.Size,
		onProgress: func(written int64) {
			pct := float64(written) / float64(asset.Size)
			if pct < 0 {
				pct = 0
			}
			if pct > 1 {
				pct = 1
			}
			s.updateState(func(x *State) {
				if x.Status == StatusDownloading {
					x.DownloadedBytes = written
					x.Progress = pct
				}
			})
		},
	}
	n, copyErr := io.Copy(io.MultiWriter(f, hasher, pw), io.LimitReader(resp.Body, asset.Size+1))
	closeErr := f.Close()
	if copyErr != nil {
		return s.failDownload(i18n.E("err.updateDownload", copyErr))
	}
	if closeErr != nil {
		return s.failDownload(i18n.E("err.updateStage", closeErr))
	}
	if n > asset.Size {
		return s.failDownload(i18n.E("err.updateTooLarge"))
	}
	if n != asset.Size {
		return s.failDownload(i18n.E("err.updateSizeMismatch", asset.Size, n))
	}
	sum := hex.EncodeToString(hasher.Sum(nil))
	if sum != asset.SHA256 {
		return s.failDownload(i18n.E("err.updateHashMismatch"))
	}

	// 校验通过后再落最终文件名；替换前最后一步确认目标可写。
	if err := os.Chmod(partPath, downloadedFilePerm); err != nil {
		return s.failDownload(i18n.E("err.updateStage", err))
	}
	if err := replaceFileWithRemove(partPath, finalPath); err != nil {
		return s.failDownload(i18n.E("err.updateStage", err))
	}

	installCommand := ""
	if !st.AutoInstall {
		installCommand = manualInstallCommand(asset.Kind, finalPath)
	}
	s.mu.Lock()
	s.stagedPath = finalPath
	s.mu.Unlock()
	s.updateState(func(x *State) {
		x.Status = StatusStaged
		x.Error = ""
		x.DownloadedBytes = asset.Size
		x.Progress = 1
		x.DownloadDir = dir
		x.InstallCommand = installCommand
	})
	return nil
}

func (s *Service) failDownload(err error) error {
	s.updateState(func(x *State) {
		x.Status = StatusError
		x.Error = err.Error()
		x.Progress = 0
		x.DownloadedBytes = 0
		x.InstallCommand = ""
	})
	return err
}

type progressWriter struct {
	total      int64
	written    int64
	lastEmit   time.Time
	onProgress func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n := len(b)
	p.written += int64(n)
	now := time.Now()
	if p.lastEmit.IsZero() || now.Sub(p.lastEmit) >= 150*time.Millisecond || p.written >= p.total {
		p.lastEmit = now
		if p.onProgress != nil {
			p.onProgress(p.written)
		}
	}
	return n, nil
}

func manualInstallCommand(kind, path string) string {
	switch kind {
	case updatemeta.KindDeb:
		return `sudo apt install "` + path + `"`
	case updatemeta.KindRPM:
		return `sudo dnf install "` + path + `"`
	case updatemeta.KindPkgZst:
		return `sudo pacman -U "` + path + `"`
	default:
		return ""
	}
}

func replaceFileWithRemove(src, dst string) error {
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(src, dst)
}
