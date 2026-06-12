// Package generate 调用 LLM 生成带 chunk 引用的结构化 JSON 答案。
package generate

import (
	"bufio"        // Scanner 逐行读 SSE
	"bytes"        // 请求 body
	"context"      // HTTP 超时
	"encoding/json" // 编解码 chat API
	"fmt"          // 错误包装
	"net/http"
	"strings"      // TrimPrefix、TrimSuffix URL
	"time"
)

// Claim LLM JSON 里的一条断言。
type Claim struct {
	Text     string   `json:"text"`
	ChunkIDs []string `json:"chunk_ids"`
}

// Response LLM 必须返回的 JSON 根结构。
type Response struct {
	Answer string  `json:"answer"`
	Claims []Claim `json:"claims"`
}

// Client 抽象 LLM 调用，便于测试 mock。
type Client interface {
	Generate(ctx context.Context, systemPrompt, userPrompt string) (Response, error)
	ModelID() string
}

// Streamer 可选流式接口：支持逐 token 回调。
// Client 实现此接口后，query.Service 可优先使用 GenerateStream。
type Streamer interface {
	Client
	// GenerateStream 流式生成：每收到一个 delta token 调用 onDelta，
	// 流结束后返回完整的 Response。
	GenerateStream(ctx context.Context, systemPrompt, userPrompt string, onDelta func(delta string)) (Response, error)
}

// OpenAICompatClient 对接 /v1/chat/completions 风格 API。
type OpenAICompatClient struct {
	BaseURL    string
	APIKey     string
	Model      string
	HTTPClient *http.Client // 可选注入，测试时用 httptest
}

func (c *OpenAICompatClient) ModelID() string {
	if c.Model == "" {
		return "default-llm"
	}
	return c.Model
}

func (c *OpenAICompatClient) client() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 180 * time.Second}
}

// chatReq 等是未导出类型，仅本包 JSON 序列化用。
type chatReq struct {
	Model          string        `json:"model"`
	Messages       []chatMessage `json:"messages"`
	ResponseFormat *respFormat   `json:"response_format,omitempty"`
	Temperature    float64       `json:"temperature"`
	Stream         bool          `json:"stream,omitempty"` // 流式请求标记
}

type chatMessage struct {
	Role    string `json:"role"`    // system | user | assistant
	Content string `json:"content"`
}

type respFormat struct {
	Type string `json:"type"` // json_object 强制 JSON 输出
}

type chatResp struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// streamChunk 是 OpenAI SSE 流式响应的单个 chunk 结构。
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"` // 非 nil 表示流结束
	} `json:"choices"`
}

func (c *OpenAICompatClient) Generate(ctx context.Context, systemPrompt, userPrompt string) (Response, error) {
	body, _ := json.Marshal(chatReq{
		Model: c.ModelID(),
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		ResponseFormat: &respFormat{Type: "json_object"},
		Temperature:    0.2, // 低温度减少幻觉
	})

	base := c.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	url := strings.TrimSuffix(base, "/") + "/chat/completions"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("LLM HTTP %d", resp.StatusCode)
	}

	var parsed chatResp
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return Response{}, err
	}
	if len(parsed.Choices) == 0 {
		return Response{}, fmt.Errorf("LLM 空响应")
	}

	content := parsed.Choices[0].Message.Content
	var out Response
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		return Response{}, fmt.Errorf("解析 LLM JSON: %w", err) // %w 包装错误供 errors.Is/Unwrap
	}
	return out, nil
}

// GenerateStream 流式生成：发送 stream:true 请求，逐 token 调用 onDelta，
// 流结束后解析完整 JSON 并返回 Response。
func (c *OpenAICompatClient) GenerateStream(ctx context.Context, systemPrompt, userPrompt string, onDelta func(delta string)) (Response, error) {
	body, _ := json.Marshal(chatReq{
		Model: c.ModelID(),
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		ResponseFormat: &respFormat{Type: "json_object"},
		Temperature:    0.2,
		Stream:         true,
	})

	base := c.BaseURL
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	url := strings.TrimSuffix(base, "/") + "/chat/completions"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("LLM HTTP %d", resp.StatusCode)
	}

	// 逐行读取 SSE 流，拼接完整内容。
	var fullContent strings.Builder
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()

		// SSE 格式：以 "data: " 开头的行包含 JSON 数据。
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")

		// [DONE] 表示流结束。
		if data == "[DONE]" {
			break
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue // 跳过解析失败的 chunk
		}

		if len(chunk.Choices) == 0 {
			continue
		}

		delta := chunk.Choices[0].Delta.Content
		if delta != "" {
			fullContent.WriteString(delta)
			if onDelta != nil {
				onDelta(delta)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return Response{}, fmt.Errorf("SSE 流读取错误: %w", err)
	}

	content := fullContent.String()
	if content == "" {
		return Response{}, fmt.Errorf("LLM 流式空响应")
	}

	var out Response
	if err := json.Unmarshal([]byte(content), &out); err != nil {
		return Response{}, fmt.Errorf("解析 LLM JSON: %w", err)
	}
	return out, nil
}
