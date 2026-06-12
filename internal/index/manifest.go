// Package index — manifest.json 与 chunks.jsonl 的读写。
package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const (
	manifestName = "manifest.json" // 索引元数据文件名
	chunksName   = "chunks.jsonl"  // 每行一个 Chunk JSON
)

// Manifest 描述索引版本、嵌入模型、文档指纹等。
type Manifest struct {
	Version         int               `json:"version"`
	EmbedModelID    string            `json:"embed_model_id"`
	DocFingerprints map[string]string `json:"doc_fingerprints,omitempty"` // doc_id → 文件指纹
	IndexedAt       time.Time         `json:"indexed_at"`
	ChunkCount      int               `json:"chunk_count"`
}

func manifestPath(dir string) string {
	return filepath.Join(dir, manifestName)
}

func chunksPath(dir string) string {
	return filepath.Join(dir, chunksName)
}

// loadManifest 文件不存在时返回空 Manifest（非错误）。
func loadManifest(dir string) (Manifest, error) {
	data, err := os.ReadFile(manifestPath(dir))
	if err != nil {
		if os.IsNotExist(err) {
			return Manifest{DocFingerprints: map[string]string{}}, nil
		}
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, err
	}
	if m.DocFingerprints == nil {
		m.DocFingerprints = map[string]string{}
	}
	return m, nil
}

func saveManifest(dir string, m Manifest) error {
	if m.DocFingerprints == nil {
		m.DocFingerprints = map[string]string{}
	}
	data, err := json.MarshalIndent(m, "", "  ") // 缩进便于人工查看
	if err != nil {
		return err
	}
	return os.WriteFile(manifestPath(dir), data, 0o644) // 0o644 = rw-r--r--
}
