// Package index — Store 内存索引与持久化；retrieve.go 负责 Search。
package index

import (
	"bufio"         // Scanner 按行读 jsonl
	"encoding/json"
	"fmt"
	"os"
	"sync" // RWMutex 保护 chunks/manifest
)

// Store 管理索引目录下的 chunks + manifest。
type Store struct {
	dir string // 索引目录，如 ./data/index

	mu       sync.RWMutex
	chunks   map[string]Chunk // chunk_id → Chunk
	manifest Manifest
}

// OpenStore 打开并加载磁盘上的 manifest 与 chunks.jsonl。
func OpenStore(indexDir string) (*Store, error) {
	if err := os.MkdirAll(indexDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		dir:    indexDir,
		chunks: map[string]Chunk{},
	}
	m, err := loadManifest(indexDir)
	if err != nil {
		return nil, err
	}
	s.manifest = m
	if err := s.loadChunks(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) loadChunks() error {
	f, err := os.Open(chunksPath(s.dir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 新索引尚无 chunks 文件
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var c Chunk
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return fmt.Errorf("解析 chunk: %w", err)
		}
		if c.ChunkID == "" {
			continue
		}
		s.chunks[c.ChunkID] = c
	}
	return sc.Err()
}

func (s *Store) Manifest() Manifest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.manifest // 返回副本（Manifest 是 struct，值拷贝）
}

func (s *Store) UpsertChunk(c Chunk) error {
	if c.ChunkID == "" {
		return fmt.Errorf("chunk_id 不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chunks[c.ChunkID] = c
	return nil
}

// Flush 原子写 chunks.jsonl.tmp 再 rename，并保存 manifest。
func (s *Store) Flush(embedModelID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.manifest.ChunkCount = len(s.chunks)
	if embedModelID != "" {
		s.manifest.EmbedModelID = embedModelID
	}
	if s.manifest.Version == 0 {
		s.manifest.Version = 1
	}

	tmpChunks := chunksPath(s.dir) + ".tmp"
	f, err := os.Create(tmpChunks)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	for _, c := range s.chunks { // map 迭代顺序随机，不影响正确性
		if err := enc.Encode(c); err != nil {
			f.Close()
			os.Remove(tmpChunks)
			return err
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpChunks)
		return err
	}
	if err := os.Rename(tmpChunks, chunksPath(s.dir)); err != nil {
		return err
	}
	return saveManifest(s.dir, s.manifest)
}

func (s *Store) BumpVersion() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.manifest.Version++
}

func (s *Store) AllChunks() []Chunk {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Chunk, 0, len(s.chunks))
	for _, c := range s.chunks {
		out = append(out, c)
	}
	return out
}

func (s *Store) RemoveByDocID(docID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, c := range s.chunks {
		if c.DocID == docID {
			delete(s.chunks, id) // 内置 delete 从 map 删键
		}
	}
	// 同时清理 manifest 中的文档指纹
	delete(s.manifest.DocFingerprints, docID)
}

func (s *Store) SetDocFingerprint(docID, fp string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.manifest.DocFingerprints == nil {
		s.manifest.DocFingerprints = map[string]string{}
	}
	s.manifest.DocFingerprints[docID] = fp
}

func (s *Store) CloneChunksFrom(other *Store, skipDocIDs map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range other.AllChunks() {
		if skipDocIDs != nil && skipDocIDs[c.DocID] {
			continue
		}
		s.chunks[c.ChunkID] = c
	}
	s.manifest.DocFingerprints = map[string]string{}
	for docID, fp := range other.manifest.DocFingerprints {
		if skipDocIDs != nil && skipDocIDs[docID] {
			continue
		}
		s.manifest.DocFingerprints[docID] = fp
	}
}

func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chunks = map[string]Chunk{}
	s.manifest.DocFingerprints = map[string]string{}
}

func (s *Store) ChunkCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.chunks)
}
