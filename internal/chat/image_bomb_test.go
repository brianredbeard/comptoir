package chat

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// craftPNGHeader builds a minimal but valid PNG stream (signature + IHDR chunk)
// declaring the given dimensions. image.DecodeConfig only needs the IHDR, so this
// is a tiny file that nonetheless claims an enormous canvas -- a decompression
// bomb. Used to verify the pre-decode dimension guard (TM-023).
func craftPNGHeader(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], width)
	binary.BigEndian.PutUint32(ihdr[4:8], height)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // color type: RGBA

	lenb := make([]byte, 4)
	binary.BigEndian.PutUint32(lenb, uint32(len(ihdr)))
	buf.Write(lenb)

	typ := []byte("IHDR")
	buf.Write(typ)
	buf.Write(ihdr)

	crcb := make([]byte, 4)
	binary.BigEndian.PutUint32(crcb, crc32.ChecksumIEEE(append(typ, ihdr...)))
	buf.Write(crcb)

	return buf.Bytes()
}

func TestReadImageAsDataURL_RejectsDecompressionBomb(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "bomb.png")

	// 100000 x 100000 = 10^10 pixels, far above the cap, but only a few bytes.
	require.NoError(t, os.WriteFile(imgPath, craftPNGHeader(100000, 100000), 0644))

	_, err := ReadImageAsDataURL(imgPath, 2048)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dimensions too large")
}

func TestReadImageAsDataURL_AllowsWithinPixelCap(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "ok.png")

	// A modest, within-cap header still passes the guard (decode fails later for
	// lack of pixel data, but not on the dimension check).
	require.NoError(t, os.WriteFile(imgPath, craftPNGHeader(100, 100), 0644))

	_, err := ReadImageAsDataURL(imgPath, 2048)
	if err != nil {
		assert.NotContains(t, err.Error(), "dimensions too large",
			"within-cap image must not be rejected by the dimension guard")
	}
}
