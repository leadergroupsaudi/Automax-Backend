package frame

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestMarshalMatchesICDExamples(t *testing.T) {
	// ICD 025-9594: "ZM14|<Test/>" and "ZM16|<Hello/>" (two bytes per character).
	for xml, head := range map[string]string{"": "ZM0|", "<Test/>": "ZM14|", "<Hello/>": "ZM16|"} {
		got := Marshal(xml, UTF16LE)
		if !bytes.HasPrefix(got, []byte(head)) || len(got) != len(head)+2*len(xml) {
			t.Errorf("Marshal(%q) = %q", xml, got)
		}
	}
	if got := Marshal("<A/>", UTF16LE); !bytes.Equal(got, []byte("ZM8|<\x00A\x00/\x00>\x00")) {
		t.Errorf("little-endian bytes = %q", got)
	}
	if got := Marshal("<A/>", UTF16BE); !bytes.Equal(got, []byte("ZM8|\x00<\x00A\x00/\x00>")) {
		t.Errorf("big-endian bytes = %q", got)
	}
}

func TestRoundTripStream(t *testing.T) {
	msgs := []string{"<SuccessResponse id=\"1\"/>", "", "<Text>مرحبا 😀</Text>", strings.Repeat("<x/>", 5000)}
	for _, enc := range []Encoding{UTF16LE, UTF16BE, UTF8} {
		var buf bytes.Buffer
		w := NewWriter(&buf, enc)
		for _, m := range msgs {
			if err := w.WriteMessage(m); err != nil {
				t.Fatal(err)
			}
		}
		// One byte at a time: frames split across reads must still decode.
		r := NewReader(iotest.OneByteReader(&buf), enc, 0)
		for _, want := range msgs {
			got, err := r.ReadMessage()
			if err != nil || got != want {
				t.Fatalf("%v: got %q, %v; want %q", enc, got, err, want)
			}
		}
		if _, err := r.ReadMessage(); err != io.EOF {
			t.Fatalf("%v: want clean io.EOF, got %v", enc, err)
		}
	}
}

func TestByteOrderMarkWins(t *testing.T) {
	payload := append([]byte{0xFE, 0xFF}, EncodeText("<A/>", UTF16BE)...)
	frameBytes := append([]byte("ZM10|"), payload...)
	got, err := NewReader(bytes.NewReader(frameBytes), UTF16LE, 0).ReadMessage()
	if err != nil || got != "<A/>" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReaderErrors(t *testing.T) {
	cases := map[string]struct {
		in   string
		want error
	}{
		"bad preamble":   {"XX4|abcd", ErrBadPreamble},
		"no digits":      {"ZM|", ErrBadLength},
		"letter in len":  {"ZM1a|", ErrBadLength},
		"too many digit": {"ZM12345678901|", ErrBadLength},
		"too large":      {"ZM999|", ErrTooLarge},
		"odd utf16":      {"ZM3|abc", ErrOddLength},
		"truncated":      {"ZM10|ab", io.ErrUnexpectedEOF},
		"cut in header":  {"ZM1", io.ErrUnexpectedEOF},
	}
	for name, c := range cases {
		_, err := NewReader(strings.NewReader(c.in), UTF16LE, 100).ReadMessage()
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}

func TestParseEncoding(t *testing.T) {
	for in, want := range map[string]Encoding{"": UTF16LE, "utf16le": UTF16LE, "utf-16be": UTF16BE, "utf8": UTF8} {
		if got, err := ParseEncoding(in); err != nil || got != want {
			t.Errorf("ParseEncoding(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := ParseEncoding("latin1"); err == nil {
		t.Error("want error for latin1")
	}
}
