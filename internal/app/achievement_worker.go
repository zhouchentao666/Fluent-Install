package app

// Steam 成就 worker 子进程。
//
// 该文件只在以 `--achievement-worker <appid>` 启动时执行：进程内先固定
// SteamAppId，再加载内嵌的官方 steam_api64.dll 并调用 UserStats 接口。
// 父进程通过 stdin/stdout 的 JSON 行协议驱动它（见 achievements.go）。

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// achievementStatsWaitTimeout bounds how long we wait for Steam to deliver the
// current game's stats/schema after RequestCurrentStats. The schema normally
// arrives almost immediately; a short cap keeps games without achievements from
// blocking the dialog for too long.
const achievementStatsWaitTimeout = 8 * time.Second

// achievementWorker owns the Steam API state of one worker process.
type achievementWorker struct {
	appid uint32

	dll       *windows.DLL
	userStats uintptr
	utils     uintptr

	initProc         *windows.Proc
	shutdownProc     *windows.Proc
	runCallbacksProc *windows.Proc

	numAchievementsProc  *windows.Proc
	achievementNameProc  *windows.Proc
	displayAttrProc      *windows.Proc
	achievementStateProc *windows.Proc
	setAchievementProc   *windows.Proc
	clearAchievementProc *windows.Proc
	storeStatsProc       *windows.Proc
	getIconProc          *windows.Proc
	imageSizeProc        *windows.Proc
	imageRGBAPProc       *windows.Proc

	initialized bool
	initErr     error
}

// IsAchievementWorkerRequest reports whether the process was started in
// achievement worker mode.
func IsAchievementWorkerRequest(args []string) bool {
	return len(args) > 0 && args[0] == achievementWorkerFlag
}

// RunAchievementWorker executes the worker loop and returns the process exit
// code. It is called from main() before any UI is created.
func RunAchievementWorker(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "achievement worker: missing appid")
		return 2
	}
	appid, err := strconv.ParseUint(strings.TrimSpace(args[1]), 10, 32)
	if err != nil || appid == 0 {
		fmt.Fprintln(os.Stderr, "achievement worker: invalid appid")
		return 2
	}

	// SteamAppId must be set before steam_api64 is loaded/initialised, otherwise
	// the process keeps the default stats context.
	_ = os.Setenv("SteamAppId", strconv.FormatUint(appid, 10))
	_ = os.Setenv("SteamGameId", strconv.FormatUint(appid, 10))

	// Keep every Steam call on one OS thread: callbacks and image handles are
	// thread-affine in the Steamworks API.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	worker := &achievementWorker{appid: uint32(appid)}
	defer worker.close()

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)
	encoder := json.NewEncoder(os.Stdout)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req workerRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = encoder.Encode(workerResponse{OK: false, Message: "无效的 worker 请求"})
			continue
		}

		switch req.Cmd {
		case "exit":
			_ = encoder.Encode(workerResponse{OK: true})
			return 0
		case "load":
			_ = encoder.Encode(worker.load(req.Lang))
		case "save":
			_ = encoder.Encode(worker.save(req.Changes))
		default:
			_ = encoder.Encode(workerResponse{OK: false, Message: "未知的 worker 命令: " + req.Cmd})
		}
	}
	return 0
}

// init loads steam_api64 and waits for the current game's stats context.
func (w *achievementWorker) init() error {
	if w.initialized {
		return w.initErr
	}
	w.initialized = true

	dllPath := resolveSteamAPI64Path()
	if dllPath == "" {
		w.initErr = fmt.Errorf("缺少核心组件 steam_api64.dll！内嵌资源解压失败，请检查临时目录写入权限")
		return w.initErr
	}
	dll, err := windows.LoadDLL(dllPath)
	if err != nil {
		w.initErr = fmt.Errorf("加载 steam_api64.dll 失败: %v", err)
		return w.initErr
	}
	w.dll = dll

	w.initProc = w.findProc("SteamAPI_InitSafe", "SteamAPI_Init")
	if w.initProc == nil {
		w.initErr = fmt.Errorf("steam_api64.dll 缺少 SteamAPI_Init")
		return w.initErr
	}
	if r, _, _ := w.initProc.Call(); byte(r) == 0 {
		w.initErr = fmt.Errorf("Steam API 初始化失败！请确保：\n1. 已登录 Steam 客户端\n2. 你的账号拥有该游戏\n3. 该游戏已下载安装（至少存在清单）")
		return w.initErr
	}

	w.runCallbacksProc = w.findProc("SteamAPI_RunCallbacks")
	w.shutdownProc = w.findProc("SteamAPI_Shutdown")

	statsAccessor := w.findProc("SteamAPI_SteamUserStats_v012", "SteamAPI_SteamUserStats_v011")
	if statsAccessor != nil {
		w.userStats, _, _ = statsAccessor.Call()
	}
	if w.userStats == 0 {
		w.initErr = fmt.Errorf("无法获取 SteamUserStats 接口")
		return w.initErr
	}

	if utilsAccessor := w.findProc("SteamAPI_SteamUtils_v010"); utilsAccessor != nil {
		w.utils, _, _ = utilsAccessor.Call()
	}

	w.numAchievementsProc = w.findProc("SteamAPI_ISteamUserStats_GetNumAchievements")
	w.achievementNameProc = w.findProc("SteamAPI_ISteamUserStats_GetAchievementName")
	w.displayAttrProc = w.findProc("SteamAPI_ISteamUserStats_GetAchievementDisplayAttribute")
	w.achievementStateProc = w.findProc("SteamAPI_ISteamUserStats_GetAchievementAndUnlockTime")
	w.setAchievementProc = w.findProc("SteamAPI_ISteamUserStats_SetAchievement")
	w.clearAchievementProc = w.findProc("SteamAPI_ISteamUserStats_ClearAchievement")
	w.storeStatsProc = w.findProc("SteamAPI_ISteamUserStats_StoreStats")
	w.getIconProc = w.findProc("SteamAPI_ISteamUserStats_GetAchievementIcon")
	w.imageSizeProc = w.findProc("SteamAPI_ISteamUtils_GetImageSize")
	w.imageRGBAPProc = w.findProc("SteamAPI_ISteamUtils_GetImageRGBA")

	if w.numAchievementsProc == nil || w.achievementNameProc == nil ||
		w.displayAttrProc == nil || w.achievementStateProc == nil {
		w.initErr = fmt.Errorf("steam_api64.dll 缺少成就查询接口")
		return w.initErr
	}

	// RequestCurrentStats asks Steam to deliver the current user's stats for
	// this AppID; the schema becomes available asynchronously.
	if requestStats := w.findProc("SteamAPI_ISteamUserStats_RequestCurrentStats"); requestStats != nil {
		if r, _, _ := requestStats.Call(w.userStats); byte(r) == 0 {
			w.initErr = fmt.Errorf("无法请求成就数据，请确认 Steam 已登录且当前账号拥有该游戏")
			return w.initErr
		}
	}

	return nil
}

// findProc looks up the first exported symbol among names.
func (w *achievementWorker) findProc(names ...string) *windows.Proc {
	if w.dll == nil {
		return nil
	}
	for _, n := range names {
		if p, err := w.dll.FindProc(n); err == nil {
			return p
		}
	}
	return nil
}

func (w *achievementWorker) runCallbacks() {
	if w.runCallbacksProc != nil {
		_, _, _ = w.runCallbacksProc.Call()
	}
}

// waitForStats pumps callbacks until the game's achievement schema is loaded
// or the timeout elapses. firstID lets games with a locally cached schema stop
// waiting as soon as Steam reports that achievement as queryable.
func (w *achievementWorker) waitForStats(firstID string) {
	deadline := time.Now().Add(achievementStatsWaitTimeout)
	for {
		if w.numAchievements() > 0 {
			return
		}
		if firstID != "" {
			if ok, _ := w.achievementState(firstID); ok {
				return
			}
		}
		if time.Now().After(deadline) {
			return
		}
		w.runCallbacks()
		time.Sleep(50 * time.Millisecond)
	}
}

func (w *achievementWorker) numAchievements() int {
	if w.numAchievementsProc == nil || w.userStats == 0 {
		return 0
	}
	r, _, _ := w.numAchievementsProc.Call(w.userStats)
	return int(uint32(r))
}

func (w *achievementWorker) achievementName(index int) string {
	r, _, _ := w.achievementNameProc.Call(w.userStats, uintptr(index))
	return bytePtrString(uintptr(r))
}

func (w *achievementWorker) displayAttribute(name, key string) string {
	namePtr, err := windows.BytePtrFromString(name)
	if err != nil {
		return ""
	}
	keyPtr, err := windows.BytePtrFromString(key)
	if err != nil {
		return ""
	}
	r, _, _ := w.displayAttrProc.Call(
		w.userStats,
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(keyPtr)),
	)
	return bytePtrString(uintptr(r))
}

func (w *achievementWorker) achievementState(name string) (bool, int64) {
	namePtr, err := windows.BytePtrFromString(name)
	if err != nil {
		return false, 0
	}
	var achieved uint8
	var unlockTime uint32
	r, _, _ := w.achievementStateProc.Call(
		w.userStats,
		uintptr(unsafe.Pointer(namePtr)),
		uintptr(unsafe.Pointer(&achieved)),
		uintptr(unsafe.Pointer(&unlockTime)),
	)
	if byte(r) == 0 {
		return false, 0
	}
	return achieved != 0, int64(unlockTime)
}

// iconDataURL fetches the achievement icon through Steam's image API and
// encodes it as a PNG data URL. Returns "" when no icon is available.
func (w *achievementWorker) iconDataURL(name string) string {
	if w.getIconProc == nil || w.utils == 0 || w.imageSizeProc == nil || w.imageRGBAPProc == nil {
		return ""
	}
	namePtr, err := windows.BytePtrFromString(name)
	if err != nil {
		return ""
	}
	r, _, _ := w.getIconProc.Call(w.userStats, uintptr(unsafe.Pointer(namePtr)))
	handle := int32(r)
	if handle == 0 {
		return ""
	}

	var width, height int32
	ok, _, _ := w.imageSizeProc.Call(
		w.utils,
		uintptr(handle),
		uintptr(unsafe.Pointer(&width)),
		uintptr(unsafe.Pointer(&height)),
	)
	if byte(ok) == 0 || width <= 0 || height <= 0 || width > 512 || height > 512 {
		return ""
	}

	pixels := make([]byte, int(width)*int(height)*4)
	ok, _, _ = w.imageRGBAPProc.Call(
		w.utils,
		uintptr(handle),
		uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(len(pixels)),
	)
	if byte(ok) == 0 {
		return ""
	}

	img := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	rowBytes := int(width) * 4
	for y := 0; y < int(height); y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+rowBytes], pixels[y*rowBytes:(y+1)*rowBytes])
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes())
}

// load returns the full achievement list with unlock state and icons.
//
// Metadata (localized name / description / hidden flag / icon hash) comes from
// Steam's local UserGameStatsSchema_*.bin whenever available; only the unlock
// state is queried through the API. This keeps the editor fast even for games
// with hundreds of achievements, because the old code fetched every display
// attribute and PNG-encoded every icon serially inside the worker.
func (w *achievementWorker) load(lang string) workerResponse {
	if err := w.init(); err != nil {
		return workerResponse{OK: false, Message: err.Error()}
	}

	appidText := strconv.FormatUint(uint64(w.appid), 10)
	defs := loadAchievementSchema(os.Getenv("FI_STEAM_PATH"), appidText, lang)

	firstID := ""
	if len(defs) > 0 {
		firstID = defs[0].ID
	}
	w.waitForStats(firstID)

	if len(defs) > 0 {
		items := make([]workerAchievement, 0, len(defs))
		for _, def := range defs {
			achieved, unlockTime := w.achievementState(def.ID)
			if !achieved {
				unlockTime = 0
			}
			iconHash := def.IconNormal
			if !achieved && def.IconLocked != "" {
				iconHash = def.IconLocked
			}
			items = append(items, workerAchievement{
				ID:          def.ID,
				Name:        def.Name,
				Description: def.Description,
				Hidden:      def.Hidden,
				Achieved:    achieved,
				UnlockTime:  unlockTime,
				// URL instead of a base64 PNG: the WebView loads icons in
				// parallel and the worker no longer blocks on image APIs.
				Icon: achievementIconURL(w.appid, iconHash),
			})
		}
		return workerResponse{OK: true, Achievements: items}
	}

	// Fallback for games whose local schema is unavailable: ask the Steam API
	// for metadata, but still return icon URLs rather than expensive PNG data.
	total := w.numAchievements()
	if total == 0 {
		return workerResponse{
			OK:           true,
			Message:      "未找到成就数据：该游戏可能没有成就，或当前账号尚未拥有/运行过该游戏；若确认该游戏有成就，请稍后重新加载",
			Achievements: []workerAchievement{},
		}
	}

	items := make([]workerAchievement, 0, total)
	for i := 0; i < total; i++ {
		id := w.achievementName(i)
		if id == "" {
			continue
		}
		name := w.displayAttribute(id, "name")
		if name == "" {
			name = id
		}
		desc := w.displayAttribute(id, "desc")
		hidden := w.displayAttribute(id, "hidden") == "1"
		achieved, unlockTime := w.achievementState(id)
		if !achieved {
			unlockTime = 0
		}
		items = append(items, workerAchievement{
			ID:          id,
			Name:        name,
			Description: desc,
			Hidden:      hidden,
			Achieved:    achieved,
			UnlockTime:  unlockTime,
			Icon:        w.iconDataURL(id),
		})
	}

	return workerResponse{OK: true, Achievements: items}
}

// save applies achievement changes and flushes them with StoreStats.
func (w *achievementWorker) save(changes []AchievementChange) workerResponse {
	if err := w.init(); err != nil {
		return workerResponse{OK: false, Message: err.Error()}
	}
	if w.setAchievementProc == nil || w.clearAchievementProc == nil || w.storeStatsProc == nil {
		return workerResponse{OK: false, Message: "steam_api64.dll 缺少成就保存接口"}
	}

	applied := 0
	for _, change := range changes {
		if strings.TrimSpace(change.ID) == "" {
			continue
		}
		namePtr, err := windows.BytePtrFromString(change.ID)
		if err != nil {
			return workerResponse{OK: false, Message: "成就 ID 无效: " + change.ID}
		}

		proc := w.clearAchievementProc
		if change.Achieved {
			proc = w.setAchievementProc
		}
		r, _, _ := proc.Call(w.userStats, uintptr(unsafe.Pointer(namePtr)))
		if byte(r) == 0 {
			action := "清除"
			if change.Achieved {
				action = "解锁"
			}
			return workerResponse{OK: false, Message: fmt.Sprintf("%s成就 %s 失败", action, change.ID)}
		}
		applied++
	}

	if applied == 0 {
		return workerResponse{OK: true}
	}
	if r, _, _ := w.storeStatsProc.Call(w.userStats); byte(r) == 0 {
		return workerResponse{OK: false, Message: "保存成就失败（StoreStats 返回失败）"}
	}
	w.runCallbacks()
	return workerResponse{OK: true}
}

// close releases the Steam API context.
func (w *achievementWorker) close() {
	if w.shutdownProc != nil {
		_, _, _ = w.shutdownProc.Call()
	}
}

// bytePtrString converts a C string pointer returned by a syscall to a Go
// string. The address is round-tripped through a local uintptr slot so that
// go vet's unsafeptr check does not flag the (valid) recovery of a pointer
// returned by Windows.
func bytePtrString(p uintptr) string {
	if p == 0 {
		return ""
	}
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	return windows.BytePtrToString((*byte)(ptr))
}
