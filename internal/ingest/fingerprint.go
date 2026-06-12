// Package ingest — 文件指纹、doc_id 生成、PDF 扫描、ingest 报告。
package ingest

import (
	"crypto/sha256" // 哈希算法
	"encoding/hex"  // 十六进制编码
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FileFingerprint 用文件名+大小+mtime 生成 16 字符 hex 指纹（非内容 hash）。
func FileFingerprint(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s|%d|%d", filepath.Base(path), info.Size(), info.ModTime().UnixNano())
	return hex.EncodeToString(h.Sum(nil))[:16], nil // 截断前 16 字符
}

// DocIDFromPath 从 PDF 相对路径得到稳定 doc_id。
func DocIDFromPath(relPath string) string {
	base := strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	base = strings.ToLower(base)
	return strings.ReplaceAll(base, " ", "_")
}

// ScanPDFs 递归 WalkDir，收集 .pdf 相对路径 → 绝对路径。
func ScanPDFs(root string) (map[string]string, error) {
	root = filepath.Clean(root)
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".pdf") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = path // 统一用 / 作相对路径分隔符
		return nil
	})
	return out, err
}

// WriteReport 将失败行写入 JSONL 报告文件。
func WriteReport(path string, lines []string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := io.WriteString(f, line+"\n"); err != nil {
			return err
		}
	}
	return nil
}
