package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Manifest 请求码 → 官方 CDN 直下引擎（对齐 Fluent-Steam-Lua 的
// CodeCdnManifestFetcher）：按固定顺序向 4 个上游取 manifest_request_code，
// 再从官方 Steam CDN 下载 manifest 文件；失败/超时换下一个源（冷却 60s）。

// manifestCodeSource 描述一个请求码上游。
type manifestCodeSource struct {
	name          string
	urlTemplate   string // %d = depot, %s = gid（模板只用得到的部分）
	manifestDexUA bool
	steamRunJSON  bool
}

// 顺序即顺位：20770407 → manifestdex → wudrm → steamrun
var manifestCodeSources = []manifestCodeSource{
	{"20770407", "https://20770407.xyz/manifest/%d/%s", false, false},
	{"manifestdex", "https://manifest.manifestdex.com/%d", true, false},
	{"wudrm", "http://gmrc.wudrm.com/manifest/%d", false, false},
	{"steamrun", "https://manifest.steam.run/api/manifest/%d", false, true},
}

// depotcache 格式的 manifest 魔数
var manifestCDNMagic = []byte{0xD0, 0x17, 0xF6, 0x71}

const (
	manifestCodeTimeout = 10 * time.Second
	manifestCDNTimeout  = 25 * time.Second
	manifestMaxDynHosts = 8
	manifestSrcCooldown = 60 * time.Second
	fixedCDNHost        = "steampipe.akamaized.net"
	manifestDexUA       = "ManifestDeX/1.0"
)

var (
	manifestSrcMu      sync.Mutex
	manifestSrcDeadHas = map[string]time.Time{}
	cdnHostsMu         sync.Mutex
	cdnHostsCache      []string
	cdnHostsCachedAt   time.Time
)

func manifestSrcCoolingDown(name string) bool {
	manifestSrcMu.Lock()
	defer manifestSrcMu.Unlock()
	if until, ok := manifestSrcDeadHas[name]; ok && time.Now().Before(until) {
		return true
	}
	return false
}

func manifestSrcMarkFailed(name string) {
	manifestSrcMu.Lock()
	manifestSrcDeadHas[name] = time.Now().Add(manifestSrcCooldown)
	manifestSrcMu.Unlock()
}

func manifestSrcRecordSuccess(name string) {
	manifestSrcMu.Lock()
	delete(manifestSrcDeadHas, name)
	manifestSrcMu.Unlock()
}

// cdnServerHosts 返回官方 CDN 主机列表：固定 host + 按 weighted_load 排序的
// 动态节点（IContentServerDirectoryService/GetServersForSteamPipe，缓存 10 分钟）。
func (a *App) cdnServerHosts() []string {
	cdnHostsMu.Lock()
	if len(cdnHostsCache) > 0 && time.Since(cdnHostsCachedAt) < 10*time.Minute {
		hosts := append([]string(nil), cdnHostsCache...)
		cdnHostsMu.Unlock()
		return hosts
	}
	cdnHostsMu.Unlock()

	hosts := a.fetchCDNServerHosts()
	cdnHostsMu.Lock()
	if len(hosts) > 0 {
		cdnHostsCache = hosts
		cdnHostsCachedAt = time.Now()
	}
	hosts = append([]string{fixedCDNHost}, hosts...)
	cdnHostsMu.Unlock()
	return hosts
}

func (a *App) fetchCDNServerHosts() []string {
	cellID := a.resolveCellID()
	url := fmt.Sprintf("https://api.steampowered.com/IContentServerDirectoryService/GetServersForSteamPipe/v1/?cell_id=%d", cellID)
	client := a.games.newHTTPClientWithTimeout(15 * time.Second)
	resp, err := client.Get(url)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	var data struct {
		Response struct {
			Servers []struct {
				Host         string  `json:"host"`
				UseAsProxy   bool    `json:"use_as_proxy"`
				Type         string  `json:"type"`
				HTTPSSupport string  `json:"https_support"`
				WeightedLoad float64 `json:"weighted_load"`
			} `json:"servers"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &data); err != nil {
		return nil
	}
	type scoredHost struct {
		load float64
		host string
	}
	scored := make([]scoredHost, 0, len(data.Response.Servers))
	seen := map[string]bool{}
	for _, s := range data.Response.Servers {
		if s.Host == "" || seen[strings.ToLower(s.Host)] {
			continue
		}
		if s.UseAsProxy || strings.EqualFold(s.Type, "OpenCache") || s.HTTPSSupport == "unavailable" {
			continue
		}
		load := s.WeightedLoad
		if load == 0 {
			load = 1e18
		}
		seen[strings.ToLower(s.Host)] = true
		scored = append(scored, scoredHost{load: load, host: s.Host})
	}
	for i := 1; i < len(scored); i++ {
		for j := i; j > 0 && scored[j].load < scored[j-1].load; j-- {
			scored[j], scored[j-1] = scored[j-1], scored[j]
		}
	}
	if len(scored) > manifestMaxDynHosts {
		scored = scored[:manifestMaxDynHosts]
	}
	out := make([]string, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.host)
	}
	return out
}

// resolveCellID 读取 config.vdf 的 CellIDServerOverride，读不到按 0（就近）。
func (a *App) resolveCellID() int {
	steamPath := a.games.getSteamPath()
	if steamPath == "" {
		return 0
	}
	data, err := os.ReadFile(filepath.Join(steamPath, "config", "config.vdf"))
	if err != nil {
		return 0
	}
	re := regexp.MustCompile(`"CellIDServerOverride"\s*"(-?\d+)"`)
	if m := re.FindSubmatch(data); m != nil {
		var id int
		if _, err := fmt.Sscanf(string(m[1]), "%d", &id); err == nil && id >= 0 {
			return id
		}
	}
	return 0
}

// fetchManifestCode 按顺位向各上游取 manifest 请求码。
func (a *App) fetchManifestCode(ctx context.Context, depotID uint32, manifestGID string, log func(string, ...interface{})) (uint64, string, error) {
	client := a.games.newHTTPClientWithTimeout(manifestCodeTimeout)
	for _, src := range manifestCodeSources {
		if manifestSrcCoolingDown(src.name) {
			continue
		}
		url := fmt.Sprintf(src.urlTemplate, depotID, manifestGID)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		if src.manifestDexUA {
			req.Header.Set("User-Agent", manifestDexUA)
		} else {
			req.Header.Set("User-Agent", browserUserAgent)
		}
		resp, err := client.Do(req)
		if err != nil {
			manifestSrcMarkFailed(src.name)
			if log != nil {
				log("请求码源 %s 失败: %v，尝试下一个源", src.name, err)
			}
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			manifestSrcMarkFailed(src.name)
			if log != nil {
				log("请求码源 %s 返回 HTTP %d，尝试下一个源", src.name, resp.StatusCode)
			}
			continue
		}
		code := parseManifestCode(string(body), src.steamRunJSON)
		if code == 0 {
			manifestSrcMarkFailed(src.name)
			if log != nil {
				log("请求码源 %s 未返回有效请求码，尝试下一个源", src.name)
			}
			continue
		}
		manifestSrcRecordSuccess(src.name)
		return code, src.name, nil
	}
	return 0, "", fmt.Errorf("所有请求码源均失败")
}

// parseManifestCode 解析请求码：普通源为纯数字；steamrun 为 JSON（取 content）。
func parseManifestCode(body string, steamRunJSON bool) uint64 {
	text := strings.TrimSpace(body)
	if steamRunJSON {
		key := strings.Index(body, `"content"`)
		if key < 0 {
			return 0
		}
		rest := body[key+9:]
		q1 := strings.IndexByte(rest, '"')
		if q1 < 0 {
			return 0
		}
		rest = rest[q1+1:]
		q2 := strings.IndexByte(rest, '"')
		if q2 < 0 {
			return 0
		}
		text = rest[:q2]
	}
	var code uint64
	if _, err := fmt.Sscanf(strings.TrimSpace(text), "%d", &code); err != nil {
		return 0
	}
	return code
}

// unwrapManifestPayload 校验并解包 CDN 返回内容：可能是 ZIP 套壳（单 entry，
// 一般叫 z），里面才是 depotcache 格式的 manifest；合法文件必须以
// D0-17-F6-71 魔数开头，绝不把坏文件（错误页是短 HTML，以 < 开头）存进缓存。
func unwrapManifestPayload(raw []byte) ([]byte, bool) {
	manifest := raw
	if len(raw) >= 4 && raw[0] == 0x50 && raw[1] == 0x4B && raw[2] == 0x03 && raw[3] == 0x04 {
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, false
		}
		var entry *zip.File
		for _, e := range zr.File {
			if e.Name == "z" {
				entry = e
				break
			}
		}
		if entry == nil && len(zr.File) == 1 {
			entry = zr.File[0]
		}
		if entry == nil {
			return nil, false
		}
		rc, err := entry.Open()
		if err != nil {
			return nil, false
		}
		out, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, false
		}
		manifest = out
	}
	if len(manifest) < 32 || manifest[0] == '<' {
		return nil, false
	}
	for i, b := range manifestCDNMagic {
		if manifest[i] != b {
			return nil, false
		}
	}
	return manifest, true
}

// fetchManifestPayload 取回一个 manifest 文件内容（请求码 + CDN 直下）。
// 返回（内容, 来源描述, 错误）。
func (a *App) fetchManifestPayload(ctx context.Context, depotID uint32, manifestGID string, log func(string, ...interface{})) ([]byte, string, error) {
	code, codeSrc, err := a.fetchManifestCode(ctx, depotID, manifestGID, log)
	if err != nil {
		return nil, "", err
	}
	if log != nil {
		log("已获取请求码（源 %s）", codeSrc)
	}

	hosts := a.cdnServerHosts()
	client := a.games.newHTTPClientWithTimeout(manifestCDNTimeout)
	var lastErr string
	for _, host := range hosts {
		url := fmt.Sprintf("https://%s/depot/%d/manifest/%s/5/%d", host, depotID, manifestGID, code)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", browserUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = host + ": " + err.Error()
			continue
		}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			resp.Body.Close()
			lastErr = fmt.Sprintf("%s: HTTP %d", host, resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			lastErr = fmt.Sprintf("%s: HTTP %d", host, resp.StatusCode)
			continue
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = host + ": " + err.Error()
			continue
		}
		manifest, ok := unwrapManifestPayload(data)
		if !ok {
			lastErr = host + ": 内容校验失败"
			continue
		}
		via := host
		if strings.EqualFold(host, fixedCDNHost) {
			via = "官方 CDN"
		}
		return manifest, codeSrc + "+" + via, nil
	}
	if lastErr == "" {
		lastErr = "无可用 CDN 节点"
	}
	return nil, "", fmt.Errorf("%s", lastErr)
}
