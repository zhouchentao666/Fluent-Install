package main

// 育碧(Uplay)绕过功能：基于 Goldberg uplay r2 模拟器，将内嵌的
// uplay_r2_loader64.dll 重命名为游戏所依赖的 Uplay DLL 名并放入游戏目录，
// 同时生成 uplay_r2.ini 配置文件，使游戏无需启动 Ubisoft Connect 即可运行。
// 仅供学习研究使用。

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed resources/uplay/uplay_r2_loader64.dll
var uplayLoaderDLL []byte

// UplayBypassRequest 育碧绕过请求参数。
type UplayBypassRequest struct {
	GameExePath string `json:"game_exe_path"`
	TargetDll   string `json:"target_dll"`
	Username    string `json:"username"`
	UserId      string `json:"user_id"`
	Email       string `json:"email"`
	Language    string `json:"language"`
	SaveType    int    `json:"save_type"`
	SavePath    string `json:"save_path"`
	Dlcs        []int  `json:"dlcs"`
	Items       []int  `json:"items"`
}

// UplayBypassResult 育碧绕过操作结果。
type UplayBypassResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// uplayCommonTargets 常见的 Uplay DLL 导入名（按常见度排序）。
var uplayCommonTargets = []string{
	"uplay64.dll",
	"uplay_r2.dll",
	"uplay_r1.dll",
	"Uplay.dll",
	"uplaypc.dll",
}

func (a *App) uplayLog(msg string) {
	if a.app != nil {
		a.app.Event.Emit("uplay:log", msg)
	}
}

// UplayLoaderAvailable 返回内嵌的 Uplay 绕过加载器是否可用。
func (a *App) UplayLoaderAvailable() bool {
	return len(uplayLoaderDLL) > 0
}

// UplayCommonTargets 返回常见的 Uplay DLL 目标名列表。
func (a *App) UplayCommonTargets() []string {
	out := make([]string, len(uplayCommonTargets))
	copy(out, uplayCommonTargets)
	return out
}

// DetectUplayDll 扫描游戏目录（含一级子目录）中已存在的 Uplay DLL，
// 返回其文件名列表，作为推荐的目标 DLL 名。
func (a *App) DetectUplayDll(gameExePath string) []string {
	gameExePath = strings.TrimSpace(gameExePath)
	if gameExePath == "" {
		return nil
	}
	dir := filepath.Dir(gameExePath)
	re := regexp.MustCompile(`(?i)^uplay.*\.dll$`)
	seen := map[string]bool{}
	var result []string
	add := func(p string) {
		name := filepath.Base(p)
		low := strings.ToLower(name)
		if low == "uplay_r2_loader64.dll" {
			return
		}
		if re.MatchString(name) && !seen[low] {
			seen[low] = true
			result = append(result, name)
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				if sub, err := os.ReadDir(filepath.Join(dir, e.Name())); err == nil {
					for _, f := range sub {
						if !f.IsDir() {
							add(filepath.Join(dir, e.Name(), f.Name()))
						}
					}
				}
				continue
			}
			add(filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(result)
	return result
}

// ApplyUplayBypass 将内嵌的 Uplay 加载器写入游戏目录并生成配置文件，
// 实现育碧(Uplay)绕过。
func (a *App) ApplyUplayBypass(req UplayBypassRequest) UplayBypassResult {
	if len(uplayLoaderDLL) == 0 {
		return UplayBypassResult{Success: false, Message: "内嵌的 Uplay 加载器缺失，无法应用绕过"}
	}
	exe := strings.TrimSpace(req.GameExePath)
	if exe == "" {
		return UplayBypassResult{Success: false, Message: "请选择游戏可执行文件"}
	}
	info, err := os.Stat(exe)
	if err != nil || info.IsDir() {
		return UplayBypassResult{Success: false, Message: "游戏可执行文件不存在: " + exe}
	}
	dir := filepath.Dir(exe)

	target := strings.TrimSpace(req.TargetDll)
	if target == "" {
		target = "uplay64.dll"
	}
	if !strings.HasSuffix(strings.ToLower(target), ".dll") {
		target += ".dll"
	}

	a.uplayLog("目标 DLL: " + target)

	// 备份原始 Uplay DLL（若存在且与加载器不同）
	dst := filepath.Join(dir, target)
	if fi, serr := os.Stat(dst); serr == nil && fi.Size() != int64(len(uplayLoaderDLL)) {
		backup := dst + ".uplay_orig"
		if _, berr := os.Stat(backup); berr != nil {
			if rerr := os.Rename(dst, backup); rerr == nil {
				a.uplayLog("已备份原 DLL -> " + backup)
			} else {
				a.uplayLog("⚠ 备份原 DLL 失败: " + rerr.Error())
			}
		}
	}

	// 写入加载器（覆盖原 Uplay DLL）
	if werr := os.WriteFile(dst, uplayLoaderDLL, 0644); werr != nil {
		return UplayBypassResult{Success: false, Message: "写入加载器失败: " + werr.Error()}
	}
	a.uplayLog("已写入 Uplay 绕过加载器: " + dst)

	// 生成并写入 ini 配置
	ini := buildUplayIni(req)
	iniPath := filepath.Join(dir, "uplay_r2.ini")
	if werr := os.WriteFile(iniPath, []byte(ini), 0644); werr != nil {
		return UplayBypassResult{Success: false, Message: "写入 uplay_r2.ini 失败: " + werr.Error()}
	}
	a.uplayLog("已写入配置: " + iniPath)

	return UplayBypassResult{
		Success: true,
		Message: "育碧绕过已应用！游戏目录下的 Uplay DLL 已替换为模拟器，直接启动游戏即可（无需 Ubisoft Connect）。如需还原，将 " + target + ".uplay_orig 改回原名即可。",
	}
}

// buildUplayIni 根据请求参数生成 uplay_r2.ini 内容。
func buildUplayIni(req UplayBypassRequest) string {
	username := strings.TrimSpace(req.Username)
	if username == "" {
		username = "Goldberg"
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = "gold@berg"
	}
	lang := strings.TrimSpace(req.Language)
	if lang == "" {
		lang = "en-US"
	}
	userId := strings.TrimSpace(req.UserId)
	if userId == "" {
		userId = newUUID()
	}
	saveType := req.SaveType
	if saveType < 0 || saveType > 2 {
		saveType = 0
	}
	savePath := strings.TrimSpace(req.SavePath)
	if savePath == "" {
		savePath = "SAVE_GAMES"
	}

	var b strings.Builder
	b.WriteString("[Settings]\n")
	fmt.Fprintf(&b, "Username = %s\n", username)
	fmt.Fprintf(&b, "UserId = %s\n", userId)
	fmt.Fprintf(&b, "Email = %s\n", email)
	fmt.Fprintf(&b, "Language = %s\n", lang)
	fmt.Fprintf(&b, "SaveType=%d\n", saveType)
	fmt.Fprintf(&b, "SavePath=%s\n", savePath)
	b.WriteString("\n")

	if len(req.Dlcs) > 0 {
		b.WriteString("[DLC]\n")
		for _, d := range req.Dlcs {
			if d > 0 {
				fmt.Fprintf(&b, "%d\n", d)
			}
		}
		b.WriteString("\n")
	}
	if len(req.Items) > 0 {
		b.WriteString("[Items]\n")
		for _, it := range req.Items {
			if it > 0 {
				fmt.Fprintf(&b, "%d\n", it)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// newUUID 生成一个随机的 v4 UUID 字符串。
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
