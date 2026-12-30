package plugin

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/appmeta"
	"nowqsvrmcompanion/internal/zipx"
	"nowqsvrmcompanion/settings"
)

// 插件市场（记录 179）：从市场源索引读取插件列表，按需下载 zip 安装/更新/卸载。
// 索引格式见独立插件仓库 market/index.json（schemaVersion=1）。
const (
	marketSchemaVersion   = 1
	marketMaxSources      = 16
	marketIndexMaxBytes   = 2 << 20  // 市场索引响应上限 2MB
	marketZipMaxBytes     = 32 << 20 // 插件安装包上限 32MB（与 zip 安装一致）
	marketFetchTimeout    = 15 * time.Second
	marketDownloadTimeout = 90 * time.Second
	hostAPIVersion        = appmeta.PluginAPIVersion
	hostAppVersion        = appmeta.Version // 与 build/config.yml 的 info.version 同步
)

// MarketSourceInfo 供前端管理市场源（含展示名与是否官方源）。
type MarketSourceInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Enabled     bool   `json:"enabled"`
	Official    bool   `json:"official"`
	DisplayName string `json:"displayName"`
}

// MarketSettings 市场源配置与自动检查开关。
type MarketSettings struct {
	Sources          []MarketSourceInfo `json:"sources"`
	AutoCheckUpdates bool               `json:"autoCheckUpdates"`
	OfficialURL      string             `json:"officialUrl"`
	OfficialID       string             `json:"officialId"`
}

// MarketSourceStatus 单个市场源的拉取状态（含离线回退缓存标记）。
type MarketSourceStatus struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	OK        bool   `json:"ok"`
	FromCache bool   `json:"fromCache"`
	Error     string `json:"error"`
	FetchedAt string `json:"fetchedAt"`
	Count     int    `json:"count"`
}

// MarketPlugin 市场列表中的插件条目（按当前语言填充名称/描述/更新日志）。
type MarketPlugin struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Version            string   `json:"version"`
	APIVersion         string   `json:"apiVersion"`
	Description        string   `json:"description"`
	Author             string   `json:"author"`
	Platforms          []string `json:"platforms"`
	Tags               []string `json:"tags"`
	Icon               string   `json:"icon"`
	Commands           []string `json:"commands"`
	Permissions        []string `json:"permissions"`
	HasPanel           bool     `json:"hasPanel"`
	Changelog          string   `json:"changelog"`
	MinAppVersion      string   `json:"minAppVersion"`
	SourceID           string   `json:"sourceId"`
	SourceName         string   `json:"sourceName"`
	Ref                string   `json:"ref"`
	Subdir             string   `json:"subdir"`
	Download           string   `json:"download"`
	Installed          bool     `json:"installed"`
	InstalledVersion   string   `json:"installedVersion"`
	UpdateAvailable    bool     `json:"updateAvailable"`
	Compatible         bool     `json:"compatible"`
	IncompatibleReason string   `json:"incompatibleReason"`
}

// MarketView 市场页一次拉取的完整结果。
type MarketView struct {
	Plugins          []MarketPlugin       `json:"plugins"`
	Sources          []MarketSourceStatus `json:"sources"`
	AutoCheckUpdates bool                 `json:"autoCheckUpdates"`
	OfficialURL      string               `json:"officialUrl"`
	OfficialID       string               `json:"officialId"`
	FetchedAt        string               `json:"fetchedAt"`
}

// MarketInstallResult 市场安装/更新结果。
type MarketInstallResult struct {
	ID              string `json:"id"`
	Version         string `json:"version"`
	SourceID        string `json:"sourceId"`
	Updated         bool   `json:"updated"`
	PreviousVersion string `json:"previousVersion"`
}

type marketIndex struct {
	SchemaVersion int                 `json:"schemaVersion"`
	UpdatedAt     string              `json:"updatedAt"`
	Plugins       []marketIndexPlugin `json:"plugins"`
}

type marketIndexPlugin struct {
	ID            string    `json:"id"`
	Name          localText `json:"name"`
	Version       string    `json:"version"`
	APIVersion    string    `json:"apiVersion"`
	Description   localText `json:"description"`
	Author        string    `json:"author"`
	Platforms     []string  `json:"platforms"`
	Tags          []string  `json:"tags"`
	Icon          string    `json:"icon"`
	Ref           string    `json:"ref"`
	Subdir        string    `json:"subdir"`
	Download      string    `json:"download"`
	Changelog     localText `json:"changelog"`
	MinAppVersion string    `json:"minAppVersion"`
	Commands      []string  `json:"commands"`
	Permissions   []string  `json:"permissions"`
	HasPanel      bool      `json:"hasPanel"`
}

// marketCacheVersion 缓存格式版本。旧版缓存中 localText 落盘为 {} 导致名称/描述/更新日志
// 丢失（记录 185），读到旧版本缓存时作废并重新完整拉取索引。
const marketCacheVersion = 2

type marketCacheEntry struct {
	Version   int         `json:"version"`
	SourceURL string      `json:"sourceUrl"`
	ETag      string      `json:"etag"`
	FetchedAt string      `json:"fetchedAt"`
	Index     marketIndex `json:"index"`
}

// marketCacheDir 返回市场索引缓存目录；测试中未注入 marketDir 时退到插件目录下的隐藏目录。
func (s *PluginService) marketCacheDir() string {
	if s.marketDir != "" {
		return s.marketDir
	}
	return filepath.Join(s.dir, ".market-cache")
}

func (s *PluginService) marketCachePath(sourceID string) string {
	sum := sha256.Sum256([]byte(sourceID))
	return filepath.Join(s.marketCacheDir(), fmt.Sprintf("%x.json", sum[:8]))
}

func marketSourceName(src settings.MarketSource) string {
	if name := strings.TrimSpace(src.Name); name != "" {
		return name
	}
	if src.ID == settings.OfficialMarketSourceID {
		return i18n.T("plugin.marketOfficialName")
	}
	if u, err := url.Parse(strings.TrimSpace(src.URL)); err == nil && u.Host != "" {
		return u.Host
	}
	return src.URL
}

func validateMarketSourceURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", i18n.E("err.marketUrl", raw)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", i18n.E("err.marketUrl", raw)
	}
	return raw, nil
}

func (s *PluginService) marketSourcesSnapshot() ([]settings.MarketSource, bool) {
	settings.RLock()
	defer settings.RUnlock()
	if s.cfg == nil {
		return settings.DefaultMarketSources(), false
	}
	return s.cfg.Plugins.MarketSourcesList(), s.cfg.Plugins.AutoCheckUpdates
}

// GetMarketSettings 返回当前市场源配置（含官方默认地址与展示名）。
func (s *PluginService) GetMarketSettings() MarketSettings {
	sources, auto := s.marketSourcesSnapshot()
	out := MarketSettings{
		Sources:          make([]MarketSourceInfo, 0, len(sources)),
		AutoCheckUpdates: auto,
		OfficialURL:      settings.OfficialMarketURL,
		OfficialID:       settings.OfficialMarketSourceID,
	}
	for _, src := range sources {
		out.Sources = append(out.Sources, MarketSourceInfo{
			ID:          src.ID,
			Name:        src.Name,
			URL:         src.URL,
			Enabled:     src.Enabled,
			Official:    src.ID == settings.OfficialMarketSourceID,
			DisplayName: marketSourceName(src),
		})
	}
	return out
}

// SaveMarketSettings 校验并保存市场源列表与自动检查开关。空 ID/非法 ID/重复 ID 会分配新的 src-* ID。
func (s *PluginService) SaveMarketSettings(inputs []MarketSourceInfo, autoCheckUpdates bool) error {
	if len(inputs) > marketMaxSources {
		return i18n.E("err.marketSourceLimit", marketMaxSources)
	}
	usedIDs := map[string]bool{}
	usedURLs := map[string]bool{}
	out := make([]settings.MarketSource, 0, len(inputs))
	for i, in := range inputs {
		rawURL, err := validateMarketSourceURL(in.URL)
		if err != nil {
			return err
		}
		urlKey := strings.ToLower(rawURL)
		if usedURLs[urlKey] {
			continue
		}
		usedURLs[urlKey] = true

		id := strings.TrimSpace(in.ID)
		if id == settings.OfficialMarketSourceID && usedIDs[id] {
			id = ""
		}
		if !pluginIDPattern.MatchString(id) || usedIDs[id] {
			id = s.newMarketSourceID(usedIDs, i)
		}
		usedIDs[id] = true
		out = append(out, settings.MarketSource{
			ID:      id,
			Name:    strings.TrimSpace(in.Name),
			URL:     rawURL,
			Enabled: in.Enabled,
		})
	}
	settings.Lock()
	if s.cfg == nil {
		settings.Unlock()
		return i18n.E("err.configDir", fmt.Errorf("config not initialized"))
	}
	s.cfg.Plugins.MarketSources = out
	s.cfg.Plugins.AutoCheckUpdates = autoCheckUpdates
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
	return nil
}

func (s *PluginService) newMarketSourceID(used map[string]bool, seed int) string {
	base := fmt.Sprintf("src-%x-%d", time.Now().UnixNano(), seed)
	for n := 0; ; n++ {
		candidate := base
		if n > 0 {
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		if !used[candidate] && candidate != settings.OfficialMarketSourceID && len(candidate) <= 64 {
			return candidate
		}
	}
}

// ResetMarketSources 恢复默认官方源（保留自动检查开关）。
func (s *PluginService) ResetMarketSources() MarketSettings {
	_, auto := s.marketSourcesSnapshot()
	settings.Lock()
	if s.cfg != nil {
		s.cfg.Plugins.MarketSources = settings.DefaultMarketSources()
		s.cfg.Plugins.AutoCheckUpdates = auto
	}
	settings.Unlock()
	if s.save != nil {
		s.save()
	}
	return s.GetMarketSettings()
}

// GetMarketPlugins 拉取全部启用的市场源（ETag 条件请求 + 离线缓存回退），合并去重后返回。
// forceRefresh=true 跳过 If-None-Match 强制重新下载索引；网络失败仍会回退到已有缓存。
func (s *PluginService) GetMarketPlugins(forceRefresh bool) MarketView {
	return s.buildMarketView(forceRefresh)
}

// CheckPluginUpdates 强制刷新市场索引并返回带 updateAvailable 标记的列表。
func (s *PluginService) CheckPluginUpdates() MarketView {
	return s.buildMarketView(true)
}

type marketSourceResult struct {
	status MarketSourceStatus
	index  marketIndex
}

func (s *PluginService) buildMarketView(forceRefresh bool) MarketView {
	sources, auto := s.marketSourcesSnapshot()
	if len(sources) > marketMaxSources {
		sources = sources[:marketMaxSources]
	}
	results := make([]marketSourceResult, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		results[i].status = MarketSourceStatus{
			ID:      src.ID,
			Name:    marketSourceName(src),
			URL:     src.URL,
			Enabled: src.Enabled,
		}
		if !src.Enabled {
			continue
		}
		wg.Add(1)
		go func(idx int, src settings.MarketSource) {
			defer wg.Done()
			index, status := s.fetchMarketSource(src, forceRefresh)
			results[idx] = marketSourceResult{status: status, index: index}
		}(i, src)
	}
	wg.Wait()

	lang := i18n.Lang()
	installed := s.installedVersions()
	statuses := make([]MarketSourceStatus, len(results))
	type candidate struct {
		plugin      MarketPlugin
		sourceOrder int
		official    bool
	}
	best := map[string]candidate{}
	latest := ""
	for i, res := range results {
		statuses[i] = res.status
		if !res.status.OK {
			continue
		}
		if res.status.FetchedAt > latest {
			latest = res.status.FetchedAt
		}
		for _, entry := range res.index.Plugins {
			mp := marketPluginFromEntry(entry, res.status, lang, installed)
			cur, exists := best[mp.ID]
			if !exists || marketCandidateBetter(mp, res.status.ID, i, cur.plugin, cur.official, cur.sourceOrder) {
				best[mp.ID] = candidate{plugin: mp, sourceOrder: i, official: res.status.ID == settings.OfficialMarketSourceID}
			}
		}
	}

	plugins := make([]MarketPlugin, 0, len(best))
	for _, c := range best {
		plugins = append(plugins, c.plugin)
	}
	sort.Slice(plugins, func(i, j int) bool {
		ni := strings.ToLower(plugins[i].Name)
		nj := strings.ToLower(plugins[j].Name)
		if ni != nj {
			return ni < nj
		}
		return plugins[i].ID < plugins[j].ID
	})
	return MarketView{
		Plugins:          plugins,
		Sources:          statuses,
		AutoCheckUpdates: auto,
		OfficialURL:      settings.OfficialMarketURL,
		OfficialID:       settings.OfficialMarketSourceID,
		FetchedAt:        latest,
	}
}

// marketCandidateBetter 同 ID 冲突规则：版本高者优先；版本相同官方源优先，其次来源排序靠前者。
func marketCandidateBetter(a MarketPlugin, aSourceID string, aOrder int, b MarketPlugin, bOfficial bool, bOrder int) bool {
	if cmp := compareVersions(a.Version, b.Version); cmp != 0 {
		return cmp > 0
	}
	aOfficial := aSourceID == settings.OfficialMarketSourceID
	if aOfficial != bOfficial {
		return aOfficial
	}
	return aOrder < bOrder
}

func marketPluginFromEntry(e marketIndexPlugin, status MarketSourceStatus, lang string, installed map[string]string) MarketPlugin {
	mp := MarketPlugin{
		ID:            e.ID,
		Name:          e.Name.Get(lang),
		Version:       e.Version,
		APIVersion:    e.APIVersion,
		Description:   e.Description.Get(lang),
		Author:        e.Author,
		Platforms:     append([]string(nil), e.Platforms...),
		Tags:          append([]string(nil), e.Tags...),
		Icon:          e.Icon,
		Commands:      append([]string(nil), e.Commands...),
		Permissions:   append([]string(nil), e.Permissions...),
		HasPanel:      e.HasPanel,
		Changelog:     e.Changelog.Get(lang),
		MinAppVersion: e.MinAppVersion,
		SourceID:      status.ID,
		SourceName:    status.Name,
		Ref:           e.Ref,
		Subdir:        e.Subdir,
		Download:      e.Download,
		Compatible:    true,
	}
	if reason := incompatibleReason(e); reason != "" {
		mp.Compatible = false
		mp.IncompatibleReason = reason
	}
	if v, ok := installed[e.ID]; ok {
		mp.Installed = true
		mp.InstalledVersion = v
		// 不兼容的市场条目不可安装/更新：不显示更新标记与更新入口。
		if mp.Compatible && compareVersions(e.Version, v) > 0 {
			mp.UpdateAvailable = true
		}
	}
	return mp
}

func incompatibleReason(e marketIndexPlugin) string {
	if strings.TrimSpace(e.APIVersion) != hostAPIVersion {
		return i18n.T("plugin.marketIncompatibleApi", e.APIVersion)
	}
	if len(e.Platforms) > 0 && !platformSupported(e.Platforms, runtime.GOOS) {
		return i18n.T("plugin.marketIncompatiblePlatform", strings.Join(e.Platforms, "/"))
	}
	if strings.TrimSpace(e.MinAppVersion) != "" && compareVersions(e.MinAppVersion, hostAppVersion) > 0 {
		return i18n.T("plugin.marketIncompatibleApp", e.MinAppVersion, hostAppVersion)
	}
	return ""
}

func (s *PluginService) installedVersions() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.plugins))
	for id, pl := range s.plugins {
		out[id] = pl.info.Version
	}
	return out
}

// fetchMarketSource 拉取单个源的索引。网络/解析失败时若有同 URL 缓存则回退缓存并保留错误提示。
func (s *PluginService) fetchMarketSource(src settings.MarketSource, forceRefresh bool) (marketIndex, MarketSourceStatus) {
	status := MarketSourceStatus{
		ID:      src.ID,
		Name:    marketSourceName(src),
		URL:     src.URL,
		Enabled: src.Enabled,
	}
	cache := s.readMarketCache(src.ID)
	cacheValid := cache != nil && cache.SourceURL == src.URL

	fail := func(err error) (marketIndex, MarketSourceStatus) {
		if cacheValid {
			status.OK = true
			status.FromCache = true
			status.Error = err.Error()
			status.FetchedAt = cache.FetchedAt
			status.Count = len(cache.Index.Plugins)
			return cache.Index, status
		}
		status.OK = false
		status.Error = err.Error()
		return marketIndex{}, status
	}

	indexURL, err := validateMarketSourceURL(src.URL)
	if err != nil {
		return fail(err)
	}
	req, err := http.NewRequest(http.MethodGet, indexURL, nil)
	if err != nil {
		return fail(i18n.E("err.marketRequest", err))
	}
	req.Header.Set("User-Agent", "NowQsVRMCompanion/"+hostAppVersion)
	if !forceRefresh && cacheValid && cache.ETag != "" {
		req.Header.Set("If-None-Match", cache.ETag)
	}
	client := &http.Client{Timeout: marketFetchTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return fail(i18n.E("err.marketRequest", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified && cacheValid {
		status.OK = true
		status.FromCache = true
		status.FetchedAt = cache.FetchedAt
		status.Count = len(cache.Index.Plugins)
		return cache.Index, status
	}
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		msg := strings.TrimSpace(string(snippet))
		return fail(i18n.E("err.marketIndexStatus", resp.StatusCode, msg))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, marketIndexMaxBytes+1))
	if err != nil {
		return fail(i18n.E("err.marketRequest", err))
	}
	if len(body) > marketIndexMaxBytes {
		return fail(i18n.E("err.marketIndexTooBig"))
	}
	index, err := parseMarketIndex(body, indexURL)
	if err != nil {
		return fail(err)
	}
	fetchedAt := time.Now().UTC().Format(time.RFC3339)
	entry := &marketCacheEntry{
		Version:   marketCacheVersion,
		SourceURL: src.URL,
		ETag:      resp.Header.Get("ETag"),
		FetchedAt: fetchedAt,
		Index:     index,
	}
	if err := s.writeMarketCache(src.ID, entry); err != nil {
		log.Printf("[plugin] write market cache failed for %s: %v", src.ID, err)
	}
	status.OK = true
	status.FromCache = false
	status.FetchedAt = fetchedAt
	status.Count = len(index.Plugins)
	return index, status
}

func parseMarketIndex(data []byte, indexURL string) (marketIndex, error) {
	var idx marketIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return marketIndex{}, i18n.E("err.marketIndexParse", err)
	}
	if idx.SchemaVersion != marketSchemaVersion {
		return marketIndex{}, i18n.E("err.marketIndexSchema", idx.SchemaVersion)
	}
	base, _ := url.Parse(indexURL)
	seen := map[string]bool{}
	out := make([]marketIndexPlugin, 0, len(idx.Plugins))
	for _, e := range idx.Plugins {
		e.ID = strings.TrimSpace(e.ID)
		e.Version = strings.TrimSpace(e.Version)
		e.APIVersion = strings.TrimSpace(e.APIVersion)
		e.Author = strings.TrimSpace(e.Author)
		e.Ref = strings.TrimSpace(e.Ref)
		e.MinAppVersion = strings.TrimSpace(e.MinAppVersion)
		e.Icon = strings.TrimSpace(e.Icon)
		e.Download = strings.TrimSpace(e.Download)
		if !pluginIDPattern.MatchString(e.ID) || e.Version == "" || e.APIVersion == "" || seen[e.ID] {
			continue
		}
		downloadURL, ok := resolveMarketURL(base, e.Download)
		if !ok {
			continue
		}
		e.Download = downloadURL
		sub, ok := normalizeMarketSubdir(e.Subdir)
		if !ok {
			continue
		}
		e.Subdir = sub
		if e.Icon != "" {
			if iconURL, ok := resolveMarketURL(base, e.Icon); ok {
				e.Icon = iconURL
			} else {
				e.Icon = ""
			}
		}
		e.Platforms = cleanStringList(e.Platforms, true)
		e.Tags = cleanStringList(e.Tags, false)
		e.Commands = cleanStringList(e.Commands, false)
		e.Permissions = cleanStringList(e.Permissions, false)
		seen[e.ID] = true
		out = append(out, e)
	}
	idx.Plugins = out
	return idx, nil
}

func resolveMarketURL(base *url.URL, raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if !u.IsAbs() && base != nil {
		u = base.ResolveReference(u)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return u.String(), true
}

func normalizeMarketSubdir(raw string) (string, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" {
		return "", true
	}
	s = strings.Trim(s, "/")
	if s == "" || s == "." {
		return "", true
	}
	clean := path.Clean(s)
	if clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	return clean, true
}

func cleanStringList(in []string, lower bool) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if lower {
			v = strings.ToLower(v)
		}
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (s *PluginService) readMarketCache(sourceID string) *marketCacheEntry {
	data, err := os.ReadFile(s.marketCachePath(sourceID))
	if err != nil {
		return nil
	}
	var entry marketCacheEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil
	}
	if entry.Version != marketCacheVersion {
		return nil
	}
	return &entry
}

func (s *PluginService) writeMarketCache(sourceID string, entry *marketCacheEntry) error {
	dir := s.marketCacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "market-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, s.marketCachePath(sourceID)); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// InstallFromMarket 从指定市场源安装（或覆盖重装）插件。
func (s *PluginService) InstallFromMarket(sourceID, pluginID string) (MarketInstallResult, error) {
	s.marketMu.Lock()
	defer s.marketMu.Unlock()
	return s.installFromMarketLocked(sourceID, pluginID, false)
}

// UpdatePlugin 将已安装插件更新到市场源中的最新版本。
func (s *PluginService) UpdatePlugin(sourceID, pluginID string) (MarketInstallResult, error) {
	s.marketMu.Lock()
	defer s.marketMu.Unlock()
	return s.installFromMarketLocked(sourceID, pluginID, true)
}

func (s *PluginService) installFromMarketLocked(sourceID, pluginID string, requireNewer bool) (MarketInstallResult, error) {
	sourceID = strings.TrimSpace(sourceID)
	pluginID = strings.TrimSpace(pluginID)
	if !pluginIDPattern.MatchString(pluginID) {
		return MarketInstallResult{}, i18n.E("err.marketPluginNotFound", pluginID)
	}
	sources, _ := s.marketSourcesSnapshot()
	var src *settings.MarketSource
	for i := range sources {
		if sources[i].ID == sourceID {
			copySrc := sources[i]
			src = &copySrc
			break
		}
	}
	if src == nil {
		return MarketInstallResult{}, i18n.E("err.marketSourceNotFound", sourceID)
	}
	if !src.Enabled {
		return MarketInstallResult{}, i18n.E("err.marketSourceDisabled", sourceID)
	}

	previousVersion := ""
	if requireNewer {
		installed := s.installedVersions()
		v, ok := installed[pluginID]
		if !ok {
			return MarketInstallResult{}, i18n.E("err.marketPluginNotInstalled", pluginID)
		}
		previousVersion = v
	}

	index, status := s.fetchMarketSource(*src, false)
	if !status.OK {
		return MarketInstallResult{}, fmt.Errorf("%s", status.Error)
	}
	var entry *marketIndexPlugin
	for i := range index.Plugins {
		if index.Plugins[i].ID == pluginID {
			e := index.Plugins[i]
			entry = &e
			break
		}
	}
	if entry == nil {
		return MarketInstallResult{}, i18n.E("err.marketPluginNotFound", pluginID)
	}
	if reason := incompatibleReason(*entry); reason != "" {
		return MarketInstallResult{}, i18n.E("err.marketPluginIncompatible", reason)
	}
	if requireNewer && compareVersions(entry.Version, previousVersion) <= 0 {
		return MarketInstallResult{}, i18n.E("err.marketUpToDate", previousVersion)
	}

	raw, err := downloadMarketZip(entry.Download)
	if err != nil {
		return MarketInstallResult{}, err
	}
	id, version, err := s.installPluginZipBytes(raw, *entry)
	if err != nil {
		return MarketInstallResult{}, err
	}
	return MarketInstallResult{
		ID:              id,
		Version:         version,
		SourceID:        src.ID,
		Updated:         previousVersion != "",
		PreviousVersion: previousVersion,
	}, nil
}

func downloadMarketZip(downloadURL string) ([]byte, error) {
	u, err := validateMarketSourceURL(downloadURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, i18n.E("err.marketRequest", err)
	}
	req.Header.Set("User-Agent", "NowQsVRMCompanion/"+hostAppVersion)
	client := &http.Client{Timeout: marketDownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, i18n.E("err.marketRequest", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, i18n.E("err.marketDownloadStatus", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, marketZipMaxBytes+1))
	if err != nil {
		return nil, i18n.E("err.marketRequest", err)
	}
	if len(raw) == 0 {
		return nil, i18n.E("err.zipData")
	}
	if len(raw) > marketZipMaxBytes {
		return nil, i18n.E("err.zipTooBig")
	}
	return raw, nil
}

// installPluginZipBytes 从市场下载的 zip 中定位匹配 entry.ID 的 manifest.json 并原子安装。
// 兼容仓库归档（archive 根目录/subdir/manifest.json）与单插件 zip（根目录或单层子目录）。
func (s *PluginService) installPluginZipBytes(raw []byte, entry marketIndexPlugin) (string, string, error) {
	if len(raw) > marketZipMaxBytes {
		return "", "", i18n.E("err.zipTooBig")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", "", i18n.E("err.zipInvalid", err)
	}
	manifestPath, m, err := findMarketManifest(zr, entry)
	if err != nil {
		return "", "", err
	}
	if !pluginIDPattern.MatchString(m.ID) {
		return "", "", i18n.E("err.pluginID", m.ID)
	}
	if strings.TrimSpace(m.Version) != entry.Version {
		return "", "", i18n.E("err.marketVersionMismatch", entry.Version, strings.TrimSpace(m.Version))
	}
	if m.Entry.Command == "" || m.APIVersion != hostAPIVersion {
		return "", "", i18n.E("err.manifestEntry")
	}
	if !platformSupported(m.Platforms, runtime.GOOS) {
		return "", "", i18n.E("plugin.errPlatform", strings.Join(m.Platforms, "/"))
	}

	base := path.Dir(manifestPath)
	if base == "." {
		base = ""
	}
	if base == ".." || strings.HasPrefix(base, "../") || strings.HasPrefix(base, "/") {
		return "", "", i18n.E("err.marketNoManifest")
	}

	// 解压到临时目录（锁外，不触碰现有插件目录）；随后持 s.mu 完成
	// 停止旧运行时 → 交换目录 → 重读登记，期间其他调用不会在旧目录上重新拉起进程。
	staging := filepath.Join(s.dir, "."+m.ID+".install")
	if err := extractPluginStaging(func(dst string) error { return zipx.Extract(zr, base, dst) }, staging); err != nil {
		return "", "", err
	}

	s.mu.Lock()
	_, hadOld := s.plugins[m.ID]
	wasRunning, stopErr := s.stopPluginRuntimeLocked(m.ID)
	if stopErr != nil {
		s.mu.Unlock()
		_ = fsRemoveAll(staging)
		return "", "", stopErr
	}
	target := filepath.Join(s.dir, m.ID)
	_, statErr := os.Stat(target)
	dirExists := statErr == nil
	if err := swapPluginDir(s.dir, m.ID, staging); err != nil {
		s.mu.Unlock()
		return "", "", err
	}
	pl := s.reloadPluginEntryLocked(m.ID)
	s.mu.Unlock()
	if pl == nil {
		return "", "", i18n.E("plugin.errManifest")
	}
	action := "installed"
	if hadOld || dirExists {
		action = "updated"
	}
	s.emitPluginChanged(PluginChangeEvent{ID: m.ID, Action: action, Version: m.Version})
	if s.shortcuts != nil {
		s.shortcuts.ApplyShortcuts()
	}
	s.afterPluginChange(pl, wasRunning, action == "installed")
	return m.ID, m.Version, nil
}

func findMarketManifest(zr *zip.Reader, entry marketIndexPlugin) (string, *pluginManifest, error) {
	bestPath := ""
	bestManifest := (*pluginManifest)(nil)
	bestScore := -1
	firstID := ""
	foundManifest := false
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		p := path.Clean(f.Name)
		if path.Base(p) != "manifest.json" || p == ".." || strings.HasPrefix(p, "../") {
			continue
		}
		foundManifest = true
		data, err := zipx.ReadFile(zr, p)
		if err != nil {
			continue
		}
		var m pluginManifest
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		if firstID == "" {
			firstID = m.ID
		}
		if m.ID != entry.ID {
			continue
		}
		score := 0
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		if entry.Subdir != "" && (dir == entry.Subdir || strings.HasSuffix(dir, "/"+entry.Subdir)) {
			score += 2
		}
		if strings.TrimSpace(m.Version) == entry.Version {
			score++
		}
		if score > bestScore {
			cp := m
			bestPath = p
			bestManifest = &cp
			bestScore = score
		}
	}
	if bestManifest == nil {
		if foundManifest && firstID != "" && firstID != entry.ID {
			return "", nil, i18n.E("err.marketIdMismatch", entry.ID, firstID)
		}
		return "", nil, i18n.E("err.marketNoManifest")
	}
	return bestPath, bestManifest, nil
}

// UninstallPlugin 卸载插件目录并停止其进程；保留插件配置与 plugin-data/<id>/ 用户数据。
func (s *PluginService) UninstallPlugin(id string) error {
	id = strings.TrimSpace(id)
	if !pluginIDPattern.MatchString(id) {
		return i18n.E("err.pluginNotFound", id)
	}
	s.marketMu.Lock()
	defer s.marketMu.Unlock()

	// 停止运行时 → 原子改名 全程持 s.mu：期间其他调用不会在待删目录上重新拉起进程。
	s.mu.Lock()
	pl, ok := s.plugins[id]
	if !ok {
		s.mu.Unlock()
		return i18n.E("err.pluginNotFound", id)
	}
	pluginDir := pl.dir
	if _, stopErr := s.stopPluginRuntimeLocked(id); stopErr != nil {
		s.mu.Unlock()
		return stopErr
	}
	root := filepath.Clean(s.dir)
	target := filepath.Clean(pluginDir)
	if target == root || !strings.HasPrefix(target, root+string(os.PathSeparator)) {
		s.mu.Unlock()
		return i18n.E("err.pluginNotFound", id)
	}
	// 先原子改名再删除：改名失败（句柄占用/权限）时旧插件保持原样并报错，不留半删目录。
	trash := filepath.Join(s.dir, "."+id+".old")
	_ = retryFS(func() error { return fsRemoveAll(trash) })
	if err := retryFS(func() error { return fsRename(target, trash) }); err != nil {
		s.mu.Unlock()
		return i18n.E("err.pluginRemove", err)
	}
	delete(s.plugins, id)
	s.removeOrderLocked(id)
	s.mu.Unlock()
	if err := retryFS(func() error { return fsRemoveAll(trash) }); err != nil {
		log.Printf("[plugin] cleanup removed dir failed id=%s: %v", id, err)
	}
	s.emitPluginChanged(PluginChangeEvent{ID: id, Action: "uninstalled"})
	if s.shortcuts != nil {
		s.shortcuts.ApplyShortcuts()
	}
	if s.winHooks != nil {
		s.winHooks.NotifyPluginRemoved(id)
	}
	return nil
}

// compareVersions 比较点分数字版本号（忽略前导 v 与 -/+ 后缀）；a>b 返回 1，a<b 返回 -1。
func compareVersions(a, b string) int {
	pa, pb := parseVersionParts(a), parseVersionParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var va, vb int
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func parseVersionParts(v string) []int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}
