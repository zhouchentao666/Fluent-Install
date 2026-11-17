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
	"sync"
	"time"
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
	return fmt.Sprintf("https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid)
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
				Appid     int    `json:"appid"`
				Name      string `json:"name"`
				HeadImage string `json:"head_image_616_353"`
				Image     string `json:"image"`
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
		image := strings.TrimSpace(g.HeadImage)
		if image == "" {
			image = strings.TrimSpace(g.Image)
		}
		if image == "" {
			image = headerImageURL(appid)
		}
		results = append(results, SearchResult{
			AppID:       appid,
			Name:        strings.TrimSpace(g.Name),
			HeaderImage: image,
		})
	}
	return results
}

func stripHTML(s string) string {
	r := regexp.MustCompile(`<[^>]+>`)
	return strings.TrimSpace(r.ReplaceAllString(s, ""))
}

// GetFeaturedGames returns the home page recommendation list.
//
// Mirroring Fluent-Steam-Lua's ScriptDownloadViewModel, the Xiaoheihe popular
// ranking (国内无需梯子) is the primary source and is fetched with parallel page
// requests. Only when it is completely unavailable do we fall back to Steam's
// official featured categories, which are frequently blocked in mainland China
// and would otherwise leave the UI spinning until several 15s timeouts elapse.
func (a *App) GetFeaturedGames() []SearchResult {
	client := a.games.newHTTPClient()
	seen := make(map[string]struct{})

	if hhResults := a.featuredXiaoheihe(client, seen); len(hhResults) > 0 {
		return hhResults
	}
	a.games.logf("小黑盒热门榜不可用，回退到 Steam featured categories")
	return a.featuredSteamCatalogs(a.games.newHTTPClientWithTimeout(8*time.Second), seen)
}

// featuredSteamCatalogs pulls Steam's official featured categories. It returns
// all deduplicated games gathered across regions, or nil if every request fails.
func (a *App) featuredSteamCatalogs(client *http.Client, seen map[string]struct{}) []SearchResult {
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

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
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

		decodeErr := json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if decodeErr != nil {
			a.games.logf("Steam featured categories decode error: %v", decodeErr)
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

	// If the proxy/DNS path completely failed, bypass DNS pollution by resolving
	// the real Steam IP via DoH and connecting to it directly.
	if len(results) == 0 {
		if body := a.games.steamIPDirectGet("store.steampowered.com",
			fmt.Sprintf("/api/featuredcategories?cc=us&l=english")); body != "" {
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
			if json.NewDecoder(strings.NewReader(body)).Decode(&data) == nil {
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
			}
		}
	}

	return results
}

// featuredXiaoheihe pulls the Xiaoheihe (国内无需梯子) popular ranking as a
// recommendation source. It mirrors XiaoHeiHeService.GetPopularPoolAsync:
// fetch several pages in parallel and dedupe. The ranking endpoint returns the
// title in "game_name" (not "name") on some deployments, so both are accepted.
func (a *App) featuredXiaoheihe(client *http.Client, seen map[string]struct{}) []SearchResult {
	const base = "https://api.xiaoheihe.cn/game/web/all_recommend/games/?os_type=web&version=999.0.0&show_type=popular&limit={limit}&offset={offset}"
	const total = 120
	const pageSize = 30
	const maxResults = 60

	type rankItem struct {
		AppID     interface{} `json:"appid"`
		Name      string      `json:"name"`
		GameName  string      `json:"game_name"`
		Image     string      `json:"game_img"`
		HeadImage string      `json:"head_image_616_353"`
	}
	type rankPage struct {
		Result struct {
			List []rankItem `json:"list"`
		} `json:"result"`
	}

	pages := (total + pageSize - 1) / pageSize
	pageResults := make(chan []SearchResult, pages)
	var wg sync.WaitGroup
	for offset := 0; offset < total; offset += pageSize {
		limit := pageSize
		if total-offset < pageSize {
			limit = total - offset
		}
		wg.Add(1)
		go func(offset, limit int) {
			defer wg.Done()
			u := strings.ReplaceAll(strings.ReplaceAll(base, "{limit}", strconv.Itoa(limit)), "{offset}", strconv.Itoa(offset))
			req, err := http.NewRequest("GET", u, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
			req.Header.Set("Accept", "application/json")

			resp, err := client.Do(req)
			if err != nil {
				a.games.logf("Xiaoheihe rank error at offset %d: %v", offset, err)
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			var data rankPage
			if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
				return
			}

			page := make([]SearchResult, 0, len(data.Result.List))
			for _, g := range data.Result.List {
				appid := appidString(g.AppID)
				name := strings.TrimSpace(g.GameName)
				if name == "" {
					name = strings.TrimSpace(g.Name)
				}
				if appid == "" || name == "" {
					continue
				}
				image := strings.TrimSpace(g.Image)
				if image == "" {
					image = strings.TrimSpace(g.HeadImage)
				}
				if image == "" {
					image = headerImageURL(appid)
				}
				page = append(page, SearchResult{AppID: appid, Name: name, HeaderImage: image})
			}
			pageResults <- page
		}(offset, limit)
	}
	wg.Wait()
	close(pageResults)

	results := make([]SearchResult, 0, maxResults)
	for page := range pageResults {
		for _, r := range page {
			if len(results) >= maxResults {
				break
			}
			if _, ok := seen[r.AppID]; ok {
				continue
			}
			seen[r.AppID] = struct{}{}
			results = append(results, r)
		}
	}
	a.games.logf("小黑盒热门榜获取到 %d 个推荐游戏", len(results))
	return results
}

// appidString normalises a JSON appid that may be encoded as a number or string.
func appidString(value interface{}) string {
	switch v := value.(type) {
	case float64:
		if v <= 0 {
			return ""
		}
		return strconv.Itoa(int(v))
	case string:
		v = strings.TrimSpace(v)
		if !isDigits(v) {
			return ""
		}
		return v
	default:
		return ""
	}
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
