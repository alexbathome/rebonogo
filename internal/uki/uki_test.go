package uki

import (
	"bytes"
	"compress/gzip"
	"debug/pe"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

type section struct {
	name string
	data []byte
}

// buildPE writes a minimal PE with the given sections, padded like a real UKI.
func buildPE(t *testing.T, secs []section) []byte {
	t.Helper()
	const align = 512
	var b bytes.Buffer
	dos := make([]byte, 0x40)
	copy(dos, "MZ")
	binary.LittleEndian.PutUint32(dos[0x3c:], 0x40)
	b.Write(dos)
	b.WriteString("PE\x00\x00")
	must(t, binary.Write(&b, binary.LittleEndian, pe.FileHeader{
		Machine: pe.IMAGE_FILE_MACHINE_ARM64, NumberOfSections: uint16(len(secs)),
	}))
	off := uint32(align * 4)
	for _, s := range secs {
		h := pe.SectionHeader32{
			VirtualSize:      uint32(len(s.data)),
			SizeOfRawData:    (uint32(len(s.data)) + align - 1) / align * align,
			PointerToRawData: off,
		}
		copy(h.Name[:], s.name)
		must(t, binary.Write(&b, binary.LittleEndian, h))
		off += h.SizeOfRawData
	}
	b.Write(make([]byte, align*4-b.Len()))
	for _, s := range secs {
		b.Write(s.data)
		b.Write(make([]byte, (align-len(s.data)%align)%align))
	}
	return b.Bytes()
}

func zboot(comp string, payload []byte) []byte {
	h := make([]byte, 0x40)
	copy(h, "MZ")
	copy(h[4:], "zimg")
	binary.LittleEndian.PutUint32(h[8:], 0x40)
	binary.LittleEndian.PutUint32(h[12:], uint32(len(payload)))
	copy(h[0x18:], comp)
	return append(h, payload...)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	kernel := bytes.Repeat([]byte("kernel code "), 50000)
	var gz, zs bytes.Buffer
	gw := gzip.NewWriter(&gz)
	gw.Write(kernel)
	must(t, gw.Close())
	zw, err := zstd.NewWriter(&zs)
	must(t, err)
	zw.Write(kernel)
	must(t, zw.Close())
	size := binary.LittleEndian.AppendUint32(nil, uint32(len(kernel)))

	for name, linux := range map[string][]byte{
		"plain":              kernel,
		"gzip":               zboot("gzip", gz.Bytes()),
		"gzip trailing size": zboot("gzip", append(bytes.Clone(gz.Bytes()), size...)),
		"zstd":               zboot("zstd22", zs.Bytes()),
		"zstd trailing size": zboot("zstd22", append(bytes.Clone(zs.Bytes()), size...)),
	} {
		t.Run(name, func(t *testing.T) {
			img, err := Parse(bytes.NewReader(buildPE(t, []section{
				{".osrel", []byte("ID=rebonogo\nIMAGE_VERSION=\"2\"\n")},
				{".cmdline", []byte("usrhash=abc quiet\n\x00")},
				{".initrd", []byte("initrd")},
				{".linux", linux},
				{".profile", []byte("ID=other")},
				{".cmdline", []byte("other profile")},
			})))
			must(t, err)
			if !bytes.Equal(img.Kernel, kernel) {
				t.Errorf("kernel differs: got %d bytes, want %d", len(img.Kernel), len(kernel))
			}
			if string(img.Initrd) != "initrd" {
				t.Errorf("initrd = %q (padding not trimmed?)", img.Initrd)
			}
			if img.Cmdline != "usrhash=abc quiet" {
				t.Errorf("cmdline = %q", img.Cmdline)
			}
			if img.Version() != "2" {
				t.Errorf("version = %q", img.Version())
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	oversized := zboot("gzip", []byte("x"))
	binary.LittleEndian.PutUint32(oversized[12:], 1<<20)
	for name, tc := range map[string]struct {
		data []byte
		want string
	}{
		"not PE":              {[]byte("hello"), "not a PE file"},
		"no kernel":           {buildPE(t, []section{{".initrd", []byte("i")}}), "no .linux"},
		"payload overrun":     {buildPE(t, []section{{".linux", oversized}}), "exceeds"},
		"unknown compression": {buildPE(t, []section{{".linux", zboot("lzma", []byte("x"))}}), "unsupported"},
		"truncated zstd":      {buildPE(t, []section{{".linux", zboot("zstd", []byte{0x28, 0xb5, 0x2f, 0xfd, 0x04, 0x00})}}), "zstd"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(bytes.NewReader(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}
