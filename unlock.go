package main

import (
	"context"
	"strings"
)

// UnlockRequest is passed from the frontend to add a game to the library.
type UnlockRequest struct {
	AppID         string `json:"appid"`
	Name          string `json:"name"`
	Source        string `json:"source"` // "sudama", "auto", "appid"
	UseAutoUpdate bool   `json:"use_auto_update"`
	AddAllDLC     bool   `json:"add_all_dlc"`
	PatchDepotKey bool   `json:"patch_depot_key"`
}

// UnlockResult reports whether the unlock operation succeeded.
type UnlockResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// UnlockGame adds the requested game to the current unlocker configuration.
func (a *App) UnlockGame(req UnlockRequest) UnlockResult {
	if req.AppID == "" || !isDigits(req.AppID) {
		return UnlockResult{Success: false, Message: "AppID 无效"}
	}

	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return UnlockResult{Success: false, Message: "未找到 Steam 路径"}
	}

	unlockerType := a.games.detectUnlockerType(steamPath)
	if unlockerType == "none" {
		return UnlockResult{Success: false, Message: "未检测到解锁工具"}
	}
	if strings.HasPrefix(unlockerType, "conflict:") {
		return UnlockResult{Success: false, Message: "检测到多个解锁工具冲突，请先强制指定内核"}
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.setUnlockCancel(cancel)
	defer func() {
		cancel()
		a.clearUnlockCancel()
	}()

	return a.unlockBySource(ctx, req, steamPath, unlockerType)
}
