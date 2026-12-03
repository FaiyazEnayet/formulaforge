package gif

import (
	"crypto/sha256"
	"image"
	"image/color"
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

// TestDitherCopyMatchesPaletteIndex proves the palette-index cache in
// ditherCopy never changes the output: every pixel's cached index must
// equal the direct pal.Index result for that exact color.
func TestDitherCopyMatchesPaletteIndex(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	colors := []color.RGBA{
		bgColor, nodeColor, edgeColor, dimColor, goldColor,
		textColor, subColor, outlineDark, outlineLite,
		{0x40, 0x60, 0x80, 0xff}, {0xc8, 0x32, 0x10, 0xff},
		{0x00, 0x00, 0x00, 0x00}, {0xff, 0xff, 0xff, 0x00},
	}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetRGBA(x, y, colors[(x+y)%len(colors)])
		}
	}
	pal := paletteFor()
	dst := image.NewPaletted(src.Bounds(), pal)
	ditherCopy(dst, src, make(map[uint32]uint8))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			want := uint8(pal.Index(src.At(x, y)))
			if got := dst.ColorIndexAt(x, y); got != want {
				t.Fatalf("pixel (%d,%d): cached index %d != pal.Index %d", x, y, got, want)
			}
		}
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
