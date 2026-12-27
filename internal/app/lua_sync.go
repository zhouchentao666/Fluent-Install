package app

import (
	"os"
	"path/filepath"
	"strings"
)

// 游戏 lua 目录互备（对齐 Fluent-Steam-Lua 的多目录 lua 管理）：
// SteamTools 内核读取 config\stplug-in，OpenSteamTools 内核读取
// config\lua（或 opensteamtool.toml [lua] paths 指定的目录）。
// 两个目录互相复制补齐，保证任一内核都能读到全部已入库游戏的 lua 清单；
// 入库（unlock）时同时写入两个目录（见 mirrorLuaFile）。

// listenerLuaFiles 是各内核专属的监听 lua（不属于游戏清单），互备时跳过，
// 避免把 OpenSteamTools 的监听脚本灌进 SteamTools（反之亦然）。
var listenerLuaFiles = map[string]bool{
	"9.lua":        true, // SteamTools 清单源监听
	"manifest.lua": true, // OpenSteamTools 清单源监听
}

// gameLuaDirs 返回所有游戏 lua 目录：SteamTools 的 config\stplug-in 与
// OpenSteamTools 的 lua 目录（opensteamtool.toml 指定路径优先，默认 config\lua）。
func gameLuaDirs(steamPath string) []string {
	if steamPath == "" {
		return nil
	}
	var dirs []string
	seen := make(map[string]bool)
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if seen[d] {
			return
		}
		seen[d] = true
		dirs = append(dirs, d)
	}
	add(filepath.Join(steamPath, "config", "stplug-in"))
	for _, d := range ostLuaDirs(steamPath) {
		add(d)
	}
	return dirs
}

// isGameLuaFile 判断目录项是否为可互备的游戏 lua（数字命名，排除监听文件）。
func isGameLuaFile(name string) bool {
	if !strings.HasSuffix(strings.ToLower(name), ".lua") {
		return false
	}
	if listenerLuaFiles[strings.ToLower(name)] {
		return false
	}
	return isDigits(strings.TrimSuffix(name, filepath.Ext(name)))
}

// syncLuaDirs 在所有游戏 lua 目录之间互相补齐缺失的 {appid}.lua；
// 同名文件大小或修改时间不一致时保留较新的一份。返回复制的文件数。
func syncLuaDirs(steamPath string) int {
	dirs := gameLuaDirs(steamPath)
	if len(dirs) < 2 {
		return 0
	}
	copied := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !isGameLuaFile(e.Name()) {
				continue
			}
			src := filepath.Join(dir, e.Name())
			for _, dstDir := range dirs {
				if filepath.Clean(dstDir) == filepath.Clean(dir) {
					continue
				}
				if copyIfNewer(src, filepath.Join(dstDir, e.Name())) {
					copied++
				}
			}
		}
	}
	return copied
}

// copyIfNewer 把 src 复制到 dst：dst 缺失时直接复制；两者大小或修改时间
// 不一致时保留较新的一份（双向同步的收敛规则）。返回是否发生了复制。
func copyIfNewer(src, dst string) bool {
	si, err := os.Stat(src)
	if err != nil || si.IsDir() {
		return false
	}
	if di, err := os.Stat(dst); err == nil {
		if di.IsDir() {
			return false
		}
		if si.Size() == di.Size() && si.ModTime().Equal(di.ModTime()) {
			return false // 完全一致
		}
		if !si.ModTime().After(di.ModTime()) {
			return false // dst 更新，保留 dst
		}
	}
	if err := copyFile(src, dst); err != nil {
		return false
	}
	// 保持与源文件一致的修改时间，避免下次同步把方向判反
	if si, err := os.Stat(src); err == nil {
		_ = os.Chtimes(dst, si.ModTime(), si.ModTime())
	}
	return true
}

// mirrorLuaFile 把刚写入的游戏 lua 清单复制到其余游戏 lua 目录（入库双写：
// 每次入库同时写入 config\stplug-in 与 config\lua 两个位置）。
func (a *App) mirrorLuaFile(luaPath string) {
	if a == nil || luaPath == "" {
		return
	}
	mirrorLuaToDirs(a.games.getSteamPath(), luaPath)
}

// mirrorLuaToDirs 是 mirrorLuaFile 的纯函数实现（便于测试）。
func mirrorLuaToDirs(steamPath, luaPath string) {
	if steamPath == "" || luaPath == "" {
		return
	}
	srcDir := filepath.Clean(filepath.Dir(luaPath))
	dirs := gameLuaDirs(steamPath)
	if len(dirs) < 2 {
		return
	}
	for _, d := range dirs {
		if filepath.Clean(d) == srcDir {
			continue
		}
		_ = os.MkdirAll(d, 0755)
		copyIfNewer(luaPath, filepath.Join(d, filepath.Base(luaPath)))
	}
}

// removeGameLuaEverywhere 删除某个 AppID 在所有游戏 lua 目录中的清单文件，
// 并从各目录的 steamtools.lua 聚合文件里移除对应的 addappid 行。
// 返回第一个非「文件不存在」的错误。
func removeGameLuaEverywhere(steamPath, appid string) error {
	var firstErr error
	for _, dir := range gameLuaDirs(steamPath) {
		luaPath := filepath.Join(dir, appid+".lua")
		if err := os.Remove(luaPath); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
		if err := removeAddAppIDFromLua(filepath.Join(dir, "steamtools.lua"), appid); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
