package app

// 本地 appcache/appinfo.vdf 解析（V40 / V41 二进制格式）。
//
// 成就页与主页都只需要游戏名；直接从 Steam 本地 appinfo.vdf 读取可以完全
// 避开逐个 AppID 请求在线 API 的漫长等待，思路与 Fluent-Steam-Lua 的
// Services/AppInfoVdf.cs 一致。解析结果按文件路径 + mtime + size 缓存，
// appinfo.vdf 更新后自动失效。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	appInfoMagicV40 = 0x07564428
	appInfoMagicV41 = 0x07564429
	appInfoMetaSize = 60
)

// appInfoName holds the English and Simplified Chinese names of one AppID.
type appInfoName struct {
	English string
	Chinese string
}

// appInfoCache caches the parsed appinfo.vdf name table across calls.
type appInfoCache struct {
	mu      sync.Mutex
	path    string
	modTime time.Time
	size    int64
	loaded  bool
	names   map[uint32]appInfoName
}

// warmLocalAppNames parses appinfo.vdf once in the background so opening the
// home / achievement pages does not pay the parse cost on the UI call.
func (gb *gameBackend) warmLocalAppNames() {
	_ = gb.localAppNames()
}

// localAppNames returns the cached AppID -> localized names table, parsing
// appinfo.vdf on first use and whenever the file changes.
func (gb *gameBackend) localAppNames() map[uint32]appInfoName {
	steamPath := gb.getSteamPath()
	if steamPath == "" {
		return nil
	}
	path := filepath.Join(steamPath, "appcache", "appinfo.vdf")
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}

	gb.appInfo.mu.Lock()
	defer gb.appInfo.mu.Unlock()

	if gb.appInfo.loaded && gb.appInfo.path == path &&
		gb.appInfo.size == info.Size() && gb.appInfo.modTime.Equal(info.ModTime()) {
		return gb.appInfo.names
	}

	names, err := parseSteamAppInfo(path)
	if err != nil {
		names = nil
	}
	gb.appInfo.path = path
	gb.appInfo.modTime = info.ModTime()
	gb.appInfo.size = info.Size()
	gb.appInfo.loaded = true
	gb.appInfo.names = names
	return names
}

// localAppNameForLang returns the locally cached name for an AppID using the
// requested Steam language (schinese/tchinese -> Chinese name when available).
func (gb *gameBackend) localAppNameForLang(appid string, steamLang string) string {
	names := gb.localAppNames()
	if len(names) == 0 {
		return ""
	}
	id, err := parseAppIDUint(appid)
	if err != nil {
		return ""
	}
	entry, ok := names[id]
	if !ok {
		return ""
	}
	if steamLang == "schinese" || steamLang == "tchinese" {
		if entry.Chinese != "" {
			return entry.Chinese
		}
	}
	if entry.English != "" {
		return entry.English
	}
	return entry.Chinese
}

// localAppNameForUI follows the UI language preference, preferring the official
// Chinese name for Chinese UIs even when an older English cache entry exists.
func (gb *gameBackend) localAppNameForUI(appid string) string {
	names := gb.localAppNames()
	if len(names) == 0 {
		return ""
	}
	id, err := parseAppIDUint(appid)
	if err != nil {
		return ""
	}
	entry, ok := names[id]
	if !ok {
		return ""
	}
	if strings.HasPrefix(resolveLanguage(gb.config.Get().Language), "zh") && entry.Chinese != "" {
		return entry.Chinese
	}
	if entry.English != "" {
		return entry.English
	}
	return entry.Chinese
}

// parseAppIDUint converts a numeric AppID string to uint32.
func parseAppIDUint(appid string) (uint32, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(appid), 10, 32)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("invalid appid")
	}
	return uint32(id), nil
}

// parseSteamAppInfo parses appcache/appinfo.vdf into an AppID -> names map.
func parseSteamAppInfo(path string) (map[uint32]appInfoName, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 16 {
		return nil, fmt.Errorf("appinfo: file too small")
	}

	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != appInfoMagicV40 && magic != appInfoMagicV41 {
		return nil, fmt.Errorf("appinfo: unknown magic 0x%08x", magic)
	}

	var keys []string
	if magic == appInfoMagicV41 {
		tableOffset := int64(binary.LittleEndian.Uint64(data[8:16]))
		keys = parseAppInfoStringTable(data, tableOffset)
	}

	names := make(map[uint32]appInfoName)
	pos := 16
	for pos+8 <= len(data) {
		appid := binary.LittleEndian.Uint32(data[pos:])
		pos += 4
		if appid == 0 {
			break
		}
		size := int(binary.LittleEndian.Uint32(data[pos:]))
		pos += 4
		if size < appInfoMetaSize || pos+size > len(data) {
			break
		}
		entryEnd := pos + size
		pos += appInfoMetaSize
		if pos >= entryEnd {
			pos = entryEnd
			continue
		}

		entry, ok := parseAppInfoPayload(data[pos:entryEnd], keys)
		if ok {
			names[appid] = entry
		}
		pos = entryEnd
	}
	return names, nil
}

// parseAppInfoStringTable reads the V41 key string table located at offset.
func parseAppInfoStringTable(data []byte, offset int64) []string {
	if offset <= 0 || offset+4 > int64(len(data)) {
		return nil
	}
	r := &kvReader{data: data, pos: int(offset)}
	count, err := r.u32()
	if err != nil {
		return nil
	}
	keys := make([]string, 0, count)
	for i := uint32(0); i < count && r.pos < len(r.data); i++ {
		value, err := r.cstring()
		if err != nil {
			break
		}
		keys = append(keys, value)
	}
	return keys
}

// parseAppInfoPayload parses one appinfo entry and extracts the English and
// Simplified Chinese display names.
func parseAppInfoPayload(payload []byte, keys []string) (appInfoName, bool) {
	r := &kvReader{data: payload, keys: keys}
	root, err := parseKVNode(r, 0)
	if err != nil || root == nil {
		return appInfoName{}, false
	}

	var english, chinese string
	for _, child := range root.Children {
		if child.Type != kvNone {
			continue
		}
		switch {
		case strings.EqualFold(child.Name, "common"):
			if name := child.child("name").strValue(); name != "" && english == "" {
				english = name
			}
		case strings.EqualFold(child.Name, "localization"):
			if localization := child.child("english"); localization != nil {
				if name := localization.child("name").strValue(); name != "" {
					english = name
				}
			}
			zh := child.child("schinese")
			if zh == nil {
				zh = child.child("tchinese")
			}
			if zh != nil {
				if name := zh.child("name").strValue(); name != "" {
					chinese = name
				}
			}
		}
	}

	if english == "" && chinese == "" {
		return appInfoName{}, false
	}
	return appInfoName{English: english, Chinese: chinese}, true
}
