package croc

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/schollz/croc/v11/src/comm"
	"github.com/schollz/croc/v11/src/message"
)

func TestAgileControlWriteDisconnectIsRetryable(t *testing.T) {
	local, remote := net.Pipe()
	defer remote.Close()
	client := &Client{Key: make([]byte, 32)}
	client.setConnection(0, comm.New(local))
	local.Close()
	if err := client.sendAgileControl(cryptoUpdate, nil); !isTransferDisconnectError(err) {
		t.Fatalf("expected reconnectable write failure, got %v", err)
	}
}

func TestAgileCancelledWaitPreservesDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(transferDisconnectError{err: net.ErrClosed})
	client := &Client{agile: &agileSession{events: make(chan message.Message)}}
	if err := client.awaitAgile(&transferAttemptState{ctx: ctx}, updateAck, nil); !isTransferDisconnectError(err) {
		t.Fatalf("expected the original disconnect, got %v", err)
	}
}

func TestAgileRejectsInvalidUpdateAndAcknowledgement(t *testing.T) {
	s := &agileSession{root: make([]byte, 32), mask: 3, interval: 2, events: make(chan message.Message, 1)}
	if err := s.install(1, 1); err != nil {
		t.Fatal(err)
	}
	s.count = 2
	c := &Client{agile: s}
	kind, _, req := s.boundary()
	bad := bytes.Clone(req)
	bad[len(bad)-1] ^= 1
	if err := c.processAgileUpdate(message.Message{Type: kind, Bytes: bad}); err == nil {
		t.Fatal("accepted changed request")
	}
	if err := s.install(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := c.processAgileUpdate(message.Message{Type: kind, Bytes: req}); err == nil {
		t.Fatal("accepted old request")
	}
	s.events <- message.Message{Type: updateAck, Bytes: bad}
	if err := c.awaitAgile(&transferAttemptState{}, updateAck, req); err == nil {
		t.Fatal("accepted unrelated ACK")
	}
}

func TestAgileControlRecordAuthentication(t *testing.T) {
	base := bytes.Repeat([]byte{7}, 32)
	recordKey, err := message.ControlRecordKey(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := message.Encode(recordKey, message.Message{Type: updateAck, Bytes: []byte("sample")})
	if err != nil {
		t.Fatal(err)
	}
	client := func(seq uint64, key []byte) *Client {
		return &Client{Key: base, Options: Options{IsSender: true}, agile: &agileSession{
			rxKey: key, rxSeq: seq, events: make(chan message.Message, 1),
		}}
	}
	c := client(1, base)
	if _, err := c.processMessage(wire, &transferAttemptState{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.processMessage(wire, &transferAttemptState{}); err == nil {
		t.Fatal("accepted replayed control")
	}
	tampered := bytes.Clone(wire)
	tampered[len(tampered)-1] ^= 1
	if _, err := client(1, base).processMessage(tampered, &transferAttemptState{}); err == nil {
		t.Fatal("accepted changed ACK")
	}
	if _, err := client(1, bytes.Repeat([]byte{8}, 32)).processMessage(wire, &transferAttemptState{}); err == nil {
		t.Fatal("accepted wrong control key")
	}
}

func TestAgileRejectedFrameNotifiesSender(t *testing.T) {
	session := func() *agileSession {
		s := &agileSession{root: bytes.Repeat([]byte{3}, 32), mask: 3, interval: 4, events: make(chan message.Message, 1)}
		if err := s.install(1, 1); err != nil {
			t.Fatal(err)
		}
		return s
	}
	plain := []byte("chunk payload")
	frame, err := session().epoch.Seal(nil, 0, 0, uint32(len(plain)), plain)
	if err != nil {
		t.Fatal(err)
	}
	frame[len(frame)-1] ^= 1

	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	key := bytes.Repeat([]byte{7}, 32)
	control := comm.New(local)
	control.EnableOrderedControl()
	receiver := &Client{Key: key, agile: session(), Options: Options{Quiet: true}}
	receiver.setConnection(0, control)
	notices := make(chan message.Message, 1)
	go func() {
		defer close(notices)
		wire, err := comm.New(remote).Receive()
		if err != nil {
			return
		}
		recordKey, err := message.ControlRecordKey(key, 1)
		if err != nil {
			return
		}
		if m, err := message.Decode(recordKey, wire); err == nil {
			notices <- m
		}
	}()
	if _, _, _, err := receiver.openAgile(frame, 0); err == nil {
		t.Fatal("accepted a changed frame")
	}
	select {
	case m, ok := <-notices:
		if !ok || m.Type != message.TypeError ||
			!strings.Contains(m.Message, "receiver rejected data frame in epoch 1") ||
			!strings.Contains(m.Message, "authentication failed") {
			t.Fatalf("unexpected rejection notice: %+v", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sender was not notified")
	}
}

func TestAgileLostACKTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("exercises the real protocol timeout")
	}
	s := &agileSession{number: 1, events: make(chan message.Message)}
	c := &Client{agile: s}
	if err := c.awaitAgile(&transferAttemptState{}, updateAck, []byte("pending")); err == nil || s.number != 1 {
		t.Fatal("advanced without an ACK")
	}
}

func TestAgileReconnect(t *testing.T) {
	for _, channel := range []int{0, 1} {
		if err := runReconnectDropWithPolicy(t, channel, false, "both"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgileTransfer(t *testing.T) {
	for _, tt := range []struct {
		name, tx, rx string
		chunks       uint32
		fail         bool
		size         int
		finalEpoch   uint32
	}{
		{"rotate", "both", "both", 2, false, 7*32768 + 91, 5},
		{"rekey", "both", "aes", 2, false, 7*32768 + 91, 4},
		{"chacha", "chacha", "both", 2, false, 7*32768 + 91, 4},
		{"no_update", "both", "both", 0, false, 7*32768 + 91, 1},
		{"no_common", "aes", "chacha", 2, true, 7*32768 + 91, 0},
		{"legacy", "both", "", 2, true, 7*32768 + 91, 0},
		{"empty", "both", "both", 2, false, 0, 1},
		{"one_byte", "both", "both", 2, false, 1, 1},
		{"exact_boundary", "both", "both", 2, false, 4 * 32768, 2},
		{"one_past_boundary", "both", "both", 2, false, 4*32768 + 1, 3},
		{"update_each_chunk", "both", "both", 1, false, 2 * 1024 * 1024, 64},
	} {
		t.Run(tt.name, func(t *testing.T) {
			relay := startTestRelay(t, 2)
			source, out := t.TempDir(), t.TempDir()
			data := make([]byte, tt.size)
			rand.Read(data)
			path := filepath.Join(source, "fixture.bin")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			paths := []string{path}
			second := bytes.Repeat([]byte("compressible"), 1800)
			if tt.name == "rotate" {
				secondPath := filepath.Join(source, "second.bin")
				if err := os.WriteFile(secondPath, second, 0600); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, secondPath)
			}
			files, dirs, total, err := GetFilesInfo(paths, false, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			base := Options{SharedSecret: "9174-agile-transfer-test", RelayAddress: relay.address, RelayPassword: "pass123", DisableLocal: true, DisableClipboard: true, NoPrompt: true, Curve: "siec"}
			tx, rx := base, base
			tx.IsSender, tx.Transport, tx.RelayPorts = true, TransportRelay, slices.Clone(relay.allPorts)
			tx.AgilePolicy, rx.AgilePolicy, tx.AgileChunks = tt.tx, tt.rx, tt.chunks
			rx.OutDir = out
			s, err := newTestClient(tx)
			if err != nil {
				t.Fatal(err)
			}
			r, err := newTestClient(rx)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { cancelClients(s, r) })
			results := make(chan error, 2)
			go func() { results <- s.Send(files, dirs, total) }()
			go func() { results <- r.Receive() }()
			timeout := time.After(25 * time.Second)
			missingFeature := false
			for range 2 {
				select {
				case err := <-results:
					if (err != nil) != tt.fail {
						t.Fatalf("transfer result: %v", err)
					}
					if tt.name == "no_common" && (err == nil || !strings.Contains(err.Error(), noCommonAgileSuite)) {
						t.Fatalf("expected an explicit suite mismatch: %v", err)
					}
					if err != nil && strings.Contains(err.Error(), "enable --agile on both endpoints") {
						missingFeature = true
					}
				case <-timeout:
					t.Fatal("transfer timed out")
				}
			}
			got, err := os.ReadFile(filepath.Join(out, "fixture.bin"))
			if tt.fail {
				if tt.name == "legacy" && !missingFeature {
					t.Fatal("missing guidance to enable agile")
				}
				if !os.IsNotExist(err) {
					t.Fatal("unexpected output file")
				}
				return
			}
			if err != nil || sha256.Sum256(got) != sha256.Sum256(data) {
				t.Fatalf("output hash mismatch: %v", err)
			}
			if tt.name == "rotate" {
				got, err := os.ReadFile(filepath.Join(out, "second.bin"))
				if err != nil || sha256.Sum256(got) != sha256.Sum256(second) {
					t.Fatalf("second file hash mismatch: %v", err)
				}
			}
			if s.agile.number != tt.finalEpoch || r.agile.number != tt.finalEpoch || s.agile.suite != r.agile.suite {
				t.Fatalf("sender epoch/suite=%d/%d receiver=%d/%d, want epoch=%d and matching suites",
					s.agile.number, s.agile.suite, r.agile.number, r.agile.suite, tt.finalEpoch)
			}
		})
	}
}
