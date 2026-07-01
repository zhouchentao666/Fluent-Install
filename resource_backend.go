package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// ── 数据结构 ─────────────────────────────────────────────────

// Trainer 表示一个 FLiNG 修改器条目。
type Trainer struct {
	GameName    string `json:"game_name"`
	TrainerName string `json:"trainer_name"`
	URL         string `json:"url"`
	Source      string `json:"source"`
	Version     string `json:"version"`
	Author      string `json:"author"`
}

// InstalledTrainer 表示本地已安装的修改器。
type InstalledTrainer struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Exe     string `json:"exe"`
	Source  string `json:"source"`
	Version string `json:"version"`
}

// TrainerResult 报告修改器下载/操作的结果。
type TrainerResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ResourceItem 表示 Resource.json 中的一个资源项。
type ResourceItem struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Size         string            `json:"size"`
	Tags         []string          `json:"tags"`
	DownloadURL  string            `json:"download_url"`
	DownloadURLs map[string]string `json:"download_urls"`
	Filenames    map[string]string `json:"filenames"`
}

// ResourceData 是 Resource.json 的顶层结构。
type ResourceData struct {
	Resources struct {
		Trainers       []ResourceItem `json:"trainers"`
		CrackPatches   []ResourceItem `json:"crack_patches"`
		Tools          []ResourceItem `json:"tools"`
		OtherResources []ResourceItem `json:"other_resources"`
	} `json:"resources"`
}

// ResourceDownloadResult 报告资源下载结果。
type ResourceDownloadResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

// ── 常量 ─────────────────────────────────────────────────────

const (
	trainerCacheTTL = 24 * time.Hour
	trainerCacheKey = "trainer_cache.json"
	trainerDirName  = "trainers"
	resourceFile    = "Resource.json"
)

var (
	archiveURL     = "https://archive.flingtrainer.com/"
	mainAZURL      = "https://flingtrainer.com/all-trainers-a-z/"
	resourceRepo   = "zhouchentao666/Fluent-Install"
	resourceBranch = "main"
	resourceRawURL = "https://raw.githubusercontent.com/" + resourceRepo + "/" + resourceBranch + "/" + resourceFile
)

// resourceBackend 管理修改器和 Resource.json 资源。
type resourceBackend struct {
	mu           sync.Mutex
	cache        []Trainer
	cacheTime    time.Time
	rscCache     *ResourceData
	rscCacheTime time.Time
	jar          http.CookieJar
}

func newResourceBackend() *resourceBackend {
	jar, _ := cookiejar.New(nil)
	return &resourceBackend{jar: jar}
}

func (rb *resourceBackend) appRoot() string {
	cwd, err := os.Getwd()
	if err == nil && isDir(filepath.Join(cwd, "config")) {
		return cwd
	}
	ex, err := os.Executable()
	if err == nil {
		return filepath.Dir(ex)
	}
	cwd, _ = os.Getwd()
	return cwd
}

func (rb *resourceBackend) configDir() string {
	return filepath.Join(rb.appRoot(), "config")
}

func (rb *resourceBackend) trainerDir() string {
	p := filepath.Join(rb.appRoot(), trainerDirName)
	_ = os.MkdirAll(p, 0755)
	return p
}

func (rb *resourceBackend) downloadsDir() string {
	p := filepath.Join(rb.appRoot(), "downloads")
	_ = os.MkdirAll(p, 0755)
	return p
}

func (rb *resourceBackend) httpClient() *http.Client {
	transport := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: transport,
		Jar:       rb.jar,
	}
}

func (rb *resourceBackend) userAgent() string {
	return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Safari/537.36 Edg/129.0.0.0"
}

// ── 修改器搜索 ───────────────────────────────────────────────

// SearchTrainers 在 FLiNG 列表中搜索修改器，首次调用会拉取在线列表。
func (a *App) SearchTrainers(keyword string) []Trainer {
	return a.resources.searchTrainers(keyword)
}

func (rb *resourceBackend) searchTrainers(keyword string) []Trainer {
	keyword = strings.TrimSpace(keyword)
	all, err := rb.refreshTrainerList(false)
	if err != nil {
		return nil
	}
	if keyword == "" {
		return nil
	}

	results := rb.doSearch(keyword, all)
	if len(results) == 0 {
		translated := rb.translateKeyword(keyword)
		if translated != "" && translated != keyword {
			results = rb.doSearch(translated, all)
		}
	}

	if len(results) > 50 {
		results = results[:50]
	}
	return results
}

func (rb *resourceBackend) doSearch(keyword string, trainers []Trainer) []Trainer {
	kwLower := strings.ToLower(keyword)
	var results []Trainer
	for _, t := range trainers {
		if fuzzyMatch(keyword, t.GameName) {
			results = append(results, t)
		}
	}
	sort.SliceStable(results, func(i, j int) bool {
		a, b := strings.ToLower(results[i].GameName), strings.ToLower(results[j].GameName)
		if a == kwLower && b != kwLower {
			return true
		}
		if b == kwLower && a != kwLower {
			return false
		}
		if strings.Contains(a, kwLower) && !strings.Contains(b, kwLower) {
			return true
		}
		return false
	})
	return results
}

// translateKeyword 使用 Bing 翻译对关键词进行中英文互译。
func (rb *resourceBackend) translateKeyword(keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return keyword
	}

	var lfrom, lto string
	if isChineseText(keyword) {
		lfrom, lto = "中文", "English"
	} else {
		lfrom, lto = "English", "中文"
	}

	langFrom := map[string]string{"自动检测": "auto-detect", "中文": "zh-Hans", "English": "en"}
	langTo := map[string]string{"中文": "zh-Hans", "English": "en"}

	baseURL := "https://cn.bing.com/translator?ref=TThis&text=&from=zh-Hans&to=en"
	headers := map[string]string{"User-Agent": rb.userAgent()}
	body, err := rb.httpGetWithHeaders(baseURL, headers)
	if err != nil {
		return keyword
	}
	html := string(body)

	iidRe := regexp.MustCompile(`<div[^>]*id=["']?tta_outGDCont["']?[^>]*data-iid=["']([^"']+)["']`)
	mm := iidRe.FindStringSubmatch(html)
	if len(mm) < 2 {
		return keyword
	}
	dataIid := mm[1]

	igRe := regexp.MustCompile(`IG:"(\w+)"`)
	igMatch := igRe.FindStringSubmatch(html)
	if len(igMatch) < 2 {
		return keyword
	}
	ig := igMatch[1]

	tokenRe := regexp.MustCompile(`var params_AbusePreventionHelper = \[(\d+),"([^"]+)",\d+\];`)
	tokenMatch := tokenRe.FindStringSubmatch(html)
	if len(tokenMatch) < 3 {
		return keyword
	}
	key := tokenMatch[1]
	token := tokenMatch[2]

	transURL := fmt.Sprintf("https://cn.bing.com/ttranslatev3?isVertical=1&&IG=%s&IID=%s", ig, dataIid)
	data := url.Values{}
	data.Set("fromLang", langFrom[lfrom])
	data.Set("to", langTo[lto])
	data.Set("token", token)
	data.Set("key", key)
	data.Set("text", keyword)
	data.Set("tryFetchingGenderDebiasedTranslations", "true")

	req, err := http.NewRequest("POST", transURL, strings.NewReader(data.Encode()))
	if err != nil {
		return keyword
	}
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := rb.httpClient()
	resp, err := client.Do(req)
	if err != nil {
		return keyword
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return keyword
	}

	var result []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil || len(result) == 0 || len(result[0].Translations) == 0 {
		return keyword
	}
	return result[0].Translations[0].Text
}

func isChineseText(text string) bool {
	for _, r := range text {
		if r >= '\u4e00' && r <= '\u9fff' {
			return true
		}
	}
	return false
}

func (rb *resourceBackend) httpGetWithHeaders(reqURL string, headers map[string]string) ([]byte, error) {
	client := rb.httpClient()
	req, _ := http.NewRequest("GET", reqURL, nil)
	req.Header.Set("User-Agent", rb.userAgent())
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

func (rb *resourceBackend) refreshTrainerList(force bool) ([]Trainer, error) {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	if !force && rb.cache != nil && time.Since(rb.cacheTime) < trainerCacheTTL {
		return rb.cache, nil
	}

	cachePath := filepath.Join(rb.configDir(), trainerCacheKey)
	if !force {
		if data, err := os.ReadFile(cachePath); err == nil {
			var cached struct {
				Ts       int64     `json:"ts"`
				Trainers []Trainer `json:"trainers"`
			}
			if json.Unmarshal(data, &cached) == nil && time.Since(time.Unix(cached.Ts, 0)) < trainerCacheTTL {
				rb.cache = cached.Trainers
				rb.cacheTime = time.Unix(cached.Ts, 0)
				return rb.cache, nil
			}
		}
	}

	archive := rb.fetchArchiveList()
	mainList := rb.fetchMainList()
	merged := make(map[string]Trainer)
	for _, t := range archive {
		merged[strings.ToLower(t.GameName)] = t
	}
	for _, t := range mainList {
		merged[strings.ToLower(t.GameName)] = t
	}
	list := make([]Trainer, 0, len(merged))
	for _, t := range merged {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].GameName) < strings.ToLower(list[j].GameName)
	})

	rb.cache = list
	rb.cacheTime = time.Now()
	rb.saveTrainerCache(cachePath, list)
	return list, nil
}

func (rb *resourceBackend) saveTrainerCache(path string, trainers []Trainer) {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	data, _ := json.Marshal(map[string]interface{}{
		"ts":       time.Now().Unix(),
		"trainers": trainers,
	})
	_ = os.WriteFile(path, data, 0644)
}

// fetchArchiveList 抓取 archive.flingtrainer.com 列表。
func (rb *resourceBackend) fetchArchiveList() []Trainer {
	client := rb.httpClient()
	req, _ := http.NewRequest("GET", archiveURL, nil)
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Referer", archiveURL)
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	ignored := map[string]bool{
		"Dying Light The Following Enhanced Edition": true,
		"Monster Hunter World":                       true,
		"Street Fighter V":                           true,
		"World War Z":                                true,
	}
	var results []Trainer
	re := regexp.MustCompile(`<a[^>]*target=['"]?_self['"]?[^>]*href=['"]([^'"]*)['"][^>]*>([^<]+)</a>`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		raw := strings.TrimSpace(string(m[2]))
		if raw == "" {
			continue
		}
		gameName := parseGameName(raw)
		if gameName == "" || ignored[gameName] {
			continue
		}
		href := string(m[1])
		results = append(results, Trainer{
			GameName:    gameName,
			TrainerName: "[FLiNG] " + gameName + " Trainer",
			URL:         resolveURL(archiveURL, href),
			Source:      "archive",
			Version:     "",
			Author:      "FLiNG",
		})
	}
	return results
}

// fetchMainList 抓取 flingtrainer.com/all-trainers-a-z/ 列表。
func (rb *resourceBackend) fetchMainList() []Trainer {
	client := rb.httpClient()
	req, _ := http.NewRequest("GET", mainAZURL, nil)
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Referer", mainAZURL)
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var results []Trainer
	sectionRe := regexp.MustCompile(`(?s)<div[^>]*class=['"]?letter-section['"]?[^>]*>(.*?)</div>\s*</div>`)
	liRe := regexp.MustCompile(`(?s)<li[^>]*>.*?<a[^>]*href=['"]([^'"]*)['"][^>]*>([^<]+)</a>.*?</li>`)
	for _, sec := range sectionRe.FindAllSubmatch(body, -1) {
		for _, m := range liRe.FindAllSubmatch(sec[1], -1) {
			raw := strings.TrimSpace(string(m[2]))
			gameName := strings.TrimSuffix(raw, " Trainer")
			if gameName == "" {
				continue
			}
			results = append(results, Trainer{
				GameName:    gameName,
				TrainerName: "[FLiNG] " + gameName + " Trainer",
				URL:         resolveURL(mainAZURL, string(m[1])),
				Source:      "main",
				Version:     "",
				Author:      "FLiNG",
			})
		}
	}
	return results
}

// ── 修改器下载 ───────────────────────────────────────────────

// DownloadTrainer 下载并解压选中的修改器。
func (a *App) DownloadTrainer(trainer Trainer) TrainerResult {
	return a.resources.downloadTrainer(trainer, a.emitTrainerLog)
}

func (rb *resourceBackend) downloadTrainer(trainer Trainer, logFn func(string)) TrainerResult {
	name := sanitizeFileName(trainer.TrainerName)
	if name == "" {
		name = sanitizeFileName(trainer.GameName)
	}
	source := trainer.Source
	if logFn != nil {
		logFn("正在获取下载链接...")
	}

	dlURL, err := rb.resolveTrainerURL(trainer)
	if err != nil {
		return TrainerResult{Success: false, Message: err.Error()}
	}
	if logFn != nil {
		logFn("正在下载: " + name)
	}

	tmpDir := filepath.Join(os.TempDir(), "FluentInstallTrainer")
	_ = os.MkdirAll(tmpDir, 0755)

	tmpFile, err := rb.downloadTrainerFile(dlURL, source, tmpDir, func(down, tot int64) {
		rb.emitProgress("trainer:download:progress", down, tot)
	}, logFn)
	if err != nil {
		// 主站/归档下载失败时回退到 archive 搜索
		if trainer.GameName != "" {
			if logFn != nil {
				logFn("下载失败，尝试从 archive 搜索...")
			}
			if fallbackURL := rb.searchArchiveDownload(trainer.GameName); fallbackURL != "" {
				tmpFile, err = rb.downloadTrainerFile(fallbackURL, "archive", tmpDir, func(down, tot int64) {
					rb.emitProgress("trainer:download:progress", down, tot)
				}, logFn)
			}
		}
		if err != nil {
			return TrainerResult{Success: false, Message: "下载失败: " + err.Error()}
		}
	}

	// 修正扩展名（部分响应未返回正确文件名）
	ext := strings.ToLower(filepath.Ext(tmpFile))
	if fixed := detectExtensionByHeader(tmpFile); fixed != "" {
		if ext == "" || !isKnownArchiveExt(ext) {
			ext = fixed
			newPath := tmpFile + fixed
			_ = os.Rename(tmpFile, newPath)
			tmpFile = newPath
		}
	}

	extractedDir := filepath.Join(tmpDir, "extracted")
	_ = os.RemoveAll(extractedDir)
	_ = os.MkdirAll(extractedDir, 0755)

	switch ext {
	case ".zip":
		if logFn != nil {
			logFn("正在解压...")
		}
		if err := unzip(tmpFile, extractedDir); err != nil {
			z7, _ := find7z()
			if z7 != "" {
				if logFn != nil {
					logFn("ZIP 解压失败，尝试 7-Zip...")
				}
				err = exec7zExtract(z7, tmpFile, extractedDir)
			}
			if err != nil {
				return TrainerResult{Success: false, Message: "解压失败: " + err.Error()}
			}
		}
		_ = os.Remove(tmpFile)
	case ".rar", ".7z":
		z7, tool := find7z()
		if z7 == "" {
			return TrainerResult{Success: false, Message: "请安装 7-Zip 来解压 " + ext + " 文件"}
		}
		if logFn != nil {
			logFn("正在解压 " + ext + " (" + tool + ")...")
		}
		if err := exec7zExtract(z7, tmpFile, extractedDir); err != nil {
			return TrainerResult{Success: false, Message: "解压失败: " + err.Error()}
		}
		_ = os.Remove(tmpFile)
	default:
		_ = moveFile(tmpFile, filepath.Join(extractedDir, filepath.Base(tmpFile)))
	}

	destDir := filepath.Join(rb.trainerDir(), name)
	_ = os.MkdirAll(destDir, 0755)

	// 处理说明文件夹
	instructionsSrc := filepath.Join(extractedDir, "gcm-instructions")
	if isDir(instructionsSrc) {
		instructionsDst := filepath.Join(destDir, "gcm-instructions")
		_ = os.RemoveAll(instructionsDst)
		_ = moveDirContents(instructionsSrc, instructionsDst)
		if logFn != nil {
			logFn("检测到说明文件夹，将一起移动")
		}
	}

	// 处理多版本文件夹结构
	entries, _ := os.ReadDir(extractedDir)
	var rootFiles []os.DirEntry
	var folders []os.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			folders = append(folders, e)
		} else {
			rootFiles = append(rootFiles, e)
		}
	}
	hasExecutableRoot := false
	for _, e := range rootFiles {
		low := strings.ToLower(e.Name())
		if strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, ".ct") || strings.HasSuffix(low, ".cetrainer") || strings.HasSuffix(low, ".png") {
			hasExecutableRoot = true
			break
		}
	}

	if !hasExecutableRoot && len(folders) > 0 {
		for _, folder := range folders {
			if folder.Name() == "gcm-instructions" {
				continue
			}
			safeName := sanitizeFileName(folder.Name())
			versionDest := filepath.Join(rb.trainerDir(), name+" "+safeName)
			_ = os.MkdirAll(versionDest, 0755)
			_ = moveDirContents(filepath.Join(extractedDir, folder.Name()), versionDest)
		}
		_ = os.RemoveAll(destDir)
		if logFn != nil {
			logFn("✅ 下载完成（多版本）")
		}
		return TrainerResult{Success: true, Message: "下载成功（多版本）"}
	}

	_ = moveDirContents(extractedDir, destDir)
	info := map[string]string{
		"game_name": trainer.GameName,
		"source":    trainer.Source,
		"version":   trainer.Version,
		"author":    trainer.Author,
	}
	_ = os.WriteFile(filepath.Join(destDir, "gcm_info.json"), mustJSON(info), 0644)
	if logFn != nil {
		logFn("✅ 下载完成: " + destDir)
	}
	return TrainerResult{Success: true, Message: "下载成功"}
}

// downloadTrainerFile 下载修改器文件，若返回 HTML 页面则递归解析真实下载链接。
func (rb *resourceBackend) downloadTrainerFile(fileURL, source, destDir string, progress func(int64, int64), logFn func(string)) (string, error) {
	return rb.downloadTrainerFileWithDepth(fileURL, source, destDir, "", progress, logFn, 0)
}

func (rb *resourceBackend) downloadTrainerFileWithDepth(fileURL, source, destDir, referer string, progress func(int64, int64), logFn func(string), depth int) (string, error) {
	if depth > 3 {
		return "", fmt.Errorf("重定向次数过多")
	}

	client := rb.httpClient()
	client.Timeout = 3 * time.Minute
	req, err := http.NewRequest("GET", fileURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Accept", "*/*")
	if referer != "" {
		req.Header.Set("Referer", referer)
	} else if strings.Contains(fileURL, "flingtrainer.com") {
		req.Header.Set("Referer", mainAZURL)
	} else {
		req.Header.Set("Referer", archiveURL)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	peek := make([]byte, 8192)
	n, _ := resp.Body.Read(peek)
	peek = peek[:n]
	trim := bytes.TrimSpace(peek)
	isHTML := strings.Contains(contentType, "text/html") ||
		bytes.HasPrefix(trim, []byte("<!DOCTYPE")) ||
		bytes.HasPrefix(trim, []byte("<html")) ||
		bytes.HasPrefix(trim, []byte("<?xml"))

	if isHTML {
		rest, _ := io.ReadAll(resp.Body)
		body := append(peek, rest...)
		if logFn != nil {
			logFn("下载的是页面，尝试解析下载链接...")
		}
		src := source
		if src == "" {
			src = sourceFromURL(fileURL)
		}
		if direct := rb.extractDownloadURLFromHTML(body, fileURL, src); direct != "" && direct != fileURL {
			if logFn != nil {
				logFn("找到实际下载链接: " + direct)
			}
			return rb.downloadTrainerFileWithDepth(direct, source, destDir, fileURL, progress, logFn, depth+1)
		}
		return "", fmt.Errorf("无法解析下载链接，网站结构可能已更改")
	}

	fname := fileNameFromResponse(resp)
	if fname == "" {
		fname = pathFromURL(fileURL)
	}
	destPath := filepath.Join(destDir, fname)
	out, err := os.Create(destPath)
	if err != nil {
		return "", err
	}
	defer out.Close()

	total, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	downloaded := int64(len(peek))
	if _, err := out.Write(peek); err != nil {
		return "", err
	}
	if progress != nil {
		progress(downloaded, total)
	}

	buf := make([]byte, 8192)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return "", werr
			}
			downloaded += int64(n)
			if progress != nil {
				progress(downloaded, total)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return destPath, nil
}

func detectExtensionByHeader(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	header := make([]byte, 8)
	n, _ := f.Read(header)
	header = header[:n]
	if bytes.HasPrefix(header, []byte("PK\x03\x04")) {
		return ".zip"
	}
	if bytes.HasPrefix(header, []byte("Rar!")) {
		return ".rar"
	}
	if bytes.HasPrefix(header, []byte("7z\xBC\xAF\x27\x1C")) {
		return ".7z"
	}
	return ""
}

func isKnownArchiveExt(ext string) bool {
	return ext == ".zip" || ext == ".rar" || ext == ".7z" || ext == ".exe" || ext == ".ct" || ext == ".cetrainer"
}

func (rb *resourceBackend) resolveTrainerURL(trainer Trainer) (string, error) {
	u := trainer.URL
	source := trainer.Source
	gameName := trainer.GameName
	if source == "archive" && u != "" {
		if strings.HasSuffix(strings.ToLower(u), ".zip") || strings.HasSuffix(strings.ToLower(u), ".rar") ||
			strings.HasSuffix(strings.ToLower(u), ".exe") || strings.HasSuffix(strings.ToLower(u), ".7z") || strings.Contains(u, "/files/") {
			return u, nil
		}
		return rb.parseArchiveDownloadPage(u)
	}
	if source == "main" && u != "" {
		return rb.parseMainDownloadPage(u, gameName)
	}
	return "", fmt.Errorf("该修改器暂无下载链接")
}

func (rb *resourceBackend) parseArchiveDownloadPage(pageURL string) (string, error) {
	body, err := rb.httpGet(pageURL, archiveURL)
	if err != nil {
		return "", err
	}
	if link := rb.extractDownloadURLFromHTML(body, pageURL, "archive"); link != "" {
		return link, nil
	}
	return "", fmt.Errorf("无法解析下载链接")
}

func (rb *resourceBackend) parseMainDownloadPage(pageURL, gameName string) (string, error) {
	body, err := rb.httpGet(pageURL, mainAZURL)
	if err != nil {
		return "", err
	}
	if link := rb.extractDownloadURLFromHTML(body, pageURL, "main"); link != "" {
		return link, nil
	}
	// 主站未找到时回退到 archive 搜索
	if gameName != "" {
		if link := rb.searchArchiveDownload(gameName); link != "" {
			return link, nil
		}
	}
	return "", fmt.Errorf("无法解析下载链接")
}

// extractDownloadURLFromHTML 从 HTML 页面中提取真实下载链接，尽量覆盖 FLiNG 主站
// 的 _self 按钮、Cloudflare/下载倒计时页、JS 中的链接等多种情况。
func (rb *resourceBackend) extractDownloadURLFromHTML(body []byte, baseURL, source string) string {
	base := baseURL
	if source == "main" && !strings.Contains(base, "flingtrainer.com") {
		base = mainAZURL
	}
	if source == "archive" && !strings.Contains(base, "archive.flingtrainer.com") {
		base = archiveURL
	}

	lowBody := bytes.ToLower(body)

	// 1. main 站：target="_self" 且包含 flingtrainer.com 的链接
	if source == "main" {
		re := regexp.MustCompile(`<a[^>]*target=['"]?_self['"]?[^>]*href=['"]([^'"]*)['"]`)
		for _, m := range re.FindAllSubmatch(body, -1) {
			href := string(m[1])
			if href != "" && strings.Contains(href, "flingtrainer.com") {
				return resolveURL(base, href)
			}
		}
	}

	// 2. archive 站：target="_self" 任意非空链接
	if source == "archive" {
		re := regexp.MustCompile(`<a[^>]*target=['"]?_self['"]?[^>]*href=['"]([^'"]*)['"]`)
		for _, m := range re.FindAllSubmatch(body, -1) {
			href := string(m[1])
			if href != "" {
				return resolveURL(base, href)
			}
		}
	}

	// 3. 直接压缩包/可执行文件链接
	re := regexp.MustCompile(`<a[^>]*href=['"]([^'"]*\.(?:zip|rar|7z|exe))['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		return resolveURL(base, string(m[1]))
	}

	// 4. 含 files/download 的链接
	re = regexp.MustCompile(`<a[^>]*href=['"]([^'"]*(?:/files/|download)[^'"]*)['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		return resolveURL(base, string(m[1]))
	}

	// 5. form action（主站常见）
	re = regexp.MustCompile(`(?is)<form[^>]*action=['"]([^'"]*)['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		href := string(m[1])
		if href != "" && (source == "archive" || strings.Contains(strings.ToLower(href), "flingtrainer")) {
			return resolveURL(base, href)
		}
	}

	// 6. data-url / data-href
	re = regexp.MustCompile(`(?is)<[^>]*(?:data-url|data-href)=['"]([^'"]+)['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		href := string(m[1])
		if strings.Contains(href, "flingtrainer") || strings.Contains(strings.ToLower(href), ".zip") {
			return resolveURL(base, href)
		}
	}

	// 7. meta refresh
	re = regexp.MustCompile(`(?is)<meta[^>]*http-equiv=['"]?refresh['"]?[^>]*content=['"][^'"]*url=([^'"\s]+)`)
	if m := re.FindSubmatch(body); m != nil {
		return resolveURL(base, string(m[1]))
	}

	// 8. JS 中的下载链接 / window.location / url: '...'
	jsPatterns := []string{
		`(?is)['"]([^'"]*flingtrainer[^'"]*\.(?:zip|rar|7z))['"]`,
		`(?is)['"]([^'"]*download[^'"]*\.(?:zip|rar|7z))['"]`,
		`(?is)window\.location\s*=\s*['"]([^'"]+)['"]`,
		`(?is)document\.location\s*=\s*['"]([^'"]+)['"]`,
		`(?is)location\.href\s*=\s*['"]([^'"]+)['"]`,
		`(?is)url:\s*['"]([^'"]+)['"]`,
	}
	for _, pattern := range jsPatterns {
		re = regexp.MustCompile(pattern)
		for _, m := range re.FindAllSubmatch(body, -1) {
			href := string(m[1])
			if strings.HasPrefix(href, "http") || strings.Contains(strings.ToLower(href), ".zip") || strings.Contains(strings.ToLower(href), ".rar") || strings.Contains(strings.ToLower(href), ".7z") {
				return resolveURL(base, href)
			}
		}
	}

	// 9. 按钮 onclick 中的压缩包链接
	re = regexp.MustCompile(`(?is)<button[^>]*onclick=['"]([^'"]*)['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		href := string(m[1])
		re2 := regexp.MustCompile(`['"]([^'"]+\.(?:zip|rar|7z|exe))['"]`)
		if mm := re2.FindStringSubmatch(href); mm != nil {
			return resolveURL(base, mm[1])
		}
	}

	// 10. 文本中包含 download 的链接
	re = regexp.MustCompile(`<a[^>]*href=['"]([^'"]*)['"][^>]*>([^<]*(?:download|Download|下载)[^<]*)</a>`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		return resolveURL(base, string(m[1]))
	}

	// 11. 如果页面是 JS 挑战页（常见 Cloudflare 纯脚本），尝试在脚本中找任意 URL
	if bytes.Contains(lowBody, []byte("challenge")) || bytes.Contains(lowBody, []byte("cf-browser-verification")) {
		re = regexp.MustCompile(`(?is)['"](https?://[^'"]+flingtrainer[^'"]+)['"]`)
		for _, m := range re.FindAllSubmatch(body, -1) {
			return string(m[1])
		}
	}

	return ""
}

func (rb *resourceBackend) downloadFile(fileURL, destDir string, progress func(int64, int64)) (string, int64, error) {
	return rb.downloadFileWithReferer(fileURL, destDir, "", progress, 0)
}

func (rb *resourceBackend) downloadFileWithReferer(fileURL, destDir, referer string, progress func(int64, int64), depth int) (string, int64, error) {
	if depth > 3 {
		return "", 0, fmt.Errorf("重定向次数过多")
	}

	client := rb.httpClient()
	client.Timeout = 3 * time.Minute
	req, err := http.NewRequest("GET", fileURL, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Accept", "*/*")
	if referer != "" {
		req.Header.Set("Referer", referer)
	} else if strings.Contains(fileURL, "flingtrainer.com") {
		req.Header.Set("Referer", mainAZURL)
	} else {
		req.Header.Set("Referer", archiveURL)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	// 检测是否返回 HTML 页面而非文件
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(contentType, "text/html") || bytes.HasPrefix(bytes.TrimSpace(body), []byte("<!DOCTYPE")) || bytes.HasPrefix(bytes.TrimSpace(body), []byte("<html")) {
		if direct := rb.extractDownloadURLFromHTML(body, fileURL, sourceFromURL(fileURL)); direct != "" && direct != fileURL {
			return rb.downloadFileWithReferer(direct, destDir, fileURL, progress, depth+1)
		}
		return "", 0, fmt.Errorf("下载的是 HTML 页面，未找到实际文件链接")
	}

	fname := fileNameFromResponse(resp)
	if fname == "" {
		fname = pathFromURL(fileURL)
	}
	destPath := filepath.Join(destDir, fname)
	out, err := os.Create(destPath)
	if err != nil {
		return "", 0, err
	}
	defer out.Close()

	total, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	buf := make([]byte, 8192)
	var downloaded int64
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			_, werr := out.Write(buf[:n])
			if werr != nil {
				return "", 0, werr
			}
			downloaded += int64(n)
			if progress != nil {
				progress(downloaded, total)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", 0, err
		}
	}
	return destPath, total, nil
}

func (rb *resourceBackend) findDirectLinkFromHTML(body []byte, baseURL string) (string, error) {
	if link := rb.extractDownloadURLFromHTML(body, baseURL, sourceFromURL(baseURL)); link != "" {
		return link, nil
	}
	return "", fmt.Errorf("未找到直接链接")
}

// httpGet 发送 GET 请求并返回响应体。
func (rb *resourceBackend) httpGet(url, referer string) ([]byte, error) {
	client := rb.httpClient()
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", rb.userAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// searchArchiveDownload 在 archive.flingtrainer.com 搜索游戏名并返回第一个压缩包链接。
func (rb *resourceBackend) searchArchiveDownload(gameName string) string {
	q := url.QueryEscape(strings.ReplaceAll(gameName, " ", "+"))
	searchURL := "https://archive.flingtrainer.com/search?q=" + q
	body, err := rb.httpGet(searchURL, archiveURL)
	if err != nil {
		return ""
	}
	re := regexp.MustCompile(`<a[^>]*href=['"]([^'"]*\.(?:zip|rar|7z|exe))['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		return resolveURL(archiveURL, string(m[1]))
	}
	re = regexp.MustCompile(`<a[^>]*href=['"]([^'"]*(?:/files/|download)[^'"]*)['"]`)
	for _, m := range re.FindAllSubmatch(body, -1) {
		return resolveURL(archiveURL, string(m[1]))
	}
	return ""
}

func sourceFromURL(u string) string {
	if strings.Contains(u, "flingtrainer.com") && !strings.Contains(u, "archive.flingtrainer.com") {
		return "main"
	}
	return "archive"
}

func pathFromURL(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return "trainer.bin"
	}
	base := filepath.Base(parsed.Path)
	if base == "" || base == "/" {
		return "trainer.bin"
	}
	return sanitizeFileName(base)
}

// ── 已安装修改器管理 ─────────────────────────────────────────

// ListInstalledTrainers 返回本地已安装的修改器列表。
func (a *App) ListInstalledTrainers() []InstalledTrainer {
	return a.resources.listInstalledTrainers()
}

func (rb *resourceBackend) listInstalledTrainers() []InstalledTrainer {
	base := rb.trainerDir()
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var result []InstalledTrainer
	defaultExts := map[string]bool{".exe": true, ".ct": true, ".cetrainer": true}
	for _, entry := range entries {
		path := filepath.Join(base, entry.Name())
		if entry.IsDir() {
			info := map[string]string{}
			if data, err := os.ReadFile(filepath.Join(path, "gcm_info.json")); err == nil {
				_ = json.Unmarshal(data, &info)
			}
			customExt := info["extension"]
			targetExts := []string{}
			if customExt != "" && customExt != "none" {
				targetExts = append(targetExts, "."+customExt)
			} else {
				for ext := range defaultExts {
					targetExts = append(targetExts, ext)
				}
			}
			var exe string
			for _, ext := range targetExts {
				if exe != "" {
					break
				}
				files, _ := os.ReadDir(path)
				for _, f := range files {
					if !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ext) {
						exe = filepath.Join(path, f.Name())
						break
					}
				}
			}
			result = append(result, InstalledTrainer{
				Name:    entry.Name(),
				Path:    path,
				Exe:     exe,
				Source:  info["source"],
				Version: info["version"],
			})
		} else {
			if defaultExts[strings.ToLower(filepath.Ext(entry.Name()))] {
				result = append(result, InstalledTrainer{
					Name: entry.Name(),
					Path: path,
					Exe:  path,
				})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result
}

// LaunchTrainer 启动已安装的修改器。
func (a *App) LaunchTrainer(path string) bool {
	return a.resources.launchTrainer(path)
}

func (rb *resourceBackend) launchTrainer(path string) bool {
	if path == "" {
		return false
	}
	if isDir(path) {
		_ = exec.Command("explorer", path).Start()
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	verb := "open"
	if ext == ".exe" {
		verb = "runas"
	}
	dir := filepath.Dir(path)
	err := windows.ShellExecute(0, windows.StringToUTF16Ptr(verb), windows.StringToUTF16Ptr(path), nil, windows.StringToUTF16Ptr(dir), windows.SW_SHOWNORMAL)
	return err == nil
}

// DeleteTrainer 删除已安装的修改器。
func (a *App) DeleteTrainer(path string) bool {
	return a.resources.deleteTrainer(path)
}

func (rb *resourceBackend) deleteTrainer(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if info.IsDir() {
		_ = os.RemoveAll(path)
		return true
	}
	parent := filepath.Dir(path)
	if filepath.Base(parent) == strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)) {
		_ = os.RemoveAll(parent)
		return true
	}
	_ = os.Remove(path)
	return true
}

// OpenTrainerFolder 在资源管理器中打开修改器目录。
func (a *App) OpenTrainerFolder() {
	_ = exec.Command("explorer", a.resources.trainerDir()).Start()
}

// ── Resource.json 资源 ───────────────────────────────────────

// LoadResourceJSON 加载 Resource.json，force=true 时强制刷新在线数据。
func (a *App) LoadResourceJSON(force bool) ResourceData {
	return a.resources.loadResourceJSON(force)
}

func (rb *resourceBackend) loadResourceJSON(force bool) ResourceData {
	rb.mu.Lock()
	defer rb.mu.Unlock()

	if !force && rb.rscCache != nil && time.Since(rb.rscCacheTime) < trainerCacheTTL {
		return *rb.rscCache
	}

	localPath := filepath.Join(rb.configDir(), resourceFile)
	if !force {
		if data, err := os.ReadFile(localPath); err == nil {
			var rsc ResourceData
			if json.Unmarshal(data, &rsc) == nil {
				rb.rscCache = &rsc
				rb.rscCacheTime = time.Now()
				return rsc
			}
		}
	}

	// 并行请求所有镜像，避免顺序超时导致加载过慢。
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	urls := rb.resourceJSONURLs(force)
	resultCh := make(chan []byte, 1)
	var wg sync.WaitGroup

	for _, u := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "Fluent-Install")
			req.Header.Set("Accept", "application/json")
			client := &http.Client{
				Timeout:   10 * time.Second,
				Transport: rb.httpClient().Transport,
			}
			resp, err := client.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return
			}
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return
			}
			var rsc ResourceData
			if json.Unmarshal(body, &rsc) != nil {
				return
			}
			select {
			case resultCh <- body:
			default:
			}
		}(u)
	}

	go func() {
		wg.Wait()
		close(resultCh)
	}()

	if body, ok := <-resultCh; ok {
		var rsc ResourceData
		if json.Unmarshal(body, &rsc) == nil {
			rb.rscCache = &rsc
			rb.rscCacheTime = time.Now()
			_ = os.MkdirAll(filepath.Dir(localPath), 0755)
			_ = os.WriteFile(localPath, body, 0644)
			return rsc
		}
	}

	// 兜底：返回本地文件或空结构
	if data, err := os.ReadFile(localPath); err == nil {
		var rsc ResourceData
		if json.Unmarshal(data, &rsc) == nil {
			rb.rscCache = &rsc
			rb.rscCacheTime = time.Now()
			return rsc
		}
	}
	empty := ResourceData{}
	rb.rscCache = &empty
	rb.rscCacheTime = time.Now()
	_ = os.MkdirAll(filepath.Dir(localPath), 0755)
	_ = os.WriteFile(localPath, []byte(`{"resources":{"trainers":[],"crack_patches":[],"tools":[],"other_resources":[]}}`), 0644)
	return empty
}

func (rb *resourceBackend) resourceJSONURLs(force bool) []string {
	rawURL := resourceRawURL
	blobURL := "https://github.com/" + resourceRepo + "/blob/" + resourceBranch + "/" + resourceFile
	mirrors := []string{
		"https://gh-proxy.org/" + rawURL,
		"https://cdn.gh-proxy.org/" + rawURL,
		"https://edgeone.gh-proxy.org/" + rawURL,
		"https://ghp.ci/" + rawURL,
		"https://github.chenc.dev/" + blobURL,
		"https://gh.akass.cn/" + resourceRepo + "/" + resourceBranch + "/" + resourceFile,
	}
	var urls []string
	if isChineseLocale() {
		urls = append(mirrors, rawURL)
	} else {
		urls = append([]string{rawURL}, mirrors...)
	}
	if !force {
		return urls
	}
	out := make([]string, 0, len(urls))
	ts := time.Now().Unix()
	for _, u := range urls {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		out = append(out, fmt.Sprintf("%s%s_t=%d", u, sep, ts))
	}
	return out
}

// DownloadResource 下载 Resource.json 中的资源文件。
func (a *App) DownloadResource(item ResourceItem) ResourceDownloadResult {
	return a.resources.downloadResource(item, a.emitResourceLog)
}

func (rb *resourceBackend) downloadResource(item ResourceItem, logFn func(string)) ResourceDownloadResult {
	url, filename := rb.resolveResourceDownload(item)
	if url == "" {
		return ResourceDownloadResult{Success: false, Message: "无法解析下载地址"}
	}

	savePath, err := rb.promptSavePath(filename)
	if err != nil || savePath == "" {
		return ResourceDownloadResult{Success: false, Message: "用户取消保存"}
	}

	if logFn != nil {
		logFn("开始下载: " + filename)
		logFn("保存路径: " + savePath)
	}

	client := rb.httpClient()
	client.Timeout = 5 * time.Minute
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", rb.userAgent())
	resp, err := client.Do(req)
	if err != nil {
		return ResourceDownloadResult{Success: false, Message: "下载失败: " + err.Error()}
	}
	defer resp.Body.Close()

	out, err := os.Create(savePath)
	if err != nil {
		return ResourceDownloadResult{Success: false, Message: "创建文件失败: " + err.Error()}
	}
	defer out.Close()

	total, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	buf := make([]byte, 8192)
	var downloaded int64
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			_, werr := out.Write(buf[:n])
			if werr != nil {
				return ResourceDownloadResult{Success: false, Message: "写入文件失败: " + werr.Error()}
			}
			downloaded += int64(n)
			rb.emitProgress("resource:download:progress", downloaded, total)
			if logFn != nil && total > 0 {
				pct := int(float64(downloaded) / float64(total) * 100)
				logFn(fmt.Sprintf("下载进度: %.1fMB / %.1fMB (%d%%)", float64(downloaded)/1024/1024, float64(total)/1024/1024, pct))
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return ResourceDownloadResult{Success: false, Message: "下载失败: " + err.Error()}
		}
	}
	if logFn != nil {
		logFn("下载完成!")
	}
	rb.emitProgress("resource:download:progress", downloaded, downloaded)
	return ResourceDownloadResult{Success: true, Message: "下载完成", Path: savePath}
}

func (rb *resourceBackend) resolveResourceDownload(item ResourceItem) (string, string) {
	name := item.Name
	if name == "" {
		name = "resource"
	}
	if len(item.DownloadURLs) > 0 {
		arch := "amd64"
		if runtime.GOARCH == "arm64" {
			arch = "arm64"
		}
		u := item.DownloadURLs[arch]
		if u == "" {
			u = item.DownloadURLs["amd64"]
		}
		if u != "" {
			if len(item.Filenames) > 0 {
				name = item.Filenames[arch]
				if name == "" {
					name = item.Filenames["amd64"]
				}
			}
			return u, sanitizeFileName(name)
		}
	}
	return item.DownloadURL, sanitizeFileName(name)
}

func (rb *resourceBackend) promptSavePath(filename string) (string, error) {
	if appInstance == nil || appInstance.app == nil {
		return "", fmt.Errorf("应用未初始化")
	}
	selection, err := appInstance.app.Dialog.SaveFile().
		SetFilename(filename).
		SetDirectory(rb.downloadsDir()).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return selection, nil
}

// ── 事件与工具 ───────────────────────────────────────────────

var appInstance *App

func (a *App) emitTrainerLog(msg string) {
	if a.app == nil {
		return
	}
	a.app.Event.Emit("trainer:download:log", msg)
}

func (a *App) emitResourceLog(msg string) {
	if a.app == nil {
		return
	}
	a.app.Event.Emit("resource:download:log", msg)
}

func (rb *resourceBackend) emitProgress(event string, downloaded, total int64) {
	if appInstance == nil || appInstance.app == nil {
		return
	}
	appInstance.app.Event.Emit(event, map[string]int64{
		"downloaded": downloaded,
		"total":      total,
	})
}

// sanitizeFileName 替换 Windows 非法文件名字符。
func sanitizeFileName(name string) string {
	if name == "" {
		return "unknown"
	}
	replacer := strings.NewReplacer(
		"\\", "_", "/", "_", ":", "_", "*", "_",
		"?", "_", `"`, "_", "<", "_", ">", "_", "|", "_",
	)
	return strings.TrimSpace(replacer.Replace(name))
}

// parseGameName 从 FLiNG 文件名中提取游戏名。
func parseGameName(raw string) string {
	re := regexp.MustCompile(`(?i)(\s+v[\d.]+.*|\.v[\d].*|\s+\d+\.\d+\.\d+.*|\s+Plus\s+\d+.*|Build\s+\d+.*|\d+\.\d+-Update.*|Update\s+\d+.*|\(Update\s.*|\s+Early\s+Access.*|\.Early\.Access.*|-FLiNG$|\s+Fixed$|\s+Updated.*)`)
	name := re.ReplaceAllString(raw, "")
	name = strings.ReplaceAll(name, "_", ": ")
	name = strings.TrimSpace(name)
	if name == "Bright.Memory.Episode.1" {
		name = "Bright Memory: Episode 1"
	}
	return name
}

// fuzzyMatch 简单的模糊匹配（清理标点和空格后包含比较）。
func fuzzyMatch(keyword, target string) bool {
	if strings.Contains(strings.ToLower(target), strings.ToLower(keyword)) {
		return true
	}
	k := sanitizeForMatch(keyword)
	t := sanitizeForMatch(target)
	return strings.Contains(t, k)
}

func sanitizeForMatch(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' {
			continue
		}
		if isPunct(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isPunct(r rune) bool {
	return (r >= '!' && r <= '/') || (r >= ':' && r <= '@') || (r >= '[' && r <= '`') || (r >= '{' && r <= '~')
}

// resolveURL 将相对 URL 转为绝对 URL。
func resolveURL(base, ref string) string {
	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		return ref
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ref
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return baseURL.ResolveReference(refURL).String()
}

// fileNameFromResponse 从响应头或 URL 中提取文件名。
func fileNameFromResponse(resp *http.Response) string {
	cd := resp.Header.Get("Content-Disposition")
	if cd != "" {
		if idx := strings.Index(cd, "filename*="); idx != -1 {
			name := strings.TrimSpace(cd[idx+10:])
			name = strings.Trim(name, `"'`)
			if strings.Contains(strings.ToUpper(name), "UTF-8'") {
				parts := strings.SplitN(name, "'", 3)
				if len(parts) == 3 {
					name = parts[2]
				}
			}
			if decoded, err := url.QueryUnescape(name); err == nil {
				name = decoded
			}
			return name
		}
		if idx := strings.Index(cd, "filename="); idx != -1 {
			name := strings.TrimSpace(cd[idx+9:])
			name = strings.Trim(name, `"'`)
			return name
		}
	}
	u := resp.Request.URL.Path
	name := filepath.Base(u)
	if decoded, err := url.QueryUnescape(name); err == nil {
		name = decoded
	}
	if name == "" || name == "/" {
		name = "download"
	}
	return name
}

func unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	_ = os.MkdirAll(dest, 0755)
	for _, f := range r.File {
		fpath := filepath.Join(dest, f.Name)
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(fpath, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(fpath), 0755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(fpath)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func find7z() (string, string) {
	candidates := []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	}
	for _, p := range candidates {
		if fileExists(p) {
			return p, "7z"
		}
	}
	return "", ""
}

func exec7zExtract(z7, archive, dest string) error {
	_ = os.MkdirAll(dest, 0755)
	cmd := exec.Command(z7, "x", "-y", archive, "-o"+dest)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

// moveFile 移动文件，跨卷时复制后删除。
func moveFile(src, dst string) error {
	_ = os.MkdirAll(filepath.Dir(dst), 0755)
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}

// moveDirContents 将 src 目录内容移动到 dst。
func moveDirContents(src, dst string) error {
	_ = os.MkdirAll(dst, 0755)
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		sPath := filepath.Join(src, entry.Name())
		dPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := moveDirContents(sPath, dPath); err != nil {
				return err
			}
			_ = os.RemoveAll(sPath)
			continue
		}
		if err := moveFile(sPath, dPath); err != nil {
			return err
		}
	}
	return nil
}

func mustJSON(v interface{}) []byte {
	data, _ := json.MarshalIndent(v, "", "  ")
	return data
}

func isChineseLocale() bool {
	// 简单通过系统区域判断是否国内环境
	return strings.HasPrefix(strings.ToLower(os.Getenv("LANG")), "zh") ||
		strings.ToLower(os.Getenv("LC_ALL")) == "zh_cn"
}
