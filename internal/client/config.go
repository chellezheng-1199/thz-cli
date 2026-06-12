// Package client — CLI 连接 RAG 服务所需的精简配置。
package client

import (
	"thz-cli/internal/config" // 复用 YAML 加载逻辑
)

// Config 是 CLI 实际用到的两个字段（从 AppConfig 投影而来）。
type Config struct {
	BaseURL string // thz-server 根 URL，如 http://127.0.0.1:8080
	PDFRoot string // 本地 PDF 目录，cite 命令打开文件用
}

// LoadConfig 读 config.yaml；读失败则用内嵌默认值。
func LoadConfig() Config {
	// 先构造带默认 Client 段的 AppConfig 指针。
	cfg := &config.AppConfig{
		Client: config.ClientConfig{
			APIURL:  "http://127.0.0.1:8080",
			PDFRoot: "./pdfs",
		},
	}
	// Load("") 按 THZ_CONFIG → ./config.yaml → ~/.thz/config.yaml 查找。
	if c, err := config.Load(""); err == nil {
		cfg = c // 只有 err==nil 才替换
	}
	return Config{
		BaseURL: cfg.Client.APIURL,
		PDFRoot: cfg.Client.PDFRoot,
	}
}
