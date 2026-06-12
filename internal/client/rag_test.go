// Package client 的测试：用 httptest 模拟 thz-server。
package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest" // 内存 HTTP 测试服务器
	"testing"

	"thz-cli/internal/api"
)

func TestStatusAndAsk(t *testing.T) {
	mux := http.NewServeMux()

	// HandleFunc 注册 mock 的 GET /status。
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(api.StatusResponse{
			IndexedCount: 2,
			IndexVersion: 1,
			IngestState:  api.IngestStateIdle,
			EmbedModel:   "mock",
		})
	})

	mux.HandleFunc("POST /ask", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(api.AskResponse{
			Type:   api.ResponseTypeAnswer,
			Answer: "ok",
			Citations: []api.Citation{{
				ID: "cite-1", DocID: "d", Page: 1, RelativePath: "d.pdf",
			}},
		})
	})

	ts := httptest.NewServer(mux) // 启动临时 HTTP 服务
	defer ts.Close()              // 测试结束关闭

	c := New(Config{BaseURL: ts.URL})
	st, err := c.Status(context.Background())
	if err != nil || st.IndexedCount != 2 {
		t.Fatalf("status: %+v err=%v", st, err)
	}

	res, err := c.Ask(context.Background(), "TDS?")
	resb, _ := json.Marshal(res)
	fmt.Printf("ask: %+v err=%v resb=%s\n", res, err, resb)
	if err != nil || res.Answer == nil {
		t.Fatalf("ask: %+v err=%v", res, err)
	}
}

func TestAskRefusal(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /ask", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(api.RefusalResponse{
			Type:   api.ResponseTypeRefusal,
			Stage:  api.RefusalStageRetrieval,
			Reason: "no hits",
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	c := New(Config{BaseURL: ts.URL})
	res, err := c.Ask(context.Background(), "x")
	if err != nil || res.Refusal == nil {
		t.Fatalf("refusal: %+v err=%v", res, err)
	}
}
