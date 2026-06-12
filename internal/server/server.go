// Package server 实现 thz RAG 的 HTTP 服务：/health、/status、/ask、/ingest。
package server

import (
	"context"       // Ask、ingest 超时
	"encoding/json" // 解析请求、写 JSON 响应
	"fmt"           // Sprintf job ID、Fprintf SSE
	"log"           // ingest 后台日志
	"net/http"      // ServeMux、HandlerFunc
	"strings"       // ReplaceAll（SSE 转义）
	"sync"          // RWMutex 保护 ingest 状态
	"time"          // 超时、时间戳

	"thz-cli/internal/api"
	"thz-cli/internal/embed"
	"thz-cli/internal/generate"
	"thz-cli/internal/index"
	"thz-cli/internal/ingest"
	"thz-cli/internal/query"
)

// Config 构造 Server 所需的全部依赖配置。
type Config struct {
	Addr        string // HTTP 监听地址
	IndexRoot   string
	PDFRoot     string
	MarkdownDir string // markitdown 输出目录
	OllamaURL   string
	EmbedModel  string
	LLMBaseURL  string
	LLMAPIKey   string
	LLMModel    string
	ReportPath  string // ingest 失败 JSONL
}

// Server 持有 query 服务、ingest runner 与 ingest 状态。
type Server struct {
	cfg    Config
	query  *query.Service   // 问答编排
	runner *ingest.Runner   // PDF → 索引

	mu          sync.RWMutex // 读多写少：status 读、ingest 写
	ingestState string       // idle/building/failed
	lastJobID   string

	// 进度广播：订阅者注册 channel，Runner 回调时写入。
	subMu      sync.Mutex
	progressSubs []chan ingest.Progress
}

// New 组装默认 embed/LLM 客户端与 ingest runner。
func New(cfg Config) *Server {
	if cfg.EmbedModel == "" {
		cfg.EmbedModel = "nomic-embed-text"
	}
	if cfg.LLMModel == "" {
		cfg.LLMModel = "deepseek-v4-pro"
	}

	// 接口类型变量可以持有具体结构体指针（隐式实现 interface）。
	var embedder embed.Client = &embed.OllamaClient{BaseURL: cfg.OllamaURL, Model: cfg.EmbedModel}
	var generator generate.Client = &generate.OpenAICompatClient{
		BaseURL: cfg.LLMBaseURL,
		APIKey:  cfg.LLMAPIKey,
		Model:   cfg.LLMModel,
	}

	// 使用 markitdown 解析器提取 PDF 文本。
	chunker := ingest.Chunker{Config: ingest.DefaultChunkerConfig()}
	parser := ingest.MarkitdownParser{Chunker: chunker}

	runner := &ingest.Runner{
		PDFRoot:     cfg.PDFRoot,
		IndexRoot:   cfg.IndexRoot,
		MarkdownDir: cfg.MarkdownDir,
		Parser:      parser,
		Embedder:    embedder,
		ReportPath:  cfg.ReportPath,
	}

	qcfg := query.Config{
		IndexRoot: cfg.IndexRoot,
		Embedder:  embedder,
		Generator: generator,
	}

	s := &Server{
		cfg:         cfg,
		query:       query.NewService(qcfg),
		runner:      runner,
		ingestState: api.IngestStateIdle,
	}

	// Runner 进度回调：广播给所有 SSE 订阅者。
	runner.OnProgress = func(p ingest.Progress) {
		s.broadcastProgress(p)
	}

	return s
}

// NewWithDeps 测试注入 mock query/runner，跳过真实 Ollama/LLM。
func NewWithDeps(cfg Config, q *query.Service, r *ingest.Runner) *Server {
	return &Server{cfg: cfg, query: q, runner: r, ingestState: api.IngestStateIdle}
}

// Handler 注册路由并返回 http.Handler（Go 1.22+ 支持 "METHOD /path" 模式）。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /status", s.handleStatus)
	mux.HandleFunc("POST /ask", s.handleAsk)
	mux.HandleFunc("POST /ask/stream", s.handleAskStream)
	mux.HandleFunc("POST /ingest", s.handleIngest)
	mux.HandleFunc("GET /ingest/progress", s.handleIngestProgress)
	return mux
}

// ListenAndServe 启动阻塞式 HTTP 服务。
func (s *Server) ListenAndServe() error {
	addr := s.cfg.Addr
	if addr == "" {
		addr = ":8080"
	}
	return http.ListenAndServe(addr, s.Handler())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	store, err := index.OpenStore(s.cfg.IndexRoot)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "index_error", err.Error())
		return
	}
	m := store.Manifest()

	s.mu.RLock() // 并发读 ingestState
	state := s.ingestState
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, api.StatusResponse{
		IndexedCount: m.ChunkCount,
		IndexedAt:    m.IndexedAt,
		IndexVersion: m.Version,
		IngestState:  state,
		EmbedModel:   m.EmbedModelID,
		LLMModel:     s.cfg.LLMModel,
		PDFRoot:      s.cfg.PDFRoot,
	})
}

func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	var req api.AskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Query == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "query 不能为空")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	result, err := s.query.Ask(ctx, req.Query)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "ask_error", err.Error())
		return
	}
	if result.LLMError != nil {
		writeErr(w, http.StatusBadGateway, "llm_error", result.LLMError.Error())
		return
	}
	if result.Refusal != nil {
		writeJSON(w, http.StatusOK, result.Refusal) // 拒答仍 200，靠 type 区分
		return
	}
	writeJSON(w, http.StatusOK, result.Answer)
}

// handleAskStream 流式问答 SSE 端点。
// 逐 token 推送 LLM 原始输出（event: delta），完成后推送完整结果（event: done）。
func (s *Server) handleAskStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}

	var req api.AskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if req.Query == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "query 不能为空")
		return
	}

	// SSE 必要的 header。
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming_unsupported", "ResponseWriter 不支持 Flush")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()

	// 立即发送首条状态，避免客户端长时间收不到任何字节。
	fmt.Fprintf(w, "event: status\ndata: retrieving\n\n")
	flusher.Flush()

	result, err := s.query.AskStream(ctx, req.Query, query.AskStreamCallbacks{
		OnStatus: func(stage string) {
			fmt.Fprintf(w, "event: status\ndata: %s\n\n", stage)
			flusher.Flush()
		},
		OnDelta: func(delta string) {
			fmt.Fprintf(w, "event: delta\ndata: %s\n\n", sseEscape(delta))
			flusher.Flush()
		},
	})
	if err != nil {
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", sseEscape(err.Error()))
		flusher.Flush()
		return
	}
	if result.LLMError != nil {
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", sseEscape(result.LLMError.Error()))
		flusher.Flush()
		return
	}
	if result.Refusal != nil {
		data, _ := json.Marshal(result.Refusal)
		fmt.Fprintf(w, "event: refusal\ndata: %s\n\n", string(data))
		flusher.Flush()
		return
	}

	// done 事件：完整的 AskResponse（含 citations/claims）。
	data, _ := json.Marshal(result.Answer)
	fmt.Fprintf(w, "event: done\ndata: %s\n\n", string(data))
	flusher.Flush()
}

// sseEscape 将字符串转义为安全的 SSE data 字段值（换行 → \\n）。
func sseEscape(s string) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	return s
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "use POST")
		return
	}
	if s.runner.IsRunning() {
		writeErr(w, http.StatusConflict, "ingest_in_progress", "ingest 正在进行中")
		return
	}

	jobID := fmt.Sprintf("job-%d", time.Now().UnixNano())

	s.mu.Lock()
	s.ingestState = api.IngestStateBuilding
	s.lastJobID = jobID
	s.mu.Unlock()

	// goroutine 异步跑 ingest，HTTP 立即返回 202。
	go func() {
		ctx := context.Background()
		res, err := s.runner.Run(ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			log.Printf("ingest failed: %v", err)
			if len(res.FailedFiles) > 0 {
				log.Printf("failed files: %v", res.FailedFiles)
			}
			if len(res.ReportLines) > 0 {
				log.Printf("error details:")
				for _, line := range res.ReportLines {
					log.Printf("  %s", line)
				}
			}
			if err == ingest.ErrIngestInProgress {
				s.ingestState = api.IngestStateBuilding
			} else {
				s.ingestState = api.IngestStateFailed
			}
			return
		}
		log.Printf("ingest completed: processed=%d skipped=%d failed=%d",
			res.Processed, res.Skipped, len(res.FailedFiles))
		s.ingestState = api.IngestStateIdle
	}()

	writeJSON(w, http.StatusAccepted, api.IngestResponse{
		JobID:   jobID,
		Message: "ingest 已启动",
		State:   api.IngestStateBuilding,
	})
}

// broadcastProgress 将进度事件发送给所有 SSE 订阅者。
func (s *Server) broadcastProgress(p ingest.Progress) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for _, ch := range s.progressSubs {
		select {
		case ch <- p:
		default: // 慢消费者丢弃，不阻塞 Runner
		}
	}
}

// subscribeProgress 注册一个进度订阅者，返回接收 channel。
func (s *Server) subscribeProgress() chan ingest.Progress {
	ch := make(chan ingest.Progress, 32)
	s.subMu.Lock()
	s.progressSubs = append(s.progressSubs, ch)
	s.subMu.Unlock()
	return ch
}

// unsubscribeProgress 移除订阅者并关闭 channel。
func (s *Server) unsubscribeProgress(ch chan ingest.Progress) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for i, sub := range s.progressSubs {
		if sub == ch {
			s.progressSubs = append(s.progressSubs[:i], s.progressSubs[i+1:]...)
			close(ch)
			return
		}
	}
}

// handleIngestProgress SSE 端点：客户端连接后实时接收 ingest 进度事件。
// 若 ingest 未在运行，先触发一次 ingest，然后流式推送进度直到完成。
func (s *Server) handleIngestProgress(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming_unsupported", "不支持 SSE")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// 先订阅进度（在触发 ingest 之前，确保不丢事件）。
	ch := s.subscribeProgress()
	defer s.unsubscribeProgress(ch)

	// 如果 ingest 未在运行，触发一次。
	if !s.runner.IsRunning() {
		jobID := fmt.Sprintf("job-%d", time.Now().UnixNano())
		s.mu.Lock()
		s.ingestState = api.IngestStateBuilding
		s.lastJobID = jobID
		s.mu.Unlock()

		go func() {
			ctx := context.Background()
			res, err := s.runner.Run(ctx)
			s.mu.Lock()
			defer s.mu.Unlock()
			if err != nil {
				log.Printf("ingest failed: %v", err)
				s.ingestState = api.IngestStateFailed
				return
			}
			log.Printf("ingest completed: processed=%d skipped=%d failed=%d",
				res.Processed, res.Skipped, len(res.FailedFiles))
			s.ingestState = api.IngestStateIdle
		}()
	}

	// 读取进度事件并写 SSE。
	for {
		select {
		case p, ok := <-ch:
			if !ok {
				return // channel 已关闭
			}
			data, _ := json.Marshal(p)
			fmt.Fprintf(w, "event: progress\ndata: %s\n\n", string(data))
			flusher.Flush()
			if p.Stage == "done" || p.Stage == "error" {
				return // 结束
			}
		case <-r.Context().Done():
			return // 客户端断开
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status) // 必须先设 Header 再 WriteHeader
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, api.ErrorResponse{Error: code, Code: code, Message: msg})
}
