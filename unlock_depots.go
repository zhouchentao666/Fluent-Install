package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	maxRetries  = 2
	retryDelay  = 2 * time.Second
	httpTimeout = 20 * time.Second
)

// getDepotsAndManifests queries CaiGames, SteamCMD, and Steam Official API for depot/manifest mappings.
// Implements the same retry logic as the Python version for better reliability.
func (ctx *unlockContext) getDepotsAndManifests(appid string) (map[string]string, error) {
	result := make(map[string]string)

	ctx.logf("正在获取 AppID %s 的Depot信息...", appid)

	if ctx.isCancelled() {
		return nil, fmt.Errorf("已取消")
	}

	// Try CaiGames API first with retry.
	depots := ctx.fetchDepotsWithRetry("CaiGames源", appid, ctx.fetchDepotsFromCaiGames)
	if ctx.isCancelled() {
		return nil, fmt.Errorf("已取消")
	}
	if len(depots) > 0 {
		ctx.logf("从 CaiGames源 成功获取到 %d 个Depot", len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	// Fallback to SteamCMD API with retry.
	depots = ctx.fetchDepotsWithRetry("SteamCMD API", appid, ctx.fetchDepotsFromSteamCMD)
	if ctx.isCancelled() {
		return nil, fmt.Errorf("已取消")
	}
	if len(depots) > 0 {
		ctx.logf("从 SteamCMD API 成功获取到 %d 个Depot", len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	// Final fallback to Steam Official API.
	depots = ctx.fetchDepotsFromSteamOfficial(appid)
	if ctx.isCancelled() {
		return nil, fmt.Errorf("已取消")
	}
	if len(depots) > 0 {
		ctx.logf("从 Steam 官方 API 成功获取到 %d 个Depot", len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	ctx.logf("未找到 AppID %s 的Depot信息（已尝试所有数据源）", appid)
	return result, nil
}

// fetchDepotsWithRetry wraps a depot fetch function with retry logic.
func (ctx *unlockContext) fetchDepotsWithRetry(sourceName, appid string, fetchFunc func(string) ([]depotInfo, error)) []depotInfo {
	ctx.logf("尝试从 %s 获取 AppID %s 的Depot...", sourceName, appid)

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if ctx.isCancelled() {
			return nil
		}
		depots, err := fetchFunc(appid)
		if err == nil && len(depots) > 0 {
			return depots
		}

		if ctx.isCancelled() {
			return nil
		}

		if err != nil {
			ctx.logf("HTTP请求异常: %v - `%s` (尝试 %d/%d)", err, sourceName, attempt, maxRetries)
		} else if len(depots) == 0 {
			ctx.logf("%s 返回空结果 (尝试 %d/%d)", sourceName, attempt, maxRetries)
		}

		if attempt < maxRetries {
			select {
			case <-ctx.ctx.Done():
				return nil
			case <-time.After(retryDelay):
			}
		}
	}

	return nil
}

type depotInfo struct {
	DepotID    string
	ManifestID string
}

func (ctx *unlockContext) fetchDepotsFromCaiGames(appid string) ([]depotInfo, error) {
	req, err := http.NewRequest("GET", "https://api.9178666.xyz/cmd/"+appid, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Client-Auth", "CaiGames")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := ctx.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data struct {
		Data map[string]struct {
			Depots map[string]json.RawMessage `json:"depots"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}

	var out []depotInfo
	for id, rawDepot := range info.Depots {
		if !isDigits(id) {
			continue
		}
		var depot struct {
			Manifests map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(rawDepot, &depot); err != nil {
			continue
		}
		for branch, manifest := range depot.Manifests {
			if branch == "public" || manifest.Gid != "" {
				out = append(out, depotInfo{DepotID: id, ManifestID: manifest.Gid})
				break
			}
		}
	}
	return out, nil
}

func (ctx *unlockContext) fetchDepotsFromSteamCMD(appid string) ([]depotInfo, error) {
	resp, err := ctx.client.Get("https://api.steamcmd.net/v1/info/" + appid)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var data struct {
		Data map[string]struct {
			Depots map[string]json.RawMessage `json:"depots"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}

	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}
	var out []depotInfo
	for id, rawDepot := range info.Depots {
		if !isDigits(id) {
			continue
		}
		var depot struct {
			Manifests map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(rawDepot, &depot); err != nil {
			continue
		}
		for branch, manifest := range depot.Manifests {
			if branch == "public" || manifest.Gid != "" {
				out = append(out, depotInfo{DepotID: id, ManifestID: manifest.Gid})
				break
			}
		}
	}
	return out, nil
}

// fetchDepotsFromSteamOfficial queries Steam's official appdetails API as a final fallback.
func (ctx *unlockContext) fetchDepotsFromSteamOfficial(appid string) []depotInfo {
	ctx.logf("尝试从 Steam 官方 API 获取 AppID %s 的Depot...", appid)

	if ctx.isCancelled() {
		return nil
	}

	// Get app language for API request
	appLang := resolveLanguage(ctx.a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	apiVariants := []string{
		fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s&l=%s", appid, steamLang),
		"https://store.steampowered.com/api/appdetails?appids=" + appid + "&l=english",
		"https://store.steampowered.com/api/appdetails?appids=" + appid,
	}

	for _, apiURL := range apiVariants {
		if ctx.isCancelled() {
			return nil
		}
		req, err := http.NewRequest("GET", apiURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

		resp, err := ctx.client.Do(req)
		if err != nil {
			ctx.logf("Steam 官方 API 请求失败 (%s): %v", apiURL, err)
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			continue
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			continue
		}

		var data map[string]struct {
			Success bool `json:"success"`
			Data    struct {
				Depots map[string]json.RawMessage `json:"depots"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &data); err != nil {
			continue
		}

		appData, ok := data[appid]
		if !ok || !appData.Success {
			continue
		}

		var out []depotInfo
		for id, rawDepot := range appData.Data.Depots {
			if !isDigits(id) {
				continue
			}
			var depot struct {
				Manifests map[string]struct {
					Gid string `json:"gid"`
				} `json:"manifests"`
			}
			if err := json.Unmarshal(rawDepot, &depot); err != nil {
				continue
			}
			for branch, manifest := range depot.Manifests {
				if branch == "public" || manifest.Gid != "" {
					out = append(out, depotInfo{DepotID: id, ManifestID: manifest.Gid})
					break
				}
			}
		}

		if len(out) > 0 {
			return out
		}
	}

	return nil
}
