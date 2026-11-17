package app

import (
	"encoding/base64"
)

// 捐赠图片资源，由 main 包启动时通过 SetAssets 注入。
var wechatPayImage []byte
var alipayImage []byte

func (a *App) GetWechatPayImage() string {
	if len(wechatPayImage) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(wechatPayImage)
}

func (a *App) GetAlipayImage() string {
	if len(alipayImage) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(alipayImage)
}
