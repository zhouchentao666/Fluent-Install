package app

import (
	"archive/zip"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func init() {
	checkChinaRegion()
}

var isInChina bool

func checkChinaRegion() {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get("https://mips.kugou.com/check/iscn?&format=json")
	if err != nil {
		isInChina = true
		return
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		isInChina = true
		return
	}
	var result struct {
		Flag int `json:"flag"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		isInChina = true
		return
	}
	isInChina = result.Flag == 1
}

// sudamaHTTPClient 是一个全局复用的 HTTP 客户端，用于高速下载 Sudama 密钥库。
// 关键点：
//  1. 复用 Transport（连接池），避免每次下载重新握手；
//  2. 禁用系统代理（浏览器通常直连，Go 默认会读系统代理，慢代理会严重拖慢）；
//  3. 不手动设置 Accept-Encoding，让 Go 的 Transport 默认协商 gzip 并自动解压，
//     服务端返回压缩后的 JSON，传输体积可大幅缩小；
//  4. 仅设置连接层超时，不设置全局总超时（16MB 文件在低速下不应被 30s 总超时中断）。
var sudamaHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy: nil, // 强制直连，不使用系统/环境变量代理
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second, // TCP 连接超时
			KeepAlive: 30 * time.Second, // 保持长连接
		}).DialContext,
		MaxIdleConns:          100,              // 最大空闲连接数
		MaxIdleConnsPerHost:   10,               // 每个主机最大空闲连接
		IdleConnTimeout:       90 * time.Second, // 空闲连接超时
		TLSHandshakeTimeout:   10 * time.Second, // TLS 握手超时
		ResponseHeaderTimeout: 15 * time.Second, // 响应头超时
		ExpectContinueTimeout: 1 * time.Second,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: false},
		// DisableCompression 默认 false，即开启 gzip 协商与自动解压
	},
}

// browserUserAgent 模拟浏览器 UA，避免服务端因缺失 UA 而限速/降级。
const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"

// unlockSudama uses the Sudama depot key database to build an unlock config.
func (ctx *unlockContext) unlockSudama() UnlockResult {
	req := ctx.req
	ctx.logf("UnlockGame sudama appid=%s unlocker=%s", req.AppID, ctx.unlockerType)

	// Check cancellation before starting
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	depotManifestMap, err := ctx.getDepotsAndManifests(req.AppID)
	if err != nil {
		ctx.logf("UnlockGame getDepots error: %v", err)
		return UnlockResult{Success: false, Message: "获取 depot 信息失败: " + err.Error()}
	}

	// Check cancellation after network request
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	ctx.logf("UnlockGame depots=%d", len(depotManifestMap))
	if len(depotManifestMap) == 0 {
		return UnlockResult{Success: false, Message: "未找到该 AppID 的 depot 信息"}
	}

	sudamaKeys, err := ctx.getCachedSudamaKeys()
	if err != nil {
		ctx.logf("UnlockGame sudama keys error: %v", err)
		return UnlockResult{Success: false, Message: "获取 Sudama 密钥失败: " + err.Error()}
	}

	// Check cancellation after fetching keys
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	ctx.logf("UnlockGame sudama keys=%d", len(sudamaKeys))
	if len(sudamaKeys) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 密钥库为空"}
	}

	validDepots := make(map[string]string)
	for depotID := range depotManifestMap {
		if key, ok := sudamaKeys[depotID]; ok && strings.TrimSpace(key) != "" {
			validDepots[depotID] = strings.TrimSpace(key)
		}
	}
	ctx.logf("UnlockGame valid depots=%d", len(validDepots))
	if len(validDepots) == 0 {
		return UnlockResult{Success: false, Message: "Sudama 中未找到该游戏有效的 depot 密钥"}
	}

	// Check cancellation before writing files
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if ctx.unlockerType == "greenluma" {
		if err := greenlumaAddAppIDs(ctx.steamPath, []string{req.AppID}); err != nil {
			return UnlockResult{Success: false, Message: err.Error()}
		}
		if err := mergeDepotKeysToConfigVDF(ctx.steamPath, validDepots); err != nil {
			return UnlockResult{Success: false, Message: "合并 depot key 失败: " + err.Error()}
		}
		return UnlockResult{Success: true, Message: "已添加到 GreenLuma 并合并密钥"}
	}

	luaDir := stLuaDir(ctx.steamPath, ctx.unlockerType)
	if err := os.MkdirAll(luaDir, 0755); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}
	luaPath := filepath.Join(luaDir, req.AppID+".lua")

	lines := []string{fmt.Sprintf("addappid(%s)", req.AppID)}
	var depotIDs []string
	for id := range validDepots {
		depotIDs = append(depotIDs, id)
	}
	sort.Strings(depotIDs)
	for _, id := range depotIDs {
		lines = append(lines, fmt.Sprintf("addappid(%s, 1, \"%s\")", id, validDepots[id]))
	}

	var manifestLines []string
	stFixed := ctx.a.config.Get().StFixed
	for _, id := range depotIDs {
		if manifestID, ok := depotManifestMap[id]; ok {
			manifestLines = append(manifestLines, manifestLine(id, manifestID, stFixed))
		}
	}

	content := strings.Join(lines, "\n") + "\n"
	if len(manifestLines) > 0 {
		content += "\n-- Manifests\n" + strings.Join(manifestLines, "\n") + "\n"
	}

	// Final cancellation check before writing the lua file
	if ctx.isCancelled() {
		return UnlockResult{Success: false, Message: "已取消"}
	}

	if err := os.WriteFile(luaPath, []byte(content), 0644); err != nil {
		return UnlockResult{Success: false, Message: err.Error()}
	}

	if req.AddAllDLC {
		_ = ctx.addFreeDLCsToLua(req.AppID, luaPath)
	}

	// 入库双写：把生成的 lua 同步到其余游戏 lua 目录（config\stplug-in 与 config\lua 互备）
	ctx.a.mirrorLuaFile(luaPath)

	return UnlockResult{Success: true, Message: fmt.Sprintf("已生成 %s.lua（%d 个 depot）", req.AppID, len(validDepots))}
}

// manifestLine 生成固定版本清单行。stFixed 为 true 时锁定指定 manifest GID，
// 否则以注释形式保留（使用最新清单）。
func manifestLine(depotID, manifestID string, stFixed bool) string {
	if stFixed {
		return fmt.Sprintf("addappid(%s, 1, \"%s\")", depotID, manifestID)
	}
	return fmt.Sprintf("-- addappid(%s, 1, \"%s\")", depotID, manifestID)
}

// getCachedSudamaKeys downloads and caches the Sudama depot key database.
// Implements retry logic and logging matching the Python version.
func (ctx *unlockContext) getCachedSudamaKeys() (map[string]string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cachePath := filepath.Join(cwd, "config", "sudama_cache.json")

	// Check if cache exists and is fresh (less than 24 hours old)
	if data, err := os.ReadFile(cachePath); err == nil {
		var cache struct {
			Timestamp float64                `json:"timestamp"`
			Data      map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(data, &cache); err == nil {
			cacheTime := time.Unix(int64(cache.Timestamp), 0)
			updateMode := ctx.a.config.Get().ManifestSourceUpdateMode
			if updateMode == "never" {
				ctx.logf("使用本地缓存的密钥库 (更新模式: 永不更新, 缓存时间: %s)", cacheTime.Format("2006-01-02 15:04:05"))
				return normalizeStringMap(cache.Data), nil
			}
			if time.Since(cacheTime) < 24*time.Hour {
				ctx.logf("使用本地缓存的密钥库 (上次更新: %s)", cacheTime.Format("2006-01-02 15:04:05"))
				return normalizeStringMap(cache.Data), nil
			}
			ctx.logf("本地密钥缓存已超过24小时，准备从服务器同步最新数据...")
		}
	}

	// 数据源：GitHub 仓库中的 depotkeys.zip（解压后为 depotkeys.json）。
	// 根据是否在中国自动调整源顺序，国内优先使用镜像。
	const sudamaRawBase = "https://raw.githubusercontent.com/zhouchentao666/ManifestHubFork/main/depotkeys.zip"
	var sources []struct {
		name string
		url  string
	}
	if isInChina {
		sources = []struct {
			name string
			url  string
		}{
			{"GitCode", "https://api.gitcode.com/api/v5/repos/zhouchentao666/SudamaBackend/raw/depotkeys.zip?ref=main"},
			{"GitHub 镜像(ghproxy.net)", "https://ghproxy.net/" + sudamaRawBase},
			{"GitHub 镜像(mirror.ghproxy.com)", "https://mirror.ghproxy.com/" + sudamaRawBase},
			{"GitHub 原始", sudamaRawBase},
			{"GitHub blob(raw)", "https://github.com/zhouchentao666/ManifestHubFork/raw/main/depotkeys.zip"},
		}
	} else {
		sources = []struct {
			name string
			url  string
		}{
			{"GitCode", "https://api.gitcode.com/api/v5/repos/zhouchentao666/SudamaBackend/raw/depotkeys.zip?ref=main"},
			{"GitHub 原始", sudamaRawBase},
			{"GitHub 镜像(ghproxy.net)", "https://ghproxy.net/" + sudamaRawBase},
			{"GitHub 镜像(mirror.ghproxy.com)", "https://mirror.ghproxy.com/" + sudamaRawBase},
			{"GitHub blob(raw)", "https://github.com/zhouchentao666/ManifestHubFork/raw/main/depotkeys.zip"},
		}
	}

	maxRetries := 3
	retryDelay := 5 * time.Second

	for _, src := range sources {
		if ctx.isCancelled() {
			return nil, fmt.Errorf("已取消")
		}
		var raw map[string]interface{}
		for attempt := 1; attempt <= maxRetries; attempt++ {
			if ctx.isCancelled() {
				return nil, fmt.Errorf("已取消")
			}
			ctx.logf("正在从 %s (`%s`) 下载密钥库压缩包... (尝试 %d/%d)", src.name, src.url, attempt, maxRetries)

			data, err := ctx.downloadSudamaZip(src.url)
			if err != nil {
				ctx.logf("第 %d 次下载失败: %s...", attempt, err.Error()[:min(200, len(err.Error()))])
				if ctx.isCancelled() {
					return nil, fmt.Errorf("已取消")
				}
				if attempt < maxRetries {
					ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
					select {
					case <-ctx.ctx.Done():
						return nil, fmt.Errorf("已取消")
					case <-time.After(retryDelay):
					}
					retryDelay *= 2 // Exponential backoff
				}
				continue
			}

			if ctx.isCancelled() {
				return nil, fmt.Errorf("已取消")
			}

			var parsed map[string]interface{}
			if err := json.Unmarshal(data, &parsed); err != nil {
				ctx.logf("第 %d 次下载失败: ZIP 内 JSON 解析错误: %v", attempt, err)
				if attempt < maxRetries {
					ctx.logf("等待 %d 秒后重试...", retryDelay/time.Second)
					select {
					case <-ctx.ctx.Done():
						return nil, fmt.Errorf("已取消")
					case <-time.After(retryDelay):
					}
					retryDelay *= 2
				}
				continue
			}
			raw = parsed
			break
		}

		if raw != nil {
			// Success - save to cache
			cacheData := struct {
				Timestamp float64                `json:"timestamp"`
				Data      map[string]interface{} `json:"data"`
			}{
				Timestamp: float64(time.Now().Unix()),
				Data:      raw,
			}
			if cached, err := json.Marshal(cacheData); err == nil {
				_ = os.MkdirAll(filepath.Dir(cachePath), 0755)
				_ = os.WriteFile(cachePath, cached, 0644)
			}
			ctx.logf("密钥库下载完成并缓存（来源: %s），共 %d 条数据。", src.name, len(raw))
			return normalizeStringMap(raw), nil
		}
		ctx.logf("%s 下载失败，尝试下一个数据源...", src.name)
	}

	ctx.logf("所有数据源均下载失败。")
	return nil, fmt.Errorf("无法从任何数据源下载 Sudama 密钥库")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func fallbackSudamaCache(cachePath string) (map[string]string, error) {
	data, err := os.ReadFile(cachePath)
	if err != nil {
		return nil, err
	}
	var cache struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(data, &cache); err != nil {
		return nil, err
	}
	return normalizeStringMap(cache.Data), nil
}

func normalizeStringMap(in map[string]interface{}) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string:
			out[k] = val
		case float64:
			out[k] = strconv.FormatInt(int64(val), 10)
		}
	}
	return out
}

// downloadSudamaZip downloads the depotkeys.zip archive from the given URL and
// returns the decompressed JSON bytes read from the first .json entry inside the
// archive. It streams the HTTP response to a temp file with a 64KB buffer and
// reports real-time progress via ctx.reportProgress. The request is bound to
// ctx.ctx so it can be cancelled, and reuses the shared sudamaHTTPClient
// (connection pool / direct connection / automatic gzip).
func (ctx *unlockContext) downloadSudamaZip(url string) ([]byte, error) {
	if strings.HasSuffix(url, ".json") {
		return ctx.downloadSudamaJson(url)
	}

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求错误: %w", err)
	}
	// 模拟浏览器请求头，避免被服务端按非浏览器 UA 限速/降级。
	// 不手动设置 Accept-Encoding：http.Transport 会自动协商 gzip 并透明解压，
	// resp.Body 已是解压后的明文数据（此处为 zip 字节流，再由 archive/zip 解包）。
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	ctx.logf("正在连接数据源...")
	startTime := time.Now()
	reqCancellable := req.WithContext(ctx.ctx)
	resp, err := sudamaHTTPClient.Do(reqCancellable)
	elapsed := time.Since(startTime)

	if err == nil {
		ctx.logf("连接成功，耗时: %.2f秒", elapsed.Seconds())
		ctx.logf("响应头 Content-Encoding=%q Transfer-Encoding=%q Content-Length=%d",
			resp.Header.Get("Content-Encoding"),
			resp.Header.Get("Transfer-Encoding"),
			resp.ContentLength)
	}
	if err != nil {
		return nil, fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	// 流式写入临时文件，边写边上报进度（支持取消）。
	tmpFile, err := os.CreateTemp("", "sudama_*.zip.tmp")
	if err != nil {
		return nil, fmt.Errorf("创建临时文件错误: %w", err)
	}
	tmpName := tmpFile.Name()

	readStart := time.Now()
	buf := make([]byte, 65536) // 64KB 缓冲
	var written int64
	total := resp.ContentLength // 服务端可能返回 -1（未知大小）
	lastReport := readStart
	lastWritten := int64(0)
	reportPending := false

	for {
		if ctx.isCancelled() {
			tmpFile.Close()
			_ = os.Remove(tmpName)
			return nil, fmt.Errorf("已取消")
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := tmpFile.Write(buf[:n]); werr != nil {
				tmpFile.Close()
				_ = os.Remove(tmpName)
				return nil, fmt.Errorf("写入临时文件错误: %w", werr)
			}
			written += int64(n)
			if written-lastWritten >= 1024*1024 {
				reportPending = true
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			tmpFile.Close()
			_ = os.Remove(tmpName)
			return nil, fmt.Errorf("读取响应错误: %w", readErr)
		}
		now := time.Now()
		if reportPending || now.Sub(lastReport) >= 500*time.Millisecond {
			avgSpeed := float64(written) / 1024 / max(now.Sub(readStart).Seconds(), 0.001)
			pct := -1.0
			if total > 0 {
				pct = float64(written) / float64(total) * 100
			}
			ctx.reportProgress(written, total, avgSpeed, pct)
			lastReport = now
			lastWritten = written
			reportPending = false
		}
	}
	tmpFile.Close()
	readElapsed := time.Since(readStart)
	ctx.logf("压缩包下载完成，大小: %.2f MB，耗时: %.2f秒 (%.2f KB/s)",
		float64(written)/(1024*1024), readElapsed.Seconds(),
		float64(written)/1024/max(readElapsed.Seconds(), 0.001))

	// 解压并读取其中的 JSON
	data, err := extractJSONFromZip(tmpName)
	_ = os.Remove(tmpName)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (ctx *unlockContext) downloadSudamaJson(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求错误: %w", err)
	}
	req.Header.Set("User-Agent", browserUserAgent)
	req.Header.Set("Accept", "application/json,text/plain,*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	ctx.logf("正在连接数据源...")
	startTime := time.Now()
	reqCancellable := req.WithContext(ctx.ctx)
	resp, err := sudamaHTTPClient.Do(reqCancellable)
	elapsed := time.Since(startTime)

	if err == nil {
		ctx.logf("连接成功，耗时: %.2f秒", elapsed.Seconds())
		ctx.logf("响应头 Content-Encoding=%q Transfer-Encoding=%q Content-Length=%d",
			resp.Header.Get("Content-Encoding"),
			resp.Header.Get("Transfer-Encoding"),
			resp.ContentLength)
	}
	if err != nil {
		return nil, fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应错误: %w", err)
	}

	readElapsed := time.Since(startTime)
	ctx.logf("JSON 下载完成，大小: %.2f KB，耗时: %.2f秒",
		float64(len(data))/1024, readElapsed.Seconds())

	return data, nil
}

// extractJSONFromZip opens a zip archive and returns the bytes of the first
// .json entry. It prefers a file named exactly "depotkeys.json" when present.
func extractJSONFromZip(zipPath string) ([]byte, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("打开 zip 错误: %w", err)
	}
	defer zr.Close()

	var target *zip.File
	for i := range zr.File {
		name := strings.ToLower(zr.File[i].Name)
		if name == "depotkeys.json" {
			target = zr.File[i]
			break
		}
		if strings.HasSuffix(name, ".json") && target == nil {
			target = zr.File[i]
		}
	}
	if target == nil {
		return nil, fmt.Errorf("zip 中未找到 json 文件")
	}

	rc, err := target.Open()
	if err != nil {
		return nil, fmt.Errorf("读取 zip 内文件错误: %w", err)
	}
	defer rc.Close()

	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("读取 zip 内文件错误: %w", err)
	}
	return data, nil
}
