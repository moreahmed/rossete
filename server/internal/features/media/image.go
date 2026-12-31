package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

type processedImage struct {
	MimeType          string
	Width             int
	Height            int
	Orientation       int
	ByteSize          int64
	Sha256            string
	Thumbnail         []byte
	ThumbnailMimeType string
	ThumbnailSha256   string
}

// detectImageFormat recognizes supported image signatures from raw bytes.
// It deliberately ignores filenames and client-provided content types.
func detectImageFormat(data []byte) string {
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "jpeg"
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		return "png"
	}
	if len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))) {
		return "gif"
	}
	if len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return "webp"
	}
	return ""
}

func processImageBytes(data []byte) (processedImage, *ServiceError) {
	if len(data) == 0 {
		return processedImage{}, validationError(http.StatusUnprocessableEntity, []FieldError{{
			Field:   "file",
			Message: "An image file is required.",
		}})
	}
	format := detectImageFormat(data)
	switch format {
	case "jpeg", "png", "gif", "webp":
	default:
		return processedImage{}, unsupportedMediaType("Only JPEG, PNG, WebP, and GIF images are supported.")
	}

	config, decodedFormat, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return processedImage{}, &ServiceError{
			Status:  http.StatusUnprocessableEntity,
			Code:    "invalid_image",
			Message: "The image file could not be decoded.",
		}
	}
	if decodedFormat != format {
		return processedImage{}, unsupportedMediaType("Only JPEG, PNG, WebP, and GIF images are supported.")
	}
	if int64(config.Width)*int64(config.Height) > maxImagePixels {
		return processedImage{}, &ServiceError{
			Status:  http.StatusUnprocessableEntity,
			Code:    "image_too_large",
			Message: "Image dimensions exceed the 40 megapixel limit.",
		}
	}

	orientation := readExifOrientation(data)
	if orientation < 1 || orientation > 8 {
		orientation = 1
	}

	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return processedImage{}, &ServiceError{
			Status:  http.StatusUnprocessableEntity,
			Code:    "invalid_image",
			Message: "The image file could not be decoded.",
		}
	}
	oriented := applyOrientation(decoded, orientation)
	width := oriented.Bounds().Dx()
	height := oriented.Bounds().Dy()

	thumbnail, thumbnailMime, err := makeThumbnail(oriented)
	if err != nil {
		return processedImage{}, &ServiceError{
			Status:  http.StatusUnprocessableEntity,
			Code:    "invalid_image",
			Message: "The image file could not be processed.",
		}
	}

	originalHash := sha256.Sum256(data)
	thumbnailHash := sha256.Sum256(thumbnail)
	return processedImage{
		MimeType:          mimeForFormat(format),
		Width:             width,
		Height:            height,
		Orientation:       orientation,
		ByteSize:          int64(len(data)),
		Sha256:            hex.EncodeToString(originalHash[:]),
		Thumbnail:         thumbnail,
		ThumbnailMimeType: thumbnailMime,
		ThumbnailSha256:   hex.EncodeToString(thumbnailHash[:]),
	}, nil
}

func mimeForFormat(format string) string {
	switch format {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// applyOrientation converts src to an EXIF-oriented NRGBA image.
func applyOrientation(src image.Image, orientation int) *image.NRGBA {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	dstWidth, dstHeight := width, height
	if orientation >= 5 && orientation <= 8 {
		dstWidth, dstHeight = height, width
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	for y := 0; y < dstHeight; y++ {
		for x := 0; x < dstWidth; x++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = width-1-x, y
			case 3:
				sx, sy = width-1-x, height-1-y
			case 4:
				sx, sy = x, height-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, height-1-x
			case 7:
				sx, sy = width-1-y, height-1-x
			case 8:
				sx, sy = width-1-y, x
			default:
				sx, sy = x, y
			}
			pixel := color.NRGBAModel.Convert(src.At(bounds.Min.X+sx, bounds.Min.Y+sy)).(color.NRGBA)
			offset := y*dst.Stride + x*4
			dst.Pix[offset] = pixel.R
			dst.Pix[offset+1] = pixel.G
			dst.Pix[offset+2] = pixel.B
			dst.Pix[offset+3] = pixel.A
		}
	}
	return dst
}

func hasTransparency(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 255 {
			return true
		}
	}
	return false
}

func makeThumbnail(oriented *image.NRGBA) ([]byte, string, error) {
	width := oriented.Bounds().Dx()
	height := oriented.Bounds().Dy()
	var thumb image.Image = oriented
	longest := width
	if height > longest {
		longest = height
	}
	if longest > maxThumbnailEdge {
		scale := float64(maxThumbnailEdge) / float64(longest)
		thumbWidth := int(math.Round(float64(width) * scale))
		thumbHeight := int(math.Round(float64(height) * scale))
		if width >= height {
			thumbWidth = maxThumbnailEdge
			thumbHeight = int(math.Round(float64(height) * scale))
		} else {
			thumbHeight = maxThumbnailEdge
			thumbWidth = int(math.Round(float64(width) * scale))
		}
		if thumbWidth < 1 {
			thumbWidth = 1
		}
		if thumbHeight < 1 {
			thumbHeight = 1
		}
		resized := image.NewNRGBA(image.Rect(0, 0, thumbWidth, thumbHeight))
		xdraw.CatmullRom.Scale(resized, resized.Bounds(), oriented, oriented.Bounds(), xdraw.Src, nil)
		thumb = resized
	}

	var buffer bytes.Buffer
	if hasTransparency(oriented) {
		encoder := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := encoder.Encode(&buffer, thumb); err != nil {
			return nil, "", err
		}
		return buffer.Bytes(), "image/png", nil
	}
	if err := jpeg.Encode(&buffer, thumb, &jpeg.Options{Quality: defaultThumbnailJPEGQ}); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), "image/jpeg", nil
}

// readExifOrientation extracts the EXIF orientation tag when present.
func readExifOrientation(data []byte) int {
	format := detectImageFormat(data)
	switch format {
	case "jpeg":
		return jpegExifOrientation(data)
	case "webp":
		return webpExifOrientation(data)
	case "png":
		return pngExifOrientation(data)
	default:
		return 1
	}
}

func jpegExifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	offset := 2
	for offset+4 <= len(data) {
		if data[offset] != 0xFF {
			break
		}
		for offset < len(data) && data[offset] == 0xFF {
			offset++
		}
		if offset >= len(data) {
			break
		}
		marker := data[offset]
		offset++
		if marker == 0xD9 || marker == 0xDA {
			break
		}
		if marker >= 0xD0 && marker <= 0xD7 {
			continue
		}
		if offset+2 > len(data) {
			break
		}
		length := int(binary.BigEndian.Uint16(data[offset : offset+2]))
		if length < 2 || offset+length > len(data) {
			break
		}
		payload := data[offset+2 : offset+length]
		if marker == 0xE1 {
			if len(payload) >= 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				if orientation := tiffOrientation(payload[6:]); orientation != 0 {
					return orientation
				}
			}
		}
		offset += length
	}
	return 1
}

func webpExifOrientation(data []byte) int {
	if len(data) < 12 {
		return 1
	}
	offset := 12
	for offset+8 <= len(data) {
		chunkID := data[offset : offset+4]
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += 8
		if size < 0 || offset+size > len(data) {
			break
		}
		payload := data[offset : offset+size]
		if string(chunkID) == "EXIF" {
			if len(payload) >= 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				payload = payload[6:]
			}
			if orientation := tiffOrientation(payload); orientation != 0 {
				return orientation
			}
		}
		offset += size
		if size%2 == 1 {
			offset++
		}
	}
	return 1
}

func pngExifOrientation(data []byte) int {
	offset := 8
	for offset+8 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		chunkType := string(data[offset+4 : offset+8])
		offset += 8
		if length < 0 || offset+length+4 > len(data) {
			break
		}
		payload := data[offset : offset+length]
		if chunkType == "eXIf" {
			if len(payload) >= 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
				payload = payload[6:]
			}
			if orientation := tiffOrientation(payload); orientation != 0 {
				return orientation
			}
		}
		offset += length + 4
	}
	return 1
}

func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 0
	}
	ifdOffset := int(order.Uint32(tiff[4:8]))
	if ifdOffset < 8 || ifdOffset+2 > len(tiff) {
		return 0
	}
	count := int(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entries := ifdOffset + 2
	for i := 0; i < count; i++ {
		entry := entries + i*12
		if entry+12 > len(tiff) {
			return 0
		}
		tag := order.Uint16(tiff[entry : entry+2])
		if tag != 0x0112 {
			continue
		}
		valueType := order.Uint16(tiff[entry+2 : entry+4])
		valueCount := order.Uint32(tiff[entry+4 : entry+8])
		if valueType != 3 || valueCount < 1 {
			return 0
		}
		value := int(order.Uint16(tiff[entry+8 : entry+10]))
		if value >= 1 && value <= 8 {
			return value
		}
		return 0
	}
	return 0
}

// Re-export gif so decoders register during package init.
var _ = gif.Decode
