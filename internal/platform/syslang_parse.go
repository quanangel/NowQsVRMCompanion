package platform

import "strings"

// parseLanguageTag 把 locale/语言标签归一到界面语言：zh 前缀 → zh，其余 → en。
// 兼容 zh_CN.UTF-8、zh-Hans-CN、en_US、C/POSIX 等形态。纯函数，全平台可测。
func parseLanguageTag(tag string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(tag)), "zh") {
		return "zh"
	}
	return "en"
}

// firstQuoted 返回文本中第一对双引号内的内容（无则空串）。
// 用于解析 macOS `defaults read -g AppleLanguages` 的数组输出。
func firstQuoted(s string) string {
	i := strings.IndexByte(s, '"')
	if i < 0 {
		return ""
	}
	j := strings.IndexByte(s[i+1:], '"')
	if j < 0 {
		return ""
	}
	return s[i+1 : i+1+j]
}

// firstLanguageFromDefaults 解析 `defaults read` 输出：
// AppleLanguages 数组取第一个引号字符串（`"zh-Hans-CN"`），
// AppleLocale 等单值输出（如 `zh_CN`）去掉引号与空白后返回。
func firstLanguageFromDefaults(s string) string {
	if q := firstQuoted(s); q != "" {
		return strings.TrimSpace(q)
	}
	return strings.Trim(strings.TrimSpace(s), "\"'() \r\n\t")
}
