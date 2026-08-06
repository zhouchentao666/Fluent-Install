package main

import (
	"context"
)

// defaultUnlockerType is used when no kernel folder/DLL is detected. The import
// only writes a manifest file into the Steam directory (folder auto-created via
// MkdirAll), so it does not actually require a kernel binary to succeed.
const defaultUnlockerType = "steamtools"

// UnlockRequest is passed from the frontend to add a game to the library.
type UnlockRequest struct {
	AppID         string `json:"appid"`
	Name          string `json:"name"`
	Source        string `json:"source"` // "sudama", "auto", "appid"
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

	unlockerType := a.games.resolveUnlockerTypeForUnlock(steamPath)

	ctx, cancel := context.WithCancel(context.Background())
	a.setUnlockCancel(cancel)
	defer func() {
		cancel()
		a.clearUnlockCancel()
	}()

	return a.unlockBySource(ctx, req, steamPath, unlockerType, nil)
}
