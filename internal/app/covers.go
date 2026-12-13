package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// xhhCoverDownUntil temporarily disables the Xiaoheihe detail lookup when the
// endpoint is unreachable, so a batch of cover fetches does not each wait for
// the same timeout. It stores a Unix-nano deadline.
var xhhCoverDownUntil atomic.Int64

func xhhCoverAvailable() bool {
	return time.Now().UnixNano() >= xhhCoverDownUntil.Load()
}

func markXhhCoverDown() {
	xhhCoverDownUntil.Store(time.Now().Add(5 * time.Minute).UnixNano())
}

// coverDirPath returns the directory used to store cached cover images.
func (gb *gameBackend) coverDirPath() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config", "covers")
}

// getGameCoverPath returns the local cached cover path for an AppID, or empty if not cached.
// Cached files that are not real images (e.g. an HTML error page saved by an older
// build) are deleted so the caller can fetch a fresh one.
func (gb *gameBackend) getGameCoverPath(appid string) string {
	coverDir := gb.coverDirPath()
	if coverDir == "" {
		return ""
	}
	localPath := filepath.Join(coverDir, fmt.Sprintf("%s.jpg", appid))
	if isValidCoverFile(localPath) {
		return localPath
	}
	if fileExists(localPath) {
		_ = os.Remove(localPath)
	}
	return ""
}

// isValidCoverFile reports whether path points at a reasonably sized, real image.
func isValidCoverFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.Size() < 1024 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	return isValidImageHeader(head[:n])
}

// isValidImageHeader verifies the magic bytes of the downloaded payload so an HTML
// error page can never be cached as a cover.
func isValidImageHeader(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	return strings.HasPrefix(http.DetectContentType(head), "image/")
}

func isValidImageBytes(data []byte) bool {
	return len(data) >= 1024 && isValidImageHeader(data[:512])
}

// coverDataURL converts image bytes into a base64 data URL, using the detected
// image MIME type instead of always claiming JPEG.
func coverDataURL(data []byte) string {
	if !isValidImageBytes(data) {
		return ""
	}
	mime := http.DetectContentType(data)
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// ensureCover downloads the Steam header image for the given AppID if not already cached.
// It returns the local absolute path to the cached image.
func (gb *gameBackend) ensureCover(client *http.Client, appid string) string {
	unlock := gb.lockCover(appid)
	defer unlock()
	return gb.ensureCoverLocked(client, appid)
}

func (gb *gameBackend) ensureCoverLocked(client *http.Client, appid string) string {
	coverDir := gb.coverDirPath()
	if coverDir == "" {
		return ""
	}
	localPath := filepath.Join(coverDir, fmt.Sprintf("%s.jpg", appid))
	if path := gb.getGameCoverPath(appid); path != "" {
		return path
	}

	// 0. Xiaoheihe direct cover (国内无需梯子) and the direct CDN header URLs are
	// raced together: whichever node answers first wins, so one dead CDN (or a
	// slow Xiaoheihe detail lookup) can no longer stall the card for the whole
	// timeout chain.
	if path := gb.tryCacheCoverFast(client, appid, directHeaderCoverURLs(appid), localPath); path != "" {
		return path
	}

	// 2. Try the Steam appdetails API for the real header_image file name.
	for _, url := range gb.fetchAppDetailsCover(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	// 3. Try the Steam store page OpenGraph image.
	for _, url := range gb.fetchStorePageCover(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	// 4. Try scraping the Steam search result page for a capsule image.
	for _, url := range gb.fetchSearchPageCovers(client, appid) {
		if path := gb.tryCacheCover(client, appid, url, localPath); path != "" {
			return path
		}
	}

	return ""
}

// directHeaderCoverURLs mirrors Fluent-Steam-Lua's CdnEndpoint list: Akamai nodes
// first (reachable in mainland China), then Steam/Cloudflare and the old CDN.
func directHeaderCoverURLs(appid string) []string {
	return []string{
		fmt.Sprintf("https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.akamai.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.cloudflare.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://steamcdn-a.akamaihd.net/steam/apps/%s/header.jpg", appid),
	}
}

// fetchXiaoheiheCover asks the Xiaoheihe detail API (国内无需梯子) for a direct
// cover URL for the given appid. Returns "" when the app is missing/unreleased.
func (gb *gameBackend) fetchXiaoheiheCover(client *http.Client, appid string) string {
	if !xhhCoverAvailable() {
		return ""
	}
	u := fmt.Sprintf("https://api.xiaoheihe.cn/game/web/get_game_detail/?appid=%s", appid)
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		markXhhCoverDown()
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		markXhhCoverDown()
		return ""
	}

	// The detail endpoint exposes the cover as "image"; some responses use
	// "game_img" and the search endpoint uses "head_image_616_353".
	var data struct {
		Result struct {
			Image     string `json:"image"`
			GameImg   string `json:"game_img"`
			HeadImage string `json:"head_image_616_353"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		markXhhCoverDown()
		return ""
	}
	for _, candidate := range []string{data.Result.Image, data.Result.GameImg, data.Result.HeadImage} {
		if c := strings.TrimSpace(candidate); c != "" {
			return c
		}
	}
	return ""
}

// downloadCoverBytes fetches a single image payload and validates it.
func (gb *gameBackend) downloadCoverBytes(ctx context.Context, client *http.Client, url string) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, false
	}
	if !isValidImageBytes(body) {
		return nil, false
	}
	return body, true
}

// writeCoverCache persists a validated cover payload to localPath.
func (gb *gameBackend) writeCoverCache(appid string, body []byte, localPath string) string {
	coverDir := gb.coverDirPath()
	if err := os.MkdirAll(coverDir, 0755); err != nil {
		return ""
	}
	if err := os.WriteFile(localPath, body, 0644); err != nil {
		return ""
	}
	gb.logf("cover cached appid=%s path=%s", appid, localPath)
	return localPath
}

// tryCacheCoverFast races the given candidate URLs (plus the Xiaoheihe lookup)
// and caches the first valid image. Every source points at the same Steam
// header, so the fastest healthy node (usually Xiaoheihe or Akamai in mainland
// China) simply wins.
func (gb *gameBackend) tryCacheCoverFast(client *http.Client, appid string, urls []string, localPath string) string {
	urls = filterNonEmpty(urls)
	// Reserve one slot for the Xiaoheihe lookup even when the template list is
	// empty; capacity equal to the source count keeps senders non-blocking.
	total := len(urls) + 1

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	ch := make(chan []byte, total)
	var wg sync.WaitGroup
	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			if data, ok := gb.downloadCoverBytes(ctx, client, url); ok {
				ch <- data
			}
		}(url)
	}
	// Xiaoheihe is an API lookup followed by an image download; run it in the
	// race instead of before it, otherwise a slow endpoint delays every CDN.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if hh := gb.fetchXiaoheiheCover(client, appid); hh != "" {
			if data, ok := gb.downloadCoverBytes(ctx, client, hh); ok {
				ch <- data
			}
		}
	}()
	go func() {
		wg.Wait()
		close(ch)
	}()

	for data := range ch {
		if len(data) > 0 {
			// Returning cancels the remaining requests via the deferred cancel.
			return gb.writeCoverCache(appid, data, localPath)
		}
	}
	return ""
}

func filterNonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

// tryCacheCover downloads a single cover URL and caches it on success.
func (gb *gameBackend) tryCacheCover(client *http.Client, appid, url, localPath string) string {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return ""
	}
	if resp.StatusCode != http.StatusOK || !isValidImageBytes(body) {
		return ""
	}
	return gb.writeCoverCache(appid, body, localPath)
}

// fetchAppDetailsCover queries the unofficial Steam appdetails endpoint and
// returns a CDN URL built from the real header_image file name.
func (gb *gameBackend) fetchAppDetailsCover(client *http.Client, appid string) []string {
	url := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s", appid)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var data map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Common struct {
				HeaderImage interface{} `json:"header_image"`
			} `json:"common"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil
	}

	item, ok := data[appid]
	if !ok || !item.Success {
		return nil
	}

	header := item.Data.Common.HeaderImage
	var imgPath string

	// Get app language for header image selection
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	switch v := header.(type) {
	case map[string]interface{}:
		// Try user's language first
		if val, ok := v[steamLang].(string); ok && val != "" {
			imgPath = val
		} else if val, ok := v["schinese"].(string); ok && val != "" {
			imgPath = val
		} else if val, ok := v["english"].(string); ok && val != "" {
			imgPath = val
		} else {
			for _, val := range v {
				if s, ok := val.(string); ok && s != "" {
					imgPath = s
					break
				}
			}
		}
	case string:
		imgPath = v
	}
	if imgPath == "" {
		return nil
	}

	// appdetails may return either a full URL or a relative path.
	if strings.HasPrefix(imgPath, "http") {
		return []string{strings.Split(imgPath, "?")[0]}
	}
	return []string{
		fmt.Sprintf("https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, imgPath),
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, imgPath),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, imgPath),
	}
}

// fetchSearchPageCovers scrapes the Steam search result page for the given
// AppID and returns a list of candidate cover URLs extracted from the capsule
// image, mirroring the logic in 1.txt.
func (gb *gameBackend) fetchSearchPageCovers(client *http.Client, appid string) []string {
	// Get app language for search
	appLang := resolveLanguage(gb.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	url := fmt.Sprintf("https://store.steampowered.com/search/?term=%s&supportedlang=%s&ndl=1", appid, steamLang)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cookie", "birthtime=0; lastagecheckage=1-January-1990")

	resp, err := client.Do(req)
	if err != nil {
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

	// Locate the search result row for this AppID and extract the first image src
	// inside its .search_capsule container.
	rowRe := regexp.MustCompile(`(?s)<a[^>]*data-ds-appid="` + regexp.QuoteMeta(appid) + `"[^>]*>(.*?)</a>`)
	rowMatch := rowRe.FindSubmatch(body)
	if len(rowMatch) < 2 {
		return nil
	}
	row := rowMatch[1]

	capsuleRe := regexp.MustCompile(`(?s)<div[^>]*class="[^"]*search_capsule[^"]*"[^>]*>(.*?)</div>`)
	capsuleMatch := capsuleRe.FindSubmatch(row)
	if len(capsuleMatch) >= 2 {
		row = capsuleMatch[1]
	}

	imgRe := regexp.MustCompile(`<img[^>]*src="([^"]+)"`)
	imgMatch := imgRe.FindSubmatch(row)
	if len(imgMatch) < 2 {
		// Try lazy-loaded images.
		imgRe = regexp.MustCompile(`<img[^>]*data-src="([^"]+)"`)
		imgMatch = imgRe.FindSubmatch(row)
		if len(imgMatch) < 2 {
			return nil
		}
	}

	rawSrc := strings.Split(string(imgMatch[1]), "?")[0]
	pathMatch := regexp.MustCompile(`/apps/\d+/(.*)`).FindStringSubmatch(rawSrc)
	if len(pathMatch) < 2 {
		return []string{rawSrc}
	}

	relativePath := pathMatch[1]
	return []string{
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, relativePath),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/%s", appid, relativePath),
	}
}

// fetchStorePageCover scrapes the Steam store page for an AppID and returns
// the OpenGraph image URL as a last-resort cover source.
func (gb *gameBackend) fetchStorePageCover(client *http.Client, appid string) []string {
	url := fmt.Sprintf("https://store.steampowered.com/app/%s", appid)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cookie", "birthtime=0; lastagecheckage=1-January-1990")

	resp, err := client.Do(req)
	if err != nil {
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

	ogRe := regexp.MustCompile(`<meta[^>]*property="og:image"[^>]*content="([^"]+)"`)
	m := ogRe.FindSubmatch(body)
	if len(m) < 2 {
		return nil
	}
	return []string{strings.Split(string(m[1]), "?")[0]}
}
