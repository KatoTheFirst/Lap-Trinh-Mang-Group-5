package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed ui/*
var assets embed.FS

type dashboard struct {
	ctx     context.Context
	temp    string
	mux     *http.ServeMux
	mu      sync.Mutex
	current *transferJob
}

func main() {
	port := flag.Int("port", 0, "local dashboard port (0 chooses a free port)")
	noBrowser := flag.Bool("no-browser", false, "print the URL without opening a browser")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, *port, *noBrowser); err != nil {
		log.Fatal(err)
	}
}

func serve(ctx context.Context, port int, noBrowser bool) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer listener.Close()
	temp, err := os.MkdirTemp("", "croc-agile-demo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	d := &dashboard{ctx: ctx, temp: temp, mux: http.NewServeMux()}
	static, err := fs.Sub(assets, "ui")
	if err != nil {
		return err
	}
	d.mux.Handle("GET /", http.FileServer(http.FS(static)))
	d.mux.HandleFunc("GET /api/state", d.state)
	d.mux.HandleFunc("GET /api/addresses", addresses)
	d.mux.HandleFunc("POST /api/start", d.start)
	d.mux.HandleFunc("POST /api/stop", d.stop)

	host := listener.Addr().String()
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != host {
				http.Error(w, "Invalid host", http.StatusForbidden)
				return
			}
			if r.Method == http.MethodPost && r.Header.Get("X-Croc-Demo") != "1" {
				http.Error(w, "Invalid request", http.StatusForbidden)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			d.mux.ServeHTTP(w, r)
		}),
	}
	url := "http://" + host
	fmt.Printf("Croc Crypto-Agile Demo: %s\n", url)
	if !noBrowser {
		openBrowser(url)
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.Serve(listener)
	if ctx.Err() != nil {
		d.mu.Lock()
		job := d.current
		d.mu.Unlock()
		if job != nil {
			select {
			case <-job.done:
			case <-time.After(3 * time.Second):
			}
		}
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func openBrowser(url string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		command = exec.Command("open", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	go func() { _ = command.Run() }()
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func report(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func (d *dashboard) state(w http.ResponseWriter, _ *http.Request) {
	d.mu.Lock()
	job := d.current
	d.mu.Unlock()
	if job == nil {
		respond(w, http.StatusOK, transferState{Status: "idle"})
		return
	}
	respond(w, http.StatusOK, job.snapshot())
}

func (d *dashboard) start(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request transferRequest
	if err := decoder.Decode(&request); err != nil {
		report(w, http.StatusBadRequest, "Thông tin demo không hợp lệ.")
		return
	}
	if err := request.validate(); err != nil {
		report(w, http.StatusBadRequest, err.Error())
		return
	}
	d.mu.Lock()
	if d.current != nil && d.current.running() {
		d.mu.Unlock()
		report(w, http.StatusConflict, "Đang có phiên truyền. Hãy dừng phiên đó trước.")
		return
	}
	job := newTransferJob(d.ctx, request.Mode)
	d.current = job
	d.mu.Unlock()
	go job.run(request, d.temp)
	respond(w, http.StatusAccepted, job.snapshot())
}

func (d *dashboard) stop(w http.ResponseWriter, _ *http.Request) {
	d.mu.Lock()
	job := d.current
	d.mu.Unlock()
	if job != nil {
		job.cancel()
	}
	w.WriteHeader(http.StatusNoContent)
}

func addresses(w http.ResponseWriter, _ *http.Request) {
	type entry struct {
		Address string `json:"address"`
		Adapter string `json:"adapter"`
	}
	list := []entry{}
	interfaces, _ := net.Interfaces()
	for _, adapter := range interfaces {
		if adapter.Flags&net.FlagUp == 0 {
			continue
		}
		assigned, _ := adapter.Addrs()
		for _, addr := range assigned {
			ip, err := netip.ParseAddr(strings.Split(addr.String(), "/")[0])
			if err == nil && ip.Is4() {
				list = append(list, entry{net.JoinHostPort(ip.String(), "19009"), adapter.Name})
			}
		}
	}
	respond(w, http.StatusOK, list)
}
