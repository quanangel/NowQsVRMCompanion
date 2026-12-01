// Package i18n 提供宿主侧中/英消息目录，供 main 与 llm/secrets 等子包共用。
// 语言解析由宿主注入（ConfigService.EffectiveLanguage），与前端 vue-i18n 同一生效结果。
package i18n

import (
	"fmt"
	"sync"
)

var (
	mu       sync.RWMutex
	resolver func() string
)

// SetResolver 注入生效语言解析函数（auto 已在解析侧归一为 zh/en）。
func SetResolver(f func() string) {
	mu.Lock()
	resolver = f
	mu.Unlock()
}

// Lang 返回当前生效语言（zh/en）；未注入解析器时回退中文基线。
func Lang() string {
	mu.RLock()
	f := resolver
	mu.RUnlock()
	if f == nil {
		return "zh"
	}
	if f() == "en" {
		return "en"
	}
	return "zh"
}

// Raw 取指定语言的原始消息（缺失回退 zh，再回退 key 本身），不做格式化。
func Raw(lang, key string) string {
	if m, ok := catalog[lang]; ok {
		if s, ok := m[key]; ok {
			return s
		}
	}
	if s, ok := catalog["zh"][key]; ok {
		return s
	}
	return key
}

// T 返回当前语言下 key 的消息文本，args 经 fmt.Sprintf 填充（%s/%d/%v）；无 args 时原样返回。
func T(key string, args ...any) string {
	raw := Raw(Lang(), key)
	if len(args) == 0 {
		return raw
	}
	return fmt.Sprintf(raw, args...)
}

// E 是 T 的错误版：目录可含 %w，保留错误链（errors.Is/As 可用）。
func E(key string, args ...any) error {
	return fmt.Errorf(Raw(Lang(), key), args...)
}
