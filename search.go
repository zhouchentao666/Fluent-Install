package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// SearchResult represents a single game returned by the search API.
type SearchResult struct {
	AppID       string `json:"appid"`
	Name        string `json:"name"`
	HeaderImage string `json:"header_image"`
}

// UnlockerStatus reports the current unlocker / Steam environment.
type UnlockerStatus struct {
	SteamPath     string `json:"steam_path"`
	UnlockerType  string `json:"unlocker_type"`
	ForceUnlocker string `json:"force_unlocker"`
}

// GetUnlockerStatus returns the detected Steam path and unlocker for diagnostics.
func (a *App) GetUnlockerStatus() UnlockerStatus {
	steamPath := a.games.getSteamPath()
	return UnlockerStatus{
		SteamPath:     steamPath,
		UnlockerType:  a.games.detectUnlockerType(steamPath),
		ForceUnlocker: a.games.getForceUnlockerType(),
	}
}

// SearchGames searches Steam Store and Xiaoheihe for games matching the query.
// If the query is numeric, it is treated as an AppID and a single result is returned.
func (a *App) SearchGames(query string) []SearchResult {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}

	if isDigits(query) {
		name := a.FetchGameName(query, "schinese")
		if name == "" || strings.HasPrefix(name, "AppID ") {
			name = a.FetchGameName(query, "english")
		}
		return []SearchResult{{
			AppID:       query,
			Name:        name,
			HeaderImage: headerImageURL(query),
		}}
	}

	client := a.games.newHTTPClient()
	seen := make(map[string]struct{})
	var results []SearchResult

	// 1. 小黑盒搜索（国内快，优先）
	if xhhResults := a.searchXiaoheihe(client, query); xhhResults != nil {
		for _, r := range xhhResults {
			if _, ok := seen[r.AppID]; !ok {
				seen[r.AppID] = struct{}{}
				results = append(results, r)
			}
		}
	}

	// 2. CaiGames 在线 API 保底
	if len(results) == 0 {
		if caiResults := a.searchCaiGames(client, query); caiResults != nil {
			for _, r := range caiResults {
				if _, ok := seen[r.AppID]; !ok {
					seen[r.AppID] = struct{}{}
					results = append(results, r)
				}
			}
		}
	}

	// 3. 最后保底：Steam 商店 HTML 搜索
	if len(results) == 0 {
		if steamResults := a.searchSteamStore(client, query); steamResults != nil {
			for _, r := range steamResults {
				if _, ok := seen[r.AppID]; !ok {
					seen[r.AppID] = struct{}{}
					results = append(results, r)
				}
			}
		}
	}

	return results
}

func headerImageURL(appid string) string {
	return fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid)
}

func (a *App) searchSteamStore(client *http.Client, gameName string) []SearchResult {
	encoded := url.QueryEscape(gameName)
	reqURL := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&supportedlang=schinese&ndl=1", encoded)
	req, err := http.NewRequest("GET", reqURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("Steam store search error: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	pattern := regexp.MustCompile(`data-ds-appid="(\d+)"[^>]*>.*?<span class="title">(.*?)</span>`)
	var results []SearchResult
	seen := make(map[string]struct{})
	for _, m := range pattern.FindAllSubmatch(body, -1) {
		appid := string(m[1])
		if _, ok := seen[appid]; ok {
			continue
		}
		seen[appid] = struct{}{}
		name := stripHTML(string(m[2]))
		if name != "" {
			results = append(results, SearchResult{
				AppID:       appid,
				Name:        name,
				HeaderImage: headerImageURL(appid),
			})
		}
	}
	return results
}

func (a *App) searchXiaoheihe(client *http.Client, gameName string) []SearchResult {
	reqURL := "https://api.xiaoheihe.cn/game/search/"
	req, err := http.NewRequest("GET", reqURL, nil)
	if err != nil {
		return nil
	}
	q := req.URL.Query()
	q.Set("q", gameName)
	q.Set("limit", "20")
	q.Set("offset", "0")
	req.URL.RawQuery = q.Encode()
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("Xiaoheihe search error: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data struct {
		Status string `json:"status"`
		Result struct {
			Games []struct {
				Appid int    `json:"appid"`
				Name  string `json:"name"`
			} `json:"games"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil
	}
	if data.Status != "ok" {
		return nil
	}

	var results []SearchResult
	for _, g := range data.Result.Games {
		if g.Appid == 0 || g.Name == "" {
			continue
		}
		appid := strconv.Itoa(g.Appid)
		results = append(results, SearchResult{
			AppID:       appid,
			Name:        strings.TrimSpace(g.Name),
			HeaderImage: headerImageURL(appid),
		})
	}
	return results
}

func stripHTML(s string) string {
	r := regexp.MustCompile(`<[^>]+>`)
	return strings.TrimSpace(r.ReplaceAllString(s, ""))
}

func (a *App) searchCaiGames(client *http.Client, gameName string) []SearchResult {
	req, err := http.NewRequest("GET", "https://api.9178666.xyz/search", nil)
	if err != nil {
		return nil
	}
	q := req.URL.Query()
	q.Set("term", gameName)
	req.URL.RawQuery = q.Encode()
	req.Header.Set("X-Client-Auth", "CaiGames")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		a.games.logf("CaiGames search error: %v", err)
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data struct {
		Status string `json:"status"`
		Data   []struct {
			Appid string `json:"appid"`
			Name  string `json:"name"`
			Image string `json:"image"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		a.games.logf("CaiGames search decode error: %v", err)
		return nil
	}
	if data.Status != "ok" && len(data.Data) == 0 {
		return nil
	}

	var results []SearchResult
	seen := make(map[string]struct{})
	for _, item := range data.Data {
		if item.Appid == "" || item.Name == "" {
			continue
		}
		if _, ok := seen[item.Appid]; ok {
			continue
		}
		seen[item.Appid] = struct{}{}
		image := item.Image
		if image == "" {
			image = headerImageURL(item.Appid)
		}
		results = append(results, SearchResult{
			AppID:       item.Appid,
			Name:        strings.TrimSpace(item.Name),
			HeaderImage: image,
		})
	}
	return results
}
