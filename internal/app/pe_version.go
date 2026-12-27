package app

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// peFileVersion 读取 PE 文件 VERSIONINFO 资源中的 FileVersion，
// 取前三段（如 "1.2.4"）；文件缺失或无版本资源时返回空串。
// 仅解析版本信息，不加载模块、不执行任何 DllMain 代码。
func peFileVersion(path string) string {
	versionDLL := windows.NewLazySystemDLL("version.dll")
	getSize := versionDLL.NewProc("GetFileVersionInfoSizeW")
	getInfo := versionDLL.NewProc("GetFileVersionInfoW")
	queryValue := versionDLL.NewProc("VerQueryValueW")

	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}

	size, _, _ := getSize.Call(uintptr(unsafe.Pointer(pathPtr)), 0)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	// GetFileVersionInfoW(路径, handle=0, 缓冲区长度, 缓冲区)
	if r, _, _ := getInfo.Call(
		uintptr(unsafe.Pointer(pathPtr)), 0,
		size, uintptr(unsafe.Pointer(&buf[0])),
	); r == 0 {
		return ""
	}

	// 根块 "\\":返回 VS_FIXEDFILEINFO 指针。
	var fixed *windows.VS_FIXEDFILEINFO
	var fixedLen uint32
	if r, _, _ := queryValue.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&rootVersionBlock[0])),
		uintptr(unsafe.Pointer(&fixed)),
		uintptr(unsafe.Pointer(&fixedLen)),
	); r == 0 || fixed == nil {
		return ""
	}
	if fixed.Signature != 0xFEEF04BD {
		return ""
	}

	major := fixed.FileVersionMS >> 16
	minor := fixed.FileVersionMS & 0xFFFF
	patch := fixed.FileVersionLS >> 16
	if major == 0 && minor == 0 && patch == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", major, minor, patch)
}

// rootVersionBlock 为版本资源查询根块名 "\\"（UTF-16，含结尾 NUL）。
var rootVersionBlock = []uint16{'\\', 0}
