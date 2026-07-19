package main

import (
	"encoding/json"
	"fmt"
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
