package skill

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"nowqsvrmcompanion/i18n"
	"nowqsvrmcompanion/internal/platform"
	"nowqsvrmcompanion/internal/zipx"
	"nowqsvrmcompanion/llm"
	"nowqsvrmcompanion/settings"
)

// SkillInfo 是设置页/对话中使用的一条技能信息。
type SkillInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Enabled     bool   `json:"enabled"`
	Path        string `json:"path"`
	Error       string `json:"error"`
}

type skillMeta struct {
	id           string
	name         string
	description  string
	version      string
	instructions string
	dir          string
	manual       bool
	err          string
}

// SkillService 管理 `%APPDATA%/NowQsVRMCompanion/skills/<id>/SKILL.md` 形式的技能包。
type SkillService struct {
	cfg  *settings.Config
	save func()
	dir  string

	// builtinFS 由根 embeds.go 注入（go:embed 资源留在仓库根）。
	builtinFS fs.FS

	mu     sync.Mutex
	skills map[string]*skillMeta
	order  []string
}

func NewSkillService(cfg *settings.Config, save func(), dir string, builtinFS fs.FS) *SkillService {
	s := &SkillService{cfg: cfg, save: save, dir: dir, builtinFS: builtinFS, skills: map[string]*skillMeta{}}
	s.seedBuiltins()
	s.discover()
	return s
}

func (s *SkillService) discover() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.discoverLocked()
}

func (s *SkillService) discoverLocked() {
	s.skills = map[string]*skillMeta{}
	s.order = nil

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("[skill] read skills dir failed: %v", err)
		}
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		id := entry.Name()
		dir := filepath.Join(s.dir, id)
		data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			continue
		}
		front := parseSkillMarkdown(data)
		name := strings.TrimSpace(front.name)
		if name == "" {
			name = id
		}
		desc := strings.TrimSpace(front.description)
		if desc == "" {
			desc = firstLine(front.body)
		}
		version := strings.TrimSpace(front.version)
		if version == "" {
			version = "1.0.0"
		}
		s.skills[id] = &skillMeta{
			id:           id,
			name:         name,
			description:  desc,
			version:      version,
			instructions: strings.TrimSpace(front.body),
			dir:          dir,
			manual:       front.manual,
		}
		s.order = append(s.order, id)
	}
	sort.Strings(s.order)
}

type skillMarkdown struct {
	name        string
	description string
	version     string
	manual      bool
	body        string
}

// parseSkillMarkdown 解析 SKILL.md 的简单 YAML frontmatter（name/description/version）。
func parseSkillMarkdown(data []byte) skillMarkdown {
	text := strings.TrimPrefix(string(data), "\uFEFF")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return skillMarkdown{body: strings.TrimSpace(text)}
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---")
	if idx < 0 {
		return skillMarkdown{body: strings.TrimSpace(text)}
	}
	header := rest[:idx]
	body := rest[idx+4:]
	body = strings.TrimPrefix(body, "\n")

	out := skillMarkdown{body: strings.TrimSpace(body)}
	for _, line := range strings.Split(header, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch key {
		case "name":
			out.name = value
		case "description":
			out.description = value
		case "version":
			out.version = value
		case "manual":
			out.manual = strings.EqualFold(value, "true") || strings.EqualFold(value, "yes") || value == "1"
		case "auto":
			if strings.EqualFold(value, "false") || strings.EqualFold(value, "no") || value == "0" {
				out.manual = true
			}
		}
	}
	return out
}

func firstLine(text string) string {
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "#"))
		if line != "" {
			runes := []rune(line)
			if len(runes) > 120 {
				return string(runes[:120]) + "…"
			}
			return line
		}
	}
	return ""
}

// ListSkills 返回全部已安装技能（含启用状态）。
func (s *SkillService) ListSkills() []SkillInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SkillInfo, 0, len(s.order))
	for _, id := range s.order {
		m := s.skills[id]
		out = append(out, SkillInfo{
			ID:          m.id,
			Name:        m.name,
			Description: m.description,
			Version:     m.version,
			Enabled:     !s.cfg.Skills.IsDisabled(m.id) && m.err == "",
			Path:        m.dir,
			Error:       m.err,
		})
	}
	return out
}

// Reload 重新扫描技能目录。
func (s *SkillService) Reload() []SkillInfo {
	s.discover()
	return s.ListSkills()
}

// SetEnabled 启用/禁用技能。
func (s *SkillService) SetEnabled(id string, enabled bool) error {
	s.mu.Lock()
	_, ok := s.skills[id]
	if !ok {
		s.mu.Unlock()
		return i18n.E("err.skillNotFound", id)
	}
	settings.Lock()
	s.cfg.Skills.SetDisabled(id, !enabled)
	settings.Unlock()
	s.mu.Unlock()
	s.save()
	return nil
}

func (s *SkillService) AutoUse() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Skills.AutoUse
}

func (s *SkillService) SetAutoUse(on bool) {
	s.mu.Lock()
	settings.Lock()
	s.cfg.Skills.AutoUse = on
	settings.Unlock()
	s.mu.Unlock()
	s.save()
}

func (s *SkillService) OpenSkillsDir() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	return platform.OpenPath(s.dir)
}

// DeleteSkill 删除已安装技能目录。
func (s *SkillService) DeleteSkill(id string) error {
	s.mu.Lock()
	m, ok := s.skills[id]
	if !ok {
		s.mu.Unlock()
		return i18n.E("err.skillNotFound", id)
	}
	dir := m.dir
	s.mu.Unlock()

	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	s.mu.Lock()
	settings.Lock()
	s.cfg.Skills.SetDisabled(id, false)
	settings.Unlock()
	s.mu.Unlock()
	s.save()
	s.discover()
	return nil
}

// GetSkillPrompt 返回供系统提示使用的完整技能说明（供 /skill 手动调用）。
func (s *SkillService) GetSkillPrompt(nameOrID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.findLocked(nameOrID)
	if m == nil {
		return "", i18n.E("err.skillMissing", nameOrID)
	}
	if s.cfg.Skills.IsDisabled(m.id) {
		return "", i18n.E("err.skillDisabled", m.name)
	}
	return s.promptLocked(m), nil
}

func (s *SkillService) findLocked(nameOrID string) *skillMeta {
	key := strings.TrimSpace(nameOrID)
	if key == "" {
		return nil
	}
	if m, ok := s.skills[key]; ok {
		return m
	}
	lower := strings.ToLower(key)
	for _, id := range s.order {
		m := s.skills[id]
		if strings.ToLower(m.id) == lower || strings.ToLower(m.name) == lower {
			return m
		}
	}
	return nil
}

func (s *SkillService) promptLocked(m *skillMeta) string {
	var b strings.Builder
	b.WriteString(i18n.T("skill.promptHead", m.name))
	if m.description != "" {
		b.WriteString(i18n.T("skill.promptDesc"))
		b.WriteString(m.description)
	}
	b.WriteString("\n\n")
	instructions := m.instructions
	if instructions == "" {
		instructions = i18n.T("skill.promptEmpty")
	}
	if r := []rune(instructions); len(r) > 12000 {
		instructions = string(r[:12000]) + i18n.T("skill.promptTrunc")
	}
	b.WriteString(instructions)
	return b.String()
}

// ToolBridge 是 toolBridge 的跨包桥（仅供宿主 LLMService 调用；包级函数不进 bindings）。
func ToolBridge(s *SkillService) ([]llm.ToolDef, llm.ToolExecutor) {
	return s.toolBridge()
}

// toolBridge 生成 `use_skill` 工具（仅在开启自动使用时）。
func (s *SkillService) toolBridge() ([]llm.ToolDef, llm.ToolExecutor) {
	s.mu.Lock()
	if !s.cfg.Skills.AutoUse {
		s.mu.Unlock()
		return nil, nil
	}
	type item struct {
		id, name, desc string
	}
	items := make([]item, 0)
	for _, id := range s.order {
		m := s.skills[id]
		// find-skills 是元技能：自动选择容易让模型跑去“找技能”，只保留手动 /skill 调用。
		if s.cfg.Skills.IsDisabled(id) || m.err != "" || m.manual || m.id == "find-skills" {
			continue
		}
		items = append(items, item{id: m.id, name: m.name, desc: m.description})
	}
	s.mu.Unlock()

	if len(items) == 0 {
		return nil, nil
	}

	var desc strings.Builder
	desc.WriteString(i18n.T("skill.toolDesc"))
	for _, it := range items {
		desc.WriteString("\n- ")
		desc.WriteString(it.id)
		desc.WriteString(": ")
		desc.WriteString(it.name)
		if it.desc != "" {
			desc.WriteString(" — ")
			desc.WriteString(it.desc)
		}
	}
	params, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{
				"type":        "string",
				"description": i18n.T("skill.toolParamDesc"),
			},
		},
		"required": []string{"name"},
	})

	exec := func(name string, args json.RawMessage) (string, error) {
		if name != "use_skill" {
			return "", i18n.E("err.unknownSkillTool", name)
		}
		var bag struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(args, &bag); err != nil {
			return "", i18n.E("err.argsParse", err)
		}
		return s.GetSkillPrompt(bag.Name)
	}
	return []llm.ToolDef{{
		Name:        "use_skill",
		Description: desc.String(),
		Parameters:  json.RawMessage(params),
	}}, exec
}

// InstallZipBase64 安装技能 zip（SKILL.md 在根目录或单层子目录）。
func (s *SkillService) InstallZipBase64(fileName, b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return "", i18n.E("err.zipData")
	}
	if len(raw) > 32<<20 {
		return "", i18n.E("err.zipTooBig")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "", i18n.E("err.zipInvalid", err)
	}

	manifestPath := ""
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		p := path.Clean(f.Name)
		if strings.EqualFold(path.Base(p), "SKILL.md") && strings.Count(p, "/") <= 1 {
			manifestPath = p
			break
		}
	}
	if manifestPath == "" {
		return "", i18n.E("err.zipNoSkill")
	}
	manifestData, err := zipx.ReadFile(zr, manifestPath)
	if err != nil {
		return "", err
	}
	front := parseSkillMarkdown(manifestData)

	base := path.Dir(manifestPath)
	if base == "." {
		base = ""
	}
	id := sanitizeSkillID(front.name)
	if id == "" && base != "" {
		id = sanitizeSkillID(path.Base(base))
	}
	if id == "" {
		id = sanitizeSkillID(strings.TrimSuffix(fileName, filepath.Ext(fileName)))
	}
	if id == "" {
		id = "skill-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}

	s.mu.Lock()
	target := filepath.Join(s.dir, id)
	s.mu.Unlock()
	// 先解压到临时目录再交换：失败不毁已装技能；"." 前缀目录 discover 跳过。
	staging := filepath.Join(s.dir, "."+id+".install")
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	if err := zipx.Extract(zr, base, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if _, err := os.Stat(filepath.Join(staging, "SKILL.md")); err != nil {
		_ = os.RemoveAll(staging)
		return "", i18n.E("err.skillAfterInstall")
	}
	if err := os.RemoveAll(target); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := os.Rename(staging, target); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}

	s.discover()
	return id, nil
}

func sanitizeSkillID(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range raw {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '.' || r == '_' || r == '-':
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), ".-_")
	if out == "" || out == "." || out == ".." {
		return ""
	}
	if runes := []rune(out); len(runes) > 64 {
		out = string(runes[:64])
	}
	return out
}
