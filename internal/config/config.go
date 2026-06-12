// Package config 负责从 YAML 文件加载应用配置并填充默认值。
package config

import (
	"os"           // ReadFile、Getenv、Stat、UserHomeDir
	"path/filepath" // Join 拼接路径

	"gopkg.in/yaml.v3" // 第三方 YAML 解析库
)

// AppConfig 映射 config.yaml 顶层键。
type AppConfig struct {
	Server    ServerConfig    `yaml:"server"`    // 结构体 tag 指定 YAML 字段名
	Embedding EmbeddingConfig `yaml:"embedding"`
	LLM       LLMConfig       `yaml:"llm"`
	Client    ClientConfig    `yaml:"client"`
}

// ServerConfig thz-server 监听与数据目录。
type ServerConfig struct {
	Addr         string `yaml:"addr"`
	IndexRoot    string `yaml:"index_root"`
	PDFRoot      string `yaml:"pdf_root"`
	MarkdownDir  string `yaml:"markdown_dir"`
	IngestReport string `yaml:"ingest_report"`
}

// EmbeddingConfig Ollama 等嵌入服务。
type EmbeddingConfig struct {
	OllamaURL string `yaml:"ollama_url"`
	Model     string `yaml:"model"`
}

// LLMConfig OpenAI 兼容大模型 API。
type LLMConfig struct {
	APIURL string `yaml:"api_url"`
	APIKey string `yaml:"api_key"`
	Model  string `yaml:"model"`
}

// ClientConfig thz CLI 连接服务端与本地 PDF 路径。
type ClientConfig struct {
	APIURL  string `yaml:"api_url"`
	PDFRoot string `yaml:"pdf_root"`
}

// Load 读取 YAML 并 applyDefaults；configPath 空则自动 findConfig。
func Load(configPath string) (*AppConfig, error) {
	cfg := new(AppConfig) // new(T) 等价 &AppConfig{}，返回 *AppConfig

	path := configPath
	if path == "" {
		path = findConfig()
	}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
	}

	cfg.applyDefaults() // 方法接收者是指针，会修改 cfg 本身
	return cfg, nil
}

// MustLoad 失败 panic，适合 main 里「配置必须存在」。
func MustLoad(configPath string) *AppConfig {
	cfg, err := Load(configPath)
	if err != nil {
		panic("加载配置失败: " + err.Error()) // panic 会打印栈并退出
	}
	return cfg
}

// findConfig 按优先级返回第一个存在的配置文件路径。
func findConfig() string {
	if p := os.Getenv("THZ_CONFIG"); p != "" {
		return p
	}
	if _, err := os.Stat("config.yaml"); err == nil {
		return "config.yaml"
	}
	home, err := os.UserHomeDir()
	if err == nil {
		p := filepath.Join(home, ".thz", "config.yaml")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "" // 全无则 Load 只用默认值
}

// applyDefaults 为空字符串的字段写入合理默认（指针接收者可改结构体）。
func (c *AppConfig) applyDefaults() {
	if c.Server.Addr == "" {
		c.Server.Addr = ":8080"
	}
	if c.Server.IndexRoot == "" {
		c.Server.IndexRoot = "./data/index"
	}
	if c.Server.PDFRoot == "" {
		c.Server.PDFRoot = "./pdfs"
	}
	if c.Server.MarkdownDir == "" {
		c.Server.MarkdownDir = "./data/markitdown"
	}
	if c.Server.IngestReport == "" {
		c.Server.IngestReport = "./data/ingest_report.jsonl"
	}
	if c.Embedding.OllamaURL == "" {
		c.Embedding.OllamaURL = "http://127.0.0.1:11434"
	}
	if c.Embedding.Model == "" {
		c.Embedding.Model = "nomic-embed-text"
	}
	if c.LLM.APIURL == "" {
		c.LLM.APIURL = "https://api.deepseek.com/v1"
	}
	if c.LLM.Model == "" {
		c.LLM.Model = "deepseek-v4-pro"
	}
	if c.Client.APIURL == "" {
		c.Client.APIURL = "http://127.0.0.1:8080"
	}
	if c.Client.PDFRoot == "" {
		c.Client.PDFRoot = "./pdfs"
	}
}
