package randomizer

import (
	"crypto/rand"
	"encoding/binary"
	"unsafe"
)

const secureBufferSize = 1024

type secureWords struct {
	buf    [secureBufferSize]byte
	unread int
}

func secureWordBuffer(p provider) *secureWords {
	if _, ok := p.(cryptoProvider); ok {
		return new(secureWords)
	}
	return nil
}

func (s *secureWords) next(remaining int) uint64 {
	return s.nextBatch(remaining, 1)
}

func (s *secureWords) nextBatch(remaining, batch int) uint64 {
	if s.unread == 0 {
		s.refill(remaining, batch)
	}
	return s.take()
}

func (s *secureWords) refill(remaining, batch int) {
	if batch > 1 {
		remaining = 1 + (remaining-1)/batch
	}
	s.unread = min(remaining, len(s.buf)/8) * 8
	rand.Read(s.buf[len(s.buf)-s.unread:])
}

func (s *secureWords) take() uint64 {
	start := len(s.buf) - s.unread
	s.unread -= 8
	return binary.LittleEndian.Uint64(s.buf[start:])
}

func fillSecureIntegers[T Integers](dst []T) {
	if len(dst) == 0 {
		return
	}
	if out, ok := any(dst).([]byte); ok {
		rand.Read(out)
		return
	}
	var (
		value T
		buf   [secureBufferSize]byte
	)
	width := int(unsafe.Sizeof(value))
	for len(dst) > 0 {
		count := min(len(dst), len(buf)/width)
		rand.Read(buf[:count*width])
		decodeIntegers(dst[:count], buf[:count*width])
		dst = dst[count:]
	}
}

func decodeIntegers[T Integers](dst []T, data []byte) {
	var value T
	switch unsafe.Sizeof(value) {
	case 1:
		for i := range dst {
			dst[i] = T(data[i])
		}
	case 2:
		for i := range dst {
			dst[i] = T(binary.LittleEndian.Uint16(data[i*2:]))
		}
	case 4:
		for i := range dst {
			dst[i] = T(binary.LittleEndian.Uint32(data[i*4:]))
		}
	case 8:
		for i := range dst {
			dst[i] = T(binary.LittleEndian.Uint64(data[i*8:]))
		}
	}
}

func fillSecureFloats[T ~float32 | ~float64](dst []T) {
	var (
		value T
		buf   [secureBufferSize]byte
	)
	width := int(unsafe.Sizeof(value))
	for len(dst) > 0 {
		count := min(len(dst), len(buf)/width)
		rand.Read(buf[:count*width])
		decodeFloats(dst[:count], buf[:count*width])
		dst = dst[count:]
	}
}

func decodeFloats[T ~float32 | ~float64](dst []T, data []byte) {
	var value T
	if unsafe.Sizeof(value) == 4 {
		for i := range dst {
			dst[i] = T(float32(binary.LittleEndian.Uint32(data[i*4:])>>8) * inv24)
		}
		return
	}
	for i := range dst {
		dst[i] = T(float64(binary.LittleEndian.Uint64(data[i*8:])>>11) * inv53)
	}
}
