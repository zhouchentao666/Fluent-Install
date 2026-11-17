package app

import "embed"

// Assets 收集由 main 包声明并注入的嵌入式资源。
//
// Go 的 //go:embed 指令只能引用声明文件所在目录及子目录下的文件，
// 因此这些资源统一在模块根目录的 main 包中嵌入，启动时再注入本包。
type Assets struct {
	AppIcon      embed.FS
	DonateAssets embed.FS
	OstDLLs      embed.FS

	WechatPayImage []byte
	AlipayImage    []byte

	SteamAPI64DLL []byte

	GoldbergRegularX86      []byte
	GoldbergRegularX64      []byte
	GoldbergExperimentalX86 []byte
	GoldbergExperimentalX64 []byte

	SteamAPICheckBypassX64 []byte
	SteamAPICheckBypassX86 []byte

	UplayLoaderDLL []byte
}

// SetAssets 注入嵌入式资源，必须在 NewApp 之前调用。
func SetAssets(a Assets) {
	appIconFS = a.AppIcon
	donateAssetsFS = a.DonateAssets
	ostDLLFS = a.OstDLLs

	wechatPayImage = a.WechatPayImage
	alipayImage = a.AlipayImage

	steamAPI64DLL = a.SteamAPI64DLL

	goldbergRegularX86 = a.GoldbergRegularX86
	goldbergRegularX64 = a.GoldbergRegularX64
	goldbergExperimentalX86 = a.GoldbergExperimentalX86
	goldbergExperimentalX64 = a.GoldbergExperimentalX64

	steamApiCheckBypassX64 = a.SteamAPICheckBypassX64
	steamApiCheckBypassX86 = a.SteamAPICheckBypassX86

	uplayLoaderDLL = a.UplayLoaderDLL
}
