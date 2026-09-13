package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// downloadManifestsFromTemplate downloads .manifest files for each depot using a
// caller-supplied URL builder. It mirrors the GMRC flow and is shared by the
// custom manifest sources (e.g. 苏大妈 / 20770407.xyz), which follow the "manifest code
// resolver" shape. The urlBuilder receives (depotID, manifestID/gid) and must
// return the full download URL.
//
// NOTE: the download host is guessed from the listener lua endpoint and may need
// adjustment once tested against the real service.
func (ctx *unlockContext) downloadManifestsFromTemplate(depotManifestMap map[string]string, urlBuilder func(depotID, manifestID string) string, sourceName string) UnlockResult {
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: sourceName + " 未找到该 AppID 的 depot 信息"}
	}

	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	depotcachePaths := []string{
		filepath.Join(ctx.steamPath, "config", "depotcache"),
		filepath.Join(ctx.steamPath, "depotcache"),
	}
	for _, p := range depotcachePaths {
		_ = os.MkdirAll(p, 0755)
	}

	successCount := 0
	for depotID, manifestID := range depotManifestMap {
		if ctx.isCancelled() {
			return UnlockResult{Success: false, Message: "已取消"}
		}
		if manifestID == "" {
			continue
		}
		url := urlBuilder(depotID, manifestID)
		ctx.logf("%s downloading %s", sourceName, url)
		resp, err := ctx.client.Get(url)
		if err != nil {
			ctx.logf("%s manifest %s download error: %v", sourceName, manifestID, err)
			continue
		}
		content, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			ctx.logf("%s manifest %s status %d", sourceName, manifestID, resp.StatusCode)
			continue
		}
		filename := fmt.Sprintf("%s_%s.manifest", depotID, manifestID)
		for _, p := range depotcachePaths {
			_ = os.WriteFile(filepath.Join(p, filename), content, 0644)
		}
		successCount++
		ctx.logf("%s downloaded %s", sourceName, filename)
	}

	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}
	if successCount == 0 {
		return UnlockResult{Success: false, Message: sourceName + " 未能下载任何 manifest"}
	}

	if ctx.manifestOnly {
		return UnlockResult{Success: true, Message: fmt.Sprintf("%s 已下载 %d 个 manifest 文件", sourceName, successCount)}
	}

	// Full unlock path: also resolve depot keys from the cached Sudama database.
	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		return UnlockResult{Success: false, Message: sourceName + " 获取密钥失败"}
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
		return UnlockResult{Success: false, Message: sourceName + " 未找到有效的 depot 密钥"}
	}
	return ctx.writeSteamToolsResultWithManifestMap(validDepots, depotManifestMap, sourceName)
}

// --- 苏大妈 (20770407.xyz) ---
// Mirrors the listener lua fetch_manifest_code_ex(app_id, depot_id, gid):
//   https://20770407.xyz/manifest/<depot_id>/<gid>
func (ctx *unlockContext) unlock20770407() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame 苏大妈 appid=%s", appid)

	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	depotManifestMap, err := ctx.getDepotsAndManifests(appid)
	if err != nil {
		ctx.logf("苏大妈 getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "苏大妈 获取 depot 信息失败"}
	}

	return ctx.downloadManifestsFromTemplate(depotManifestMap, func(depotID, manifestID string) string {
		return fmt.Sprintf("https://20770407.xyz/manifest/%s/%s", depotID, manifestID)
	}, "苏大妈")
}
