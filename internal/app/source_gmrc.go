package app

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// --- GMRC ---
func (ctx *unlockContext) unlockGMRC() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame gmrc appid=%s", appid)

	// Check cancellation before starting
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	depotManifestMap, err := ctx.getDepotsAndManifests(appid)
	if err != nil {
		ctx.logf("GMRC getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取 depot 信息失败"}
	}
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未找到该 AppID 的 depot 信息"}
	}

	// Check cancellation after network request
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("GMRC sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取密钥失败"}
	}

	// Check cancellation after fetching keys
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	validDepots := make(map[string]string)
	for depotID, manifestID := range depotManifestMap {
		if manifestID == "" {
			continue
		}
		if key, ok := sudamaKeys[depotID]; ok && strings.TrimSpace(key) != "" {
			validDepots[depotID] = strings.TrimSpace(key)
		}
	}
	if len(validDepots) == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未找到有效的 depot 密钥"}
	}

	depotcachePaths := []string{
		filepath.Join(ctx.steamPath, "config", "depotcache"),
		filepath.Join(ctx.steamPath, "depotcache"),
	}
	for _, p := range depotcachePaths {
		_ = os.MkdirAll(p, 0755)
	}

	// Check cancellation before downloading manifests
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	successCount := 0
	for depotID, manifestID := range depotManifestMap {
		// Check cancellation during loop
		if ctx.isCancelled() {
			return UnlockResult{Success: false, Message: "已取消"}
		}

		if manifestID == "" {
			continue
		}
		url := fmt.Sprintf("http://gmrc.wudrm.com/manifest/%s", manifestID)
		resp, err := ctx.client.Get(url)
		if err != nil {
			ctx.logf("GMRC manifest %s download error: %v", manifestID, err)
			continue
		}
		content, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			ctx.logf("GMRC manifest %s status %d", manifestID, resp.StatusCode)
			continue
		}

		filename := fmt.Sprintf("%s_%s.manifest", depotID, manifestID)
		for _, p := range depotcachePaths {
			_ = os.WriteFile(filepath.Join(p, filename), content, 0644)
		}
		successCount++
		ctx.logf("GMRC downloaded %s", filename)
	}

	// Check cancellation before writing result
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if successCount == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未能下载任何 manifest"}
	}

	if ctx.manifestOnly {
		return UnlockResult{Success: true, Message: fmt.Sprintf("GMRC 已下载 %d 个 manifest 文件", successCount)}
	}

	return ctx.writeSteamToolsResultWithManifestMap(validDepots, depotManifestMap, "GMRC")
}
