//go:build windows

package i18n

import (
	"os"
	"strings"
	"syscall"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetUserDefaultUILg = kernel32.NewProc("GetUserDefaultUILanguage")
)

func detectSystemLang() Lang {
	// Respect standard POSIX locale env vars first (e.g. Git Bash / WSL / CI)
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			if strings.Contains(strings.ToLower(v), "zh") {
				return LangZH
			}
			return LangEN
		}
	}
	if err := procGetUserDefaultUILg.Find(); err == nil {
		r1, _, _ := procGetUserDefaultUILg.Call()
		primaryLangID := r1 & 0x3FF
		// LANG_CHINESE = 0x04 (covers zh-CN, zh-TW, zh-HK, zh-SG)
		if primaryLangID == 0x04 {
			return LangZH
		}
	}
	return LangEN
}
