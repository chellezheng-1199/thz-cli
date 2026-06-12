// Package generate 的测试。
package generate

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"thz-cli/internal/index"
)

func TestBuildPromptContainsChunkIDs(t *testing.T) {
	_, user := BuildPrompt("Q?", []index.Chunk{{ChunkID: "c1", DocID: "d", Page: 1, Text: "hello"}})
	if user == "" || !strings.Contains(user, "chunk_id=c1") {
		t.Fatalf("prompt: %s", user)
	}
}

func TestGenerateStream(t *testing.T) {
	// 模拟 LLM SSE 流式响应。
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		// 发送 3 个 delta token，模拟 JSON 流。
		deltas := []string{
			`{"answer":"根据`,
			`文献研究，`,
			`太赫兹频率为0.3THz。","claims":[]}`,
		}
		for _, d := range deltas {
			fmt.Fprintf(w, "data: %s\n\n", fmt.Sprintf(
				`{"choices":[{"delta":{"content":%q}}]}`, d))
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		w.(http.Flusher).Flush()
	}))
	defer ts.Close()

	client := &OpenAICompatClient{
		BaseURL:    ts.URL,
		APIKey:     "test",
		Model:      "test-model",
		HTTPClient: ts.Client(),
	}

	var deltas []string
	resp, err := client.GenerateStream(context.Background(), "sys", "user", func(d string) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("GenerateStream 失败: %v", err)
	}

	if len(deltas) != 3 {
		t.Errorf("期望 3 个 delta，得到 %d: %v", len(deltas), deltas)
	}

	if resp.Answer == "" {
		t.Error("Answer 不应为空")
	}
	t.Logf("Answer: %s", resp.Answer)
}
