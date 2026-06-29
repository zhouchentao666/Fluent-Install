package main

import (
	"os"
	"sort"
	"strconv"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	_, err := strconv.Atoi(s)
	return err == nil
}

// sortGames sorts games according to the requested sort mode.
func sortGames(games []Game, sortMode string) {
	switch sortMode {
	case "az":
		sort.Slice(games, func(i, j int) bool {
			return games[i].GameName < games[j].GameName
		})
	case "za":
		sort.Slice(games, func(i, j int) bool {
			return games[i].GameName > games[j].GameName
		})
	default:
		sort.Slice(games, func(i, j int) bool {
			a, _ := strconv.Atoi(games[i].AppID)
			b, _ := strconv.Atoi(games[j].AppID)
			return a > b
		})
	}
}
