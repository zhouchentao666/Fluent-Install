package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// unlockSudama uses the Sudama depot key database to build an unlock config.
func (ctx *unlockContext) unlockSudama() UnlockResult {
	req := ctx.req
	ctx.logf("UnlockGame sudama appid=%s unlocker=%s", req.AppID, ctx.unlockerType)

	// Check cancellation before starting
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	depotManifestMap, err := ctx.getDepotsAndManifests(req.AppID)
	if err != nil {
		ctx.logf("UnlockGame getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "获取 depot 信息失败: " + err.Error()}
	}

	// Check cancellation after network request
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	ctx.logf("UnlockGame depots=%d", len(depotManifestMap))
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "未找到该 AppID 的 depot 信息"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("UnlockGame sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "获取 Sudama 密钥失败: " + err.Error()}
	}

	// Check cancellation after fetching keys
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	ctx.logf("UnlockGame sudama keys=%d", len(sudamaKeys))
	if len(sudamaKeys) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 密钥库为空"}
	}

	validDepots := make(map[string]string)
	for depotID := range depotManifestMap {
		if key, ok := sudamaKeys[depotID]; ok && strings.TrimSpace(key) != "" {
			validDepots[depotID] = strings.TrimSpace(key)
		}
	}
	ctx.logf("UnlockGame valid depots=%d", len(validDepots))
	if len(validDepots) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 中未找到该游戏有效的 depot 密钥"}
	}

	// Check cancellation before writing files
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if ctx.unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(ctx.steamPath, []string{req.AppID}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		if err := mergeDepotKeysToConfigVDF(ctx.steamPath, validDepots); err != nil {
			return UnlockResult{Success: false, Message: "合并 depot key 失败: " + err.Error()}
		}
		return UnlockResult{Success: true, Message: "已添加到 GreenLuma 并合并密钥"}
	}

	luaDir := stLuaDir(ctx.steamPath, ctx.unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, req.AppID+".lua")

	lines := []string{fmt.Sprintf("addappid(%s)", req.AppID)}
	var depotIDs []string
	for id := range validDepots {
		depotIDs = append(depotIDs, id)
	}
	sort.Strings(depotIDs)
	for _, id := range depotIDs {
		lines = append(lines, fmt.Sprintf("addappid(%s, 1, \"%s\")", id, validDepots[id]))
	}

	var manifestLines []string
	stFixed := ctx.a.config.Get().StFixed
	for _, id := range depotIDs {
		if manifestID, ok := depotManifestMap[id]; ok {
			manifestLines = append(manifestLines, manifestLine(id, manifestID, stFixed))
		}
	}

	content := strings.Join(lines, "\n") + "\n"
	if len(manifestLines) > 0 {
		content += "\n-- Manifests\n" + strings.Join(manifestLines, "\n") + "\n"
	}

	// Final cancellation check before writing the lua file
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	if req.AddAllDLC {
		_ = ctx.addFreeDLCsToLua(req.AppID, luaPath)
	}

	return UnlockResult{Success: true, Message: fmt.Sprintf("已生成 %s.lua（%d 个 depot）", req.AppID, len(validDepots))}
}

// manifestLine 生成固定版本清单行。stFixed 为 true 时锁定指定 manifest GID，
// 否则以注释形式保留（使用最新清单）。
func manifestLine(depotID, manifestID string, stFixed bool) string {
	if stFixed {
		return fmt.Sprintf("addappid(%s, 1, \"%s\")", depotID, manifestID)
	}
	return fmt.Sprintf("-- addappid(%s, 1, \"%s\")", depotID, manifestID)
}

// getCachedSudamaKeys downloads and caches the Sudama depot key database.
// Implements retry logic and logging matching the Python version.
func (ctx *unlockContext) getCachedSudamaKeys() (map[string]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cachePath := filepath.Join(cwd, "config", "sudama_cache.json")

	// Check if cache exists and is fresh (less than 24 hours old)
	if data, err := os.ReadFile(cachePath); err == nil {
		var cache struct {
			Timestamp float64                `json:"timestamp"`
			Data      map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(data, &cache); err == nil {
			cacheTime := time.Unix(int64(cache.Timestamp), 0)
			if time.Since(cacheTime) < 24*time.Hour {
				ctx.logf("使用本地缓存的密钥库 (上次更新: %s)", cacheTime.Format("2006-01-02 15:04:05"))
				return normalizeStringMap(cache.Data), nil
			}
			ctx.logf("本地密钥缓存已超过24小时，准备从服务器同步最新数据...")
		}
	}

	// Download with retry logic
	url := "https://api.993499094.xyz/depotkeys.json"
	maxRetries := 3
	retryDelay := 5 * time.Second

	for attempt := 1; attempt <= maxRetries; attempt++ {
		ctx.logf("正在从 Sudama API (`%s`) 下载全量密钥库... (尝试 %d/%d)", url, attempt, maxRetries)

		client := &http.Client{Timeout: 60 * time.Second}
		resp, err := client.Get(url)

		if err != nil {
			ctx.logf("第 %d 次下载 Sudama 数据失败: %s...", attempt, err.Error()[:min(200, len(err.Error()))])

			if attempt < maxRetries {
				ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
				time.Sleep(retryDelay)
				retryDelay *= 2 // Exponential backoff
			}
			continue
		}

		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			ctx.logf("第 %d 次下载 Sudama 数据失败: HTTP %d", attempt, resp.StatusCode)

			if attempt < maxRetries {
				ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
				time.Sleep(retryDelay)
				retryDelay *= 2
			}
			continue
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			ctx.logf("第 %d 次下载 Sudama 数据失败: %s...", attempt, err.Error()[:min(200, len(err.Error()))])

			if attempt < maxRetries {
				ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
				time.Sleep(retryDelay)
				retryDelay *= 2
			}
			continue
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(body, &raw); err != nil {
			ctx.logf("第 %d 次下载 Sudama 数据失败: JSON解析错误", attempt)

			if attempt < maxRetries {
				ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
				time.Sleep(retryDelay)
				retryDelay *= 2
			}
			continue
		}

		// Success - save to cache
		cacheData := struct {
			Timestamp float64                `json:"timestamp"`
			Data      map[string]interface{} `json:"data"`
		}{
			Timestamp: float64(time.Now().Unix()),
			Data:      raw,
		}
		if cached, err := json.Marshal(cacheData); err == nil {
			_ = os.MkdirAll(filepath.Dir(cachePath), 0755)
			_ = os.WriteFile(cachePath, cached, 0644)
		}

		ctx.logf("密钥库下载完成并缓存，共 %d 条数据。", len(raw))
		return normalizeStringMap(raw), nil
	}

	// All retries failed - try fallback
	ctx.logf("所有下载尝试失败，尝试使用本地缓存...")
	return fallbackSudamaCache(cachePath)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func fallbackSudamaCache(cachePath string) (map[string]string, error) {
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, err
	}
	var cache struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, err
	}
	return normalizeStringMap(cache.Data), nil
}

func normalizeStringMap(in map[string]interface{}) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string:
			out[k] = val
		case float64:
			out[k] = strconv.FormatInt(int64(val), 10)
		}
	}
	return out
}
