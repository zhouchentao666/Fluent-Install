package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// --- Common result writers ---
func (ctx *unlockContext) writeSteamToolsResult(depotKeys map[string]string, manifestFiles []string, sourceName string) UnlockResult {
	return ctx.writeSteamToolsResultWithManifestMap(depotKeys, nil, sourceName)
}

// manifestLine formats a setManifestid line according to the fixed-version
// setting: active (uncommented) when "fixed", commented-out when "auto".
func manifestLine(depotID, manifestID string, fixed bool) string {
	if fixed {
		return fmt.Sprintf("setManifestid(%s, \"%s\")", depotID, manifestID)
	}
	return fmt.Sprintf("--setManifestid(%s, \"%s\")", depotID, manifestID)
}

func (ctx *unlockContext) writeSteamToolsResultWithManifestMap(depotKeys map[string]string, depotManifestMap map[string]string, sourceName string) UnlockResult {
	appid := ctx.req.AppID

	// Check cancellation before writing
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if len(depotKeys) == 0 {
		return UnlockResult{Success: false, Message: sourceName + " 未解析到有效 depot 密钥"}
	}

	// Check cancellation before file operations
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if ctx.unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(ctx.steamPath, []string{appid}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		if err := mergeDepotKeysToConfigVDF(ctx.steamPath, depotKeys); err != nil {
			return UnlockResult{Success: false, Message: "合并 depot key 失败: " + err.Error()}
		}
		return UnlockResult{Success: true, Message: sourceName + " 已添加到 GreenLuma"}
	}

	luaDir := stLuaDir(ctx.steamPath, ctx.unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, appid+".lua")

	lines := []string{fmt.Sprintf("addappid(%s)", appid)}
	var depotIDs []string
	for id := range depotKeys {
		depotIDs = append(depotIDs, id)
	}
	sort.Strings(depotIDs)
	for _, id := range depotIDs {
		lines = append(lines, fmt.Sprintf("addappid(%s, 1, \"%s\")", id, depotKeys[id]))
	}

	var manifestLines []string
	if depotManifestMap != nil {
		stFixed := ctx.a.config.Get().StFixed
		for _, id := range depotIDs {
			if mid, ok := depotManifestMap[id]; ok && mid != "" {
				manifestLines = append(manifestLines, manifestLine(id, mid, stFixed))
			}
		}
	}

	content := strings.Join(lines, "\n") + "\n"
	if len(manifestLines) > 0 {
		content += "\n-- Manifests\n" + strings.Join(manifestLines, "\n") + "\n"
	}

	// Final cancellation check before writing lua file
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	if ctx.req.AddAllDLC {
		_ = ctx.addFreeDLCsToLua(appid, luaPath)
	}

	return UnlockResult{Success: true, Message: fmt.Sprintf("%s 已生成 %s.lua（%d 个 depot）", sourceName, appid, len(depotKeys))}
}
