package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
	"sync"
)

// EnvLang is the environment variable overriding system locale settings for penguins-lab.
const EnvLang = "PENGUINS_LAB_LANG"

// DefaultLocale is the default and fallback language code.
const DefaultLocale = "en"

// LocaleInfo describes a supported locale in CLI and Web UI.
type LocaleInfo struct {
	Code        string `json:"code"`
	NativeLabel string `json:"native_label"`
	RTL         bool   `json:"rtl,omitempty"`
}

//go:embed locales/*.json
var embeddedLocales embed.FS

var supportedLocales = []LocaleInfo{
	{Code: "de", NativeLabel: "Deutsch"},
	{Code: "en", NativeLabel: "English"},
	{Code: "es", NativeLabel: "Español"},
	{Code: "fr", NativeLabel: "Français"},
	{Code: "it", NativeLabel: "Italiano"},
	{Code: "pl", NativeLabel: "Polski"},
	{Code: "pt", NativeLabel: "Português"},
	{Code: "bg", NativeLabel: "Български"},
	{Code: "ru", NativeLabel: "Русский"},
	{Code: "uk", NativeLabel: "Українська"},
	{Code: "ja", NativeLabel: "日本語"},
	{Code: "zh", NativeLabel: "中文"},
	{Code: "fa", NativeLabel: "فارسی", RTL: true},
}

var (
	loadOnce     sync.Once
	loadErr      error
	rawCatalogs  map[string]map[string]string
	fullCatalogs map[string]map[string]string

	mu            sync.RWMutex
	currentLocale = DefaultLocale
)

// Locales returns metadata for all 13 supported locales in UI display order.
func Locales() []LocaleInfo {
	out := make([]LocaleInfo, len(supportedLocales))
	copy(out, supportedLocales)
	return out
}

// Codes returns all supported canonical locale codes.
func Codes() []string {
	out := make([]string, len(supportedLocales))
	for i, l := range supportedLocales {
		out[i] = l.Code
	}
	return out
}

// IsSupported reports whether code is an exact canonical locale code (e.g. "en", "zh", "fa").
func IsSupported(code string) bool {
	for _, l := range supportedLocales {
		if l.Code == code {
			return true
		}
	}
	return false
}

// IsRTL reports whether the given locale uses right-to-left text direction.
func IsRTL(lang string) bool {
	code := Normalize(lang)
	for _, l := range supportedLocales {
		if l.Code == code {
			return l.RTL
		}
	}
	return false
}

// Normalize maps a raw locale identifier (e.g. "zh_CN.UTF-8", "pt_BR.UTF-8", "fa-IR", "DE_AT@euro")
// to one of the 13 supported locale codes, falling back to DefaultLocale ("en").
func Normalize(raw string) string {
	code, ok := Parse(raw)
	if !ok {
		return DefaultLocale
	}
	return code
}

// Parse normalizes a raw locale tag and reports whether it matched a supported locale.
func Parse(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return DefaultLocale, false
	}
	for _, sep := range []string{".", "@", ";", ","} {
		if idx := strings.Index(s, sep); idx >= 0 {
			s = strings.TrimSpace(s[:idx])
		}
	}
	if s == "" || s == "c" || s == "posix" {
		return DefaultLocale, false
	}
	if IsSupported(s) {
		return s, true
	}
	if idx := strings.IndexAny(s, "_-"); idx > 0 {
		primary := s[:idx]
		if IsSupported(primary) {
			return primary, true
		}
	}
	return DefaultLocale, false
}

// Resolve determines the active locale from --lang, PENGUINS_LAB_LANG, LC_ALL, or LANG,
// falling back to "en". When getenv is nil, os.Getenv is used.
func Resolve(langFlag string, getenv func(string) string) string {
	if trimmed := strings.TrimSpace(langFlag); trimmed != "" {
		return Normalize(trimmed)
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	for _, envKey := range []string{EnvLang, "LC_ALL", "LANG"} {
		if val := strings.TrimSpace(getenv(envKey)); val != "" {
			return Normalize(val)
		}
	}
	return DefaultLocale
}

func ensureLoaded() error {
	loadOnce.Do(func() {
		rawCatalogs = make(map[string]map[string]string, len(supportedLocales))
		for _, loc := range supportedLocales {
			m, err := readEmbeddedLocale(loc.Code)
			if err != nil {
				loadErr = err
				return
			}
			rawCatalogs[loc.Code] = m
		}

		enBase := rawCatalogs[DefaultLocale]
		fullCatalogs = make(map[string]map[string]string, len(supportedLocales))
		for _, loc := range supportedLocales {
			merged := make(map[string]string, len(enBase))
			maps.Copy(merged, enBase)
			if loc.Code != DefaultLocale {
				for k, v := range rawCatalogs[loc.Code] {
					if strings.TrimSpace(v) != "" {
						merged[k] = v
					}
				}
			}
			fullCatalogs[loc.Code] = merged
		}
	})
	return loadErr
}

func readEmbeddedLocale(code string) (map[string]string, error) {
	path := "locales/" + code + ".json"
	data, err := embeddedLocales.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read embedded locale %s: %w", path, err)
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse embedded locale %s: %w", path, err)
	}
	return m, nil
}

// RawCatalog reads the unmerged JSON map for an exact locale code directly from the embedded filesystem.
func RawCatalog(code string) (map[string]string, error) {
	return readEmbeddedLocale(code)
}

// Catalog returns a copy of the resolved catalog for lang, using en.json as fallback for any missing key.
func Catalog(lang string) map[string]string {
	_ = ensureLoaded()
	code := Normalize(lang)
	src := fullCatalogs[code]
	if src == nil {
		src = fullCatalogs[DefaultLocale]
	}
	out := make(map[string]string, len(src))
	maps.Copy(out, src)
	return out
}

// SetLocale normalizes and sets the process-wide active CLI locale, returning the normalized code.
func SetLocale(lang string) string {
	code := Normalize(lang)
	mu.Lock()
	currentLocale = code
	mu.Unlock()
	return code
}

// Current returns the currently active CLI locale code.
func Current() string {
	mu.RLock()
	code := currentLocale
	mu.RUnlock()
	return code
}

// Translate looks up key in lang (with fallback to en.json) and substitutes {name} placeholders from kv pairs.
func Translate(lang, key string, kv ...any) string {
	_ = ensureLoaded()
	code := Normalize(lang)
	var tmpl string
	if cat := fullCatalogs[code]; cat != nil {
		tmpl = cat[key]
	}
	if tmpl == "" {
		if enCat := fullCatalogs[DefaultLocale]; enCat != nil {
			tmpl = enCat[key]
		}
	}
	if tmpl == "" {
		tmpl = key
	}
	return Format(tmpl, kv...)
}

// T translates key using the currently active CLI locale and optional key-value pairs ("name", value, ...).
func T(key string, kv ...any) string {
	return Translate(Current(), key, kv...)
}

// Format replaces {placeholder} tokens in tmpl using alternating key, value arguments in a single pass.
func Format(tmpl string, kv ...any) string {
	if len(kv) < 2 || strings.IndexByte(tmpl, '{') < 0 {
		return tmpl
	}
	pairs := make([]string, 0, (len(kv)/2)*2)
	for i := 0; i+1 < len(kv); i += 2 {
		k := fmt.Sprint(kv[i])
		v := fmt.Sprint(kv[i+1])
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(tmpl)
}
