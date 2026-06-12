// Package client 提供 CLI 侧连接 thz-server 的 HTTP 客户端与配置。
package client

import (
	"bufio"        // Scanner 逐行读 SSE
	"bytes"        // bytes.NewReader 包装 JSON body
	"context"      // 请求超时与取消
	"encoding/json" // JSON 编解码
	"fmt"          // Errorf
	"io"           // ReadAll 读响应体
	"net/http"     // 标准 HTTP 客户端
	"strings"      // TrimPrefix、ReplaceAll
	"time"         // Client.Timeout

	"thz-cli/internal/api" // 共享的 API 类型
)

// RAGClient 封装 BaseURL 与 http.Client。
type RAGClient struct {
	cfg    Config       // BaseURL、PDFRoot
	client *http.Client // 带全局超时的 HTTP 客户端
}

// New 根据配置构造 RAGClient。
func New(cfg Config) *RAGClient {
	return &RAGClient{
		cfg:    cfg,
		client: &http.Client{Timeout: 120 * time.Second}, // 单次请求最长 120s
	}
}

// AskResult 区分三种业务结果：成功答案、拒答、LLM 错误（502）。
type AskResult struct {
	Answer  *api.AskResponse    // type=answer
	Refusal *api.RefusalResponse // type=refusal
	Err     *api.ErrorResponse   // HTTP 502 llm_error
}

// Status 调用 GET /status，返回索引 chunk 数、版本、ingest 状态等。
func (c *RAGClient) Status(ctx context.Context) (api.StatusResponse, error) {
	// NewRequestWithContext 把 ctx 绑到请求上，超时/取消会中断 Do。
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/status", nil)
	if err != nil {
		return api.StatusResponse{}, err // 零值 + err 是 Go 常见返回模式
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return api.StatusResponse{}, err
	}
	defer resp.Body.Close() // defer 确保关闭 body，释放连接回连接池

	if resp.StatusCode != http.StatusOK {
		return api.StatusResponse{}, readAPIError(resp)
	}

	var st api.StatusResponse
	// json.Decoder 从 resp.Body 流式解码到结构体。
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return api.StatusResponse{}, err
	}
	return st, nil
}

// Ask 调用 POST /ask，根据 JSON 的 type 字段解析不同响应体。
func (c *RAGClient) Ask(ctx context.Context, query string) (AskResult, error) {
	body, _ := json.Marshal(api.AskRequest{Query: query}) // Marshal 得到 []byte

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/ask", bytes.NewReader(body))
	if err != nil {
		return AskResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return AskResult{}, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body) // 先读全 body，便于多次 Unmarshal
	if err != nil {
		return AskResult{}, err
	}

	if resp.StatusCode == http.StatusBadGateway {
		var er api.ErrorResponse
		_ = json.Unmarshal(data, &er) // 忽略 unmarshal 错误，可能部分字段为空
		return AskResult{Err: &er}, nil // 业务错误不算 transport error
	}
	if resp.StatusCode != http.StatusOK {
		return AskResult{}, fmt.Errorf("ask HTTP %d: %s", resp.StatusCode, string(data))
	}

	// 匿名 struct 只解析 type 字段，决定完整反序列化目标类型。
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return AskResult{}, err
	}
	if probe.Type == api.ResponseTypeRefusal {
		var ref api.RefusalResponse
		if err := json.Unmarshal(data, &ref); err != nil {
			return AskResult{}, err
		}
		return AskResult{Refusal: &ref}, nil
	}

	var ans api.AskResponse
	if err := json.Unmarshal(data, &ans); err != nil {
		return AskResult{}, err
	}
	return AskResult{Answer: &ans}, nil
}

// AskStream 流式调用 POST /ask/stream。
// onStatus 在检索/生成阶段切换时被调用；onDelta 每收到一段 answer 正文增量。
// 流结束后返回完整的 AskResult（含 citations/claims）。
func (c *RAGClient) AskStream(ctx context.Context, query string, onStatus func(stage string), onDelta func(delta string)) (AskResult, error) {
	body, _ := json.Marshal(api.AskRequest{Query: query})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/ask/stream", bytes.NewReader(body))
	if err != nil {
		return AskResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return AskResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		return AskResult{}, fmt.Errorf("ask/stream HTTP %d: %s", resp.StatusCode, string(data))
	}

	// 逐行读取 SSE 事件流；done 事件可能较大，扩大单行缓冲。
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64*1024), 2*1024*1024)
	var result AskResult

	for scanner.Scan() {
		line := scanner.Text()

		// 事件类型行：event: delta / done / refusal / error
		if strings.HasPrefix(line, "event: ") {
			eventType := strings.TrimPrefix(line, "event: ")

			// 下一行应为 "data: ..."
			if !scanner.Scan() {
				break
			}
			dataLine := scanner.Text()
			if !strings.HasPrefix(dataLine, "data: ") {
				continue
			}
			data := strings.TrimPrefix(dataLine, "data: ")

			switch eventType {
			case "status":
				if onStatus != nil {
					onStatus(data)
				}
			case "delta":
				// 反转义 SSE 换行。
				text := strings.ReplaceAll(data, "\\n", "\n")
				if onDelta != nil {
					onDelta(text)
				}
			case "done":
				var ans api.AskResponse
				if err := json.Unmarshal([]byte(data), &ans); err == nil {
					result.Answer = &ans
				}
			case "refusal":
				var ref api.RefusalResponse
				if err := json.Unmarshal([]byte(data), &ref); err == nil {
					result.Refusal = &ref
				}
			case "error":
				result.Err = &api.ErrorResponse{Error: "stream_error", Message: data}
			}
			continue
		}
	}

	if err := scanner.Err(); err != nil {
		return AskResult{}, fmt.Errorf("SSE 流读取错误: %w", err)
	}

	return result, nil
}

// readAPIError 非 200 时把 body 拼进 error 字符串。
func readAPIError(resp *http.Response) error {
	data, _ := io.ReadAll(resp.Body)
	return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(data))
}

// IngestAndWatch 触发 ingest 并实时接收进度事件。
// onProgress 每收到一个进度事件时被调用，直到 ingest 完成（stage=done/error）或 ctx 取消。
func (c *RAGClient) IngestAndWatch(ctx context.Context, onProgress func(p api.IngestProgress)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/ingest/progress", nil)
	if err != nil {
		return err
	}

	// 使用无超时的客户端（ingest 可能很久）。
	httpClient := &http.Client{}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ingest/progress HTTP %d: %s", resp.StatusCode, string(data))
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event: ") {
			// 下一行应为 "data: ..."
			if !scanner.Scan() {
				break
			}
			dataLine := scanner.Text()
			if !strings.HasPrefix(dataLine, "data: ") {
				continue
			}
			data := strings.TrimPrefix(dataLine, "data: ")

			var p api.IngestProgress
			if err := json.Unmarshal([]byte(data), &p); err != nil {
				continue
			}
			if onProgress != nil {
				onProgress(p)
			}
			if p.Stage == "done" || p.Stage == "error" {
				return nil
			}
		}
	}

	return scanner.Err()
}
