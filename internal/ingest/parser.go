// Package ingest — Parser 接口与通用工具函数。
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"thz-cli/internal/index"
)

// Parser 接口：实现类只需提供 Parse 方法即可被 Runner 使用。
type Parser interface {
	Parse(ctx context.Context, pdfPath, relativePath string) ([]index.Chunk, error)
}

// hashText 取文本前 128 字节 + 末尾 32 字节的 SHA-256 前 8 字节 hex（16 字符）。
// 选取头+尾而非全文，使大文本的 ID 生成仍然是 O(1) 开销。
func hashText(s string) string {
	h := sha256.New()
	if len(s) > 128 {
		h.Write([]byte(s[:128]))
	} else {
		h.Write([]byte(s))
	}
	if len(s) > 160 {
		h.Write([]byte(s[len(s)-32:]))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
