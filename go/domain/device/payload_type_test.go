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
