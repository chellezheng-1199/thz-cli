// Package api 定义 thz RAG 服务与 CLI 之间的 HTTP JSON 契约。
// 包注释会出现在 godoc 文档顶部；api 包只放类型与常量，不含业务逻辑。
package api

import "time" // IndexedAt 等字段用 time.Time

// 响应 JSON 里 type 字段的取值常量。
const (
	ResponseTypeAnswer  = "answer"  // 正常回答
	ResponseTypeRefusal = "refusal" // 拒答（语料外或校验失败）
)

// 拒答发生在哪一阶段。
const (
	RefusalStageRetrieval  = "retrieval"  // 检索：无命中/分数低
	RefusalStageGeneration = "generation" // 生成后 claim 校验失败
)

// ingest 索引构建任务在服务端的状态机字符串。
const (
	IngestStateIdle     = "idle"     // 空闲
	IngestStateBuilding = "building" // 后台构建索引
	IngestStateSwapping = "swapping" // 切换 stable（本项目中较少单独暴露）
	IngestStateFailed   = "failed"   // 构建失败
)

// AskRequest POST /ask 的请求体。
type AskRequest struct {
	Query string `json:"query"` // json tag 指定序列化字段名
}

// AskResponse 成功回答时的 JSON 形状。
type AskResponse struct {
	Type         string          `json:"type"`                    // 应为 "answer"
	Answer       string          `json:"answer,omitempty"`        // omitempty：空字符串时不输出该键
	Claims       []Claim         `json:"claims,omitempty"`        // 带引用的断言列表
	Citations    []Citation      `json:"citations,omitempty"`     // 文献锚点
	Evidence     []EvidenceEntry `json:"evidence,omitempty"`      // 检索得分明细
	IndexVersion int             `json:"index_version"`           // 回答所依据的索引版本
	IndexedAt    time.Time       `json:"indexed_at"`              // 索引构建 UTC 时间
}

// RefusalResponse POST /ask 返回拒答时的 JSON。
type RefusalResponse struct {
	Type          string          `json:"type"`                     // "refusal"
	Stage         string          `json:"stage"`                    // retrieval | generation
	Reason        string          `json:"reason"`                   // 人类可读原因
	CorpusSummary string          `json:"corpus_summary,omitempty"` // 语料覆盖摘要
	Evidence      []EvidenceEntry `json:"evidence,omitempty"`
	IndexVersion  int             `json:"index_version"`
	IndexedAt     time.Time       `json:"indexed_at"`
}

// Claim LLM 输出的一条断言及其绑定的 citation_id。
type Claim struct {
	Text        string   `json:"text"`
	CitationIDs []string `json:"citation_ids"` // 如 ["cite-1","cite-2"]
}

// Citation 可追溯到 PDF 页码的引用条目。
type Citation struct {
	ID           string `json:"id"`            // 如 cite-1
	DocID        string `json:"doc_id"`        // 文献 ID
	Page         int    `json:"page"`          // 页码
	ChunkID      string `json:"chunk_id"`      // 索引 chunk 主键
	RelativePath string `json:"relative_path"` // 相对 PDFRoot 的路径
	Excerpt      string `json:"excerpt"`       // 摘录片段
}

// EvidenceEntry 检索阶段每条 chunk 的得分与状态。
type EvidenceEntry struct {
	ChunkID string  `json:"chunk_id,omitempty"`
	DocID   string  `json:"doc_id,omitempty"`
	Page    int     `json:"page,omitempty"`
	Score   float64 `json:"score,omitempty"` // 融合分或 BM25 分
	Status  string  `json:"status"`          // hit | excluded | below_threshold
	Reason  string  `json:"reason,omitempty"`
}

// StatusResponse GET /status 的响应。
type StatusResponse struct {
	IndexedCount int       `json:"indexed_count"`      // chunk 总数
	IndexedAt    time.Time `json:"indexed_at"`
	IndexVersion int       `json:"index_version"`
	IngestState  string    `json:"ingest_state"`
	EmbedModel   string    `json:"embed_model"`
	LLMModel     string    `json:"llm_model"`
	PDFRoot      string    `json:"pdf_root,omitempty"`
}

// IngestRequest POST /ingest 可选 body（限定路径）。
type IngestRequest struct {
	Paths []string `json:"paths,omitempty"` // 空则扫描整个 PDFRoot
}

// IngestResponse ingest 任务已受理的响应（202 Accepted）。
type IngestResponse struct {
	JobID   string `json:"job_id"`
	Message string `json:"message"`
	State   string `json:"state"`
}

// ErrorResponse 通用错误 JSON（4xx/5xx）。
type ErrorResponse struct {
	Error   string `json:"error"`             // 简短错误码
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"` // 详细说明
}

// IngestProgress 描述 ingest 的实时进度（SSE 事件数据）。
type IngestProgress struct {
	Stage   string `json:"stage"`   // scanning | parsing | embedding | flushing | swapping | done | error
	File    string `json:"file"`    // 当前处理的文件
	Current int    `json:"current"` // 已处理文件数
	Total   int    `json:"total"`   // 总文件数
	Chunks  int    `json:"chunks"`  // 当前文件的 chunk 数
	Message string `json:"message"` // 人类可读消息
}
