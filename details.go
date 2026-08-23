package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var regexpStripHTML = regexp.MustCompile(`<[^>]+>`)

// GamePlatforms holds the supported platform flags.
type GamePlatforms struct {
	Windows bool `json:"windows"`
	Mac     bool `json:"mac"`
	Linux   bool `json:"linux"`
}

// GamePriceOverview holds the formatted price string.
type GamePriceOverview struct {
	FinalFormatted string `json:"final_formatted"`
}

// GameMetacritic holds the Metacritic score.
type GameMetacritic struct {
	Score int `json:"score"`
}

// GameCategory represents a Steam store category tag.
type GameCategory struct {
	Description string `json:"description"`
}

// GameDetails holds selected metadata from the Steam appdetails endpoint.
type GameDetails struct {
	AppID            string            `json:"appid"`
	Name             string            `json:"name"`
	Description      string            `json:"description"`
	HeaderImage      string            `json:"header_image"`
	Developers       []string          `json:"developers"`
	Publishers       []string          `json:"publishers"`
	Genres           []string          `json:"genres"`
	ReleaseDate      string            `json:"release_date"`
	ShortDescription string            `json:"short_description"`
	IsFree           bool              `json:"is_free"`
	Platforms        GamePlatforms     `json:"platforms"`
	PriceOverview    GamePriceOverview `json:"price_overview"`
	Metacritic       GameMetacritic    `json:"metacritic"`
	Categories       []GameCategory    `json:"categories"`
}

// GetGameDetails fetches game metadata from the Steam appdetails endpoint.
func (a *App) GetGameDetails(appid string) GameDetails {
	client := a.games.newHTTPClient()
	client.Timeout = 15 * time.Second

	// Get app language for API request
	appLang := resolveLanguage(a.config.Get().Language)
	steamLang := getSteamLanguage(appLang)

	url := fmt.Sprintf("https://store.steampowered.com/api/appdetails?appids=%s&l=%s", appid, steamLang)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return GameDetails{AppID: appid}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return GameDetails{AppID: appid}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return GameDetails{AppID: appid}
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return GameDetails{AppID: appid}
	}

	var data map[string]struct {
		Success bool `json:"success"`
		Data    struct {
			Name             string   `json:"name"`
			AboutTheGame     string   `json:"about_the_game"`
			ShortDescription string   `json:"short_description"`
			HeaderImage      string   `json:"header_image"`
			Developers       []string `json:"developers"`
			Publishers       []string `json:"publishers"`
			Genres           []struct {
				Description string `json:"description"`
			} `json:"genres"`
			ReleaseDate struct {
				Date string `json:"date"`
			} `json:"release_date"`
			IsFree    bool `json:"is_free"`
			Platforms struct {
				Windows bool `json:"windows"`
				Mac     bool `json:"mac"`
				Linux   bool `json:"linux"`
			} `json:"platforms"`
			PriceOverview struct {
				FinalFormatted string `json:"final_formatted"`
			} `json:"price_overview"`
			Metacritic struct {
				Score int `json:"score"`
			} `json:"metacritic"`
			Categories []struct {
				Description string `json:"description"`
			} `json:"categories"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return GameDetails{AppID: appid}
	}

	item, ok := data[appid]
	if !ok || !item.Success {
		return GameDetails{AppID: appid}
	}

	d := item.Data
	result := GameDetails{
		AppID:            appid,
		Name:             d.Name,
		Description:      stripHTMLTags(d.AboutTheGame),
		ShortDescription: stripHTMLTags(d.ShortDescription),
		HeaderImage:      d.HeaderImage,
		Developers:       d.Developers,
		Publishers:       d.Publishers,
		ReleaseDate:      d.ReleaseDate.Date,
		IsFree:           d.IsFree,
		Platforms: GamePlatforms{
			Windows: d.Platforms.Windows,
			Mac:     d.Platforms.Mac,
			Linux:   d.Platforms.Linux,
		},
		PriceOverview: GamePriceOverview{FinalFormatted: d.PriceOverview.FinalFormatted},
		Metacritic:    GameMetacritic{Score: d.Metacritic.Score},
		Categories:    make([]GameCategory, 0, len(d.Categories)),
		Genres:        make([]string, 0, len(d.Genres)),
	}
	for _, c := range d.Categories {
		result.Categories = append(result.Categories, GameCategory{Description: c.Description})
	}
	for _, g := range d.Genres {
		if g.Description != "" {
			result.Genres = append(result.Genres, g.Description)
		}
	}
	if result.Developers == nil {
		result.Developers = []string{}
	}
	if result.Publishers == nil {
		result.Publishers = []string{}
	}
	return result
}

func stripHTMLTags(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(regexpStripHTML.ReplaceAllString(s, ""), "\n", ""))
}
