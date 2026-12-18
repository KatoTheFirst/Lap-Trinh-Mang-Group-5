package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/schollz/croc/v11/src/croc"
)

const sampleInterval = 300 * time.Millisecond

type transferState struct {
	Mode        string         `json:"mode"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	Relay       string         `json:"relay,omitempty"`
	Code        string         `json:"code,omitempty"`
	Password    string         `json:"password,omitempty"`
	File        string         `json:"file,omitempty"`
	FileCount   int            `json:"fileCount"`
	Bytes       int64          `json:"bytes"`
	Total       int64          `json:"total"`
	Elapsed     float64        `json:"elapsed"`
	Rate        float64        `json:"rate"`
	Average     float64        `json:"average"`
	Peak        float64        `json:"peak"`
	Epoch       epochEvent     `json:"epoch"`
	UpdateCount uint64         `json:"updates"`
	Events      []epochEvent   `json:"events"`
	Samples     []rateSample   `json:"samples"`
	Result      transferResult `json:"result"`
}

type epochEvent struct {
	Session   string   `json:"session"`
	Number    uint32   `json:"number"`
	Algorithm string   `json:"algorithm"`
	Chunks    uint32   `json:"chunks"`
	PauseMS   *float64 `json:"pauseMs,omitempty"`
}

type rateSample struct {
	Elapsed float64 `json:"elapsed"`
	Rate    float64 `json:"rate"`
}

type transferResult struct {
	SourceHash   string `json:"sourceHash,omitempty"`
	ReceivedHash string `json:"receivedHash,omitempty"`
	Output       string `json:"output,omitempty"`
	Verified     bool   `json:"verified"`
}

type transferJob struct {
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	mu      sync.Mutex
	state   transferState
	files   []croc.FileInfo
	first   time.Time
	last    time.Time
	sampled time.Time
	counted int64
}

func newTransferJob(ctx context.Context, mode string) *transferJob {
	ctx, cancel := context.WithCancel(ctx)
	return &transferJob{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		state: transferState{Mode: mode, Status: "preparing"},
	}
}

func (j *transferJob) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

func (j *transferJob) snapshot() transferState {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := j.state
	state.Events = slices.Clone(state.Events)
	state.Samples = slices.Clone(state.Samples)
	return state
}

func (j *transferJob) run(req transferRequest, temp string) {
	defer close(j.done)
	defer j.cancel()
	go j.collectRates()
	result, err := j.transfer(req, temp)
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state.Status == "transferring" {
		j.sample(j.last, true)
	}
	j.state.Result = result
	j.state.Code = ""
	j.state.Password = ""
	switch {
	case j.ctx.Err() != nil:
		j.state.Status = "cancelled"
	case err != nil:
		j.state.Status = "failed"
		j.state.Error = err.Error()
	default:
		j.state.Status = "complete"
	}
}

func (j *transferJob) waiting(address, password, code string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state.Relay = address
	j.state.Password = password
	j.state.Code = code
	j.state.Status = "waiting"
}

func (j *transferJob) verifying() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.sample(j.last, true)
	j.state.Status = "verifying"
}

func (j *transferJob) observer() *croc.TransferObserver {
	return &croc.TransferObserver{
		OnFiles:   j.recordFiles,
		OnPayload: j.recordBytes,
		OnEpoch:   j.recordEpoch,
	}
}

func (j *transferJob) recordFiles(files []croc.FileInfo) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.files = slices.Clone(files)
	j.state.Total = 0
	j.state.FileCount = len(files)
	for _, file := range files {
		j.state.Total += file.Size
	}
	switch len(files) {
	case 0:
		j.state.File = ""
	case 1:
		j.state.File = files[0].Name
	default:
		j.state.File = fmt.Sprintf("%d tệp", len(files))
	}
}

func (j *transferJob) recordBytes(bytes int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.first.IsZero() {
		j.first = time.Now()
		j.sampled = j.first
	}
	j.last = time.Now()
	j.state.Status = "transferring"
	j.state.Bytes += bytes
	j.state.Elapsed = j.last.Sub(j.first).Seconds()
	if j.state.Elapsed >= 0.001 {
		j.state.Average = float64(j.state.Bytes) / j.state.Elapsed
	}
}

func (j *transferJob) recordEpoch(epoch croc.AgileEpoch) {
	j.mu.Lock()
	defer j.mu.Unlock()
	event := epochEvent{Session: epoch.SessionID, Number: epoch.Number, Algorithm: epoch.Algorithm, Chunks: epoch.ChunkLimit}
	if epoch.Number > 1 {
		j.state.UpdateCount++
		if j.state.Mode != "receive" {
			pause := float64(epoch.UpdatePause) / float64(time.Millisecond)
			event.PauseMS = &pause
		}
	}
	if j.state.Status == "waiting" {
		j.state.Status = "connected"
	}
	j.state.Epoch = event
	if len(j.state.Events) == 120 {
		j.state.Events = slices.Delete(j.state.Events, 0, 1)
	}
	j.state.Events = append(j.state.Events, event)
}

func (j *transferJob) collectRates() {
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-j.ctx.Done():
			return
		case t := <-ticker.C:
			j.mu.Lock()
			if j.state.Status == "transferring" {
				j.sample(t, false)
			}
			j.mu.Unlock()
		}
	}
}

func (j *transferJob) sample(now time.Time, final bool) {
	window := now.Sub(j.sampled)
	if j.first.IsZero() || window <= 0 || (!final && window < sampleInterval/2) {
		return
	}
	delta := j.state.Bytes - j.counted
	if final && delta == 0 {
		return
	}
	duration := max(window, time.Millisecond).Seconds()
	j.state.Rate = float64(delta) / duration
	if window >= sampleInterval/2 {
		j.state.Peak = max(j.state.Peak, j.state.Rate)
	}
	if len(j.state.Samples) == 240 {
		j.state.Samples = slices.Delete(j.state.Samples, 0, 1)
	}
	j.state.Samples = append(j.state.Samples, rateSample{Elapsed: now.Sub(j.first).Seconds(), Rate: j.state.Rate})
	j.sampled, j.counted = now, j.state.Bytes
}
