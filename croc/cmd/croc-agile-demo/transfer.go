package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/schollz/croc/v11/src/croc"
	"github.com/schollz/croc/v11/src/tcp"
)

const sampleSize = 20_000_000

type transferRequest struct {
	Mode     string `json:"mode"`
	Relay    string `json:"relay"`
	File     string `json:"file"`
	Out      string `json:"out"`
	Code     string `json:"code"`
	Password string `json:"password"`
	Chunks   uint32 `json:"chunks"`
}

func (r *transferRequest) validate() error {
	if r.Mode == "local" || r.Mode == "send" {
		if r.Chunks == 0 || r.Chunks > 1<<24 {
			return errors.New("Số chunk mỗi epoch phải từ 1 đến 16777216.")
		}
	}
	if r.Mode == "local" {
		return nil
	}
	if r.Mode != "send" && r.Mode != "receive" {
		return errors.New("Chế độ truyền không hợp lệ.")
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(r.Relay))
	ip, ipErr := netip.ParseAddr(host)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || ipErr != nil || !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || portErr != nil || portNumber < 1 || portNumber > 65534 {
		return errors.New("Nhập địa chỉ relay dạng IPv4:cổng, ví dụ 192.168.1.20:19009.")
	}
	r.Relay = net.JoinHostPort(ip.String(), strconv.Itoa(portNumber))
	if r.Mode == "receive" {
		r.Code = strings.TrimSpace(r.Code)
		r.Password = strings.TrimSpace(r.Password)
		if r.Code == "" || r.Password == "" {
			return errors.New("Nhập mã nhận và mật khẩu relay từ máy gửi.")
		}
		return nil
	}
	r.File, err = filepath.Abs(strings.Trim(strings.TrimSpace(r.File), `"`))
	if err != nil {
		return err
	}
	info, err := os.Lstat(r.File)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("Chọn đường dẫn tới một tệp thường trên máy gửi.")
	}
	return nil
}

func (j *transferJob) transfer(req transferRequest, temp string) (transferResult, error) {
	switch req.Mode {
	case "local":
		return j.runLocal(req.Chunks, temp)
	case "send":
		return j.runSend(req)
	default:
		return j.runReceive(req)
	}
}

func (j *transferJob) runLocal(chunks uint32, temp string) (transferResult, error) {
	work, err := os.MkdirTemp(temp, "local-")
	if err != nil {
		return transferResult{}, err
	}
	defer os.RemoveAll(work)
	file := filepath.Join(work, "demo-20mb.bin")
	if err := writeSample(file); err != nil {
		return transferResult{}, err
	}
	out := filepath.Join(work, "received")
	if err := os.Mkdir(out, 0700); err != nil {
		return transferResult{}, err
	}
	password, code := credentials()
	address, stop, err := startRelay(j.ctx, "127.0.0.1", 0, password)
	if err != nil {
		return transferResult{}, err
	}
	defer stop()
	j.waiting(address, "", "")
	ctx, cancel := context.WithCancel(j.ctx)
	defer cancel()
	results := make(chan error, 2)
	go func() {
		results <- sendFile(ctx, file, address, password, code, chunks, "4M", j.observer())
	}()
	go func() {
		results <- receiveFiles(ctx, out, address, password, code, nil)
	}()
	var transferErr error
	for range 2 {
		if err := <-results; err != nil && transferErr == nil {
			transferErr = err
			cancel()
		}
	}
	if transferErr != nil {
		return transferResult{}, transferErr
	}
	j.verifying()
	return verifyLocal(j.ctx, file, filepath.Join(out, filepath.Base(file)))
}

func (j *transferJob) runSend(req transferRequest) (transferResult, error) {
	host, portText, _ := net.SplitHostPort(req.Relay)
	port, _ := strconv.Atoi(portText)
	password, code := credentials()
	address, stop, err := startRelay(j.ctx, host, port, password)
	if err != nil {
		return transferResult{}, err
	}
	defer stop()
	j.waiting(address, password, code)
	if err := sendFile(j.ctx, req.File, address, password, code, req.Chunks, "", j.observer()); err != nil {
		return transferResult{}, err
	}
	j.verifying()
	hash, err := hashPath(j.ctx, req.File)
	return transferResult{SourceHash: hash}, err
}

func (j *transferJob) runReceive(req transferRequest) (transferResult, error) {
	parent := strings.Trim(strings.TrimSpace(req.Out), `"`)
	if parent == "" {
		parent = "croc-received"
	}
	parent, err := filepath.Abs(parent)
	if err != nil {
		return transferResult{}, err
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return transferResult{}, err
	}
	out, err := os.MkdirTemp(parent, "croc-")
	if err != nil {
		return transferResult{}, err
	}
	result := transferResult{Output: out}
	j.waiting(req.Relay, "", "")
	if err := receiveFiles(j.ctx, out, req.Relay, req.Password, req.Code, j.observer()); err != nil {
		return result, err
	}
	j.verifying()
	j.mu.Lock()
	files := j.files
	j.mu.Unlock()
	if len(files) != 1 || files[0].Symlink != "" {
		return result, nil
	}
	root, err := os.OpenRoot(out)
	if err != nil {
		return result, err
	}
	defer root.Close()
	file, err := root.Open(filepath.Join(files[0].FolderRemote, files[0].Name))
	if err != nil {
		return result, err
	}
	defer file.Close()
	result.ReceivedHash, err = hashFile(j.ctx, file)
	return result, err
}

func sendFile(ctx context.Context, file, address, password, code string, chunks uint32, limit string, observer *croc.TransferObserver) error {
	files, folders, count, err := croc.GetFilesInfoContext(ctx, []string{file}, false, false, nil)
	if err != nil {
		return err
	}
	options := transferOptions(address, password, code, observer)
	options.IsSender = true
	options.Transport = croc.TransportRelay
	options.AgileChunks = chunks
	options.HashAlgorithm = "highway"
	options.ThrottleUpload = limit
	client, err := croc.NewCtx(ctx, options)
	if err != nil {
		return err
	}
	return client.Send(files, folders, count)
}

func receiveFiles(ctx context.Context, out, address, password, code string, observer *croc.TransferObserver) error {
	options := transferOptions(address, password, code, observer)
	options.IP = address
	options.OutDir = out
	client, err := croc.NewCtx(ctx, options)
	if err != nil {
		return err
	}
	return client.Receive()
}

func transferOptions(address, password, code string, observer *croc.TransferObserver) croc.Options {
	return croc.Options{
		RelayAddress: address, RelayPassword: password, SharedSecret: code,
		AgilePolicy: "both", Curve: "siec", DisableLocal: true, NoPrompt: true,
		DisableClipboard: true, NoUpdateCheck: true, NoCompress: true, Observer: observer,
	}
}

func credentials() (password, code string) {
	secret := make([]byte, 14)
	rand.Read(secret)
	return rand.Text(), fmt.Sprintf("%x-%x", secret[:2], secret[2:])
}

func startRelay(ctx context.Context, host string, port int, password string) (string, func(), error) {
	control, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return "", nil, err
	}
	dataPort := 0
	if port != 0 {
		dataPort = port + 1
	}
	data, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(dataPort)))
	if err != nil {
		control.Close()
		return "", nil, err
	}
	capabilities, err := tcp.NewRelayCapabilitySet(1)
	if err != nil {
		control.Close()
		data.Close()
		return "", nil, err
	}
	relayCtx, cancel := context.WithCancel(ctx)
	var done sync.WaitGroup
	done.Add(2)
	go func() {
		defer done.Done()
		_ = tcp.RunWithListener(data, password, tcp.WithCtx(relayCtx), tcp.WithFastAdmission(capabilities))
	}()
	go func() {
		defer done.Done()
		port := strconv.Itoa(data.Addr().(*net.TCPAddr).Port)
		_ = tcp.RunWithListener(control, password, tcp.WithCtx(relayCtx), tcp.WithBanner(port), tcp.WithFastAdmission(capabilities))
	}()
	return control.Addr().String(), func() {
		cancel()
		done.Wait()
	}, nil
}

func writeSample(path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, writeErr := io.CopyN(file, rand.Reader, sampleSize)
	return errors.Join(writeErr, file.Close())
}

func verifyLocal(ctx context.Context, source, destination string) (transferResult, error) {
	sourceHash, err := hashPath(ctx, source)
	if err != nil {
		return transferResult{}, err
	}
	receivedHash, err := hashPath(ctx, destination)
	if err != nil {
		return transferResult{SourceHash: sourceHash}, err
	}
	result := transferResult{SourceHash: sourceHash, ReceivedHash: receivedHash, Verified: sourceHash == receivedHash}
	if !result.Verified {
		return result, errors.New("SHA-256 của hai tệp không khớp.")
	}
	return result, nil
}

func hashPath(ctx context.Context, path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return hashFile(ctx, file)
}

func hashFile(ctx context.Context, file io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, cancelableReader{ctx, file}); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

type cancelableReader struct {
	ctx context.Context
	io.Reader
}

func (r cancelableReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
