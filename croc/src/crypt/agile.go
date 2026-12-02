package crypt

import (
	"bytes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/crypto/chacha20poly1305"
)

const (
	SuiteAES    byte = 1
	SuiteChaCha byte = 2
)

// AgileKey separates the extension from the base protocol. The input key
// already commits to the PAKE transcript, room and fresh salt.
func AgileKey(root []byte, label string, size int) ([]byte, error) {
	if len(root) != 32 {
		return nil, errors.New("invalid PAKE key length")
	}
	return hkdf.Key(sha256.New, root, nil, "croc/agile/v1/"+label, size)
}

// Epoch is owned by one ordered relay stream. Failed authentication never
// consumes a sequence number.
type Epoch struct {
	number uint32
	suite  byte
	id     [16]byte
	aead   cipher.AEAD
	count  uint64
}

func NewEpoch(root []byte, id [16]byte, number uint32, suite byte) (*Epoch, error) {
	if number == 0 {
		return nil, errors.New("invalid epoch zero")
	}
	key, err := AgileKey(root, fmt.Sprintf("data/sender/%x/%d/%d", id, number, suite), 32)
	if err != nil {
		return nil, err
	}
	var aead cipher.AEAD
	switch suite {
	case SuiteAES:
		aead, err = NewAESGCM(key)
	case SuiteChaCha:
		aead, err = chacha20poly1305.New(key)
	default:
		return nil, errors.New("unsupported data suite")
	}
	clear(key)
	if err != nil {
		return nil, err
	}
	return &Epoch{number: number, suite: suite, id: id, aead: aead}, nil
}

// Session, suite, epoch, sequence, file index, offset and uncompressed length.
const AgileHeaderSize = 16 + 1 + 4 + 8 + 4 + 8 + 4

func (e *Epoch) header(dst []byte, file uint32, offset uint64, length uint32) []byte {
	h := append(dst[:0], e.id[:]...)
	h = append(h, e.suite)
	h = binary.BigEndian.AppendUint32(h, e.number)
	h = binary.BigEndian.AppendUint64(h, e.count)
	h = binary.BigEndian.AppendUint32(h, file)
	h = binary.BigEndian.AppendUint64(h, offset)
	return binary.BigEndian.AppendUint32(h, length)
}

func (e *Epoch) nonce() []byte {
	var n [12]byte
	binary.BigEndian.PutUint64(n[4:], e.count)
	return n[:]
}

func (e *Epoch) Seal(dst []byte, file uint32, offset uint64, length uint32, payload []byte) ([]byte, error) {
	if e.count >= 1<<24 {
		return nil, errors.New("data key usage limit reached")
	}
	required := AgileHeaderSize + len(payload) + e.aead.Overhead()
	if cap(dst) < required {
		dst = make([]byte, 0, required)
	}
	header := e.header(dst, file, offset, length)
	body := dst[AgileHeaderSize:AgileHeaderSize]
	ciphertext := e.aead.Seal(body, e.nonce(), payload, header)
	e.count++
	return dst[:AgileHeaderSize+len(ciphertext)], nil
}

func (e *Epoch) Open(frame []byte, file uint32) (payload []byte, offset uint64, length uint32, err error) {
	if len(frame) < AgileHeaderSize+e.aead.Overhead() || e.count >= 1<<24 {
		return nil, 0, 0, errors.New("invalid agile frame")
	}
	offset = binary.BigEndian.Uint64(frame[33:41])
	length = binary.BigEndian.Uint32(frame[41:45])
	var expected [AgileHeaderSize]byte
	header := e.header(expected[:0], file, offset, length)
	// Compare with the locally expected header before authenticating it.
	if !bytes.Equal(frame[:AgileHeaderSize], header) {
		return nil, 0, 0, errors.New("unexpected agile frame header")
	}
	body := frame[AgileHeaderSize:]
	payload, err = e.aead.Open(body[:0], e.nonce(), body, header)
	if err != nil {
		return nil, 0, 0, err
	}
	e.count++
	return payload, offset, length, nil
}
