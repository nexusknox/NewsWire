package feeds

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// windows1252 maps bytes 0x80–0x9F, where Windows-1252 differs from
// ISO-8859-1, to their Unicode code points. Undefined bytes map to U+FFFD.
var windows1252 = [32]rune{
	'€', '�', '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', '�', 'Ž', '�',
	'�', '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', '�', 'ž', 'Ÿ',
}

// charsetReader lets encoding/xml read feeds that declare a non-UTF-8
// encoding. Only the encodings common in feeds are supported without
// pulling in extra dependencies; others are reported as errors.
func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return input, nil
	case "iso-8859-1", "iso8859-1", "latin1", "latin-1", "windows-1252", "cp1252":
		data, err := io.ReadAll(input)
		if err != nil {
			return nil, err
		}
		return bytes.NewReader(decodeWindows1252(data)), nil
	default:
		return nil, fmt.Errorf("unsupported feed encoding %q", charset)
	}
}

// decodeWindows1252 converts Windows-1252 (a superset of the printable
// ISO-8859-1 range) to UTF-8.
func decodeWindows1252(data []byte) []byte {
	out := make([]byte, 0, len(data)+len(data)/4)
	for _, b := range data {
		r := rune(b)
		if b >= 0x80 && b <= 0x9F {
			r = windows1252[b-0x80]
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
