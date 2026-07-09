package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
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
}

func (uc *unlockContext) logf(format string, v ...interface{}) {
	msg := fmt.Sprintf(format, v...)
	uc.a.games.logf("%s", msg)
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
func (a *App) unlockBySource(parentCtx context.Context, req UnlockRequest, steamPath, unlockerType string) UnlockResult {
	baseClient := a.games.newHTTPClient()
	baseClient.Timeout = 180 * time.Second

	tempDir, err := os.MkdirTemp("", "fi_unlock_")
	if err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	ctx := &unlockContext{
		a:            a,
		appid:        req.AppID,
		client:       &contextClient{ctx: parentCtx, Client: baseClient},
		ctx:          parentCtx,
		steamPath:    steamPath,
		unlockerType: unlockerType,
		req:          req,
		tempDir:      tempDir,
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
	default:
		return UnlockResult{Success: false, Message: "不支持的清单源: " + source}
	}
}
