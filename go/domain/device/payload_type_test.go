package device

import "testing"

func TestDetectPayloadType(t *testing.T) {
	cases := []struct {
		b    []byte
		want string
	}{
		{[]byte{0xFF, 0xD8, 0xFF, 0xE0}, "image/jpeg"},
		{[]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, "image/png"},
		{[]byte("GIF89a"), "image/gif"},
		{[]byte{0x25, 0x50, 0x44, 0x46}, "application/pdf"},
		{[]byte{1, 2, 3}, UnknownPayloadType},
	}
	for _, c := range cases {
		if got := DetectPayloadType(c.b); got != c.want {
			t.Errorf("got %s want %s", got, c.want)
		}
	}
}

func TestDetectPayloadTypeEdgeCases(t *testing.T) {
	snapshot := []byte{0xFF, 0xD8, 0xFF, 0xFE, 0x00, 0x10, 'L', 'a', 'v', 'c', '6', '1', '.', '1', '9', '.', '1', '0', '1', 0x00}
	if got := DetectPayloadType(snapshot); got != "image/jpeg" {
		t.Fatalf("snapshot=%s", got)
	}
	if got := DetectPayloadType([]byte("RIFFxxxxWEBPVP8 ")); got != "image/webp" {
		t.Fatalf("webp=%s", got)
	}
	if got := DetectPayloadType([]byte("0000ftypisom")); got != "video/mp4" {
		t.Fatalf("mp4=%s", got)
	}
	if got := DetectPayloadType([]byte("0000ftypmif1")); got != "image/heif" {
		t.Fatalf("heif=%s", got)
	}
	if got := DetectPayloadType([]byte{0x1F, 0x8B, 0x08, 0x00}); got != "application/gzip" {
		t.Fatalf("gzip=%s", got)
	}
	if got := DetectPayloadType([]byte("ON")); got != UnknownPayloadType {
		t.Fatalf("unknown=%s", got)
	}
}
