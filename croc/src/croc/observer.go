package croc

import (
	"encoding/hex"
	"time"
)

// TransferObserver observes ordinary file payloads and crypto-agile updates.
// Callbacks may run concurrently. They must return promptly and may not modify
// or retain the file slice passed to OnFiles.
type TransferObserver struct {
	OnFiles   func([]FileInfo)
	OnPayload func(int64)
	OnEpoch   func(AgileEpoch)
}

// AgileEpoch is reported after negotiation or an authenticated update ACK.
// UpdatePause is measured by the sender and includes the drain and ACK waits.
type AgileEpoch struct {
	SessionID   string
	Number      uint32
	Algorithm   string
	ChunkLimit  uint32
	UpdatePause time.Duration
}

func (c *Client) observeFiles() {
	if observer := c.Options.Observer; observer != nil && observer.OnFiles != nil {
		observer.OnFiles(c.FilesToTransfer)
	}
}

func (c *Client) observePayload(bytes int64) {
	if observer := c.Options.Observer; observer != nil && observer.OnPayload != nil {
		observer.OnPayload(bytes)
	}
}

func (c *Client) observeAgileEpoch(session *agileSession, pause time.Duration) {
	if observer := c.Options.Observer; observer != nil && observer.OnEpoch != nil {
		observer.OnEpoch(AgileEpoch{
			SessionID:   hex.EncodeToString(session.id[:4]),
			Number:      session.number,
			Algorithm:   agileSuiteName(session.suite),
			ChunkLimit:  session.interval,
			UpdatePause: pause,
		})
	}
}
