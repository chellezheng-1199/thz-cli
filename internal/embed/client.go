// Package embed 调用 Ollama 等服务把文本变成向量。
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Client 嵌入服务接口：批量 Embed + 模型 ID。
type Client interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
	ModelID() string
}

// OllamaClient 对接 POST /api/embeddings。
type OllamaClient struct {
	BaseURL    string
	Model      string
	HTTPClient *http.Client
}

func (c *OllamaClient) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (c *OllamaClient) ModelID() string {
	if c.Model == "" {
		return "nomic-embed-text"
	}
	return c.Model
}

type ollamaEmbedReq struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"` // Ollama 单条 prompt 字段
}

type ollamaEmbedResp struct {
	Embedding []float64 `json:"embedding"` // Ollama 返回 float64 数组
}

// Embed 逐条调用 embedOne（Ollama API 一次一条）。
func (c *OllamaClient) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts)) // 与输入等长
	for i, text := range texts {
		vec, err := c.embedOne(ctx, text)
		if err != nil {
			return nil, err // 任一条失败则整体失败
		}
		out[i] = vec
	}
	return out, nil
}

func (c *OllamaClient) embedOne(ctx context.Context, text string) ([]float32, error) {
	base := c.BaseURL
	if base == "" {
		base = "http://127.0.0.1:11434"
	}
	body, _ := json.Marshal(ollamaEmbedReq{Model: c.ModelID(), Prompt: text})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama embeddings: HTTP %d", resp.StatusCode)
	}

	var parsed ollamaEmbedResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}

	// float64 → float32 显式转换（索引存储用 float32 省空间）。
	vec := make([]float32, len(parsed.Embedding))
	for i, v := range parsed.Embedding {
		vec[i] = float32(v)
	}
	return vec, nil
}
