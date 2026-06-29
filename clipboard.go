package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard       = user32.NewProc("OpenClipboard")
	procCloseClipboard      = user32.NewProc("CloseClipboard")
	procEmptyClipboard      = user32.NewProc("EmptyClipboard")
	procSetClipboardData    = user32.NewProc("SetClipboardData")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGlobalAlloc         = kernel32.NewProc("GlobalAlloc")
	procGlobalFree          = kernel32.NewProc("GlobalFree")
	procGlobalLock          = kernel32.NewProc("GlobalLock")
	procGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	procRtlMoveMemory       = kernel32.NewProc("RtlMoveMemory")
)

const (
	GMEM_MOVEABLE  = 0x0002
	CF_UNICODETEXT = 13
	CF_DIB         = 8
)

func foregroundWindow() uintptr {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

func openClipboard(hwnd uintptr) bool {
	r, _, _ := procOpenClipboard.Call(hwnd)
	return r != 0
}

func closeClipboard() bool {
	r, _, _ := procCloseClipboard.Call()
	return r != 0
}

func emptyClipboard() bool {
	r, _, _ := procEmptyClipboard.Call()
	return r != 0
}

func globalAlloc(flags uint32, size uintptr) uintptr {
	r, _, _ := procGlobalAlloc.Call(uintptr(flags), size)
	return r
}

func globalFree(hMem uintptr) uintptr {
	r, _, _ := procGlobalFree.Call(hMem)
	return r
}

func globalLock(hMem uintptr) unsafe.Pointer {
	r, _, _ := procGlobalLock.Call(hMem)
	return unsafe.Pointer(r)
}

func globalUnlock(hMem uintptr) bool {
	r, _, _ := procGlobalUnlock.Call(hMem)
	return r != 0
}

func setClipboardData(format uint32, hMem uintptr) bool {
	r, _, _ := procSetClipboardData.Call(uintptr(format), hMem)
	return r != 0
}

func rtlMoveMemory(dst, src unsafe.Pointer, size uintptr) {
	procRtlMoveMemory.Call(uintptr(dst), uintptr(src), size)
}

// CopyTextToClipboard copies plain text to the Windows clipboard.
func (a *App) CopyTextToClipboard(text string) bool {
	if text == "" {
		return false
	}

	utf16, err := syscall.UTF16FromString(text)
	if err != nil {
		return false
	}
	memSize := len(utf16) * 2

	if !openClipboard(foregroundWindow()) {
		return false
	}
	defer closeClipboard()

	if !emptyClipboard() {
		return false
	}

	hMem := globalAlloc(GMEM_MOVEABLE, uintptr(memSize))
	if hMem == 0 {
		return false
	}

	p := globalLock(hMem)
	if p == nil {
		globalFree(hMem)
		return false
	}
	rtlMoveMemory(p, unsafe.Pointer(&utf16[0]), uintptr(memSize))
	globalUnlock(hMem)

	if !setClipboardData(CF_UNICODETEXT, hMem) {
		globalFree(hMem)
		return false
	}
	return true
}

// CopyImageToClipboard copies the cached cover image of the given AppID to the
// Windows clipboard. If the cover is not cached, it attempts to download it.
func (a *App) CopyImageToClipboard(appid string) bool {
	imgData, err := a.getCoverImageBytes(appid)
	if err != nil {
		return false
	}

	img, _, err := image.Decode(bytes.NewReader(imgData))
	if err != nil {
		// Try decoding as JPEG explicitly.
		img, err = jpeg.Decode(bytes.NewReader(imgData))
		if err != nil {
			return false
		}
	}

	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Build a 24-bit DIB (bottom-up) for CF_DIB.
	rowSize := ((width*3 + 3) / 4) * 4
	dibSize := 40 + rowSize*height

	hMem := globalAlloc(GMEM_MOVEABLE, uintptr(dibSize))
	if hMem == 0 {
		return false
	}

	p := globalLock(hMem)
	if p == nil {
		globalFree(hMem)
		return false
	}

	dib := (*[1 << 30]byte)(p)[:dibSize]

	// BITMAPINFOHEADER
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(width))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(height))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 24)
	binary.LittleEndian.PutUint32(dib[16:20], 0)
	binary.LittleEndian.PutUint32(dib[20:24], uint32(rowSize*height))
	binary.LittleEndian.PutUint32(dib[24:28], 0)
	binary.LittleEndian.PutUint32(dib[28:32], 0)
	binary.LittleEndian.PutUint32(dib[32:36], 0)
	binary.LittleEndian.PutUint32(dib[36:40], 0)

	// Pixels: bottom-up, BGR
	for y := 0; y < height; y++ {
		dstRow := dib[40+(height-1-y)*rowSize:]
		for x := 0; x < width; x++ {
			r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			dstRow[x*3+0] = byte(b >> 8)
			dstRow[x*3+1] = byte(g >> 8)
			dstRow[x*3+2] = byte(r >> 8)
		}
	}

	globalUnlock(hMem)

	if !openClipboard(foregroundWindow()) {
		globalFree(hMem)
		return false
	}
	defer closeClipboard()

	if !emptyClipboard() {
		globalFree(hMem)
		return false
	}

	if !setClipboardData(CF_DIB, hMem) {
		globalFree(hMem)
		return false
	}
	return true
}

// getCoverImageBytes returns the raw cover image bytes for an AppID, trying
// the local cache first, then the common remote URLs.
func (a *App) getCoverImageBytes(appid string) ([]byte, error) {
	coverDir := a.games.coverDirPath()
	localPath := filepath.Join(coverDir, fmt.Sprintf("%s.jpg", appid))
	if data, err := os.ReadFile(localPath); err == nil && len(data) > 0 {
		return data, nil
	}

	urls := []string{
		fmt.Sprintf("https://shared.fastly.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://shared.cloudflare.steamstatic.com/store_item_assets/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://cdn.cloudflare.steamstatic.com/steam/apps/%s/header.jpg", appid),
		fmt.Sprintf("https://steamcdn-a.akamaihd.net/steam/apps/%s/header.jpg", appid),
	}

	client := a.games.newHTTPClient()
	for _, url := range urls {
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusOK && len(body) > 1024 {
			_ = os.MkdirAll(coverDir, 0755)
			_ = os.WriteFile(localPath, body, 0644)
			return body, nil
		}
	}

	return nil, fmt.Errorf("cover not found for %s", appid)
}
