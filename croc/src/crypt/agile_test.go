package crypt

import (
	"bytes"
	"testing"
)

func TestAgileFrame(t *testing.T) {
	for _, suite := range []byte{SuiteAES, SuiteChaCha} {
		root := make([]byte, 32)
		newEpoch := func(n uint32) *Epoch {
			e, err := NewEpoch(root, [16]byte{}, n, suite)
			if err != nil {
				t.Fatal(err)
			}
			return e
		}
		s, r := newEpoch(1), newEpoch(1)
		frame, err := s.Seal(nil, 2, 32768, 3, []byte("abc"))
		if err != nil {
			t.Fatal(err)
		}
		// Give the second key the original valid header and nonce directly.
		// This isolates the key check from the frame parser's epoch check.
		other := newEpoch(2)
		if _, err := other.aead.Open(nil, make([]byte, 12), frame[AgileHeaderSize:], frame[:AgileHeaderSize]); err == nil {
			t.Fatal("second epoch key opened first epoch ciphertext")
		}
		secondFrame, err := other.Seal(nil, 2, 32768, 3, []byte("def"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.aead.Open(nil, make([]byte, 12), secondFrame[AgileHeaderSize:], secondFrame[:AgileHeaderSize]); err == nil {
			t.Fatal("first epoch key opened second epoch ciphertext")
		}
		for i := range frame {
			bad := bytes.Clone(frame)
			bad[i] ^= 1
			if _, _, _, err := r.Open(bad, 2); err == nil {
				t.Fatalf("accepted mutation at %d", i)
			}
		}
		if _, _, _, err := r.Open(bytes.Clone(frame), 1); err == nil {
			t.Fatal("accepted wrong file")
		}
		if _, _, _, err := newEpoch(2).Open(bytes.Clone(frame), 2); err == nil {
			t.Fatal("accepted wrong epoch")
		}
		data, off, n, err := r.Open(bytes.Clone(frame), 2)
		if err != nil || off != 32768 || n != 3 || string(data) != "abc" {
			t.Fatal("round-trip failed", err)
		}
		if _, _, _, err := r.Open(frame, 2); err == nil {
			t.Fatal("accepted replay")
		}
	}
}
