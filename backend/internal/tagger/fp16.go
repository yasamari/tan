package tagger

import (
	"encoding/binary"

	"github.com/gomlx/compute/dtypes/float16"
)

func float32SliceToFloat16Bytes(src []float32) []byte {
	dst := make([]byte, len(src)*2)
	for i, v := range src {
		binary.LittleEndian.PutUint16(dst[i*2:], float16.FromFloat32(v).Bits())
	}
	return dst
}

func float16BytesToFloat32Slice(src []byte) []float32 {
	n := len(src) / 2
	dst := make([]float32, n)
	for i := range n {
		dst[i] = float16.FromBits(binary.LittleEndian.Uint16(src[i*2:])).Float32()
	}
	return dst
}
