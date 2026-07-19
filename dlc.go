package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// dlcInfo mirrors the SteamCMD/CaiGames appinfo shape used to extract DLC lists.
type dlcInfo struct {
	Extended struct {
		ListOfDLC string `json:"listofdlc"`
	} `json:"extended"`
	Common struct {
		ListOfDLC string `json:"listofdlc"`
	} `json:"common"`
}

// parseListOfDLC parses a comma-separated DLC string into sorted numeric IDs.
func parseListOfDLC(dlcStr string) []string {
	if dlcStr == "" {
		return nil
	}
	seen := make(map[string]struct{})
	for _, s := range strings.Split(dlcStr, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			seen[s] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (ctx *unlockContext) fetchDLCIDs(appid string) ([]string, error) {
	// Get app language for API request
	appLang := resolveLanguage(ctx.a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	// 1. Steam DLC API with a 3-second timeout; fail fast and fall back.
	ctx.logf("fetchDLCIDs steam appid=%s", appid)
	steamCtx, cancel := context.WithTimeout(ctx.ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(steamCtx, "GET", fmt.Sprintf("https://store.steampowered.com/dlc/%s/ajaxgetdlclist/?l=%s&cc=us&start=0", appid, steamLang), nil)
	if err == nil {
		resp, err := ctx.client.Client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			var data struct {
				Success bool `json:"success"`
				Dlcs    []struct {
					Appid int `json:"appid"`
				} `json:"dlcs"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&data); err == nil && data.Success {
				var ids []string
				for _, d := range data.Dlcs {
					ids = append(ids, strconv.Itoa(d.Appid))
				}
				if len(ids) > 0 {
					ctx.logf("fetchDLCIDs steam ok appid=%s count=%d", appid, len(ids))
					return ids, nil
				}
			}
		} else if resp != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			ctx.logf("fetchDLCIDs steam timeout/error appid=%s: %v", appid, err)
		}
	}

	// 2. CaiGames (9178666.xyz) as the first fallback.
	ctx.logf("fetchDLCIDs cai appid=%s", appid)
	caiReq, err := http.NewRequestWithContext(ctx.ctx, "GET", "https://api.9178666.xyz/cmd/"+appid, nil)
	if err == nil {
		caiReq.Header.Set("X-Client-Auth", "CaiGames")
		caiReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		caiReq.Header.Set("Accept", "application/json")
		resp, err := ctx.client.Do(caiReq)
		if err == nil && resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			var caiData struct {
				Success bool            `json:"success"`
				Data    json.RawMessage `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&caiData); err == nil && caiData.Success {
				ids := parseDLCIDsFromCaiGames(caiData.Data, appid)
				if len(ids) > 0 {
					ctx.logf("fetchDLCIDs cai ok appid=%s count=%d", appid, len(ids))
					return ids, nil
				}
			}
		} else if resp != nil {
			_ = resp.Body.Close()
		}
		if err != nil {
			ctx.logf("fetchDLCIDs cai error appid=%s: %v", appid, err)
		}
	}

	// 3. SteamCMD API as the final fallback.
	ctx.logf("fetchDLCIDs steamcmd appid=%s", appid)
	resp2, err := ctx.client.Get("https://api.steamcmd.net/v1/info/" + appid)
	if err != nil {
		return nil, err
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("steamcmd status %d", resp2.StatusCode)
	}
	var data struct {
		Data map[string]dlcInfo `json:"data"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&data); err != nil {
		return nil, err
	}
	info, ok := data.Data[appid]
	if !ok {
		return nil, fmt.Errorf("appid not found")
	}
	ids := parseListOfDLC(info.Extended.ListOfDLC)
	if len(ids) == 0 {
		ids = parseListOfDLC(info.Common.ListOfDLC)
	}
	if len(ids) > 0 {
		ctx.logf("fetchDLCIDs steamcmd ok appid=%s count=%d", appid, len(ids))
	}
	return ids, nil
}

// parseDLCIDsFromCaiGames handles both {appid: {...}} and direct appinfo shapes.
func parseDLCIDsFromCaiGames(raw json.RawMessage, appid string) []string {
	keyed := make(map[string]dlcInfo)
	if err := json.Unmarshal(raw, &keyed); err == nil {
		if info, ok := keyed[appid]; ok {
			ids := parseListOfDLC(info.Extended.ListOfDLC)
			if len(ids) == 0 {
				ids = parseListOfDLC(info.Common.ListOfDLC)
			}
			if len(ids) > 0 {
				return ids
			}
		}
	}
	var direct dlcInfo
	if err := json.Unmarshal(raw, &direct); err == nil {
		ids := parseListOfDLC(direct.Extended.ListOfDLC)
		if len(ids) == 0 {
			ids = parseListOfDLC(direct.Common.ListOfDLC)
		}
		return ids
	}
	return nil
}

// addFreeDLCsToLua appends free DLC AppIDs to the generated lua file.
func (ctx *unlockContext) addFreeDLCsToLua(appid, luaPath string) error {
	dlcIDs, err := ctx.fetchDLCIDs(appid)
	if err != nil || len(dlcIDs) == 0 {
		return err
	}

	data, err := os.ReadFile(luaPath)
	if err != nil {
		return err
	}
	existing := make(map[string]struct{})
	for _, m := range regexp.MustCompile(`addappid\((\d+)`).FindAllStringSubmatch(string(data), -1) {
		existing[m[1]] = struct{}{}
	}

	var additions []string
	for _, id := range dlcIDs {
		if _, ok := existing[id]; !ok {
			additions = append(additions, fmt.Sprintf("addappid(%s)", id))
			existing[id] = struct{}{}
		}
	}
	if len(additions) == 0 {
		return nil
	}
	content := string(data) + "\n-- DLCs\n" + strings.Join(additions, "\n") + "\n"
	return os.WriteFile(luaPath, []byte(content), 0644)
}
