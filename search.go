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
		// Use auto language detection for game name
		name := a.FetchGameNameAuto(query)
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
	// Get app language for search
	appLang := resolveLanguage(a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	encoded := url.QueryEscape(gameName)
	reqURL := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&supportedlang=%s&ndl=1", encoded, steamLang)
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

// GetFeaturedGames fetches featured games from Steam's featured categories API.
// Returns games from top_sellers, new_releases, and specials sections.
func (a *App) GetFeaturedGames() []SearchResult {
	client := a.games.newHTTPClient()
	seen := make(map[string]struct{})
	var results []SearchResult

	// Get app language and convert to Steam API language
	appLang := resolveLanguage(a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	// Determine country code based on language
	cc := "us"
	switch appLang {
	case "zh_CN":
		cc = "cn"
	case "zh_TW":
		cc = "tw"
	}

	// Try multiple regions for better coverage
	regions := []struct {
		cc string
		l  string
	}{
		{cc, steamLang},
		{"us", "english"},
	}

	for _, region := range regions {
		reqURL := fmt.Sprintf("https://store.steampowered.com/api/featuredcategories?cc=%s&l=%s", region.cc, region.l)
		req, err := http.NewRequest("GET", reqURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

		resp, err := client.Do(req)
		if err != nil {
			a.games.logf("Steam featured categories error for region %s: %v", region.cc, err)
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			continue
		}

		var data struct {
			TopSellers struct {
				Items []struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"items"`
			} `json:"top_sellers"`
			NewReleases struct {
				Items []struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"new_releases"`
			} `json:"new_releases"`
			Specials struct {
				Items []struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"items"`
			} `json:"specials"`
		}

		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			a.games.logf("Steam featured categories decode error: %v", err)
			continue
		}

		// Add games from all sections
		sections := [][]struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		}{
			data.TopSellers.Items,
			data.NewReleases.Items,
			data.Specials.Items,
		}

		for _, section := range sections {
			for _, item := range section {
				if item.ID == 0 || item.Name == "" {
					continue
				}
				appid := strconv.Itoa(item.ID)
				if _, ok := seen[appid]; ok {
					continue
				}
				seen[appid] = struct{}{}
				results = append(results, SearchResult{
					AppID:       appid,
					Name:        strings.TrimSpace(item.Name),
					HeaderImage: headerImageURL(appid),
				})
			}
		}

		// If we got results from this region, use them
		if len(results) > 0 {
			a.games.logf("从 Steam %s 区获取到 %d 个热门推荐游戏", region.cc, len(results))
			break
		}
	}

	return results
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
