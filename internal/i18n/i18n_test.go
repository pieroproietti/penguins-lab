package i18n

import (
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

var placeholderRe = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)

func extractPlaceholders(s string) []string {
	matches := placeholderRe.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	var out []string
	for _, m := range matches {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return out
}

func TestAll13LocaleCatalogsKeyAndPlaceholderParity(t *testing.T) {
	wantLocales := []struct {
		code  string
		label string
		rtl   bool
	}{
		{"de", "Deutsch", false},
		{"en", "English", false},
		{"es", "Español", false},
		{"fr", "Français", false},
		{"it", "Italiano", false},
		{"pl", "Polski", false},
		{"pt", "Português", false},
		{"bg", "Български", false},
		{"ru", "Русский", false},
		{"uk", "Українська", false},
		{"ja", "日本語", false},
		{"zh", "中文", false},
		{"fa", "فارسی", true},
	}

	gotLocales := Locales()
	if len(gotLocales) != len(wantLocales) {
		t.Fatalf("Locales() len = %d, want %d", len(gotLocales), len(wantLocales))
	}
	for i, w := range wantLocales {
		g := gotLocales[i]
		if g.Code != w.code || g.NativeLabel != w.label || g.RTL != w.rtl {
			t.Errorf("Locales()[%d] = %+v, want %+v", i, g, w)
		}
		if IsRTL(w.code) != w.rtl {
			t.Errorf("IsRTL(%q) = %v, want %v", w.code, IsRTL(w.code), w.rtl)
		}
	}

	// Ensure embedded filesystem has strictly the 13 expected *.json files.
	entries, err := fs.ReadDir(embeddedLocales, "locales")
	if err != nil {
		t.Fatalf("ReadDir embedded locales: %v", err)
	}
	var embeddedCodes []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			embeddedCodes = append(embeddedCodes, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(embeddedCodes)
	wantCodesSorted := Codes()
	sort.Strings(wantCodesSorted)
	if !slices.Equal(embeddedCodes, wantCodesSorted) {
		t.Fatalf("embedded locale files = %v, want %v", embeddedCodes, wantCodesSorted)
	}

	enCatalog, err := RawCatalog("en")
	if err != nil {
		t.Fatalf("RawCatalog(en): %v", err)
	}
	if len(enCatalog) == 0 {
		t.Fatal("en.json catalog must not be empty")
	}

	enKeys := make([]string, 0, len(enCatalog))
	for k, v := range enCatalog {
		if strings.TrimSpace(v) == "" {
			t.Errorf("en.json key %q has empty value", k)
		}
		enKeys = append(enKeys, k)
	}
	sort.Strings(enKeys)

	for _, loc := range wantLocales {
		cat, err := RawCatalog(loc.code)
		if err != nil {
			t.Fatalf("RawCatalog(%s) failed: %v", loc.code, err)
		}

		for _, k := range enKeys {
			val, exists := cat[k]
			if !exists {
				t.Errorf("%s.json is missing key %q (present in en.json)", loc.code, k)
				continue
			}
			if strings.TrimSpace(val) == "" {
				t.Errorf("%s.json key %q has empty translation", loc.code, k)
				continue
			}
			wantPH := extractPlaceholders(enCatalog[k])
			gotPH := extractPlaceholders(val)
			if !slices.Equal(gotPH, wantPH) {
				t.Errorf("%s.json key %q placeholders = %v, want %v (value=%q)", loc.code, k, gotPH, wantPH, val)
			}
		}

		for k := range cat {
			if _, inEN := enCatalog[k]; !inEN {
				t.Errorf("%s.json contains extra key %q not present in en.json", loc.code, k)
			}
		}
	}
}

func TestNormalizeAndResolvePrecedence(t *testing.T) {
	normCases := []struct {
		raw  string
		want string
	}{
		{"", "en"},
		{"C", "en"},
		{"C.UTF-8", "en"},
		{"POSIX", "en"},
		{"sv_SE.UTF-8", "en"},
		{"en_US.UTF-8", "en"},
		{"de_DE.UTF-8", "de"},
		{"DE_AT@euro", "de"},
		{"es_MX.UTF-8", "es"},
		{"es-419", "es"},
		{"fr_CA.UTF-8", "fr"},
		{"it_IT.UTF-8", "it"},
		{"pl_PL.UTF-8", "pl"},
		{"pt_BR.UTF-8", "pt"},
		{"pt-PT", "pt"},
		{"bg_BG.UTF-8", "bg"},
		{"ru_RU.UTF-8", "ru"},
		{"uk_UA.UTF-8", "uk"},
		{"ja_JP.UTF-8", "ja"},
		{"zh_CN.UTF-8", "zh"},
		{"zh-CN", "zh"},
		{"zh-Hans-CN", "zh"},
		{"fa_IR.UTF-8", "fa"},
		{"fa-IR", "fa"},
	}
	for _, tc := range normCases {
		if got := Normalize(tc.raw); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	makeEnv := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	// 1. --lang beats PENGUINS_LAB_LANG, LC_ALL, and LANG
	if got := Resolve("fa_IR", makeEnv(map[string]string{
		EnvLang:  "de",
		"LC_ALL": "fr_FR.UTF-8",
		"LANG":   "it_IT.UTF-8",
	})); got != "fa" {
		t.Errorf("Resolve(--lang=fa_IR) = %q, want fa", got)
	}

	// 2. PENGUINS_LAB_LANG beats LC_ALL and LANG
	if got := Resolve("", makeEnv(map[string]string{
		EnvLang:  "zh_CN.UTF-8",
		"LC_ALL": "fr_FR.UTF-8",
		"LANG":   "it_IT.UTF-8",
	})); got != "zh" {
		t.Errorf("Resolve(PENGUINS_LAB_LANG=zh_CN.UTF-8) = %q, want zh", got)
	}

	// 3. LC_ALL beats LANG
	if got := Resolve("", makeEnv(map[string]string{
		"LC_ALL": "pt_BR.UTF-8",
		"LANG":   "it_IT.UTF-8",
	})); got != "pt" {
		t.Errorf("Resolve(LC_ALL=pt_BR.UTF-8) = %q, want pt", got)
	}

	// 4. LC_ALL=C forces English even when LANG is non-English
	if got := Resolve("", makeEnv(map[string]string{
		"LC_ALL": "C",
		"LANG":   "ja_JP.UTF-8",
	})); got != "en" {
		t.Errorf("Resolve(LC_ALL=C, LANG=ja_JP.UTF-8) = %q, want en", got)
	}

	// 5. LANG used when --lang, PENGUINS_LAB_LANG, and LC_ALL are unset
	if got := Resolve("", makeEnv(map[string]string{
		"LANG": "uk_UA.UTF-8",
	})); got != "uk" {
		t.Errorf("Resolve(LANG=uk_UA.UTF-8) = %q, want uk", got)
	}

	// 6. Fallback to en when all empty
	if got := Resolve("", makeEnv(nil)); got != "en" {
		t.Errorf("Resolve(empty) = %q, want en", got)
	}
}

func TestFallbackAndPlaceholderFormatting(t *testing.T) {
	t.Cleanup(func() { SetLocale(DefaultLocale) })

	// Single-pass replacement must not re-expand placeholder syntax inside parameter values.
	got := Format("Hello {a} and {b}", "a", "{b}", "b", "world")
	if got != "Hello {b} and world" {
		t.Errorf("Format single-pass = %q, want %q", got, "Hello {b} and world")
	}

	// Unknown locale falls back cleanly to en.json
	cat := Catalog("unknown_XX")
	if cat["web.sidebar.datacenter"] != "Datacenter" {
		t.Errorf("Catalog(unknown_XX) fallback failed, got %q", cat["web.sidebar.datacenter"])
	}

	// Missing key returns key name itself
	if tr := Translate("de", "nonexistent.test.key"); tr != "nonexistent.test.key" {
		t.Errorf("Translate(missing key) = %q, want key literal", tr)
	}
}
