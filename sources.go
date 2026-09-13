package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// contextClient wraps http.Client so every request is bound to a cancellation context.
type contextClient struct {
	ctx context.Context
	*http.Client
}

func (c *contextClient) Do(req *http.Request) (*http.Response, error) {
	return c.Client.Do(req.WithContext(c.ctx))
}

func (c *contextClient) Get(url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(c.ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

func (c *contextClient) Post(url, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(c.ctx, "POST", url, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return c.Do(req)
}

type unlockContext struct {
	a            *App
	appid        string
	client       *contextClient
	ctx          context.Context
	steamPath    string
	unlockerType string
	req          UnlockRequest
	tempDir      string
	// unlockTaskRef is the optional unlock task bound to this context. When set,
	// real-time progress is pushed to the frontend unlock task card.
	unlockTaskRef *unlockTask
	// manifestTaskRef is the optional manifest task bound to this context. When
	// set, real-time progress is pushed to the frontend manifest task card.
	manifestTaskRef *manifestTask
	// manifestOnly, when true, downloads the game's .manifest files into the
	// Steam depotcache without generating the lua/txt unlock configuration.
	// This backs the "获取清单" (download manifest only) feature.
	manifestOnly bool
}

// reportProgress emits a real-time progress update for a long-running operation
// (e.g. downloading the Sudama key database). It always writes a log line and,
// when a task is bound, also updates the task's status message and broadcasts it
// to the frontend so the task card can show a live progress indicator.
// pct must be < 0 when the total size is unknown (server returned no
// Content-Length / chunked encoding) so the log never shows a misleading 0.0%.
func (uc *unlockContext) reportProgress(downloaded, total int64, speedKBs, pct float64) {
	var msg string
	if pct < 0 {
		// 未知总大小：只显示已下载量与速度，不输出百分比
		msg = fmt.Sprintf("下载中: %.2f MB, %.1f KB/s",
			float64(downloaded)/1048576, speedKBs)
	} else {
		msg = fmt.Sprintf("下载进度: %.1f%% (%.2f / %.2f MB, %.1f KB/s)",
			pct, float64(downloaded)/1048576, float64(total)/1048576, speedKBs)
	}
	uc.logf("%s", msg)
	if uc.unlockTaskRef != nil {
		uc.unlockTaskRef.setStatus(TaskStatusRunning, msg)
		uc.a.emitUnlockUpdate(uc.unlockTaskRef)
	}
	if uc.manifestTaskRef != nil {
		uc.manifestTaskRef.setStatus(TaskStatusRunning, msg)
		uc.a.emitManifestUpdate(uc.manifestTaskRef)
	}
}

// copyManifestFilesToDepotcache copies the given .manifest files into every
// known Steam depotcache directory so the game can be decrypted. It returns the
// number of files successfully written.
func (ctx *unlockContext) copyManifestFilesToDepotcache(manifestFiles []string) int {
	if len(manifestFiles) == 0 {
		return 0
	}
	depotcachePaths := []string{
		filepath.Join(ctx.steamPath, "config", "depotcache"),
		filepath.Join(ctx.steamPath, "depotcache"),
	}
	for _, p := range depotcachePaths {
		_ = os.MkdirAll(p, 0755)
	}
	count := 0
	for _, src := range manifestFiles {
		data, err := os.ReadFile(src)
		if err != nil {
			ctx.logf("读取 manifest 失败 %s: %v", src, err)
			continue
		}
		base := filepath.Base(src)
		for _, p := range depotcachePaths {
			if err := os.WriteFile(filepath.Join(p, base), data, 0644); err != nil {
				ctx.logf("写入 manifest 失败 %s: %v", base, err)
			}
		}
		count++
		ctx.logf("已保存 manifest: %s", base)
	}
	return count
}

func (uc *unlockContext) logf(format string, v ...interface{}) {
	msg := fmt.Sprintf(format, v...)
	uc.a.games.logf("%s", msg)
	if uc.manifestOnly {
		uc.a.emitManifestLog(uc.appid, "%s", msg)
		return
	}
	uc.a.emitUnlockLog(uc.appid, "%s", msg)
}

// isCancelled returns true if the unlock operation has been cancelled.
func (uc *unlockContext) isCancelled() bool {
	select {
	case <-uc.ctx.Done():
		return true
	default:
		return false
	}
}

// checkCancelled returns an error if the operation was cancelled.
func (uc *unlockContext) checkCancelled() error {
	if uc.isCancelled() {
		return fmt.Errorf("已取消")
	}
	return nil
}

func (uc *unlockContext) cleanup() {
	if uc.tempDir != "" {
		_ = os.RemoveAll(uc.tempDir)
	}
}

// unlockBySource dispatches to the requested manifest source.
// task may be nil (e.g. the synchronous UnlockGame path); when provided it
// receives real-time progress updates.
func (a *App) unlockBySource(parentCtx context.Context, req UnlockRequest, steamPath, unlockerType string, task *unlockTask) UnlockResult {
	baseClient := a.games.newHTTPClient()
	baseClient.Timeout = 180 * time.Second

	tempDir, err := os.MkdirTemp("", "fi_unlock_")
	if err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	ctx := &unlockContext{
		a:              a,
		appid:          req.AppID,
		client:         &contextClient{ctx: parentCtx, Client: baseClient},
		ctx:            parentCtx,
		steamPath:      steamPath,
		unlockerType:   unlockerType,
		req:            req,
		tempDir:        tempDir,
		unlockTaskRef:  task,
	}
	defer ctx.cleanup()

	selectSource := req.Source
	if selectSource == "auto" {
		selectSource = ""
	}
	if selectSource == "" {
		// 自动：依次尝试所有源
		for _, src := range []string{"sudama", "cysaw", "gmrc", "github"} {
			select {
			case <-parentCtx.Done():
				return UnlockResult{Success: false, Message: "已取消"}
			default:
			}
			res := ctx.unlockSingle(src)
			if res.Success {
				return res
			}
		}
		return UnlockResult{Success: false, Message: "所有自动源均未能成功入库"}
	}
	select {
	case <-parentCtx.Done():
		return UnlockResult{Success: false, Message: "已取消"}
	default:
	}
	return ctx.unlockSingle(selectSource)
}

func (ctx *unlockContext) unlockSingle(source string) UnlockResult {
	if strings.HasPrefix(source, "github:") {
		repo := strings.TrimPrefix(source, "github:")
		return ctx.unlockGitHubRepo(repo)
	}
	switch source {
	case "sudama":
		return ctx.unlockSudama()
	case "cysaw":
		return ctx.unlockCysaw()
	case "gmrc":
		return ctx.unlockGMRC()
	case "github":
		return ctx.unlockGitHub()
	case "20770407":
		return ctx.unlock20770407()
	default:
		return UnlockResult{Success: false, Message: "不支持的清单源: " + source}
	}
}

// getManifestBySource downloads the game's .manifest files from the chosen
// source without generating the lua/txt unlock configuration. Sudama is a
// key-only source and is therefore excluded (it does not provide manifest
// files). "auto" tries every manifest-capable source in turn.
func (a *App) getManifestBySource(parentCtx context.Context, appid, source, steamPath string, task *manifestTask) UnlockResult {
	baseClient := a.games.newHTTPClient()
	baseClient.Timeout = 180 * time.Second

	tempDir, err := os.MkdirTemp("", "fi_manifest_")
	if err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	ctx := &unlockContext{
		a:               a,
		appid:           appid,
		client:          &contextClient{ctx: parentCtx, Client: baseClient},
		ctx:             parentCtx,
		steamPath:       steamPath,
		unlockerType:    "steamtools",
		req:             UnlockRequest{AppID: appid, Source: source},
		tempDir:         tempDir,
		manifestTaskRef: task,
		manifestOnly:    true,
	}
	defer ctx.cleanup()

	selectSource := source
	if selectSource == "" || selectSource == "auto" {
	for _, src := range []string{"gmrc", "cysaw", "github", "20770407"} {
			select {
			case <-parentCtx.Done():
				return UnlockResult{Success: false, Message: "已取消"}
			default:
			}
			res := ctx.unlockSingle(src)
			if res.Success {
				return res
			}
		}
		return UnlockResult{Success: false, Message: "所有清单源均未能成功获取清单"}
	}
	if selectSource == "sudama" {
		return UnlockResult{Success: false, Message: "Sudama 为仅密钥源，不支持获取清单"}
	}
	select {
	case <-parentCtx.Done():
		return UnlockResult{Success: false, Message: "已取消"}
	default:
	}
	return ctx.unlockSingle(selectSource)
}
