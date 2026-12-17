// Package uki takes a unified kernel image apart into the pieces kexec needs.
//
// systemd can do this for plain kernels, but not for an EFI_ZBOOT kernel nested
// inside a UKI, which is what Fedora ships on arm64.
package uki

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// maxKernel bounds decompression so a corrupt image cannot exhaust memory.
const maxKernel = 512 << 20

// Image holds the parts of a UKI. Kernel is always directly loadable: a ZBOOT
// wrapper has already been removed.
type Image struct {
	Kernel    []byte
	Initrd    []byte
	Cmdline   string
	OSRelease map[string]string
}

// Version is the IMAGE_VERSION recorded in the UKI's embedded os-release.
func (i *Image) Version() string { return i.OSRelease["IMAGE_VERSION"] }

// Open reads the UKI at path.
func Open(path string) (*Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return img, nil
}

// Parse reads a UKI from r. Only the base profile is considered.
func Parse(r io.ReaderAt) (*Image, error) {
	f, err := pe.NewFile(r)
	if err != nil {
		return nil, fmt.Errorf("not a PE file: %w", err)
	}
	defer f.Close()

	sections := map[string][]byte{}
	for _, s := range f.Sections {
		if s.Name == ".profile" {
			break // sections after this belong to alternative profiles
		}
		switch s.Name {
		case ".linux", ".initrd", ".cmdline", ".osrel":
		default:
			continue
		}
		if _, dup := sections[s.Name]; dup {
			return nil, fmt.Errorf("duplicate %s section", s.Name)
		}
		data, err := sectionData(s)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", s.Name, err)
		}
		sections[s.Name] = data
	}
	if len(sections[".linux"]) == 0 {
		return nil, errors.New("not a UKI: no .linux section")
	}

	kernel, err := unwrapZboot(sections[".linux"])
	if err != nil {
		return nil, err
	}
	return &Image{
		Kernel:    kernel,
		Initrd:    sections[".initrd"],
		Cmdline:   strings.TrimSpace(string(bytes.TrimRight(sections[".cmdline"], "\x00"))),
		OSRelease: parseOSRelease(sections[".osrel"]),
	}, nil
}

// sectionData returns the section without its file alignment padding.
func sectionData(s *pe.Section) ([]byte, error) {
	data, err := s.Data()
	if err != nil {
		return nil, err
	}
	if s.VirtualSize < uint32(len(data)) {
		data = data[:s.VirtualSize]
	}
	return data, nil
}

// unwrapZboot decompresses an EFI_ZBOOT kernel and returns anything else as is.
// Layout: linux/drivers/firmware/efi/libstub/zboot-header.S.
func unwrapZboot(k []byte) ([]byte, error) {
	if len(k) < 0x40 || string(k[:2]) != "MZ" || string(k[4:8]) != "zimg" {
		return k, nil
	}
	off := uint64(binary.LittleEndian.Uint32(k[8:]))
	size := uint64(binary.LittleEndian.Uint32(k[12:]))
	if size == 0 || off+size > uint64(len(k)) {
		return nil, fmt.Errorf("ZBOOT payload (offset %d, size %d) exceeds the %d byte kernel", off, size, len(k))
	}
	payload := bytes.NewReader(k[off : off+size])
	comp := string(bytes.TrimRight(k[0x18:0x20], "\x00"))

	var r io.Reader
	switch comp {
	case "gzip":
		zr, err := gzip.NewReader(payload)
		if err != nil {
			return nil, fmt.Errorf("ZBOOT gzip payload: %w", err)
		}
		// The kernel build may append the uncompressed size after the stream.
		zr.Multistream(false)
		r = zr
	case "zstd", "zstd22":
		// Same trailing size, which zstd would report as a bad frame, so stop
		// at the end of the first one.
		frame, err := firstZstdFrame(k[off : off+size])
		if err != nil {
			return nil, err
		}
		zr, err := zstd.NewReader(bytes.NewReader(frame), zstd.WithDecoderMaxWindow(1<<30))
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		r = zr
	default:
		return nil, fmt.Errorf("unsupported ZBOOT compression %q", comp)
	}

	out, err := io.ReadAll(io.LimitReader(r, maxKernel+1))
	if err != nil {
		return nil, fmt.Errorf("decompressing ZBOOT kernel (%s): %w", comp, err)
	}
	if len(out) > maxKernel {
		return nil, errors.New("ZBOOT kernel is implausibly large")
	}
	return out, nil
}

// firstZstdFrame walks the block headers to find where the first frame ends.
func firstZstdFrame(b []byte) ([]byte, error) {
	var h zstd.Header
	if err := h.Decode(b); err != nil {
		return nil, fmt.Errorf("ZBOOT zstd header: %w", err)
	}
	pos := h.HeaderSize
	for {
		if pos+3 > len(b) {
			return nil, errors.New("truncated zstd frame")
		}
		bh := uint32(b[pos]) | uint32(b[pos+1])<<8 | uint32(b[pos+2])<<16
		pos += 3
		if (bh>>1)&3 == 1 { // RLE block: one byte, repeated
			pos++
		} else {
			pos += int(bh >> 3)
		}
		if bh&1 == 1 {
			break
		}
	}
	if h.HasCheckSum {
		pos += 4
	}
	if pos > len(b) {
		return nil, errors.New("truncated zstd frame")
	}
	return b[:pos], nil
}

func parseOSRelease(b []byte) map[string]string {
	m := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(bytes.TrimRight(b, "\x00")))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok && !strings.HasPrefix(k, "#") {
			m[k] = strings.Trim(v, `"'`)
		}
	}
	return m
}
