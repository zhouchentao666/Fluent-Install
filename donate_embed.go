package main

import (
	_ "embed"
	"encoding/base64"
)

//go:embed resources/assets/微信.jpg
var wechatPayImage []byte

//go:embed resources/assets/支付宝.jpg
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
