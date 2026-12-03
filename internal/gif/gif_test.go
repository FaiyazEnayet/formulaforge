package gif

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildGIF(t *testing.T) {
	out := filepath.Join(t.TempDir(), "demo.gif")
	if err := Build("phy131", out); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 20_000 {
		t.Errorf("GIF too small: %d bytes", fi.Size())
	}
	fh, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	head := make([]byte, 6)
	if _, err := fh.Read(head); err != nil {
		t.Fatal(err)
	}
	if string(head) != "GIF89a" && string(head) != "GIF87a" {
		t.Errorf("not a GIF: %q", head)
	}
}

func TestBuildGIFUnknownSheet(t *testing.T) {
	out := filepath.Join(t.TempDir(), "demo.gif")
	if err := Build("nope101", out); err == nil {
		t.Error("expected error for unknown sheet")
	}
}

// TestBuildGIFDeterministic rebuilds the GIF and requires identical
// bytes: the frames come from embedded fonts and real sheet data only,
// so two builds on any machine must hash the same. If this fails, the
// shipped demo GIF is not reproducible.
func TestBuildGIFDeterministic(t *testing.T) {
	dir := t.TempDir()
	var sums [][32]byte
	for i := 0; i < 2; i++ {
		out := filepath.Join(dir, "demo.gif")
		if err := Build("phy131", out); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		sums = append(sums, sha256.Sum256(data))
	}
	if sums[0] != sums[1] {
		t.Errorf("GIF not reproducible: %x != %x", sums[0], sums[1])
	}
}
