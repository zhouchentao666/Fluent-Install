package app

// 主页 / 成就页的批量名称与封面接口。
//
// 前端过去会为每个游戏单独调用 GetGameCoverBase64 / FetchGameNameAuto，
// 一个接一个地等待，几百个游戏时首屏补全需要很久。这里把请求合并为一个
// 批量调用，由后端用固定并发池并行解析（参考 Fluent-Steam-Lua 的
// SteamApiService.RefreshGameInfoAsync：名称 8 并发、封面 6 并发），
// 名称优先走本地 appinfo.vdf，封面优先命中本地缓存。

import (
	"os"
	"strings"
	"sync"
	"time"
)

const (
	gameNameBatchWorkers  = 8
	gameCoverBatchWorkers = 6
)

// GameInfoResult is the per-AppID payload returned by FetchGamesInfoBatch:
// the resolved localized name plus the cover as a base64 data URL. An empty
// field means that particular piece could not be obtained yet.
type GameInfoResult struct {
	Name  string `json:"name"`
	Cover string `json:"cover"`
}

// FetchGameNamesBatch resolves names for many AppIDs at once using a bounded
// worker pool (concurrency 8, each request internally races its sources with
// short timeouts). This mirrors the Fluent-Steam-Lua parallel name resolution
// strategy and avoids the frontend's old serial promise chain.
func (a *App) FetchGameNamesBatch(appids []string) map[string]string {
	lang := getSteamLanguage(resolveLanguage(a.config.Get().Language))
	ids := normalizeAppIDs(appids)
	result := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return result
	}

	var mu sync.Mutex
	runBounded(ids, gameNameBatchWorkers, func(id string) {
		name := a.games.fetchGameNameInternal(id, lang, false)
		if name == "" {
			return
		}
		mu.Lock()
		result[id] = name
		mu.Unlock()
	})
	a.games.saveNameCache()
	return result
}

// FetchGamesInfoBatch resolves names and covers for many AppIDs at once. It is
// the single batch entry point the home page uses: names go through the
// multi-source racing pipeline, covers through the same multi-CDN ensureCover
// chain used by single-game fetch. This removes the old serial per-game
// GetGameCoverBase64 loop (mirrors Fluent-Steam-Lua RefreshGameInfoAsync).
func (a *App) FetchGamesInfoBatch(appids []string) map[string]GameInfoResult {
	lang := getSteamLanguage(resolveLanguage(a.config.Get().Language))
	ids := normalizeAppIDs(appids)
	result := make(map[string]GameInfoResult, len(ids))
	if len(ids) == 0 {
		return result
	}

	client := a.games.newHTTPClientWithTimeout(8 * time.Second)
	var mu sync.Mutex
	runBounded(ids, gameCoverBatchWorkers, func(id string) {
		info := GameInfoResult{}

		// 封面下载与名称解析互不阻塞：慢的在线名称源不会拖住已在本地
		// 缓存或可快速命中的封面。
		var cover string
		var coverWG sync.WaitGroup
		coverWG.Add(1)
		go func() {
			defer coverWG.Done()
			// 本地缓存优先：已下载的封面直接读文件，不再访问任何网络。
			if localPath := a.games.getGameCoverPath(id); localPath != "" {
				cover = readCoverDataURL(localPath)
			}
			if cover == "" {
				if localPath := a.games.ensureCover(client, id); localPath != "" {
					cover = readCoverDataURL(localPath)
				}
			}
		}()

		name := a.games.fetchGameNameInternal(id, lang, false)
		coverWG.Wait()
		info.Name = name
		info.Cover = cover

		if info.Name == "" && info.Cover == "" {
			return
		}
		mu.Lock()
		result[id] = info
		mu.Unlock()
	})
	a.games.saveNameCache()
	return result
}

// readCoverDataURL reads a cached cover file and encodes it as a data URL.
func readCoverDataURL(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return coverDataURL(data)
}

// normalizeAppIDs trims, validates and de-duplicates AppID strings while
// preserving their original order.
func normalizeAppIDs(appids []string) []string {
	seen := make(map[string]struct{}, len(appids))
	out := make([]string, 0, len(appids))
	for _, raw := range appids {
		id := strings.TrimSpace(raw)
		if !validAppID(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// runBounded runs fn for every item using at most workers goroutines.
func runBounded(items []string, workers int, fn func(item string)) {
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, item := range items {
		item := item
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fn(item)
		}()
	}
	wg.Wait()
}
