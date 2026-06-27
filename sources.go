package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	uc.a.emitUnlockLog("%s", msg)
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

// --- Cysaw ---

func (ctx *unlockContext) unlockCysaw() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame cysaw appid=%s", appid)

	payload := map[string]int{"appId": atoi(appid)}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequest("POST", "https://cysaw.pw/proxy", bytes.NewReader(body))
	if err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://cysaw.pw")
	req.Header.Set("Referer", "https://cysaw.pw/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := ctx.client.Do(req)
	if err != nil {
		ctx.logf("Cysaw request error: %v", err)
		return UnlockResult{Success: false, Message: "Cysaw 请求失败"}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return UnlockResult{Success: false, Message: "Cysaw 中未找到该 AppID"}
	}
	if resp.StatusCode != http.StatusOK {
		return UnlockResult{Success: false, Message: fmt.Sprintf("Cysaw 下载失败，状态码 %d", resp.StatusCode)}
	}

	zipData, err := io.ReadAll(resp.Body)
	if err != nil {
		return UnlockResult{Success: false, Message: "读取 Cysaw 响应失败"}
	}

	extractDir := filepath.Join(ctx.tempDir, "cysaw")
	if err := extractZip(zipData, extractDir); err != nil {
		ctx.logf("Cysaw extract error: %v", err)
		return UnlockResult{Success: false, Message: "解压 Cysaw 清单包失败"}
	}

	if err := ctx.convertSTFiles(extractDir); err != nil {
		ctx.logf("Cysaw .st conversion warning: %v", err)
	}

	manifestFiles := findFiles(extractDir, `.manifest$`)
	luaFiles := findFiles(extractDir, `.lua$`)
	depots := parseDepotsFromLuaFiles(luaFiles)

	ctx.logf("Cysaw appid=%s manifests=%d lua=%d depots=%d", appid, len(manifestFiles), len(luaFiles), len(depots))
	if len(depots) == 0 {
		return UnlockResult{Success: false, Message: "Cysaw 包中未解析到 depot 密钥"}
	}

	return ctx.writeSteamToolsResult(depots, manifestFiles, "Cysaw")
}

// --- GMRC ---

func (ctx *unlockContext) unlockGMRC() UnlockResult {
	appid := ctx.req.AppID
	ctx.logf("UnlockGame gmrc appid=%s", appid)

	depotManifestMap, err := ctx.getDepotsAndManifests(appid)
	if err != nil {
		ctx.logf("GMRC getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取 depot 信息失败"}
	}
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未找到该 AppID 的 depot 信息"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("GMRC sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "GMRC 获取密钥失败"}
	}

	validDepots := make(map[string]string)
	for depotID, manifestID := range depotManifestMap {
		if manifestID == "" {
			continue
		}
		if key, ok := sudamaKeys[depotID]; ok && strings.TrimSpace(key) != "" {
			validDepots[depotID] = strings.TrimSpace(key)
		}
	}
	if len(validDepots) == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未找到有效的 depot 密钥"}
	}

	depotcachePaths := []string{
		filepath.Join(ctx.steamPath, "config", "depotcache"),
		filepath.Join(ctx.steamPath, "depotcache"),
	}
	for _, p := range depotcachePaths {
		_ = os.MkdirAll(p, 0755)
	}

	successCount := 0
	for depotID, manifestID := range depotManifestMap {
		if manifestID == "" {
			continue
		}
		url := fmt.Sprintf("http://gmrc.wudrm.com/manifest/%s", manifestID)
		resp, err := ctx.client.Get(url)
		if err != nil {
			ctx.logf("GMRC manifest %s download error: %v", manifestID, err)
			continue
		}
		content, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			ctx.logf("GMRC manifest %s status %d", manifestID, resp.StatusCode)
			continue
		}

		filename := fmt.Sprintf("%s_%s.manifest", depotID, manifestID)
		for _, p := range depotcachePaths {
			_ = os.WriteFile(filepath.Join(p, filename), content, 0644)
		}
		successCount++
		ctx.logf("GMRC downloaded %s", filename)
	}

	if successCount == 0 {
		return UnlockResult{Success: false, Message: "GMRC 未能下载任何 manifest"}
	}

	return ctx.writeSteamToolsResultWithManifestMap(validDepots, depotManifestMap, "GMRC")
}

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

// --- Common result writers ---

func (ctx *unlockContext) writeSteamToolsResult(depotKeys map[string]string, manifestFiles []string, sourceName string) UnlockResult {
	return ctx.writeSteamToolsResultWithManifestMap(depotKeys, nil, sourceName)
}

func (ctx *unlockContext) writeSteamToolsResultWithManifestMap(depotKeys map[string]string, depotManifestMap map[string]string, sourceName string) UnlockResult {
	appid := ctx.req.AppID
	useAuto := ctx.req.UseAutoUpdate

	if len(depotKeys) == 0 {
		return UnlockResult{Success: false, Message: sourceName + " 未解析到有效 depot 密钥"}
	}

	if ctx.unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(ctx.steamPath, []string{appid}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		if err := mergeDepotKeysToConfigVDF(ctx.steamPath, depotKeys); err != nil {
			return UnlockResult{Success: false, Message: "合并 depot key 失败: " + err.Error()}
		}
		return UnlockResult{Success: true, Message: sourceName + " 已添加到 GreenLuma"}
	}

	luaDir := stLuaDir(ctx.steamPath, ctx.unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, appid+".lua")

	lines := []string{fmt.Sprintf("addappid(%s)", appid)}
	var depotIDs []string
	for id := range depotKeys {
		depotIDs = append(depotIDs, id)
	}
	sort.Strings(depotIDs)
	for _, id := range depotIDs {
		lines = append(lines, fmt.Sprintf("addappid(%s, 1, \"%s\")", id, depotKeys[id]))
	}

	var manifestLines []string
	if depotManifestMap != nil {
		for _, id := range depotIDs {
			if mid, ok := depotManifestMap[id]; ok && mid != "" {
				line := fmt.Sprintf("setManifestid(%s, \"%s\")", id, mid)
				if useAuto {
					line = "--" + line
				}
				manifestLines = append(manifestLines, line)
			}
		}
	}

	content := strings.Join(lines, "\n") + "\n"
	if len(manifestLines) > 0 {
		content += "\n-- Manifests\n" + strings.Join(manifestLines, "\n") + "\n"
	}

	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	if ctx.req.AddAllDLC {
		_ = ctx.addFreeDLCsToLua(appid, luaPath)
	}

	return UnlockResult{Success: true, Message: fmt.Sprintf("%s 已生成 %s.lua（%d 个 depot）", sourceName, appid, len(depotKeys))}
}

// --- Helpers ---

func extractZip(data []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		path := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(path, filepath.Clean(dest)+string(os.PathSeparator)) {
			continue // zip slip
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(path, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(path), 0755)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		out, err := os.Create(path)
		if err != nil {
			rc.Close()
			continue
		}
		_, _ = io.Copy(out, rc)
		out.Close()
		rc.Close()
	}
	return nil
}

func findFiles(root, pattern string) []string {
	re := regexp.MustCompile(pattern)
	var out []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if re.MatchString(filepath.Base(path)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func findFilesCaseInsensitive(root, pattern string) []string {
	re := regexp.MustCompile("(?i)" + pattern)
	var out []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if re.MatchString(filepath.Base(path)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func parseDepotsFromLuaFiles(luaFiles []string) map[string]string {
	depots := make(map[string]string)
	re := regexp.MustCompile(`addappid\((\d+),\s*1,\s*"([^"]*)"\)`)
	for _, f := range luaFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			depots[m[1]] = m[2]
		}
	}
	return depots
}

func parseKeyVDF(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	depots := make(map[string]string)
	// Minimal VDF parser for "depots" -> { "<id>" { "DecryptionKey" "<key>" } }
	re := regexp.MustCompile(`"depots"\s*\{([\s\S]*?)\n\s*\}`)
	m := re.FindStringSubmatch(string(data))
	if m == nil {
		return nil
	}
	block := m[1]
	idRe := regexp.MustCompile(`"(\d+)"\s*\{[^}]*"DecryptionKey"\s*"([^"]+)"`)
	for _, mm := range idRe.FindAllStringSubmatch(block, -1) {
		depots[mm[1]] = mm[2]
	}
	return depots
}

func (ctx *unlockContext) convertSTFiles(root string) error {
	files := findFiles(root, `.st$`)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lua, err := convertSTToLua(data)
		if err != nil {
			ctx.logf("convertSTFiles %s error: %v", f, err)
			continue
		}
		outPath := strings.TrimSuffix(f, ".st") + ".lua"
		_ = os.WriteFile(outPath, []byte(lua), 0644)
	}
	return nil
}

func convertSTToLua(data []byte) (string, error) {
	if len(data) < 12 {
		return "", fmt.Errorf("file too short")
	}
	xorkey := binary.LittleEndian.Uint32(data[0:4])
	size := binary.LittleEndian.Uint32(data[4:8])
	// xorkeyverify := binary.LittleEndian.Uint32(data[8:12])
	xorkey ^= 0xFFFEA4C8
	xorkey &= 0xFF

	if int(size)+12 > len(data) {
		return "", fmt.Errorf("encrypted data larger than file")
	}
	enc := data[12 : 12+size]
	dec := make([]byte, len(enc))
	for i := range enc {
		dec[i] = enc[i] ^ byte(xorkey)
	}
	zr, err := zlib.NewReader(bytes.NewReader(dec))
	if err != nil {
		return "", err
	}
	decompressed, err := io.ReadAll(zr)
	zr.Close()
	if err != nil {
		return "", err
	}
	if len(decompressed) < 512 {
		return "", fmt.Errorf("decompressed data too short")
	}
	return string(decompressed[512:]), nil
}

func (ctx *unlockContext) downloadBytes(url string) ([]byte, error) {
	resp, err := ctx.client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func atoi(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
