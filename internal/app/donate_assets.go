package app

import (
	"embed"
	"encoding/base64"
)

// donateAssetsFS 捐赠图片资源，由 main 包启动时通过 SetAssets 注入。
var donateAssetsFS embed.FS

// DonateImageResult 返回捐赠图片的 base64 编码
type DonateImageResult struct {
	Success bool   `json:"success"`
	Data    string `json:"data"`
	Error   string `json:"error,omitempty"`
}

// GetDonateImageBase64 返回指定捐赠图片的 base64 编码
// name 可以是: "wechat" (微信), "alipay" (支付宝)
func (a *App) GetDonateImageBase64(name string) DonateImageResult {
	var filename string
	switch name {
	case "wechat":
		filename = "resources/assets/微信.jpg"
	case "alipay":
		filename = "resources/assets/支付宝.jpg"
	default:
		return DonateImageResult{
			Success: false,
			Error:   "未知的图片名称",
		}
	}

	data, err := donateAssetsFS.ReadFile(filename)
	if err != nil {
		return DonateImageResult{
			Success: false,
			Error:   err.Error(),
		}
	}

	// 转换为 base64
	base64Data := base64.StdEncoding.EncodeToString(data)
	return DonateImageResult{
		Success: true,
		Data:    "data:image/jpeg;base64," + base64Data,
	}
}
