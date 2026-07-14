package main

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

func newSteamAPI(logger func(string)) (*steamAPI, error) {
	dllPath := findSteamAPI64()
	if dllPath == "" {
		return nil, fmt.Errorf("缺少核心组件 steam_api64.dll！请确保该文件存在于程序目录下")
	}
	d, err := windows.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("加载 steam_api64.dll 失败: %v", err)
	}
	return &steamAPI{dll: d, log: logger}, nil
}

func findSteamAPI64() string {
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
	return ""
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
