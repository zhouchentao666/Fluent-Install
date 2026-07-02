package main

import (
	"archive/zip"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	ostRepo       = "OpenSteam001/OpenSteamTool"
	ostReleaseAPI = "https://api.github.com/repos/" + ostRepo + "/releases/latest"
)

// OSTManifest records which files were installed by FluentInstall so they can be
// removed cleanly during uninstall.
type OSTManifest struct {
	SteamPath   string   `json:"steam_path"`
	Files       []string `json:"files"`
	Version     string   `json:"version"`
	InstalledAt int64    `json:"installed_at"`
}

// OSTOperationResult reports the result of an OpenSteamTools operation.
type OSTOperationResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ostManager handles OpenSteamTools kernel install/update/uninstall.
type ostManager struct {
	games *gameBackend
}

func newOSTManager(games *gameBackend) *ostManager {
	return &ostManager{games: games}
}

func (om *ostManager) getSteamPath() string {
	return om.games.getSteamPath()
}

func (om *ostManager) configDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return filepath.Join(cwd, "config")
}

func (om *ostManager) manifestPath() string {
	return filepath.Join(om.configDir(), "ost_manifest.json")
}

func (om *ostManager) httpClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
}

// fetchLatestRelease returns the release tag and the browser download URL of the
// OpenSteamTool-*-Release.zip asset.
func (om *ostManager) fetchLatestRelease() (string, string, error) {
	req, _ := http.NewRequest("GET", ostReleaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "FluentInstall")
	resp, err := om.httpClient().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub API 返回 %d", resp.StatusCode)
	}
	var data struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", "", err
	}
	for _, a := range data.Assets {
		if strings.HasSuffix(a.Name, "-Release.zip") {
			return data.TagName, a.BrowserDownloadURL, nil
		}
	}
	return "", "", fmt.Errorf("未找到 Release 压缩包")
}

// downloadZip downloads the given URL to a temporary zip file and returns the path.
func (om *ostManager) downloadZip(url string) (string, error) {
	client := om.httpClient()
	client.Timeout = 5 * time.Minute
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "FluentInstall")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败: %d", resp.StatusCode)
	}

	tmpFile := filepath.Join(os.TempDir(), "ost_download.zip")
	out, err := os.Create(tmpFile)
	if err != nil {
		return "", err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return tmpFile, err
}

// extractZip extracts the zip file into destDir and returns the relative paths of
// all extracted files (not directories).
func (om *ostManager) extractZip(zipPath, destDir string) ([]string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	var files []string
	for _, f := range r.File {
		fpath := filepath.Join(destDir, f.Name)
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(fpath, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(fpath), 0755)
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, err := os.Create(fpath)
		if err != nil {
			rc.Close()
			return nil, err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(destDir, fpath)
		files = append(files, rel)
	}
	return files, nil
}

func (om *ostManager) writeManifest(steamPath, version string, files []string) error {
	manifest := OSTManifest{
		SteamPath:   steamPath,
		Files:       files,
		Version:     version,
		InstalledAt: time.Now().Unix(),
	}
	data, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.MkdirAll(om.configDir(), 0755)
	return os.WriteFile(om.manifestPath(), data, 0644)
}

func (om *ostManager) readManifest() (*OSTManifest, error) {
	data, err := os.ReadFile(om.manifestPath())
	if err != nil {
		return nil, err
	}
	var m OSTManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (om *ostManager) deleteManifest() {
	_ = os.Remove(om.manifestPath())
}

// InitOpenSteamTools performs a full automatic OpenSteamTools initialization.
func (a *App) InitOpenSteamTools() OSTOperationResult {
	return a.ost.installOrUpdate(true)
}

// UpdateOpenSteamTools downloads and installs the latest OpenSteamTools release.
func (a *App) UpdateOpenSteamTools() OSTOperationResult {
	return a.ost.installOrUpdate(false)
}

// UninstallOpenSteamTools removes files recorded in the OST manifest.
func (a *App) UninstallOpenSteamTools() OSTOperationResult {
	return a.ost.uninstall()
}

func (om *ostManager) installOrUpdate(isInit bool) OSTOperationResult {
	steamPath := om.getSteamPath()
	if steamPath == "" {
		return OSTOperationResult{Success: false, Message: "未找到 Steam 路径"}
	}

	tag, url, err := om.fetchLatestRelease()
	if err != nil {
		return OSTOperationResult{Success: false, Message: "获取最新版本失败: " + err.Error()}
	}

	zipPath, err := om.downloadZip(url)
	if err != nil {
		return OSTOperationResult{Success: false, Message: "下载失败: " + err.Error()}
	}
	defer os.Remove(zipPath)

	if isInit {
		// Delete conflicting DLLs that may have been left by other unlockers.
		for _, f := range []string{"hid.dll", "XInput1_4.dll", "dwmapi.dll"} {
			p := filepath.Join(steamPath, f)
			if fileExists(p) {
				if err := os.Remove(p); err != nil {
					return OSTOperationResult{Success: false, Message: "删除 " + f + " 失败: " + err.Error()}
				}
			}
		}

		// Migrate SteamTools plugin folder to OST Lua folder.
		stpluginPath := filepath.Join(steamPath, "config", "stplug-in")
		luaPath := filepath.Join(steamPath, "config", "lua")
		if isDir(stpluginPath) {
			if err := os.Rename(stpluginPath, luaPath); err != nil {
				return OSTOperationResult{Success: false, Message: "重命名 stplug-in 失败: " + err.Error()}
			}
		} else {
			_ = os.MkdirAll(luaPath, 0755)
		}
	}

	files, err := om.extractZip(zipPath, steamPath)
	if err != nil {
		return OSTOperationResult{Success: false, Message: "解压失败: " + err.Error()}
	}

	// Ensure opensteamtool.toml exists with the required manifest URL.
	tomlPath := filepath.Join(steamPath, "opensteamtool.toml")
	tomlContent := "[manifest]\nurl = \"wurm\"\n"
	if err := os.WriteFile(tomlPath, []byte(tomlContent), 0644); err != nil {
		return OSTOperationResult{Success: false, Message: "写入 opensteamtool.toml 失败: " + err.Error()}
	}
	files = append(files, "opensteamtool.toml")

	fileSet := make(map[string]bool)
	var unique []string
	for _, f := range files {
		f = filepath.ToSlash(f)
		if !fileSet[f] {
			fileSet[f] = true
			unique = append(unique, f)
		}
	}
	sort.Strings(unique)

	if err := om.writeManifest(steamPath, tag, unique); err != nil {
		return OSTOperationResult{Success: false, Message: "记录清单失败: " + err.Error()}
	}

	action := "初始化"
	if !isInit {
		action = "更新"
	}
	return OSTOperationResult{Success: true, Message: action + "完成: " + tag}
}

func (om *ostManager) uninstall() OSTOperationResult {
	steamPath := om.getSteamPath()
	if steamPath == "" {
		return OSTOperationResult{Success: false, Message: "未找到 Steam 路径"}
	}

	manifest, err := om.readManifest()
	if err != nil {
		// No manifest: fall back to removing files from the latest release zip.
		_, url, err := om.fetchLatestRelease()
		if err != nil {
			return OSTOperationResult{Success: false, Message: "没有安装记录且无法获取最新版本: " + err.Error()}
		}
		zipPath, err := om.downloadZip(url)
		if err != nil {
			return OSTOperationResult{Success: false, Message: "下载失败: " + err.Error()}
		}
		defer os.Remove(zipPath)

		r, err := zip.OpenReader(zipPath)
		if err != nil {
			return OSTOperationResult{Success: false, Message: "读取压缩包失败: " + err.Error()}
		}
		for _, f := range r.File {
			if f.FileInfo().IsDir() {
				continue
			}
			_ = os.Remove(filepath.Join(steamPath, f.Name))
		}
		r.Close()
		om.deleteManifest()
		return OSTOperationResult{Success: true, Message: "卸载完成（基于最新版本清单）"}
	}

	for _, f := range manifest.Files {
		p := filepath.Join(manifest.SteamPath, f)
		if fileExists(p) {
			_ = os.Remove(p)
		}
	}
	om.deleteManifest()
	return OSTOperationResult{Success: true, Message: "卸载完成"}
}
