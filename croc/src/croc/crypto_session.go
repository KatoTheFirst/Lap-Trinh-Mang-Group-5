package croc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/crypt"
	log "github.com/schollz/croc/v11/src/logger"
	"github.com/schollz/croc/v11/src/message"
)

const agileFeature = "crypto-agile-v1"
const agileTimeout = 15 * time.Second
const agileRejectionNoticeTimeout = 250 * time.Millisecond
const noCommonAgileSuite = "no common agile suite"
const (
	offer         message.Type = "agile-offer-v1"
	selectSuites  message.Type = "agile-select-v1"
	confirmSuites message.Type = "agile-confirm-v1"
	drained       message.Type = "agile-drained-v1"
	keyUpdate     message.Type = "agile-key-update-v1"
	cryptoUpdate  message.Type = "agile-crypto-update-v1"
	updateAck     message.Type = "agile-update-ack-v1"
)

type agileNegotiationError struct{ err error }

func (e agileNegotiationError) Error() string { return "agile negotiation: " + e.err.Error() }
func (e agileNegotiationError) Unwrap() error { return e.err }

func agileMask(policy string) (byte, error) {
	switch policy {
	case "both":
		return crypt.SuiteAES | crypt.SuiteChaCha, nil
	case "aes":
		return crypt.SuiteAES, nil
	case "chacha":
		return crypt.SuiteChaCha, nil
	default:
		return 0, fmt.Errorf("unknown agile policy %q", policy)
	}
}

func agileSuiteName(suite byte) string {
	switch suite {
	case crypt.SuiteAES:
		return "AES-256-GCM"
	case crypt.SuiteChaCha:
		return "ChaCha20-Poly1305"
	default:
		return "AES-256-GCM+ChaCha20-Poly1305"
	}
}

func (c *Client) logAgile(format string, args ...any) {
	if !c.Options.Quiet {
		fmt.Fprintf(os.Stderr, "[agile] "+format+"\n", args...)
	}
}

func (c *Client) sendAgileControl(kind message.Type, payload []byte) error {
	err := message.Send(c.connection(0), c.Key, message.Message{Type: kind, Bytes: payload})
	var socketError *net.OpError
	if errors.As(err, &socketError) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
		return transferDisconnectError{err: err}
	}
	return err
}

type agileSession struct {
	root, rxKey             []byte
	rxSeq                   uint64 // control reader only
	id                      [16]byte
	mask, suite             byte
	interval, number, count uint32
	epoch                   *crypt.Epoch
	mu                      sync.Mutex // receiver control transitions and data worker
	events                  chan message.Message
}

func (s *agileSession) install(number uint32, suite byte) error {
	epoch, err := crypt.NewEpoch(s.root, s.id, number, suite)
	if err != nil {
		return err
	}
	s.epoch, s.number, s.suite, s.count = epoch, number, suite, 0
	log.Debugf("agile epoch=%d suite=%d", number, suite)
	return nil
}

// The control reader requests one frame per iteration. During PAKE
// confirmation this goroutine owns the socket until negotiation returns.
func (c *Client) negotiateAgile(root []byte) error {
	mask, err := agileMask(c.Options.AgilePolicy)
	if err != nil {
		return err
	}
	tx, err := crypt.AgileKey(root, "control/sender", 32)
	if err != nil {
		return err
	}
	rx, err := crypt.AgileKey(root, "control/receiver", 32)
	if err != nil {
		return err
	}
	if !c.Options.IsSender {
		tx, rx = rx, tx
	}
	id, err := crypt.AgileKey(root, "session-id", 16)
	if err != nil {
		return err
	}
	s := &agileSession{root: root, rxKey: rx, rxSeq: 1, id: [16]byte(id), events: make(chan message.Message, 2)}
	conn := c.connection(0)
	deadline := time.Now().Add(agileTimeout)
	read := func(kind message.Type) ([]byte, error) {
		for {
			b, err := conn.ReceiveWithDeadlineLimit(deadline, 4096)
			if err != nil {
				return nil, err
			}
			if bytes.Equal(b, []byte{1}) {
				continue
			}
			m, err := message.DecodeWithLimit(rx, b, 2048)
			if err != nil {
				return nil, err
			}
			if m.Type == message.TypeError && m.Message == noCommonAgileSuite {
				return nil, errors.New(noCommonAgileSuite)
			}
			if m.Type != kind {
				return nil, fmt.Errorf("expected %s during negotiation", kind)
			}
			return m.Bytes, nil
		}
	}
	send := func(kind message.Type, b []byte) error {
		return message.Send(conn, tx, message.Message{Type: kind, Bytes: b})
	}
	// Fixed encoding: session id, sender mask, receiver selection, interval.
	params := append([]byte(nil), id...)
	params = append(params, mask, 0)
	params = binary.BigEndian.AppendUint32(params, c.Options.AgileChunks)
	if c.Options.IsSender {
		if err := send(offer, params); err != nil {
			return err
		}
		selected, err := read(selectSuites)
		if err != nil {
			return err
		}
		if len(selected) != 22 || selected[17] == 0 || selected[17]&mask != selected[17] {
			return errors.New("no acceptable agile suite")
		}
		params[17] = selected[17]
		if !bytes.Equal(params, selected) {
			return errors.New("agile negotiation mismatch")
		}
		if err := send(confirmSuites, params); err != nil {
			return err
		}
	} else {
		params, err = read(offer)
		if err != nil {
			return err
		}
		if len(params) != 22 || !bytes.Equal(params[:16], id) || params[16]&^byte(3) != 0 || params[17] != 0 {
			return errors.New("invalid agile offer")
		}
		params[17] = params[16] & mask
		if params[17] == 0 {
			// Report the rejection with the authenticated negotiation key.
			_ = message.Send(conn, tx, message.Message{Type: message.TypeError, Message: noCommonAgileSuite})
			return errors.New(noCommonAgileSuite)
		}
		if binary.BigEndian.Uint32(params[18:]) > 1<<24 {
			return errors.New("invalid agile update interval")
		}
		if err := send(selectSuites, params); err != nil {
			return err
		}
		confirmed, err := read(confirmSuites)
		if err != nil {
			return err
		}
		if !bytes.Equal(params, confirmed) {
			return errors.New("agile confirmation mismatch")
		}
	}
	s.mask, s.interval = params[17], binary.BigEndian.Uint32(params[18:])
	initial := byte(crypt.SuiteAES)
	if s.mask&initial == 0 {
		initial = crypt.SuiteChaCha
	}
	if err := s.install(1, initial); err != nil {
		return err
	}
	c.Key, c.agile = tx, s
	conn.EnableOrderedControl()
	c.logAgile("session=%x epoch=1 suite=%s allowed=%s interval=%d chunks",
		s.id[:4], agileSuiteName(initial), agileSuiteName(s.mask), s.interval)
	c.observeAgileEpoch(s, 0)
	return nil
}

// A boundary identifies the exact previous epoch and number of completed
// writes, as well as the next epoch and its suite.
func (s *agileSession) boundary() (message.Type, byte, []byte) {
	next := s.suite
	kind := keyUpdate
	if s.mask == 3 {
		next = 3 - s.suite
		kind = cryptoUpdate
	}
	b := append([]byte(nil), s.id[:]...)
	b = binary.BigEndian.AppendUint32(b, s.number)
	b = binary.BigEndian.AppendUint32(b, s.count)
	b = binary.BigEndian.AppendUint32(b, s.number+1)
	return kind, next, append(b, next)
}

func (c *Client) awaitAgile(a *transferAttemptState, kind message.Type, want []byte) error {
	timer := time.NewTimer(agileTimeout)
	defer timer.Stop()
	select {
	case m := <-c.agile.events:
		if m.Type == kind && bytes.Equal(m.Bytes, want) {
			return nil
		}
		return errors.New("agile acknowledgement mismatch")
	case <-timer.C:
		c.logAgile("timeout waiting for %s after %s; reconnecting with a new session", kind, agileTimeout)
		return transferDisconnectError{err: fmt.Errorf("timeout waiting for %s", kind)}
	case <-a.contextDone():
		return context.Cause(a.ctx)
	}
}

func (c *Client) sealAgile(a *transferAttemptState, dst []byte, file uint32, off uint64, n uint32, plain []byte) ([]byte, error) {
	s := c.agile
	if s.interval != 0 && s.count == s.interval {
		started := time.Now()
		kind, next, request := s.boundary()
		if err := c.awaitAgile(a, drained, request); err != nil {
			return nil, err
		}
		if err := c.sendAgileControl(kind, request); err != nil {
			return nil, err
		}
		digest := sha256.Sum256(request)
		if err := c.awaitAgile(a, updateAck, digest[:]); err != nil {
			return nil, err
		}
		if err := s.install(s.number+1, next); err != nil {
			return nil, err
		}
		pause := time.Since(started)
		c.logAgile("%s ACK OK epoch=%d suite=%s chunks=%d pause_us=%d",
			kind, s.number, agileSuiteName(s.suite), s.interval, pause.Microseconds())
		c.observeAgileEpoch(s, pause)
	}
	data, err := s.epoch.Seal(dst, file, off, n, plain)
	if err == nil {
		s.count++
	}
	return data, err
}

func (c *Client) openAgile(frame []byte, file uint32) ([]byte, uint64, uint32, error) {
	s := c.agile
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.interval != 0 && s.count >= s.interval {
		err := errors.New("agile epoch awaiting update")
		c.notifyAgileRejection(s.number, err)
		return nil, 0, 0, err
	}
	data, offset, length, err := s.epoch.Open(frame, file)
	if err != nil {
		c.logAgile("rejected frame in epoch=%d: %v", s.number, err)
		c.notifyAgileRejection(s.number, err)
	}
	return data, offset, length, err
}

// notifyAgileRejection tells the sender why the receiver is stopping before
// the attempt closes its connections. The notice is an ordinary control record,
// so it is authenticated and numbered like DRAINED and UPDATE_ACK. Delivery is
// best effort and bounded; the local error is reported either way.
func (c *Client) notifyAgileRejection(epoch uint32, reason error) {
	control, key := c.connection(0), c.Key
	if control == nil || key == nil {
		return
	}
	notice := message.Message{
		Type:    message.TypeError,
		Message: fmt.Sprintf("agile: receiver rejected data frame in epoch %d: %v", epoch, reason),
	}
	sent := make(chan error, 1)
	go func() { sent <- message.Send(control, key, notice) }()
	timer := time.NewTimer(agileRejectionNoticeTimeout)
	defer timer.Stop()
	select {
	case err := <-sent:
		if err != nil {
			log.Debugf("could not send agile rejection notice: %v", err)
		}
	case <-timer.C:
		log.Debug("agile rejection notice still pending; closing the attempt")
	}
}

func (c *Client) agileWritten() error {
	s := c.agile
	s.mu.Lock()
	defer s.mu.Unlock()
	s.count++
	if s.interval != 0 && s.count == s.interval {
		_, _, request := s.boundary()
		return c.sendAgileControl(drained, request)
	}
	return nil
}

func (c *Client) processAgileUpdate(m message.Message) error {
	s := c.agile
	if s == nil {
		return errors.New("unnegotiated agile message")
	}
	if c.Options.IsSender {
		if m.Type != drained && m.Type != updateAck {
			return errors.New("unexpected agile update")
		}
		select {
		case s.events <- m:
			return nil
		default:
			return errors.New("unexpected agile acknowledgement")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kind, next, request := s.boundary()
	if m.Type != kind || s.interval == 0 || s.count != s.interval || !bytes.Equal(m.Bytes, request) {
		return errors.New("unexpected agile boundary")
	}
	if err := s.install(s.number+1, next); err != nil {
		return err
	}
	digest := sha256.Sum256(request)
	if err := c.sendAgileControl(updateAck, digest[:]); err != nil {
		return err
	}
	c.logAgile("%s verified epoch=%d suite=%s chunks=%d ACK sent",
		kind, s.number, agileSuiteName(s.suite), s.interval)
	c.observeAgileEpoch(s, 0)
	return nil
}
