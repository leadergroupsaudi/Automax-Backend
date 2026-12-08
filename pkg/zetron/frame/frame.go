// Package frame implements the Zetron Messaging on-wire frame format
// (ICD 025-9594, "Message Frame Format"):
//
//	ZM<length>|<Unicode XML>
//
// "ZM" and the decimal length are ASCII; length is the size of the payload in
// bytes. The payload is Unicode XML, two bytes per character in the ICD's
// examples (ZM14|<Test/>). The ICD does not state the UTF-16 byte order, so it
// is configurable; little-endian (Windows .NET) is the default.
package frame

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

// Encoding is the payload text encoding.
type Encoding int

const (
	UTF16LE Encoding = iota // default; UNCONFIRMED by Zetron
	UTF16BE
	UTF8 // not in the ICD; for diagnostics only
)

func (e Encoding) String() string {
	switch e {
	case UTF16LE:
		return "utf16le"
	case UTF16BE:
		return "utf16be"
	case UTF8:
		return "utf8"
	}
	return fmt.Sprintf("Encoding(%d)", int(e))
}

// ParseEncoding accepts "utf16le", "utf16be" or "utf8".
func ParseEncoding(s string) (Encoding, error) {
	switch s {
	case "", "utf16le", "utf-16le":
		return UTF16LE, nil
	case "utf16be", "utf-16be":
		return UTF16BE, nil
	case "utf8", "utf-8":
		return UTF8, nil
	}
	return 0, fmt.Errorf("frame: unknown encoding %q", s)
}

// DefaultMaxPayload limits a single payload; larger frames are refused.
const DefaultMaxPayload = 4 << 20

// maxLengthDigits bounds the length field so a corrupt stream fails fast.
const maxLengthDigits = 10

var (
	ErrBadPreamble = errors.New("frame: missing ZM preamble")
	ErrBadLength   = errors.New("frame: invalid length field")
	ErrTooLarge    = errors.New("frame: payload exceeds limit")
	ErrOddLength   = errors.New("frame: UTF-16 payload has an odd number of bytes")
)

// EncodeText converts s to payload bytes in enc.
func EncodeText(s string, enc Encoding) []byte {
	if enc == UTF8 {
		return []byte(s)
	}
	units := utf16.Encode([]rune(s))
	out := make([]byte, 2*len(units))
	for i, u := range units {
		if enc == UTF16BE {
			binary.BigEndian.PutUint16(out[2*i:], u)
		} else {
			binary.LittleEndian.PutUint16(out[2*i:], u)
		}
	}
	return out
}

// DecodeText converts payload bytes in enc to a string. A leading byte order
// mark is honoured and removed, whatever enc says.
func DecodeText(b []byte, enc Encoding) (string, error) {
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}):
		enc, b = UTF16LE, b[2:]
	case bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		enc, b = UTF16BE, b[2:]
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		enc, b = UTF8, b[3:]
	}
	if enc == UTF8 {
		if !utf8.Valid(b) {
			return "", errors.New("frame: invalid UTF-8 payload")
		}
		return string(b), nil
	}
	if len(b)%2 != 0 {
		return "", ErrOddLength
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		if enc == UTF16BE {
			units[i] = binary.BigEndian.Uint16(b[2*i:])
		} else {
			units[i] = binary.LittleEndian.Uint16(b[2*i:])
		}
	}
	return string(utf16.Decode(units)), nil
}

// Marshal returns the complete frame for an XML message.
func Marshal(xml string, enc Encoding) []byte {
	payload := EncodeText(xml, enc)
	head := "ZM" + strconv.Itoa(len(payload)) + "|"
	out := make([]byte, 0, len(head)+len(payload))
	return append(append(out, head...), payload...)
}

// Writer writes frames. It is not safe for concurrent use; callers serialise.
type Writer struct {
	w   io.Writer
	enc Encoding
}

func NewWriter(w io.Writer, enc Encoding) *Writer { return &Writer{w: w, enc: enc} }

// WriteMessage writes one frame in a single Write call.
func (fw *Writer) WriteMessage(xml string) error {
	_, err := fw.w.Write(Marshal(xml, fw.enc))
	return err
}

// Reader reads frames from a byte stream.
type Reader struct {
	r          *bufio.Reader
	enc        Encoding
	maxPayload int
}

// NewReader reads frames from r. maxPayload <= 0 means DefaultMaxPayload.
func NewReader(r io.Reader, enc Encoding, maxPayload int) *Reader {
	if maxPayload <= 0 {
		maxPayload = DefaultMaxPayload
	}
	return &Reader{r: bufio.NewReaderSize(r, 64<<10), enc: enc, maxPayload: maxPayload}
}

// ReadMessage returns the next payload as text. An empty frame (ZM0|) returns
// "" with no error. io.EOF is returned only at a clean frame boundary.
func (fr *Reader) ReadMessage() (string, error) {
	raw, err := fr.ReadRaw()
	if err != nil {
		return "", err
	}
	return DecodeText(raw, fr.enc)
}

// ReadRaw returns the next payload bytes without decoding them.
func (fr *Reader) ReadRaw() ([]byte, error) {
	z, err := fr.r.ReadByte()
	if err != nil {
		return nil, err // io.EOF at a boundary is a clean close
	}
	m, err := fr.r.ReadByte()
	if err != nil {
		return nil, unexpected(err)
	}
	if z != 'Z' || m != 'M' {
		return nil, fmt.Errorf("%w (got %q)", ErrBadPreamble, []byte{z, m})
	}
	n, digits := 0, 0
	for {
		c, err := fr.r.ReadByte()
		if err != nil {
			return nil, unexpected(err)
		}
		if c == '|' {
			break
		}
		if c < '0' || c > '9' || digits == maxLengthDigits {
			return nil, fmt.Errorf("%w (byte %q)", ErrBadLength, c)
		}
		n = n*10 + int(c-'0')
		digits++
	}
	if digits == 0 {
		return nil, ErrBadLength
	}
	if n > fr.maxPayload {
		return nil, fmt.Errorf("%w (%d > %d bytes)", ErrTooLarge, n, fr.maxPayload)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(fr.r, buf); err != nil {
		return nil, unexpected(err)
	}
	return buf, nil
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}
