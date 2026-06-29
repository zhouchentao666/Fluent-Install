package main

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

	depotManifestMap, err := ctx.getDepotsAndManifests(appid)
	if err != nil {
		ctx.logf("GMRC getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取 depot 信息失败"}
	}
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未找到该 AppID 的 depot 信息"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("GMRC sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取密钥失败"}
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

	successCount := 0
	for depotID, manifestID := range depotManifestMap {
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

	if successCount == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未能下载任何 manifest"}
	}

	return ctx.writeSteamToolsResultWithManifestMap(validDepots, depotManifestMap, "GMRC")
}