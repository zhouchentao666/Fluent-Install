package app

// steam_api64.dll 封装（移植自 backend/cw_extractor_core.py 的 MySteamAPI）。
// 直接与本地 Steam 客户端通信获取加密票证。仅供学习使用。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// steamAPI64DLL 内嵌的官方 steam_api64.dll（取自 backend/steam_api64.dll），
// 运行时解压到临时文件供加载，使 D加密授权功能不再依赖程序目录外的文件。
// 由 main 包启动时通过 SetAssets 注入。
var steamAPI64DLL []byte

// steamAPI 封装对 steam_api64.dll 的调用。
type steamAPI struct {
	dll *windows.DLL
	log func(string)
}

// ticketResult 保存一次票证获取的结果。
type ticketResult struct {
	steamID uint64
	ticket  []byte
}

func (a *App) newSteamAPI(logger func(string)) (*steamAPI, error) {
	dllPath := a.findSteamAPI64()
	if dllPath == "" {
		return nil, fmt.Errorf("缺少核心组件 steam_api64.dll！内嵌资源解压失败，请检查临时目录写入权限")
	}
	d, err := windows.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("加载 steam_api64.dll 失败: %v", err)
	}
	return &steamAPI{dll: d, log: logger}, nil
}

// findSteamAPI64 依次在程序目录、上级 resources 目录寻找 steam_api64.dll，
// 若均不存在则解压内嵌的 steam_api64.dll 到临时文件并返回其路径。
func (a *App) findSteamAPI64() string {
	return resolveSteamAPI64Path()
}

// extractEmbeddedSteamAPI 将内嵌的 steam_api64.dll 解压到系统临时目录（固定文件名，避免重复写入），
// 返回解压后的路径；失败时返回空字符串。
func (a *App) extractEmbeddedSteamAPI() string {
	return writeEmbeddedSteamAPI()
}

// resolveSteamAPI64Path 与 findSteamAPI64 等价，但不依赖 App 实例，
// 方便成就 worker 子进程复用（worker 启动时不初始化 App/UI）。
func resolveSteamAPI64Path() string {
	base := ""
	if exe, err := os.Executable(); err == nil {
		base = filepath.Dir(exe)
	}
	candidates := []string{
		filepath.Join(base, "resources", "DRM", "steam_api64.dll"),
		filepath.Join(base, "steam_api64.dll"),
		filepath.Join(base, "..", "resources", "DRM", "steam_api64.dll"),
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c
		}
	}
	// 回退：解压内嵌的 steam_api64.dll 到临时目录
	return writeEmbeddedSteamAPI()
}

// writeEmbeddedSteamAPI 将内嵌的 steam_api64.dll 写入临时目录并返回路径。
func writeEmbeddedSteamAPI() string {
	if len(steamAPI64DLL) == 0 {
		return ""
	}
	dst := filepath.Join(os.TempDir(), "fluentinstall_steam_api64.dll")
	if fi, err := os.Stat(dst); err == nil && fi.Size() == int64(len(steamAPI64DLL)) {
		return dst
	}
	if err := os.WriteFile(dst, steamAPI64DLL, 0644); err != nil {
		return ""
	}
	return dst
}

func (s *steamAPI) findProc(names ...string) *windows.Proc {
	for _, n := range names {
		if p, err := s.dll.FindProc(n); err == nil {
			return p
		}
	}
	return nil
}

func (s *steamAPI) initialize(appid int64) error {
	os.Setenv("SteamAppId", strconv.FormatInt(appid, 10))
	os.Setenv("SteamGameId", strconv.FormatInt(appid, 10))
	for _, cand := range []string{"SteamAPI_InitSafe", "SteamAPI_Init"} {
		p := s.findProc(cand)
		if p == nil {
			continue
		}
		r, _, _ := p.Call()
		if r != 0 {
			return nil
		}
	}
	return fmt.Errorf("Steam API 初始化失败！请确保：\n1. 已登录 Steam 客户端\n2. 你的账号拥有该游戏\n3. 游戏已下载安装 (至少存在清单)")
}

func (s *steamAPI) getUser() (uintptr, error) {
	names := []string{
		"SteamAPI_SteamUser_v023", "SteamAPI_SteamUser_v022",
		"SteamAPI_SteamUser_v021", "SteamAPI_SteamUser_v020",
		"SteamAPI_SteamUser", "SteamUser",
	}
	for _, n := range names {
		p := s.findProc(n)
		if p == nil {
			continue
		}
		r, _, _ := p.Call()
		if r != 0 {
			return r, nil
		}
	}
	return 0, fmt.Errorf("无法获取 SteamUser 接口")
}

func (s *steamAPI) getSteamID(user uintptr) uint64 {
	p := s.findProc("SteamAPI_ISteamUser_GetSteamID", "GetSteamID")
	if p == nil {
		return 0
	}
	r, _, _ := p.Call(user)
	return uint64(r)
}

func (s *steamAPI) getTicket() (ticketResult, error) {
	user, err := s.getUser()
	if err != nil {
		return ticketResult{}, err
	}
	req := s.findProc(
		"SteamAPI_ISteamUser_RequestEncryptedAppTicket",
		"SteamAPI_RequestEncryptedAppTicket",
		"RequestEncryptedAppTicket",
	)
	if req == nil {
		return ticketResult{}, fmt.Errorf("找不到 RequestEncryptedAppTicket 函数")
	}
	req.Call(user, 0, 0)

	get := s.findProc(
		"SteamAPI_ISteamUser_GetEncryptedAppTicket",
		"SteamAPI_GetEncryptedAppTicket",
		"GetEncryptedAppTicket",
	)
	if get == nil {
		return ticketResult{}, fmt.Errorf("找不到 GetEncryptedAppTicket 函数")
	}
	run := s.findProc("SteamAPI_RunCallbacks")

	buf := make([]byte, 8192)
	var sz uint32
	for i := 0; i < 60; i++ {
		if run != nil {
			run.Call()
		}
		r, _, _ := get.Call(user, uintptr(unsafe.Pointer(&buf[0])), 8192, uintptr(unsafe.Pointer(&sz)))
		if r != 0 && sz > 0 {
			return ticketResult{
				steamID: s.getSteamID(user),
				ticket:  append([]byte(nil), buf[:sz]...),
			}, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return ticketResult{}, fmt.Errorf("向 Steam 请求加密票证超时")
}

func (s *steamAPI) getAppTicket() (ticketResult, error) {
	user, err := s.getUser()
	if err != nil {
		return ticketResult{}, err
	}
	candidates := []string{
		"SteamAPI_ISteamUser_GetAuthSessionTicket",
		"SteamAPI_GetAuthSessionTicket",
		"GetAuthSessionTicket",
	}
	for _, n := range candidates {
		p := s.findProc(n)
		if p == nil {
			continue
		}
		buf := make([]byte, 8192)
		var sz uint32
		handle, _, _ := p.Call(user, uintptr(unsafe.Pointer(&buf[0])), 8192, uintptr(unsafe.Pointer(&sz)))
		if handle != 0 && sz > 0 {
			return ticketResult{
				steamID: s.getSteamID(user),
				ticket:  append([]byte(nil), buf[:sz]...),
			}, nil
		}
	}
	return ticketResult{}, fmt.Errorf("无法获取 App Ticket 接口")
}

func (s *steamAPI) getApps() (uintptr, error) {
	names := []string{"SteamAPI_SteamApps_v008", "SteamAPI_SteamApps"}
	for _, n := range names {
		p := s.findProc(n)
		if p == nil {
			continue
		}
		r, _, _ := p.Call()
		if r != 0 {
			return r, nil
		}
	}
	return 0, fmt.Errorf("无法获取 SteamApps 接口")
}

func (s *steamAPI) getDLCCount(apps uintptr) int {
	p := s.findProc("SteamAPI_ISteamApps_GetDLCCount")
	if p == nil {
		return 0
	}
	r, _, _ := p.Call(apps)
	return int(int32(r))
}

func (s *steamAPI) getDLCData(apps uintptr, index int) (appid uint32, available bool, name string, ok bool) {
	p := s.findProc("SteamAPI_ISteamApps_BGetDLCDataByIndex")
	if p == nil {
		return 0, false, "", false
	}
	var aid uint32
	var avail uint32
	nameBuf := make([]byte, 256)
	r, _, _ := p.Call(
		apps,
		uintptr(index),
		uintptr(unsafe.Pointer(&aid)),
		uintptr(unsafe.Pointer(&avail)),
		uintptr(unsafe.Pointer(&nameBuf[0])),
		256,
	)
	if r != 0 {
		end := bytes.IndexByte(nameBuf, 0)
		if end < 0 {
			end = len(nameBuf)
		}
		return aid, avail != 0, string(nameBuf[:end]), true
	}
	return 0, false, "", false
}

func (s *steamAPI) isSubscribedApp(apps uintptr, appid uint32) bool {
	p := s.findProc("SteamAPI_ISteamApps_BIsSubscribedApp")
	if p == nil {
		return false
	}
	r, _, _ := p.Call(apps, uintptr(appid))
	return r != 0
}

func (s *steamAPI) ownsDLC(apps uintptr, dlc uint32) bool {
	p := s.findProc("SteamAPI_ISteamApps_BIsDlcInstalled")
	if p == nil {
		return false
	}
	r, _, _ := p.Call(apps, uintptr(dlc))
	return r != 0
}

func (s *steamAPI) getOwnedDLCs() []string {
	apps, err := s.getApps()
	if err != nil {
		return nil
	}
	count := s.getDLCCount(apps)
	if s.log != nil {
		s.log(fmt.Sprintf("检测到游戏共有 %d 个 DLC", count))
	}
	keywords := []string{"ticket", "pass", "bundle", "edition", "pack"}
	var owned []string
	for i := 0; i < count; i++ {
		aid, _, name, ok := s.getDLCData(apps, i)
		if !ok {
			continue
		}
		nameL := strings.ToLower(name)
		subscribed := s.isSubscribedApp(apps, aid)
		installed := s.ownsDLC(apps, aid)
		isBundle := false
		for _, kw := range keywords {
			if strings.Contains(nameL, kw) {
				isBundle = true
				break
			}
		}
		if subscribed || (isBundle && installed) {
			owned = append(owned, fmt.Sprintf("%d=%s", aid, name))
		}
	}
	return owned
}

func (s *steamAPI) shutdown() {
	if p := s.findProc("SteamAPI_Shutdown"); p != nil {
		p.Call()
	}
}
