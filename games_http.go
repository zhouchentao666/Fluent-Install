package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// newHTTPClient creates an HTTP client that honours the system proxy settings.
func (gb *gameBackend) newHTTPClient() *http.Client {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
	}
	// If the user has set a proxy URL in config.json, use it explicitly.
	if proxyURL := gb.getProxyURL(); proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
	}
}

// newHTTPClientWithTimeout behaves like newHTTPClient but with a custom timeout,
// which is useful for cover requests that must fail fast instead of stalling a UI card.
func (gb *gameBackend) newHTTPClientWithTimeout(timeout time.Duration) *http.Client {
	client := gb.newHTTPClient()
	client.Timeout = timeout
	return client
}

// getProxyURL reads Proxy_URL from the local config.json.
func (gb *gameBackend) getProxyURL() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, "config", "config.json"))
	if err != nil {
		return ""
	}
	var config map[string]interface{}
	if err := json.Unmarshal(data, &config); err != nil {
		return ""
	}
	val, ok := config["Proxy_URL"].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(val)
}

// logf writes a message to the application log file with Python-style format.
func (gb *gameBackend) logf(format string, v ...interface{}) {
	dir, err := os.Getwd()
	if err != nil {
		return
	}
	logPath := filepath.Join(dir, "logs", "fluentinstall.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		return
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()

	now := time.Now()
	timestamp := now.Format("15:04:05")
	msg := fmt.Sprintf(format, v...)
	level := gb.detectLogLevel(msg)
	logLine := fmt.Sprintf("%s [%s] %s", timestamp, level, msg)
	fmt.Fprintln(f, logLine)
}

// detectLogLevel determines the log level based on message content (matching Python version).
func (gb *gameBackend) detectLogLevel(msg string) string {
	msgLower := strings.ToLower(msg)
	if strings.Contains(msgLower, "error") || strings.Contains(msgLower, "失败") ||
		strings.Contains(msgLower, "exception") || strings.Contains(msgLower, "异常") {
		return "ERROR"
	}
	if strings.Contains(msgLower, "warning") || strings.Contains(msgLower, "警告") ||
		strings.Contains(msgLower, "skip") || strings.Contains(msgLower, "跳过") {
		return "WARNING"
	}
	return "INFO"
}

// ---- Steam IP-direct helpers (DNS 污染绕过, 参考 Fluent-Install-Not-open-source) ----

// Steam fallback IPs used when all DoH resolvers fail.
var steamFallbackIPs = []string{
	"23.62.115.105",
	"23.62.115.106",
	"104.127.180.127",
	"104.127.180.128",
}

var (
	steamIPCached   string
	steamIPCachedTs time.Time
	steamIPTTL      = 5 * time.Minute
)

// resolveSteamIP resolves the real IP of store.steampowered.com via DNS-over-HTTPS,
// bypassing local DNS pollution. Falls back to a hardcoded Steam CDN IP otherwise.
func (gb *gameBackend) resolveSteamIP() string {
	now := time.Now()
	if steamIPCached != "" && now.Sub(steamIPCachedTs) < steamIPTTL {
		return steamIPCached
	}

	dohServers := []string{
		"https://dns.alidns.com/resolve?name=store.steampowered.com&type=A",
		"https://doh.pub/dns-query?name=store.steampowered.com&type=A",
		"https://dns.google/resolve?name=store.steampowered.com&type=A",
	}
	httpClient := &http.Client{Timeout: 5 * time.Second}
	for _, u := range dohServers {
		req, err := http.NewRequest("GET", u, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := httpClient.Do(req)
		if err != nil {
			continue
		}
		var data struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if decodeErr != nil {
			continue
		}
		for _, ans := range data.Answer {
			if ans.Type == 1 && net.ParseIP(ans.Data) != nil {
				steamIPCached = ans.Data
				steamIPCachedTs = now
				return steamIPCached
			}
		}
	}

	// Fall back to a hardcoded Steam CDN IP.
	for _, ip := range steamFallbackIPs {
		if net.ParseIP(ip) != nil {
			steamIPCached = ip
			steamIPCachedTs = now
			return ip
		}
	}
	return ""
}

// steamIPDirectGet performs an HTTP GET to the given Steam host path using the
// resolved real IP (with the original Host header and skipped certificate
// verification), bypassing DNS pollution entirely. Returns response body on
// HTTP 200, empty string otherwise.
func (gb *gameBackend) steamIPDirectGet(host string, pathQuery string) string {
	ip := gb.resolveSteamIP()
	if ip == "" {
		return ""
	}
	tlsConfig := &tls.Config{InsecureSkipVerify: true}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			return (&net.Dialer{Timeout: 6 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip, "443"))
		},
		TLSClientConfig: tlsConfig,
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: transport}
	req, err := http.NewRequest("GET", "https://"+host+pathQuery, nil)
	if err != nil {
		return ""
	}
	req.Host = host
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	return string(body)
}
