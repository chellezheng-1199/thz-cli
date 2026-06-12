// Package ingest 的测试。
package ingest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileFingerprintChangesOnModify(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.pdf")
	_ = os.WriteFile(p, []byte("v1"), 0o644)
	fp1, _ := FileFingerprint(p)
	_ = os.WriteFile(p, []byte("v2-longer"), 0o644)
	fp2, _ := FileFingerprint(p)
	if fp1 == fp2 {
		t.Fatal("fingerprint should change when file changes")
	}
}
