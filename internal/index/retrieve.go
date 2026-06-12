// Package index — BM25 + 向量余弦 + RRF 融合的混合检索。
package index

import (
	"math"     // Sqrt
	"sort"     // Slice 排序
	"strings"  // ToLower、Contains
	"unicode"  // IsLetter、Han
)

const defaultRRFK = 60 // RRF 公式里的常数 k

// Hit 单条检索结果：chunk + 分数 + 排名。
type Hit struct {
	Chunk Chunk
	Score float64
	Rank  int // 1-based 排名，供 RRF 使用
}

// SearchResult 同时保留融合结果与 BM25/向量分项（调试用）。
type SearchResult struct {
	Hits       []Hit
	BM25Hits   []Hit
	VectorHits []Hit
}

// Search 对 stable store 做混合检索。
func (s *Store) Search(query string, queryVector []float32, topK int) SearchResult {
	chunks := s.AllChunks()
	if topK <= 0 {
		topK = 10
	}
	if len(chunks) == 0 {
		return SearchResult{}
	}

	bm25 := rankBM25(chunks, query)
	var vec []Hit
	if len(queryVector) > 0 {
		vec = rankVector(chunks, queryVector)
	}

	fused := reciprocalRankFusion(bm25, vec)
	if len(fused) > topK {
		fused = fused[:topK] // slice 截断前 topK
	}
	return SearchResult{
		Hits:       fused,
		BM25Hits:   trimTop(bm25, topK),
		VectorHits: trimTop(vec, topK),
	}
}

func trimTop(hits []Hit, topK int) []Hit {
	if len(hits) <= topK {
		return hits
	}
	return hits[:topK]
}

// tokenize 小写 + 按非字母数字切分 + CJK bigram。
func tokenize(s string) []string {
	s = strings.ToLower(s)
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields)*2)
	for _, f := range fields {
		if f == "" {
			continue
		}
		if isCJK(f) {
			out = append(out, cjkBigrams(f)...)
		} else {
			out = append(out, f)
		}
	}
	return out
}

func isCJK(s string) bool {
	cjk := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			cjk++
		}
	}
	return cjk > 0 && cjk*2 >= len([]rune(s))
}

func cjkBigrams(s string) []string {
	runes := []rune(s)
	if len(runes) <= 1 {
		return []string{s}
	}
	out := make([]string, 0, len(runes)-1)
	for i := 0; i < len(runes)-1; i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			out = append(out, string(runes[i:i+2]))
		}
	}
	if len(out) == 0 {
		out = append(out, s)
	}
	return out
}

// BM25 Okapi 参数。
const (
	bm25K1 = 1.2  // TF 饱和速度：越大 TF 增长越慢
	bm25B  = 0.75 // 文档长度归一化强度：0=不归一，1=完全归一
)

// rankBM25 标准 Okapi BM25 检索：IDF × TF饱和 × 长度归一化。
func rankBM25(chunks []Chunk, query string) []Hit {
	terms := tokenize(query)
	if len(terms) == 0 {
		return nil
	}

	N := len(chunks)
	if N == 0 {
		return nil
	}

	// 预计算每个 chunk 的 token 列表和词频表。
	type docInfo struct {
		chunk Chunk
		freq  map[string]int
		len   int // token 数
	}
	docs := make([]docInfo, N)
	avgdl := 0.0
	for i, c := range chunks {
		tokens := tokenize(c.Text)
		freq := make(map[string]int, len(tokens))
		for _, t := range tokens {
			freq[t]++
		}
		docs[i] = docInfo{chunk: c, freq: freq, len: len(tokens)}
		avgdl += float64(len(tokens))
	}
	avgdl /= float64(N)
	if avgdl == 0 {
		avgdl = 1 // 防空除
	}

	// 预计算 IDF：每个 query term 在多少文档中出现过。
	idf := make(map[string]float64, len(terms))
	for _, term := range terms {
		nq := 0 // 包含该 term 的文档数
		for _, d := range docs {
			if d.freq[term] > 0 {
				nq++
			}
		}
		// BM25 IDF 公式（带 +1 防止负值）
		idf[term] = math.Log((float64(N)-float64(nq)+0.5)/(float64(nq)+0.5) + 1.0)
	}

	// 逐文档打分。
	type scored struct {
		chunk Chunk
		score float64
	}
	scores := make([]scored, 0, N)
	for _, d := range docs {
		if d.len == 0 {
			continue
		}
		var score float64
		for _, term := range terms {
			tf := float64(d.freq[term])
			if tf == 0 {
				continue
			}
			// BM25 TF 分量：tf*(k1+1) / (tf + k1*(1-b+b*dl/avgdl))
			tfNorm := tf * (bm25K1 + 1) / (tf + bm25K1*(1-bm25B+bm25B*float64(d.len)/avgdl))
			score += idf[term] * tfNorm
		}
		if score > 0 {
			scores = append(scores, scored{chunk: d.chunk, score: score})
		}
	}

	sort.Slice(scores, func(i, j int) bool {
		return scores[i].score > scores[j].score
	})

	hits := make([]Hit, len(scores))
	for i, sc := range scores {
		hits[i] = Hit{Chunk: sc.chunk, Score: sc.score, Rank: i + 1}
	}
	return hits
}

func rankVector(chunks []Chunk, queryVector []float32) []Hit {
	type scored struct {
		chunk Chunk
		score float64
	}
	scores := make([]scored, 0, len(chunks))
	for _, c := range chunks {
		if len(c.Vector) == 0 {
			continue
		}
		sim := cosineSimilarity(queryVector, c.Vector)
		if sim > 0 {
			scores = append(scores, scored{chunk: c, score: sim})
		}
	}
	sort.Slice(scores, func(i, j int) bool {
		return scores[i].score > scores[j].score
	})
	hits := make([]Hit, len(scores))
	for i, sc := range scores {
		hits[i] = Hit{Chunk: sc.chunk, Score: sc.score, Rank: i + 1}
	}
	return hits
}

// cosineSimilarity 余弦相似度 = dot(a,b) / (|a||b|)。
func cosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// reciprocalRankFusion 多路排序列表的 RRF 融合：score += 1/(k+rank)。
func reciprocalRankFusion(lists ...[]Hit) []Hit {
	scores := map[string]float64{}
	chunks := map[string]Chunk{}
	k := float64(defaultRRFK)

	for _, list := range lists { // 变参 ...[]Hit
		for _, h := range list {
			id := h.Chunk.ChunkID
			chunks[id] = h.Chunk
			scores[id] += 1.0 / (k + float64(h.Rank))
		}
	}

	type pair struct {
		id    string
		score float64
	}
	pairs := make([]pair, 0, len(scores))
	for id, sc := range scores {
		pairs = append(pairs, pair{id: id, score: sc})
	}
	sort.Slice(pairs, func(i, j int) bool {
		return pairs[i].score > pairs[j].score
	})

	out := make([]Hit, len(pairs))
	for i, p := range pairs {
		out[i] = Hit{
			Chunk: chunks[p.id],
			Score: p.score,
			Rank:  i + 1,
		}
	}
	return out
}
