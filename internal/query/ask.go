// Package query 编排 RAG 问答：归一化 → 检索 → LLM → 引用校验。
package query

import (
	"context" // 传递给 embed、generate
	"errors"  // ErrNoGenerator
	"fmt"     // Sprintf 拒答原因
	"strings" // Join、Contains
	"time"    // IndexedAt

	"thz-cli/internal/api"
	"thz-cli/internal/embed"
	"thz-cli/internal/generate"
	"thz-cli/internal/index"
	"thz-cli/internal/normalize"
)

// Config 问答服务依赖注入。
type Config struct {
	IndexRoot     string
	TopK          int     // 检索返回条数
	MinScore      float64 // 融合分阈值 τ
	Embedder      embed.Client
	Generator     generate.Client
	CorpusSummary func(m index.Manifest) string // 可选自定义语料摘要
}

// Service 持有 Config，无额外状态。
type Service struct {
	cfg Config
}

// NewService 填充 TopK、MinScore 默认值。
func NewService(cfg Config) *Service {
	if cfg.TopK <= 0 {
		cfg.TopK = 8
	}
	if cfg.MinScore <= 0 {
		cfg.MinScore = 0.01
	}
	return &Service{cfg: cfg}
}

// AskResult 与 server 层类似：Answer / Refusal / LLMError 三选一。
type AskResult struct {
	Answer   *api.AskResponse
	Refusal  *api.RefusalResponse
	LLMError error // 网络/解析失败，非业务拒答
}

// Ask 完整 RAG 链路入口。
func (s *Service) Ask(ctx context.Context, query string) (AskResult, error) {
	store, err := index.OpenStore(s.cfg.IndexRoot)
	if err != nil {
		return AskResult{}, err
	}
	manifest := store.Manifest()

	// 闭包 meta 避免重复写 Version/IndexedAt 取值逻辑。
	meta := func() (int, time.Time) {
		return manifest.Version, manifest.IndexedAt
	}

	if store.ChunkCount() == 0 {
		ver, at := meta()
		return AskResult{Refusal: &api.RefusalResponse{
			Type:          api.ResponseTypeRefusal,
			Stage:         api.RefusalStageRetrieval,
			Reason:        "当前索引为空，请先 ingest PDF 语料",
			CorpusSummary: s.corpusSummary(manifest),
			IndexVersion:  ver,
			IndexedAt:     at,
		}}, nil
	}

	norm := normalize.Expand(query) // THz 同义词、单位换算扩展
	var queryVec []float32
	if s.cfg.Embedder != nil {
		vecs, err := s.cfg.Embedder.Embed(ctx, []string{norm.Original})
		if err == nil && len(vecs) > 0 {
			queryVec = vecs[0]
		}
	}

	searchRes := store.Search(norm.Expanded, queryVec, s.cfg.TopK)
	evidence := buildEvidence(searchRes, s.cfg.MinScore)

	// 放宽拒答条件：只要有检索结果就尝试回答，让 LLM 判断是否相关。
	// 若无命中或分数极低，仍传给 LLM，由 prompt 引导其基于通用知识回答。
	retrieved := map[string]index.Chunk{} // chunk_id → Chunk，供校验引用
	chunks := make([]index.Chunk, 0, len(searchRes.Hits)) // 预分配容量
	for _, h := range searchRes.Hits {
		retrieved[h.Chunk.ChunkID] = h.Chunk
		chunks = append(chunks, h.Chunk)
	}

	sysPrompt, userPrompt := generate.BuildPrompt(norm.Original, chunks)
	genResp, err := s.cfg.Generator.Generate(ctx, sysPrompt, userPrompt)
	if err != nil {
		return AskResult{LLMError: err}, nil
	}

	if err := ValidateClaims(genResp.Claims, retrieved); err != nil {
		ver, at := meta()
		return AskResult{Refusal: &api.RefusalResponse{
			Type:          api.ResponseTypeRefusal,
			Stage:         api.RefusalStageGeneration,
			Reason:        fmt.Sprintf("生成结果未通过引用校验: %v", err),
			CorpusSummary: s.corpusSummary(manifest),
			Evidence:      evidence,
			IndexVersion:  ver,
			IndexedAt:     at,
		}}, nil
	}

	citations := BuildCitations(genResp.Claims, retrieved)
	apiCitations := make([]api.Citation, len(citations))
	for i, c := range citations {
		apiCitations[i] = api.Citation{
			ID: c.ID, DocID: c.DocID, Page: c.Page,
			ChunkID: c.ChunkID, RelativePath: c.RelativePath, Excerpt: c.Excerpt,
		}
	}

	apiClaims := make([]api.Claim, len(genResp.Claims))
	for i, c := range genResp.Claims {
		citeIDs := make([]string, 0, len(c.ChunkIDs))
		for _, cid := range c.ChunkIDs {
			for _, ac := range apiCitations {
				if ac.ChunkID == cid {
					citeIDs = append(citeIDs, ac.ID)
					break
				}
			}
		}
		apiClaims[i] = api.Claim{Text: c.Text, CitationIDs: citeIDs}
	}

	answer := genResp.Answer
	if answer == "" {
		var parts []string
		for _, c := range genResp.Claims {
			parts = append(parts, c.Text)
		}
		answer = joinParts(parts)
	}

	ver, at := meta()
	return AskResult{Answer: &api.AskResponse{
		Type:         api.ResponseTypeAnswer,
		Answer:       answer,
		Claims:       apiClaims,
		Citations:    apiCitations,
		Evidence:     evidence,
		IndexVersion: ver,
		IndexedAt:    at,
	}}, nil
}

func (s *Service) corpusSummary(m index.Manifest) string {
	if s.cfg.CorpusSummary != nil {
		return s.cfg.CorpusSummary(m)
	}
	docs := docTopics(m)
	if len(docs) == 0 {
		return fmt.Sprintf("已索引 %d 个 chunk，版本 v%d", m.ChunkCount, m.Version)
	}
	return fmt.Sprintf("%d 篇文献，%d chunks | v%d | 覆盖：%s",
		len(docs), m.ChunkCount, m.Version, strings.Join(docs, "、"))
}

func (s *Service) refusalReason(m index.Manifest, query string) string {
	docs := docTopics(m)
	if len(docs) == 0 {
		return "当前索引为空，请先 ingest PDF 语料"
	}
	return fmt.Sprintf("语料未覆盖「%s」相关内容。当前覆盖：%s 等 %d 篇文献，可尝试 THz 光谱、食品添加剂、有机分子检测等问题",
		query, docs[0], len(docs))
}

// hasCJKMatch 防止仅靠「太赫兹」等扩展词命中但语义无关。
func (s *Service) hasCJKMatch(query string, res index.SearchResult) bool {
	hasCJK := false
	for _, r := range query { // range string 得到 rune
		if r >= 0x4e00 && r <= 0x9fff { // Unicode 基本汉字区
			hasCJK = true
			break
		}
	}
	if !hasCJK {
		return true
	}

	tokens := extractCJKBigrams(query)
	if len(tokens) == 0 {
		return true
	}

	for _, h := range res.BM25Hits {
		for _, tok := range tokens {
			if strings.Contains(h.Chunk.Text, tok) {
				return true
			}
		}
	}
	return false
}

// extractCJKBigrams 连续汉字段生成二元组。
func extractCJKBigrams(s string) []string {
	var cjkSegments []string
	var current []rune
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			current = append(current, r)
		} else {
			if len(current) > 0 {
				cjkSegments = append(cjkSegments, string(current))
				current = nil
			}
		}
	}
	if len(current) > 0 {
		cjkSegments = append(cjkSegments, string(current))
	}

	var out []string
	for _, seg := range cjkSegments {
		runes := []rune(seg)
		if len(runes) <= 1 {
			out = append(out, seg)
			continue
		}
		for i := 0; i < len(runes)-1; i++ {
			out = append(out, string(runes[i:i+2]))
		}
	}
	return out
}

func docTopics(m index.Manifest) []string {
	topics := make([]string, 0, len(m.DocFingerprints))
	for docID := range m.DocFingerprints { // map 迭代顺序随机
		t := extractTopic(docID)
		if t != "" {
			topics = append(topics, t)
		}
	}
	return topics
}

func extractTopic(docID string) string {
	runes := []rune(docID)
	count := 0
	var b strings.Builder // 高效拼接字符串
	for _, r := range runes {
		if r > 127 {
			b.WriteRune(r)
			count++
			if count >= 15 {
				break
			}
		}
	}
	return b.String()
}

func buildEvidence(res index.SearchResult, minScore float64) []api.EvidenceEntry {
	var out []api.EvidenceEntry
	for _, h := range res.Hits {
		status := "hit"
		if h.Score < minScore {
			status = "low_score"
		}
		out = append(out, api.EvidenceEntry{
			ChunkID: h.Chunk.ChunkID,
			DocID:   h.Chunk.DocID,
			Page:    h.Chunk.Page,
			Score:   h.Score,
			Status:  status,
		})
	}
	return out
}

// countRelevantHits 统计分数高于阈值的命中数
func countRelevantHits(evidence []api.EvidenceEntry) int {
	count := 0
	for _, e := range evidence {
		if e.Status == "hit" {
			count++
		}
	}
	return count
}

func joinParts(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	s := parts[0]
	for i := 1; i < len(parts); i++ {
		s += " " + parts[i]
	}
	return s
}

// ErrNoGenerator 未注入 LLM 客户端时使用。
var ErrNoGenerator = errors.New("Generator 未配置")

// AskStreamCallbacks 流式问答过程中的阶段与正文回调。
type AskStreamCallbacks struct {
	OnStatus func(stage string) // retrieving | generating
	OnDelta  func(delta string) // 已提取的 answer 正文增量
}

// AskStream 流式问答：与 Ask 逻辑相同，但 LLM 生成阶段逐 token 回调 OnDelta。
// 如果 Generator 不实现 generate.Streamer 接口，则退化为非流式 Ask。
func (s *Service) AskStream(ctx context.Context, query string, cb AskStreamCallbacks) (AskResult, error) {
	if cb.OnStatus != nil {
		cb.OnStatus("retrieving")
	}
	store, err := index.OpenStore(s.cfg.IndexRoot)
	if err != nil {
		return AskResult{}, err
	}
	manifest := store.Manifest()

	meta := func() (int, time.Time) {
		return manifest.Version, manifest.IndexedAt
	}

	if store.ChunkCount() == 0 {
		ver, at := meta()
		return AskResult{Refusal: &api.RefusalResponse{
			Type: api.ResponseTypeRefusal, Stage: api.RefusalStageRetrieval,
			Reason: "当前索引为空，请先 ingest PDF 语料",
			CorpusSummary: s.corpusSummary(manifest), IndexVersion: ver, IndexedAt: at,
		}}, nil
	}

	norm := normalize.Expand(query)
	var queryVec []float32
	if s.cfg.Embedder != nil {
		vecs, err := s.cfg.Embedder.Embed(ctx, []string{norm.Original})
		if err == nil && len(vecs) > 0 {
			queryVec = vecs[0]
		}
	}

	searchRes := store.Search(norm.Expanded, queryVec, s.cfg.TopK)
	evidence := buildEvidence(searchRes, s.cfg.MinScore)

	// 放宽拒答条件：只要有检索结果就尝试回答，让 LLM 判断是否相关。
	retrieved := map[string]index.Chunk{}
	chunks := make([]index.Chunk, 0, len(searchRes.Hits))
	for _, h := range searchRes.Hits {
		retrieved[h.Chunk.ChunkID] = h.Chunk
		chunks = append(chunks, h.Chunk)
	}

	sysPrompt, userPrompt := generate.BuildPrompt(norm.Original, chunks)

	if cb.OnStatus != nil {
		cb.OnStatus("generating")
	}

	// 尝试流式生成；如果 Generator 不支持则退化为非流式。
	var genResp generate.Response
	if streamer, ok := s.cfg.Generator.(generate.Streamer); ok && cb.OnDelta != nil {
		var extractor generate.AnswerStreamExtractor
		genResp, err = streamer.GenerateStream(ctx, sysPrompt, userPrompt, func(jsonDelta string) {
			if text := extractor.Feed(jsonDelta); text != "" {
				cb.OnDelta(text)
			}
		})
	} else {
		genResp, err = s.cfg.Generator.Generate(ctx, sysPrompt, userPrompt)
	}
	if err != nil {
		return AskResult{LLMError: err}, nil
	}

	// 后续处理与非流式完全一致：校验 claims → 构建 citations。
	if err := ValidateClaims(genResp.Claims, retrieved); err != nil {
		ver, at := meta()
		return AskResult{Refusal: &api.RefusalResponse{
			Type: api.ResponseTypeRefusal, Stage: api.RefusalStageGeneration,
			Reason: fmt.Sprintf("生成结果未通过引用校验: %v", err),
			CorpusSummary: s.corpusSummary(manifest), Evidence: evidence,
			IndexVersion: ver, IndexedAt: at,
		}}, nil
	}

	citations := BuildCitations(genResp.Claims, retrieved)
	apiCitations := make([]api.Citation, len(citations))
	for i, c := range citations {
		apiCitations[i] = api.Citation{
			ID: c.ID, DocID: c.DocID, Page: c.Page,
			ChunkID: c.ChunkID, RelativePath: c.RelativePath, Excerpt: c.Excerpt,
		}
	}

	apiClaims := make([]api.Claim, len(genResp.Claims))
	for i, c := range genResp.Claims {
		citeIDs := make([]string, 0, len(c.ChunkIDs))
		for _, cid := range c.ChunkIDs {
			for _, ac := range apiCitations {
				if ac.ChunkID == cid {
					citeIDs = append(citeIDs, ac.ID)
					break
				}
			}
		}
		apiClaims[i] = api.Claim{Text: c.Text, CitationIDs: citeIDs}
	}

	answer := genResp.Answer
	if answer == "" {
		var parts []string
		for _, c := range genResp.Claims {
			parts = append(parts, c.Text)
		}
		answer = joinParts(parts)
	}

	ver, at := meta()
	return AskResult{Answer: &api.AskResponse{
		Type: api.ResponseTypeAnswer, Answer: answer,
		Claims: apiClaims, Citations: apiCitations,
		Evidence: evidence, IndexVersion: ver, IndexedAt: at,
	}}, nil
}
