package httpx

import "bytes"

func stringTrimSpaceBytes(raw []byte) []byte {
	return bytes.TrimSpace(raw)
}

func bytesReader(raw []byte) *bytes.Reader {
	return bytes.NewReader(raw)
}
