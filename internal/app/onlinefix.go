package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/transform"
)

// OnlineFix patch browser/downloader.
//
// The source site (online-fix.me) has no JSON API: search results, article
// details and the Apache directory listings are all HTML. It also enforces a
// minimum delay between requests and requires the directory page to be opened
// in the same session (with a matching Referer) before a file can be fetched.

const (
	onlineFixSiteRoot    = "https://online-fix.me"
	onlineFixRequestGap  = 3 * time.Second
	onlineFixHTTPTimeout = 60 * time.Second
	onlineFixChunkSize   = 64 * 1024
	onlineFixMaxPageSize = 12 << 20

	// onlineFixArchivePassword is the site-wide password of every patch archive.
	onlineFixArchivePassword = "online-fix.me"
	// onlineFixInstructionFile is written next to the downloaded patch files.
	onlineFixInstructionFile = "使用说明 (必看).txt"
)

var onlineFixUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

// OnlineFixSearchItem is one search result row.
type OnlineFixSearchItem struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	VersionText string `json:"version_text"`
	Source      string `json:"source"`
	UpdatedText string `json:"updated_text"`
	Cover       string `json:"cover"`
}

// OnlineFixFile is one patch file inside the "Fix Repair" directory.
type OnlineFixFile struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	SizeText string `json:"size_text"`
	DateText string `json:"date_text"`
}

// OnlineFixDetail is the parsed article detail page.
type OnlineFixDetail struct {
	Title          string          `json:"title"`
	ArticleURL     string          `json:"article_url"`
	GameDirName    string          `json:"game_dir_name"`
	UploadsBaseURL string          `json:"uploads_base_url"`
	VersionText    string          `json:"version_text"`
	Source         string          `json:"source"`
	UpdatedText    string          `json:"updated_text"`
	Instructions   string          `json:"instructions"`
	Files          []OnlineFixFile `json:"files"`
}

// OnlineFixSearchResult is returned by SearchOnlineFix.
type OnlineFixSearchResult struct {
	Success bool                  `json:"success"`
	Message string                `json:"message"`
	Items   []OnlineFixSearchItem `json:"items"`
}

// OnlineFixDetailResult is returned by GetOnlineFixDetail.
type OnlineFixDetailResult struct {
	Success bool             `json:"success"`
	Message string           `json:"message"`
	Detail  *OnlineFixDetail `json:"detail"`
}

// OnlineFixDownloadRequest describes what StartOnlineFixDownload should fetch.
// Supplying the already parsed detail avoids re-requesting the article page.
type OnlineFixDownloadRequest struct {
	ArticleURL     string          `json:"article_url"`
	GameDirName    string          `json:"game_dir_name"`
	Title          string          `json:"title"`
	VersionText    string          `json:"version_text"`
	Source         string          `json:"source"`
	Instructions   string          `json:"instructions"`
	UploadsBaseURL string          `json:"uploads_base_url"`
	Files          []OnlineFixFile `json:"files"`
}

// OnlineFixProgress is emitted through "onlinefix:download:progress".
type OnlineFixProgress struct {
	Percent    float64 `json:"percent"`
	FileName   string  `json:"file_name"`
	FileIndex  int     `json:"file_index"`
	FileCount  int     `json:"file_count"`
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
}

// OnlineFixDownloadResult is emitted through "onlinefix:download:done".
type OnlineFixDownloadResult struct {
	Success    bool     `json:"success"`
	Message    string   `json:"message"`
	Dir        string   `json:"dir"`
	Downloaded int      `json:"downloaded"`
	Total      int      `json:"total"`
	Files      []string `json:"files"`
}

// OnlineFixDownloadEntry describes one cached patch folder.
type OnlineFixDownloadEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	FileCount  int    `json:"file_count"`
	SizeBytes  int64  `json:"size_bytes"`
	ModifiedAt string `json:"modified_at"`
}

// OnlineFixLogEntry mirrors the launcher log entry shape so the UI can reuse a
// single log renderer.
type OnlineFixLogEntry struct {
	Time    string `json:"time"`
	Message string `json:"message"`
	Level   string `json:"level"`
}

type onlineFixPacer struct {
	mu   sync.Mutex
	last time.Time
}

func (p *onlineFixPacer) wait(ctx context.Context) error {
	for {
		p.mu.Lock()
		remain := onlineFixRequestGap - time.Since(p.last)
		if remain <= 0 {
			p.last = time.Now()
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		if remain > 250*time.Millisecond {
			remain = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(remain):
		}
	}
}

var onlineFixGlobalPacer = &onlineFixPacer{}

type onlineFixService struct {
	mu          sync.Mutex
	downloading bool
	cancel      context.CancelFunc
	logFn       func(OnlineFixLogEntry)
	cfg         *configManager
}

func newOnlineFixService(cfg *configManager) *onlineFixService {
	return &onlineFixService{cfg: cfg}
}

func (s *onlineFixService) setLogFn(fn func(OnlineFixLogEntry)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logFn = fn
}

func (s *onlineFixService) log(msg, level string) {
	if level == "" {
		level = "info"
	}
	entry := OnlineFixLogEntry{
		Time:    time.Now().Format("15:04:05"),
		Message: msg,
		Level:   level,
	}
	s.mu.Lock()
	fn := s.logFn
	s.mu.Unlock()
	if fn != nil {
		fn(entry)
	}
}

// proxy returns the configured proxy URL. An empty string means "follow the
// system proxy", matching the rest of the app.
func (s *onlineFixService) proxy() string {
	if s.cfg == nil {
		return ""
	}
	return strings.TrimSpace(s.cfg.Get().OnlineProxy)
}

func (s *onlineFixService) newClient() (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: onlineFixHTTPTimeout,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	if proxy := s.proxy(); proxy != "" {
		parsed, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("代理地址无效: %w", err)
		}
		transport.Proxy = http.ProxyURL(parsed)
	}
	// No overall client timeout: patch archives can take longer than a minute.
	// Header and handshake timeouts keep a stalled request from hanging forever.
	return &http.Client{
		Transport: transport,
		Jar:       jar,
	}, nil
}

func (s *onlineFixService) rootDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return filepath.Join("config", "onlinefix")
	}
	return filepath.Join(cwd, "config", "onlinefix")
}

func (s *onlineFixService) targetDir(name string) string {
	return filepath.Join(s.rootDir(), sanitizeOnlineFixName(name))
}

// ── HTTP helpers ─────────────────────────────────────────────

func (s *onlineFixService) fetch(ctx context.Context, client *http.Client, rawURL, referer string) ([]byte, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, errors.New("请求地址为空")
	}
	if err := onlineFixGlobalPacer.wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", onlineFixUserAgent)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("请求过于频繁（HTTP 401），请稍后重试")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, onlineFixMaxPageSize))
	if err != nil {
		return nil, err
	}
	return body, nil
}

// ── HTML helpers ─────────────────────────────────────────────

// decodeOnlineFixPage converts the windows-1251 page body to UTF-8. A small
// number of pages already declare UTF-8, so the header is inspected first.
func decodeOnlineFixPage(body []byte) string {
	head := body
	if len(head) > 4096 {
		head = head[:4096]
	}
	lower := strings.ToLower(string(head))
	if strings.Contains(lower, "charset=utf-8") || strings.Contains(lower, `charset="utf-8"`) {
		return string(body)
	}
	if out, _, err := transform.Bytes(charmap.Windows1251.NewDecoder(), body); err == nil {
		return string(out)
	}
	return string(body)
}

func parseOnlineFixHTML(body []byte) *html.Node {
	doc, err := html.Parse(strings.NewReader(decodeOnlineFixPage(body)))
	if err != nil {
		return nil
	}
	return doc
}

func ofxWalk(n *html.Node, visit func(*html.Node) bool) {
	if n == nil {
		return
	}
	if !visit(n) {
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		ofxWalk(child, visit)
	}
}

func ofxFindAll(root *html.Node, pred func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	ofxWalk(root, func(n *html.Node) bool {
		if pred(n) {
			out = append(out, n)
		}
		return true
	})
	return out
}

func ofxFindFirst(root *html.Node, pred func(*html.Node) bool) *html.Node {
	var found *html.Node
	ofxWalk(root, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if pred(n) {
			found = n
			return false
		}
		return true
	})
	return found
}

func ofxAttr(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func ofxHasClass(n *html.Node, class string) bool {
	if n == nil {
		return false
	}
	for _, field := range strings.Fields(ofxAttr(n, "class")) {
		if strings.EqualFold(field, class) {
			return true
		}
	}
	return false
}

func ofxIsTag(n *html.Node, tag string) bool {
	return n != nil && n.Type == html.ElementNode && strings.EqualFold(n.Data, tag)
}

// ofxClean collapses whitespace and non-breaking spaces.
func ofxClean(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.Join(strings.Fields(s), " ")
}

func ofxNodeText(n *html.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	ofxWalk(n, func(node *html.Node) bool {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			return false
		}
		if node.Type == html.ElementNode {
			switch strings.ToLower(node.Data) {
			case "script", "style":
				return false
			}
		}
		return true
	})
	return ofxClean(b.String())
}

// ofxTextWithBreaks keeps line breaks so the Russian instructions stay
// readable (html <br> and block elements become newlines).
func ofxTextWithBreaks(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node == nil {
			return
		}
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			return
		}
		if node.Type != html.ElementNode {
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				walk(child)
			}
			return
		}
		name := strings.ToLower(node.Data)
		if name == "script" || name == "style" {
			return
		}
		if name == "br" {
			b.WriteString("\n")
			return
		}
		block := name == "p" || name == "div" || name == "li" ||
			(len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6')
		if block {
			b.WriteString("\n")
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if block {
			b.WriteString("\n")
		}
	}
	walk(n)
	text := strings.ReplaceAll(b.String(), "\u00a0", " ")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	text = strings.Join(lines, "\n")
	text = regexp.MustCompile(`\n{3,}`).ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

func ofxAncestor(n *html.Node, pred func(*html.Node) bool) *html.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if pred(p) {
			return p
		}
	}
	return nil
}

func ofxAbsURL(href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	lower := strings.ToLower(href)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return href
	}
	if strings.HasPrefix(href, "//") {
		return "https:" + href
	}
	return onlineFixSiteRoot + "/" + strings.TrimPrefix(href, "/")
}

// ── Search ───────────────────────────────────────────────────

// SearchOnlineFix searches the patch site case-insensitively (the site's own
// search is case-sensitive, so the raw, lower-case and upper-case queries are
// merged).
func (a *App) SearchOnlineFix(query string) OnlineFixSearchResult {
	return a.onlinefix.searchPatches(query)
}

func (s *onlineFixService) searchPatches(query string) OnlineFixSearchResult {
	q := strings.TrimSpace(query)
	if q == "" {
		return OnlineFixSearchResult{Success: false, Message: "请输入游戏名称"}
	}

	variants := make([]string, 0, 3)
	for _, v := range []string{q, strings.ToLower(q), strings.ToUpper(q)} {
		if v == "" {
			continue
		}
		duplicate := false
		for _, existing := range variants {
			if existing == v {
				duplicate = true
				break
			}
		}
		if !duplicate {
			variants = append(variants, v)
		}
	}

	client, err := s.newClient()
	if err != nil {
		return OnlineFixSearchResult{Success: false, Message: err.Error()}
	}
	defer client.CloseIdleConnections()

	merged := make(map[string]OnlineFixSearchItem)
	order := make([]string, 0, 16)
	var lastErr error
	for _, v := range variants {
		s.log("-> 搜索联机补丁: "+v, "info")
		items, err := s.searchOnce(client, v)
		if err != nil {
			lastErr = err
			s.log("⚠ 搜索失败: "+err.Error(), "warning")
			continue
		}
		for _, item := range items {
			if _, ok := merged[item.URL]; ok {
				continue
			}
			merged[item.URL] = item
			order = append(order, item.URL)
		}
	}

	items := make([]OnlineFixSearchItem, 0, len(order))
	for _, key := range order {
		items = append(items, merged[key])
	}
	if len(items) == 0 {
		msg := "未找到该游戏的联机补丁"
		if lastErr != nil {
			msg = "搜索失败: " + lastErr.Error()
		}
		s.log("❌ "+msg, "error")
		return OnlineFixSearchResult{Success: false, Message: msg}
	}
	s.log(fmt.Sprintf("✅ 找到 %d 个联机补丁", len(items)), "success")
	return OnlineFixSearchResult{Success: true, Items: items}
}

func (s *onlineFixService) searchOnce(client *http.Client, query string) ([]OnlineFixSearchItem, error) {
	searchURL := onlineFixSiteRoot + "/index.php?do=search&subaction=search&story=" + url.QueryEscape(strings.TrimSpace(query))
	body, err := s.fetch(context.Background(), client, searchURL, "")
	if err != nil {
		return nil, err
	}
	doc := parseOnlineFixHTML(body)
	if doc == nil {
		return nil, errors.New("页面解析失败")
	}
	return parseOnlineFixSearchPage(doc), nil
}

// parseOnlineFixSearchPage extracts result rows from a DLE search page.
func parseOnlineFixSearchPage(doc *html.Node) []OnlineFixSearchItem {
	if doc == nil {
		return nil
	}
	containers := ofxFindAll(doc, func(n *html.Node) bool {
		return ofxIsTag(n, "div") && ofxHasClass(n, "news-search")
	})

	var results []OnlineFixSearchItem
	for _, container := range containers {
		links := ofxFindAll(container, func(n *html.Node) bool {
			return ofxIsTag(n, "a") && ofxHasClass(n, "big-link")
		})
		for _, link := range links {
			href := strings.TrimSpace(ofxAttr(link, "href"))
			if href == "" {
				continue
			}
			article := ofxAncestor(link, func(n *html.Node) bool {
				return ofxIsTag(n, "div") && ofxHasClass(n, "article")
			})
			if article == nil {
				continue
			}
			title := ofxNodeText(ofxFindFirst(article, func(n *html.Node) bool {
				return ofxIsTag(n, "h2") && ofxHasClass(n, "title")
			}))
			if title == "" {
				continue
			}

			source := ""
			previewLinks := ofxFindAll(article, func(n *html.Node) bool {
				return ofxIsTag(n, "a") && ofxAttr(n, "href") != ""
			})
			for _, link := range previewLinks {
				h := ofxAttr(link, "href")
				if strings.Contains(h, "/files/progs/") || strings.Contains(h, "/programs/") {
					source = ofxNodeText(link)
					break
				}
			}

			version := ofxNodeText(ofxFindFirst(article, func(n *html.Node) bool {
				return ofxIsTag(n, "div") && ofxHasClass(n, "edit")
			}))
			timeNode := ofxFindFirst(article, func(n *html.Node) bool {
				return ofxIsTag(n, "time") && ofxAttr(n, "datetime") != ""
			})
			updated := ""
			if timeNode != nil {
				updated = ofxAttr(timeNode, "datetime")
			}
			cover := ""
			if img := ofxFindFirst(article, func(n *html.Node) bool {
				return ofxIsTag(n, "img")
			}); img != nil {
				cover = ofxAttr(img, "data-src")
				if cover == "" {
					cover = ofxAttr(img, "src")
				}
				cover = ofxAbsURL(cover)
			}

			results = append(results, OnlineFixSearchItem{
				Title:       title,
				URL:         ofxAbsURL(href),
				VersionText: version,
				Source:      source,
				UpdatedText: updated,
				Cover:       cover,
			})
		}
	}
	return results
}

// ── Detail ───────────────────────────────────────────────────

// GetOnlineFixDetail parses an article page and its "Fix Repair" file list.
func (a *App) GetOnlineFixDetail(articleURL string) OnlineFixDetailResult {
	return a.onlinefix.getDetail(articleURL)
}

func (s *onlineFixService) getDetail(articleURL string) OnlineFixDetailResult {
	articleURL = strings.TrimSpace(articleURL)
	if articleURL == "" {
		return OnlineFixDetailResult{Success: false, Message: "缺少页面地址"}
	}

	client, err := s.newClient()
	if err != nil {
		return OnlineFixDetailResult{Success: false, Message: err.Error()}
	}
	defer client.CloseIdleConnections()

	body, err := s.fetch(context.Background(), client, articleURL, "")
	if err != nil {
		s.log("❌ 读取补丁详情失败: "+err.Error(), "error")
		return OnlineFixDetailResult{Success: false, Message: err.Error()}
	}
	doc := parseOnlineFixHTML(body)
	if doc == nil {
		return OnlineFixDetailResult{Success: false, Message: "页面解析失败"}
	}

	detail, parseMsg := parseOnlineFixDetailPage(doc, articleURL)
	if detail == nil {
		return OnlineFixDetailResult{Success: false, Message: parseMsg}
	}

	files := s.listFilesWithClient(context.Background(), client, detail.UploadsBaseURL+"Fix%20Repair/", "")
	if len(files) == 0 {
		s.log("⚠ 补丁目录为空，可能站点临时不可用", "warning")
	}

	detail.Files = files
	s.log(fmt.Sprintf("✅ 已获取补丁详情: %s（%d 个文件）", detail.Title, len(files)), "success")
	return OnlineFixDetailResult{Success: true, Detail: detail}
}

// parseOnlineFixDetailPage extracts every article field except the file list
// (which needs an extra directory request). It returns nil plus a user-facing
// message when the page is not a patch article.
func parseOnlineFixDetailPage(doc *html.Node, articleURL string) (*OnlineFixDetail, string) {
	if doc == nil {
		return nil, "页面解析失败"
	}

	title := ofxNodeText(ofxFindFirst(doc, func(n *html.Node) bool {
		return ofxIsTag(n, "h1") && ofxAttr(n, "id") == "news-title"
	}))
	if title == "" {
		return nil, "无法识别补丁页面"
	}

	version := ofxNodeText(ofxFindFirst(doc, func(n *html.Node) bool {
		return ofxIsTag(n, "div") && ofxHasClass(n, "lightedited")
	}))

	source := ""
	for _, link := range ofxFindAll(doc, func(n *html.Node) bool {
		return ofxIsTag(n, "a") && ofxAttr(n, "href") != ""
	}) {
		h := ofxAttr(link, "href")
		if strings.Contains(h, "/files/progs/") || strings.Contains(h, "/programs/") {
			source = ofxNodeText(link)
			break
		}
	}

	updated := ofxNodeText(ofxFindFirst(doc, func(n *html.Node) bool {
		return ofxAttr(n, "itemprop") == "dateModified"
	}))
	if updated == "" {
		if timeNode := ofxFindFirst(doc, func(n *html.Node) bool {
			return ofxIsTag(n, "time") && ofxAttr(n, "datetime") != ""
		}); timeNode != nil {
			updated = ofxAttr(timeNode, "datetime")
		}
	}

	uploadsBase := ""
	for _, link := range ofxFindAll(doc, func(n *html.Node) bool {
		if !ofxIsTag(n, "a") || ofxAttr(n, "href") == "" {
			return false
		}
		return ofxAncestor(n, func(p *html.Node) bool {
			return ofxIsTag(p, "div") && ofxHasClass(p, "quote")
		}) != nil
	}) {
		href := strings.TrimSpace(ofxAttr(link, "href"))
		if !strings.Contains(href, "online-fix.me:2053") {
			continue
		}
		lower := strings.ToLower(href)
		if strings.Contains(lower, "/uploads/") && !strings.Contains(lower, "/torrents/") {
			uploadsBase = href
			break
		}
	}
	if uploadsBase == "" {
		return nil, "该页面没有可用的联机补丁文件"
	}
	if !strings.HasSuffix(uploadsBase, "/") {
		uploadsBase += "/"
	}

	instructions := extractOnlineFixInstructions(ofxTextWithBreaks(ofxFindFirst(doc, func(n *html.Node) bool {
		return ofxAttr(n, "itemprop") == "articleBody"
	})))

	dirName := sanitizeOnlineFixName(dirNameFromURL(uploadsBase))
	if dirName == "unknown" {
		dirName = sanitizeOnlineFixName(title)
	}

	return &OnlineFixDetail{
		Title:          title,
		ArticleURL:     articleURL,
		GameDirName:    dirName,
		UploadsBaseURL: uploadsBase,
		VersionText:    version,
		Source:         source,
		UpdatedText:    updated,
		Instructions:   instructions,
	}, ""
}

// ListOnlineFixFiles returns the files of an Apache directory listing.
func (a *App) ListOnlineFixFiles(dirURL string) OnlineFixDetailResult {
	files := a.onlinefix.listFiles(dirURL)
	detail := &OnlineFixDetail{UploadsBaseURL: dirURL, Files: files}
	if len(files) == 0 {
		return OnlineFixDetailResult{Success: false, Message: "未读取到补丁文件", Detail: detail}
	}
	return OnlineFixDetailResult{Success: true, Detail: detail}
}

func (s *onlineFixService) listFiles(dirURL string) []OnlineFixFile {
	client, err := s.newClient()
	if err != nil {
		s.log("❌ "+err.Error(), "error")
		return nil
	}
	defer client.CloseIdleConnections()
	return s.listFilesWithClient(context.Background(), client, dirURL, "")
}

func (s *onlineFixService) listFilesWithClient(ctx context.Context, client *http.Client, dirURL, referer string) []OnlineFixFile {
	dirURL = strings.TrimSpace(dirURL)
	if dirURL == "" {
		return nil
	}
	if !strings.HasSuffix(dirURL, "/") {
		dirURL += "/"
	}
	body, err := s.fetch(ctx, client, dirURL, referer)
	if err != nil {
		s.log("⚠ 读取补丁目录失败: "+err.Error(), "warning")
		return nil
	}
	doc := parseOnlineFixHTML(body)
	if doc == nil {
		return nil
	}
	return parseOnlineFixDirectory(doc, dirURL)
}

// parseOnlineFixDirectory turns an Apache "pre" listing into patch files.
func parseOnlineFixDirectory(doc *html.Node, dirURL string) []OnlineFixFile {
	if doc == nil {
		return nil
	}
	if !strings.HasSuffix(dirURL, "/") {
		dirURL += "/"
	}
	var files []OnlineFixFile
	for _, pre := range ofxFindAll(doc, func(n *html.Node) bool { return ofxIsTag(n, "pre") }) {
		for _, link := range ofxFindAll(pre, func(n *html.Node) bool {
			return ofxIsTag(n, "a") && ofxAttr(n, "href") != ""
		}) {
			href := strings.TrimSpace(ofxAttr(link, "href"))
			if href == "" || href == "../" || href == "./" {
				continue
			}
			name := href
			if decoded, err := url.PathUnescape(strings.TrimSuffix(href, "/")); err == nil {
				name = decoded
			}
			tail := ofxNodeText(link.NextSibling)
			dateText, sizeText := "", ""
			if m := onlineFixSizeRe.FindStringSubmatch(tail); m != nil {
				dateText, sizeText = m[1], m[2]
			}
			fileURL := dirURL + href
			if strings.HasPrefix(href, "http") {
				fileURL = href
			}
			files = append(files, OnlineFixFile{
				Name:     name,
				URL:      fileURL,
				SizeText: sizeText,
				DateText: dateText,
			})
		}
	}
	return files
}

var onlineFixSizeRe = regexp.MustCompile(`(\d{2}-[A-Za-z]{3}-\d{4}\s+\d{2}:\d{2})\s+([\d.]+[KMG]?)`)

// extractOnlineFixInstructions returns the "Как запускать / Как играть" block
// of the Russian article body.
func extractOnlineFixInstructions(bodyText string) string {
	text := strings.TrimSpace(bodyText)
	if text == "" {
		return ""
	}
	lower := strings.ToLower(text)
	start := -1
	for _, marker := range []string{"как запускать", "как играть"} {
		if idx := strings.Index(lower, strings.ToLower(marker)); idx >= 0 {
			start = idx
			break
		}
	}
	if start < 0 {
		runes := []rune(text)
		if len(runes) > 6000 {
			runes = runes[:6000]
		}
		return strings.TrimSpace(string(runes))
	}

	end := len(text)
	for _, marker := range []string{"кооператив", "мультиплеер", "достижения", "примечание", "важно:", "дополнительно"} {
		if idx := strings.Index(lower[start+5:], strings.ToLower(marker)); idx >= 0 {
			abs := start + 5 + idx
			if abs > start && abs < end {
				end = abs
			}
		}
	}
	out := strings.TrimSpace(text[start:end])
	runes := []rune(out)
	if len(runes) > 8000 {
		runes = runes[:8000]
	}
	return strings.TrimSpace(string(runes))
}

func dirNameFromURL(rawURL string) string {
	trimmed := strings.TrimSuffix(strings.TrimSpace(rawURL), "/")
	if trimmed == "" {
		return ""
	}
	idx := strings.LastIndex(trimmed, "/")
	seg := trimmed
	if idx >= 0 {
		seg = trimmed[idx+1:]
	}
	if decoded, err := url.PathUnescape(seg); err == nil {
		return decoded
	}
	return seg
}

var onlineFixNameRe = regexp.MustCompile(`[\\/:*?"<>|\r\n\t]+`)

func sanitizeOnlineFixName(name string) string {
	clean := onlineFixNameRe.ReplaceAllString(strings.TrimSpace(name), "_")
	clean = strings.Trim(clean, " .")
	if clean == "" {
		return "unknown"
	}
	return clean
}

// ── Download ─────────────────────────────────────────────────

// StartOnlineFixDownload starts an asynchronous patch download. Progress is
// reported through "onlinefix:download:progress" and completion through
// "onlinefix:download:done".
func (a *App) StartOnlineFixDownload(req OnlineFixDownloadRequest) OnlineFixDownloadResult {
	return a.onlinefix.startDownload(req)
}

func (s *onlineFixService) startDownload(req OnlineFixDownloadRequest) OnlineFixDownloadResult {
	files := make([]OnlineFixFile, 0, len(req.Files))
	for _, f := range req.Files {
		if strings.TrimSpace(f.URL) != "" {
			files = append(files, f)
		}
	}
	req.Files = files

	if len(req.Files) == 0 && strings.TrimSpace(req.ArticleURL) == "" {
		return OnlineFixDownloadResult{Success: false, Message: "没有可下载的补丁文件"}
	}

	s.mu.Lock()
	if s.downloading {
		s.mu.Unlock()
		return OnlineFixDownloadResult{Success: false, Message: "已有补丁正在下载，请先取消"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.downloading = true
	s.cancel = cancel
	s.mu.Unlock()

	name := sanitizeOnlineFixName(req.GameDirName)
	if strings.TrimSpace(req.GameDirName) == "" {
		name = sanitizeOnlineFixName(req.Title)
	}
	dir := filepath.Join(s.rootDir(), name)
	s.log("-> 开始下载联机补丁: "+name, "info")

	go s.runDownload(ctx, req, dir)
	return OnlineFixDownloadResult{
		Success: true,
		Message: "开始下载补丁",
		Dir:     dir,
		Total:   len(req.Files),
	}
}

// CancelOnlineFixDownload cancels the running download, if any.
func (a *App) CancelOnlineFixDownload() bool {
	return a.onlinefix.cancelDownload()
}

func (s *onlineFixService) cancelDownload() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.downloading || s.cancel == nil {
		return false
	}
	s.cancel()
	return true
}

func (s *onlineFixService) runDownload(ctx context.Context, req OnlineFixDownloadRequest, dir string) {
	result := OnlineFixDownloadResult{Success: false, Dir: dir, Total: len(req.Files)}
	defer func() {
		s.mu.Lock()
		s.downloading = false
		s.cancel = nil
		s.mu.Unlock()
		if a := appInstance; a != nil && a.app != nil {
			a.app.Event.Emit("onlinefix:download:done", result)
		}
	}()

	client, err := s.newClient()
	if err != nil {
		result.Message = err.Error()
		s.log("❌ "+err.Error(), "error")
		return
	}
	defer client.CloseIdleConnections()

	if len(req.Files) == 0 {
		detailRes := s.getDetail(req.ArticleURL)
		if !detailRes.Success || detailRes.Detail == nil {
			result.Message = detailRes.Message
			return
		}
		req.Files = detailRes.Detail.Files
		result.Total = len(req.Files)
		if req.GameDirName == "" {
			req.GameDirName = detailRes.Detail.GameDirName
		}
		if req.UploadsBaseURL == "" {
			req.UploadsBaseURL = detailRes.Detail.UploadsBaseURL
		}
		if req.Title == "" {
			req.Title = detailRes.Detail.Title
		}
		if req.Instructions == "" {
			req.Instructions = detailRes.Detail.Instructions
		}
		if req.VersionText == "" {
			req.VersionText = detailRes.Detail.VersionText
		}
		if req.Source == "" {
			req.Source = detailRes.Detail.Source
		}
	}
	if len(req.Files) == 0 {
		result.Message = "没有可下载的补丁文件"
		s.log("❌ "+result.Message, "error")
		return
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		result.Message = "创建下载目录失败: " + err.Error()
		s.log("❌ "+result.Message, "error")
		return
	}

	referer := req.UploadsBaseURL + "Fix%20Repair/"
	if req.UploadsBaseURL == "" {
		referer = req.Files[0].URL
		if idx := strings.LastIndex(referer, "/"); idx > 0 {
			referer = referer[:idx+1]
		}
	}

	// Warm up the download session on the directory page. Failures are not
	// fatal: the file request itself reports the real problem.
	if _, err := s.fetch(ctx, client, referer, ""); err != nil && ctx.Err() == nil {
		s.log("⚠ 预热补丁目录失败: "+err.Error(), "warning")
	}

	count := len(req.Files)
	downloadedFiles := make([]string, 0, count)
	for index, file := range req.Files {
		if err := ctx.Err(); err != nil {
			result.Message = "下载已取消"
			s.log("⚠ 下载已取消", "warning")
			return
		}
		fileName := file.Name
		if fileName == "" {
			fileName = dirNameFromURL(file.URL)
		}
		dest := filepath.Join(dir, sanitizeOnlineFixName(fileName))
		s.log(fmt.Sprintf("-> [%d/%d] %s", index+1, count, fileName), "info")
		if err := s.downloadFile(ctx, client, file.URL, referer, dest, index, count, func(p OnlineFixProgress) {
			s.emitProgress(p)
		}); err != nil {
			if errors.Is(err, context.Canceled) {
				result.Message = "下载已取消"
				s.log("⚠ 下载已取消", "warning")
				return
			}
			result.Message = fmt.Sprintf("下载 %s 失败: %s", fileName, err.Error())
			s.log("❌ "+result.Message, "error")
			return
		}
		downloadedFiles = append(downloadedFiles, dest)
	}

	instructionPath := filepath.Join(dir, onlineFixInstructionFile)
	if err := os.WriteFile(instructionPath, []byte(buildOnlineFixInstructions(req)), 0644); err != nil {
		s.log("⚠ 写入使用说明失败: "+err.Error(), "warning")
	} else {
		downloadedFiles = append(downloadedFiles, instructionPath)
	}

	result.Success = true
	result.Message = fmt.Sprintf("补丁下载完成，共 %d 个文件", count)
	result.Downloaded = count
	result.Files = downloadedFiles
	s.log("✅ "+result.Message, "success")
	s.log("-> 保存位置: "+dir, "info")
	s.emitProgress(OnlineFixProgress{Percent: 100, FileIndex: count, FileCount: count})
}

func (s *onlineFixService) emitProgress(p OnlineFixProgress) {
	if a := appInstance; a != nil && a.app != nil {
		a.app.Event.Emit("onlinefix:download:progress", p)
	}
}

func (s *onlineFixService) downloadFile(
	ctx context.Context,
	client *http.Client,
	fileURL, referer, dest string,
	index, count int,
	progress func(OnlineFixProgress),
) error {
	if err := onlineFixGlobalPacer.wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", onlineFixUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/html") {
		return errors.New("站点返回了网页而不是文件，请稍后重试")
	}

	total := resp.ContentLength
	tmp := dest + ".part"
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}

	var done int64
	lastReport := time.Now()
	buf := make([]byte, onlineFixChunkSize)
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			_ = os.Remove(tmp)
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				out.Close()
				_ = os.Remove(tmp)
				return err
			}
			done += int64(n)
			if progress != nil && (time.Since(lastReport) > 150*time.Millisecond || done == total) {
				lastReport = time.Now()
				percent := 0.0
				if total > 0 {
					percent = (float64(index) + float64(done)/float64(total)) / float64(count) * 100
				}
				progress(OnlineFixProgress{
					Percent:    percent,
					FileName:   filepath.Base(dest),
					FileIndex:  index + 1,
					FileCount:  count,
					Downloaded: done,
					Total:      total,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			out.Close()
			_ = os.Remove(tmp)
			if errors.Is(readErr, context.Canceled) {
				return readErr
			}
			return readErr
		}
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// Windows os.Rename does not overwrite an existing file.
	if fileExists(dest) {
		_ = os.Remove(dest)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if progress != nil {
		progress(OnlineFixProgress{
			Percent:    float64(index+1) / float64(count) * 100,
			FileName:   filepath.Base(dest),
			FileIndex:  index + 1,
			FileCount:  count,
			Downloaded: done,
			Total:      total,
		})
	}
	return nil
}

func buildOnlineFixInstructions(req OnlineFixDownloadRequest) string {
	lines := []string{
		"以下为 OnlineFix 官方俄文使用说明，请自行翻译查看：",
		"",
	}
	if req.Title != "" {
		lines = append(lines, "游戏："+req.Title)
	}
	if req.VersionText != "" {
		lines = append(lines, "版本："+req.VersionText)
	}
	if req.Source != "" {
		lines = append(lines, "来源："+req.Source)
	}
	if req.ArticleURL != "" {
		lines = append(lines, "原文地址："+req.ArticleURL)
	}
	lines = append(lines, "补丁压缩包解压密码："+onlineFixArchivePassword)
	lines = append(lines, "")
	if strings.TrimSpace(req.Instructions) != "" {
		lines = append(lines, req.Instructions)
	} else {
		lines = append(lines, "（本补丁未附带使用说明）")
	}
	return strings.Join(lines, "\n") + "\n"
}

// ── Cache management ─────────────────────────────────────────

// GetOnlineFixDownloads lists the cached patch folders under config/onlinefix.
func (a *App) GetOnlineFixDownloads() []OnlineFixDownloadEntry {
	return a.onlinefix.listDownloads()
}

func (s *onlineFixService) listDownloads() []OnlineFixDownloadEntry {
	root := s.rootDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return []OnlineFixDownloadEntry{}
	}
	out := make([]OnlineFixDownloadEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		item := OnlineFixDownloadEntry{Name: entry.Name(), Path: path}
		_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, statErr := d.Info()
			if statErr == nil {
				item.SizeBytes += info.Size()
				item.FileCount++
			}
			return nil
		})
		if info, err := entry.Info(); err == nil {
			item.ModifiedAt = info.ModTime().Format("2006-01-02 15:04")
		}
		out = append(out, item)
	}
	return out
}

// OpenOnlineFixFolder opens a cached patch folder in Explorer.
func (a *App) OpenOnlineFixFolder(name string) error {
	return a.onlinefix.openFolder(name)
}

func (s *onlineFixService) openFolder(name string) error {
	path := s.targetDir(name)
	if !isDir(path) {
		path = s.rootDir()
	}
	if err := os.MkdirAll(path, 0755); err != nil {
		return err
	}
	return exec.Command("explorer", path).Start()
}

// DeleteOnlineFixDownload removes a cached patch folder.
func (a *App) DeleteOnlineFixDownload(name string) bool {
	return a.onlinefix.deleteDownload(name)
}

func (s *onlineFixService) deleteDownload(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return false
	}
	return os.RemoveAll(filepath.Join(s.rootDir(), name)) == nil
}

// GetOnlineProxy returns the configured patch-site proxy.
func (a *App) GetOnlineProxy() string {
	if a.config == nil {
		return ""
	}
	return a.config.Get().OnlineProxy
}

// SetOnlineProxy stores the patch-site proxy. An empty value follows the
// system proxy (the default).
func (a *App) SetOnlineProxy(proxy string) error {
	if a.config == nil {
		return errors.New("配置未初始化")
	}
	proxy = strings.TrimSpace(proxy)
	if proxy != "" {
		parsed, err := url.Parse(proxy)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "socks5") {
			return errors.New("代理地址无效，请填写 http://127.0.0.1:7890 这样的地址")
		}
	}
	cfg := a.config.Get()
	cfg.OnlineProxy = proxy
	if err := a.config.Set(cfg); err != nil {
		return err
	}
	if a.app != nil {
		a.app.Event.Emit("config:changed", cfg)
	}
	return nil
}

// hasDownloaded reports whether a patch folder already exists for the game.
func (s *onlineFixService) hasDownloaded(name string) bool {
	return isDir(s.targetDir(name))
}
