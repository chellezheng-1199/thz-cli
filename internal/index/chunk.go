// Package index 定义 Chunk、Manifest，以及 stable 索引存储与混合检索。
package index

// ChunkType 区分 chunk 来源的语义类型。
type ChunkType string

const (
	ChunkTypeText      ChunkType = "text"      // 正文段落
	ChunkTypeTable     ChunkType = "table"     // 表格
	ChunkTypeReference ChunkType = "reference" // 参考文献
	ChunkTypeCaption   ChunkType = "caption"   // 图/表标题
)

// Chunk 是索引中的一条文本块，贯穿 ingest、检索、引用溯源。
type Chunk struct {
	ChunkID      string    `json:"chunk_id"`           // 全局唯一 ID
	DocID        string    `json:"doc_id"`             // 所属文献
	Page         int       `json:"page"`               // 页码
	Section      string    `json:"section,omitempty"`  // 章节名（可选）
	RelativePath string    `json:"relative_path"`      // PDF 相对路径
	Text         string    `json:"text"`               // 正文
	Vector       []float32 `json:"vector,omitempty"`   // 嵌入向量
	ChunkType    ChunkType `json:"chunk_type,omitempty"` // 语义类型（可选）
}
