// Package ingest 负责 PDF 扫描、解析、嵌入、写入索引。
package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"thz-cli/internal/embed"
	"thz-cli/internal/index"
)

var (
	// ErrIngestInProgress 并发触发 ingest 时返回。
	ErrIngestInProgress = errors.New("ingest 正在进行中")
)

// Runner 增量 ingest 编排器。
type Runner struct {
	PDFRoot    string
	IndexRoot  string
	MarkdownDir string // markitdown 输出目录，如 ./data/markitdown
	Parser     Parser // 接口：PDF → []Chunk
	Embedder   embed.Client
	ReportPath string

	// OnProgress 可选回调，每个阶段调用一次。
	OnProgress func(Progress)

	mu      sync.Mutex
	running bool
}

// Progress 描述 ingest 的实时进度。
type Progress struct {
	Stage    string `json:"stage"`    // scanning | parsing | embedding | flushing | swapping | done | error
	File     string `json:"file"`     // 当前正在处理的文件（相对路径）
	Current  int    `json:"current"`  // 已处理文件数
	Total    int    `json:"total"`    // 总文件数
	Chunks   int    `json:"chunks"`   // 当前文件产出的 chunk 数
	Message  string `json:"message"`  // 人类可读消息
}

// Result 一次 ingest 周期的统计。
type Result struct {
	Manifest    index.Manifest
	Processed   int      // 重新索引的 PDF 数
	Skipped     int      // 指纹未变跳过
	FailedFiles []string // 解析/嵌入失败的相对路径
	ReportLines []string // JSONL 行
}

// Run 完整 ingest：对比指纹 → 增量更新 stable 索引。
func (r *Runner) Run(ctx context.Context) (Result, error) {
	if !r.mu.TryLock() { // TryLock 非阻塞，拿不到锁立即失败
		return Result{}, ErrIngestInProgress
	}
	defer func() {
		r.running = false
		r.mu.Unlock()
	}()
	r.running = true

	if r.Parser == nil {
		return Result{}, fmt.Errorf("Parser 未配置")
	}
	if r.Embedder == nil {
		return Result{}, fmt.Errorf("Embedder 未配置")
	}

	r.report(Progress{Stage: "scanning", Message: "扫描 PDF 目录…"})
	pdfs, err := ScanPDFs(r.PDFRoot)
	if err != nil {
		r.report(Progress{Stage: "error", Message: err.Error()})
		return Result{}, err
	}

	store, err := index.OpenStore(r.IndexRoot)
	if err != nil {
		return Result{}, err
	}
	stableManifest := store.Manifest()

	changed := map[string]bool{}
	currentFP := map[string]string{}
	for rel, abs := range pdfs {
		docID := DocIDFromPath(rel)
		fp, err := FileFingerprint(abs)
		if err != nil {
			continue
		}
		currentFP[docID] = fp
		if stableManifest.DocFingerprints[docID] != fp {
			changed[docID] = true
		}
	}

	deleted := map[string]bool{}
	for docID := range stableManifest.DocFingerprints {
		if _, ok := currentFP[docID]; !ok {
			deleted[docID] = true
			changed[docID] = true
		}
	}

	// 删除已移除文档的 chunk、指纹和 markitdown 文件
	for docID := range deleted {
		store.RemoveByDocID(docID)
		// 删除对应的 markitdown 文件
		if r.MarkdownDir != "" {
			mdPath := filepath.Join(r.MarkdownDir, docID+".md")
			_ = os.Remove(mdPath)
		}
	}

	res := Result{ReportLines: []string{}}
	embedModel := r.Embedder.ModelID()
	total := len(changed) // 需要处理的文件数

	r.report(Progress{Stage: "parsing", Total: total, Message: fmt.Sprintf("发现 %d 个变更文件", total)})

	for rel, abs := range pdfs {
		select {
		case <-ctx.Done(): // 支持取消
			r.report(Progress{Stage: "error", Message: "已取消"})
			return res, ctx.Err()
		default:
		}

		docID := DocIDFromPath(rel)
		if !changed[docID] {
			res.Skipped++
			continue
		}

		res.Processed++
		r.report(Progress{Stage: "parsing", File: rel, Current: res.Processed, Total: total, Message: fmt.Sprintf("解析 [%d/%d] %s", res.Processed, total, rel)})

		chunks, err := r.Parser.Parse(ctx, abs, rel)
		if err != nil {
			res.FailedFiles = append(res.FailedFiles, rel)
			line, _ := json.Marshal(map[string]string{"file": rel, "error": err.Error(), "stage": "parsing"})
			res.ReportLines = append(res.ReportLines, string(line))
			r.report(Progress{Stage: "error", File: rel, Current: res.Processed, Total: total, Message: fmt.Sprintf("解析失败: %s — %v", rel, err)})
			continue
		}

		r.report(Progress{Stage: "embedding", File: rel, Current: res.Processed, Total: total, Chunks: len(chunks), Message: fmt.Sprintf("嵌入 [%d/%d] %s (%d chunks)", res.Processed, total, rel, len(chunks))})

		texts := make([]string, len(chunks))
		for i, c := range chunks {
			texts[i] = c.Text
		}
		vectors, err := r.Embedder.Embed(ctx, texts)
		if err != nil {
			res.FailedFiles = append(res.FailedFiles, rel)
			line, _ := json.Marshal(map[string]string{"file": rel, "error": err.Error(), "stage": "embedding"})
			res.ReportLines = append(res.ReportLines, string(line))
			r.report(Progress{Stage: "error", File: rel, Current: res.Processed, Total: total, Message: fmt.Sprintf("嵌入失败: %s — %v", rel, err)})
			continue
		}

		// 删除旧 chunk，写入新 chunk
		store.RemoveByDocID(docID)
		for i, c := range chunks {
			c.Vector = vectors[i]
			if err := store.UpsertChunk(c); err != nil {
				return res, err
			}
		}
		store.SetDocFingerprint(docID, currentFP[docID])
	}

	// 写报告（如果有失败文件）
	if r.ReportPath != "" && len(res.ReportLines) > 0 {
		_ = WriteReport(r.ReportPath, res.ReportLines)
	}

	if res.Processed == 0 && len(deleted) == 0 {
		res.Manifest = stableManifest
		r.report(Progress{Stage: "done", Total: total, Message: "无变更，索引未更新"})
		return res, nil
	}

	r.report(Progress{Stage: "flushing", Current: res.Processed, Total: total, Message: "写入索引…"})
	if err := store.Flush(embedModel); err != nil {
		return res, err
	}

	manifest := store.Manifest()
	manifest.IndexedAt = time.Now().UTC()
	res.Manifest = manifest

	r.report(Progress{Stage: "done", Current: res.Processed, Total: total, Chunks: store.ChunkCount(), Message: fmt.Sprintf("完成: %d 处理, %d 跳过, %d 失败, %d 删除, %d chunks", res.Processed, res.Skipped, len(res.FailedFiles), len(deleted), store.ChunkCount())})
	return res, nil
}

// report 安全调用 OnProgress 回调。
func (r *Runner) report(p Progress) {
	if r.OnProgress != nil {
		r.OnProgress(p)
	}
}

func (r *Runner) IsRunning() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runner) SetRunningForTest(v bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.running = v
}
