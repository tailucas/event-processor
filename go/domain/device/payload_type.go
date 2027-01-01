package device

// PayloadType identifies binary payloads by magic bytes.
const UnknownPayloadType = "application/octet-stream"

// DetectPayloadType returns MIME type.
func DetectPayloadType(payload []byte) string {
	if len(payload) < 4 {
		return UnknownPayloadType
	}
	if matches(payload, 0, 0xFF, 0xD8, 0xFF) {
		return "image/jpeg"
	}
	if matches(payload, 0, 0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A) {
		return "image/png"
	}
	if matches(payload, 0, 'G', 'I', 'F', '8') {
		return "image/gif"
	}
	if matches(payload, 0, 'R', 'I', 'F', 'F') && matches(payload, 8, 'W', 'E', 'B', 'P') {
		return "image/webp"
	}
	if matches(payload, 4, 'f', 't', 'y', 'p') {
		if matches(payload, 8, 'h', 'e', 'i', 'c', 'm', 'i', 'f', '1') ||
			matches(payload, 8, 'h', 'e', 'i', 'c') ||
			matches(payload, 8, 'm', 'i', 'f', '1') {
			return "image/heif"
		}
		return "video/mp4"
	}
	if matches(payload, 0, '%', 'P', 'D', 'F') {
		return "application/pdf"
	}
	if matches(payload, 0, 'P', 'K', 0x03, 0x04) {
		return "application/zip"
	}
	if matches(payload, 0, 0x1F, 0x8B) {
		return "application/gzip"
	}
	return UnknownPayloadType
}

func matches(payload []byte, offset int, signature ...int) bool {
	if len(payload) < offset+len(signature) {
		return false
	}
	for i, s := range signature {
		if int(payload[offset+i])&0xFF != s {
			return false
		}
	}
	return true
}
