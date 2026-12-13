package app

// 本地成就 schema 解析：appcache/stats/UserGameStatsSchema_<appid>.bin。
//
// 参考 Fluent-Steam-Lua 的 SteamAchievementService.LoadSchema：成就的名称、
// 描述、隐藏标记与图标 hash 都直接来自本地 schema，不再逐条调用 Steam
// UserStats 的 GetAchievementDisplayAttribute / GetAchievementIcon。图标只返回
// CDN URL，由 WebView 并行加载，避免 worker 串行取图并 PNG 编码导致长时间等待。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// achievementDefinition is one achievement's localized display metadata.
type achievementDefinition struct {
	ID          string
	Name        string
	Description string
	IconNormal  string
	IconLocked  string
	Hidden      bool
	Permission  int64
}

// loadAchievementSchema reads the localized achievement definitions for appid.
// It returns nil when the schema file is missing or unparsable.
func loadAchievementSchema(steamPath, appid, language string) []achievementDefinition {
	steamPath = strings.TrimSpace(steamPath)
	if steamPath == "" || appid == "" {
		return nil
	}
	path := filepath.Join(steamPath, "appcache", "stats", "UserGameStatsSchema_"+appid+".bin")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	root, err := parseKVTree(data)
	if err != nil {
		return nil
	}

	app := root.child(appid)
	stats := app.child("stats")
	if stats == nil || len(stats.Children) == 0 {
		return nil
	}

	language = normalizeSchemaLanguage(language)
	defs := make([]achievementDefinition, 0, 64)
	for _, stat := range stats.Children {
		if stat.Type != kvNone {
			continue
		}
		statType := userStatType(stat)
		// 4 = Achievements, 5 = GroupAchievements (UserStatType)
		if statType != 4 && statType != 5 {
			continue
		}
		for _, bits := range stat.childrenNamed("bits") {
			if bits.Type != kvNone {
				continue
			}
			for _, bit := range bits.Children {
				id := bit.child("name").strValue()
				if id == "" {
					continue
				}
				display := bit.child("display")
				defs = append(defs, achievementDefinition{
					ID:          id,
					Name:        display.child("name").localizedString(language, id),
					Description: display.child("desc").localizedString(language, ""),
					IconNormal:  display.child("icon").strValue(),
					IconLocked:  display.child("icon_gray").strValue(),
					Hidden:      display.child("hidden").boolValue(false),
					Permission:  bit.child("permission").intValue(0),
				})
			}
		}
	}
	return defs
}

// normalizeSchemaLanguage maps Steam language codes to the keys embedded in the
// achievement schema. Reference project collapses everything non-Chinese to
// english.
func normalizeSchemaLanguage(language string) string {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "schinese", "tchinese", "zh", "zh-cn", "zh_cn", "zh-tw", "zh_tw":
		if strings.Contains(strings.ToLower(language), "t") || strings.Contains(strings.ToLower(language), "tw") {
			return "tchinese"
		}
		return "schinese"
	case "english", "en", "en_us", "":
		return "english"
	default:
		return "english"
	}
}

// userStatType resolves the numeric stat type from the "type" / "type_int"
// nodes (Steam stores either a string enum or an integer).
func userStatType(stat *kvNode) int64 {
	typeNode := stat.child("type")
	if typeNode != nil && typeNode.isString() {
		value := strings.ToLower(strings.TrimSpace(typeNode.Str))
		switch value {
		case "achievements":
			return 4
		case "groupachievements":
			return 5
		case "integer", "int":
			return 1
		case "float":
			return 2
		case "averagerate":
			return 3
		case "invalid":
			return 0
		}
		if v := typeNode.intValue(-1); v >= 0 {
			return v
		}
	}
	if v := stat.child("type_int").intValue(-1); v >= 0 {
		return v
	}
	return typeNode.intValue(0)
}

// achievementIconURL builds the Steam community icon URL for an icon hash.
func achievementIconURL(appid uint32, hash string) string {
	hash = strings.TrimSpace(hash)
	if hash == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.steamstatic.com/steamcommunity/public/images/apps/%d/%s", appid, hash)
}
