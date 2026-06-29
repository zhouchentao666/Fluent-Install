package main

import (
	"fmt"
	"os"
	"path/filepath"
)

var githubRepos = []string{
	"Auiowu/ManifestAutoUpdate",
	"zhouchentao666/ManifestHubFork",
	"satisl/MAU",
	"SteamAutoCracks/ManifestHub",
}

// --- GitHub ---
func (ctx *unlockContext) unlockGitHub() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame github appid=%s", appid)

	for _, repo := range githubRepos {
		res := ctx.unlockGitHubRepo(repo)
		if res.Success {
			return res
		}
	}
	return UnlockResult{Success: false, Message: "GitHub 所有仓库均未找到该 AppID 的清单"}
}

func (ctx *unlockContext) unlockGitHubRepo(repo string) UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame github repo=%s appid=%s", repo, appid)

	urls := githubBranchZipURLs(repo, appid)
	for _, url := range urls {
		ctx.logf("GitHub trying %s", url)
		zipData, err := ctx.downloadBytes(url)
		if err != nil {
			ctx.logf("GitHub download error: %v", err)
			continue
		}
		extractDir := filepath.Join(ctx.tempDir, "github")
		_ = os.RemoveAll(extractDir)
		if err := extractZip(zipData, extractDir); err != nil {
			ctx.logf("GitHub extract error: %v", err)
			continue
		}

		manifestFiles := findFiles(extractDir, `.manifest$`)
		luaFiles := findFiles(extractDir, `.lua$`)
		keyVdfFiles := findFilesCaseInsensitive(extractDir, `key\.vdf$`)

		depots := parseDepotsFromLuaFiles(luaFiles)
		if len(depots) == 0 && len(keyVdfFiles) > 0 {
			depots = parseKeyVDF(keyVdfFiles[0])
		}

		ctx.logf("GitHub/%s appid=%s manifests=%d lua=%d depots=%d", repo, appid, len(manifestFiles), len(luaFiles), len(depots))
		if len(depots) == 0 {
			continue
		}

		return ctx.writeSteamToolsResult(depots, manifestFiles, "GitHub/"+repo)
	}

	return UnlockResult{Success: false, Message: "GitHub 仓库 " + repo + " 未找到该 AppID"}
}

func githubBranchZipURLs(repo, appid string) []string {
	base := fmt.Sprintf("https://codeload.github.com/%s/zip/refs/heads/%s", repo, appid)
	return []string{
		base,
		fmt.Sprintf("https://gh-proxy.org/%s", base),
		fmt.Sprintf("https://cdn.gh-proxy.org/%s", base),
		fmt.Sprintf("https://edgeone.gh-proxy.org/%s", base),
	}
}