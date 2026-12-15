package catalog

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
)

// GGUF value types, from the file format's specification.
const (
	ggufUint8 = iota
	ggufInt8
	ggufUint16
	ggufInt16
	ggufUint32
	ggufInt32
	ggufFloat32
	ggufBool
	ggufString
	ggufArray
	ggufUint64
	ggufInt64
	ggufFloat64
)

// ggufSizes is the byte size of each fixed-size value type.
var ggufSizes = map[uint32]int64{
	ggufUint8: 1, ggufInt8: 1, ggufBool: 1,
	ggufUint16: 2, ggufInt16: 2,
	ggufUint32: 4, ggufInt32: 4, ggufFloat32: 4,
	ggufUint64: 8, ggufInt64: 8, ggufFloat64: 8,
}

// ContextLength reads the longest conversation a model was trained for, in
// tokens, from its GGUF header ("<architecture>.context_length"). Only the
// header is read, stopping as soon as the value is found, so this is quick
// even for very large files. It returns 0 when the file does not say.
func ContextLength(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	var head struct {
		Magic   [4]byte
		Version uint32
		Tensors uint64
		Values  uint64
	}
	if err := binary.Read(r, binary.LittleEndian, &head); err != nil {
		return 0, err
	}
	if string(head.Magic[:]) != "GGUF" {
		return 0, errors.New("not a GGUF file")
	}
	if head.Version < 2 { // version 1 used 32-bit counts and is long obsolete
		return 0, nil
	}
	arch := ""
	lengths := map[string]uint64{}
	for i := uint64(0); i < head.Values && i < 1<<20; i++ {
		key, err := readText(r, 1<<16)
		if err != nil {
			return 0, err
		}
		var kind uint32
		if err := binary.Read(r, binary.LittleEndian, &kind); err != nil {
			return 0, err
		}
		switch {
		case key == "general.architecture" && kind == ggufString:
			if arch, err = readText(r, 256); err != nil {
				return 0, err
			}
		case strings.HasSuffix(key, ".context_length") && kind != ggufString && kind != ggufArray && ggufSizes[kind] > 0:
			n, err := readWhole(r, kind)
			if err != nil {
				return 0, err
			}
			lengths[strings.TrimSuffix(key, ".context_length")] = n
		default:
			if err := skipValue(r, kind, 0); err != nil {
				return 0, err
			}
		}
		if n, ok := lengths[arch]; ok && arch != "" {
			return int(min(n, 1<<31-1)), nil
		}
	}
	return 0, nil
}

func readText(r *bufio.Reader, limit uint64) (string, error) {
	var n uint64
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return "", err
	}
	if n > limit {
		return "", errors.New("GGUF header text is too long")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return string(b), err
}

// readWhole reads a whole-number value of any width. Floats and negative
// numbers are read as 0, which callers treat as "not stated".
func readWhole(r *bufio.Reader, kind uint32) (uint64, error) {
	b := make([]byte, ggufSizes[kind])
	if _, err := io.ReadFull(r, b); err != nil {
		return 0, err
	}
	switch kind {
	case ggufUint8, ggufBool:
		return uint64(b[0]), nil
	case ggufInt8:
		return uint64(max(int8(b[0]), 0)), nil
	case ggufUint16:
		return uint64(binary.LittleEndian.Uint16(b)), nil
	case ggufInt16:
		return uint64(max(int16(binary.LittleEndian.Uint16(b)), 0)), nil
	case ggufUint32:
		return uint64(binary.LittleEndian.Uint32(b)), nil
	case ggufInt32:
		return uint64(max(int32(binary.LittleEndian.Uint32(b)), 0)), nil
	case ggufUint64:
		return binary.LittleEndian.Uint64(b), nil
	case ggufInt64:
		return uint64(max(int64(binary.LittleEndian.Uint64(b)), 0)), nil
	}
	return 0, nil
}

// skipValue moves past one value without keeping it. Word lists are arrays of
// hundreds of thousands of strings, so they are skipped without allocating.
func skipValue(r *bufio.Reader, kind uint32, depth int) error {
	if size := ggufSizes[kind]; size > 0 {
		_, err := r.Discard(int(size))
		return err
	}
	switch kind {
	case ggufString:
		var n uint64
		if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
			return err
		}
		if n > 1<<32 {
			return errors.New("GGUF header text is too long")
		}
		_, err := io.CopyN(io.Discard, r, int64(n))
		return err
	case ggufArray:
		if depth > 4 {
			return errors.New("GGUF header is nested too deeply")
		}
		var elem uint32
		var count uint64
		if err := binary.Read(r, binary.LittleEndian, &elem); err != nil {
			return err
		}
		if err := binary.Read(r, binary.LittleEndian, &count); err != nil {
			return err
		}
		if count > 1<<32 {
			return errors.New("GGUF header list is too long")
		}
		if size := ggufSizes[elem]; size > 0 {
			_, err := io.CopyN(io.Discard, r, int64(count)*size)
			return err
		}
		for range count {
			if err := skipValue(r, elem, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("unknown GGUF value type")
}

// ContextLimit is the longest conversation the installed model supports, in
// tokens, or 0 when its file does not say.
func (m Model) ContextLimit() int {
	p := m.LocalPath("model")
	if p == "" {
		return 0
	}
	n, _ := ContextLength(p)
	return n
}
