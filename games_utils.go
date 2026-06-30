package main

import (
	"io"
	"os"
	"path/filepath"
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

// copyFile copies a single file from src to dst.
func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	dstFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer dstFile.Close()

	_, err = io.Copy(dstFile, srcFile)
	return err
}

// copyDirContents copies all files and subdirectories from src to dst.
func copyDirContents(src, dst string) (int, error) {
	if err := os.MkdirAll(dst, 0755); err != nil {
		return 0, err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, err
	}

	copied := 0
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())

		if entry.IsDir() {
			if err := os.MkdirAll(dstPath, 0755); err != nil {
				return copied, err
			}
			subCopied, err := copyDirContents(srcPath, dstPath)
			copied += subCopied
			if err != nil {
				return copied, err
			}
			continue
		}

		if err := copyFile(srcPath, dstPath); err != nil {
			return copied, err
		}
		copied++
	}

	return copied, nil
}
