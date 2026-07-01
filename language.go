package main

import (
	"strings"
	"syscall"
	"unsafe"
)

var procGetUserDefaultLocaleName = kernel32.NewProc("GetUserDefaultLocaleName")

// getSystemLanguage returns the detected Windows user language in our config format.
// It maps Chinese variants to zh_CN/zh_TW and everything else to en_US.
func getSystemLanguage() string {
	name, err := getUserDefaultLocaleName()
	if err != nil {
		return "en_US"
	}
	name = strings.ToLower(name)
	switch {
	case strings.HasPrefix(name, "zh-hans"), strings.HasPrefix(name, "zh-cn"), strings.HasPrefix(name, "zh-sg"):
		return "zh_CN"
	case strings.HasPrefix(name, "zh-hant"), strings.HasPrefix(name, "zh-tw"), strings.HasPrefix(name, "zh-hk"), strings.HasPrefix(name, "zh-mo"):
		return "zh_TW"
	case strings.HasPrefix(name, "zh"):
		return "zh_CN"
	default:
		return "en_US"
	}
}

// resolveLanguage returns the effective language code.
// When config is "system" it falls back to the detected Windows user language.
func resolveLanguage(lang string) string {
	switch lang {
	case "zh_CN", "en_US", "zh_TW":
		return lang
	case "system", "":
		return getSystemLanguage()
	default:
		return getSystemLanguage()
	}
}

// getUserDefaultLocaleName wraps the Windows GetUserDefaultLocaleName API.
func getUserDefaultLocaleName() (string, error) {
	buf := make([]uint16, 85)
	ret, _, err := procGetUserDefaultLocaleName.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if ret == 0 {
		return "", err
	}
	return syscall.UTF16ToString(buf), nil
}
