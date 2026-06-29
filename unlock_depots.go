package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// getDepotsAndManifests queries CaiGames and SteamCMD for depot/manifest mappings.
func (ctx *unlockContext) getDepotsAndManifests(appid string) (map[string]string, error) {
	result := make(map[string]string)

	// Try CaiGames API first.
	depots, err := ctx.fetchDepotsFromCaiGames(appid)
	if err != nil {
		ctx.logf("getDepotsAndManifests CaiGames appid=%s error: %v", appid, err)
	} else if len(depots) > 0 {
		ctx.logf("getDepotsAndManifests CaiGames appid=%s depots=%d", appid, len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	// Fallback to SteamCMD API.
	depots, err = ctx.fetchDepotsFromSteamCMD(appid)
	if err != nil {
		ctx.logf("getDepotsAndManifests SteamCMD appid=%s error: %v", appid, err)
	} else if len(depots) > 0 {
		ctx.logf("getDepotsAndManifests SteamCMD appid=%s depots=%d", appid, len(depots))
		for _, d := range depots {
			result[d.DepotID] = d.ManifestID
		}
		return result, nil
	}

	return result, nil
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
	req.Header.Set("User-Agent", "Mozilla/5.0")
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
			continue // skip branches, workshopdepot, etc.
		}
		var depot struct {
			Manifests map[string]struct {
				Gid string `json:"gid"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal(rawDepot, &depot); err != nil {
			ctx.logf("fetchDepotsFromCaiGames skip depot %s: %v", id, err)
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
			ctx.logf("fetchDepotsFromSteamCMD skip depot %s: %v", id, err)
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