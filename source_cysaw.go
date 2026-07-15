package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
)

// --- Cysaw ---
func (ctx *unlockContext) unlockCysaw() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame cysaw appid=%s", appid)

	// Check cancellation before starting
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	payload := map[string]int{"appId": atoi(appid)}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", "https://cysaw.pw/proxy", bytes.NewReader(body))
	if err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://cysaw.pw")
	req.Header.Set("Referer", "https://cysaw.pw/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := ctx.client.Do(req)
	if err != nil {
		ctx.logf("Cysaw request error: %v", err)
		return UnlockResult{Success: false, Message: "Cysaw 请求失败"}
	}
	defer resp.Body.Close()

	// Check cancellation after network request
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if resp.StatusCode == http.StatusNotFound {
		return UnlockResult{Success: false, Message: "Cysaw 中未找到该 AppID"}
	}
	if resp.StatusCode != http.StatusOK {
		return UnlockResult{Success: false, Message: fmt.Sprintf("Cysaw 下载失败，状态码 %d", resp.StatusCode)}
	}

	zipData, err := io.ReadAll(resp.Body)
	if err != nil {
		return UnlockResult{Success: false, Message: "读取 Cysaw 响应失败"}
	}

	// Check cancellation before extraction
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	extractDir := filepath.Join(ctx.tempDir, "cysaw")
	if err := extractZip(zipData, extractDir); err != nil {
		ctx.logf("Cysaw extract error: %v", err)
		return UnlockResult{Success: false, Message: "解压 Cysaw 清单包失败"}
	}

	if err := ctx.convertSTFiles(extractDir); err != nil {
		ctx.logf("Cysaw .st conversion warning: %v", err)
	}

	manifestFiles := findFiles(extractDir, `.manifest$`)
	luaFiles := findFiles(extractDir, `.lua$`)
	depots := parseDepotsFromLuaFiles(luaFiles)

	ctx.logf("Cysaw appid=%s manifests=%d lua=%d depots=%d", appid, len(manifestFiles), len(luaFiles), len(depots))
	if len(depots) == 0 {
		return UnlockResult{Success: false, Message: "Cysaw 包中未解析到 depot 密钥"}
	}

	// Check cancellation before writing result
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if ctx.manifestOnly {
		count := ctx.copyManifestFilesToDepotcache(manifestFiles)
		if count == 0 {
			return UnlockResult{Success: false, Message: "Cysaw 包中未找到 manifest 文件"}
		}
		return UnlockResult{Success: true, Message: fmt.Sprintf("Cysaw 已下载 %d 个 manifest 文件", count)}
	}

	return ctx.writeSteamToolsResult(depots, manifestFiles, "Cysaw")
}
