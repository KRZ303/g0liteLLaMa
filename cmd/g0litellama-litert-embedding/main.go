package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"g0litellama/internal/litertembedding"
)

var version = "dev"

func main() {
	host := flag.String("host", "127.0.0.1", "loopback HTTP host")
	port := flag.Int("port", 9483, "HTTP port")
	enginePath := flag.String("engine", "", "absolute path to litert-embedding-engine")
	modelPath := flag.String("model", "", "absolute path to a compatible LiteRT-LM embedding bundle")
	modelID := flag.String("model-id", "embedding", "fixed OpenAI model identifier")
	backend := flag.String("backend", "cpu", "LiteRT backend: cpu, gpu, or npu")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if err := run(*host, *port, *enginePath, *modelPath, *modelID, *backend); err != nil {
		log.Fatal(err)
	}
}

func run(host string, port int, enginePath, modelPath, modelID, backend string) error {
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("embedding bridge host must be a loopback IP")
	}
	if port < 1 || port > 65535 {
		return errors.New("embedding bridge port must be between 1 and 65535")
	}
	if !filepath.IsAbs(enginePath) || !filepath.IsAbs(modelPath) {
		return errors.New("embedding engine and model paths must be absolute")
	}
	if modelID == "" {
		return errors.New("embedding model id is required")
	}
	if backend != "cpu" && backend != "gpu" && backend != "npu" {
		return fmt.Errorf("unsupported LiteRT embedding backend %q", backend)
	}
	startup, cancelStartup := context.WithTimeout(context.Background(), 2*time.Minute)
	engine, err := litertembedding.Start(startup, []string{enginePath, "--model_path=" + modelPath, "--backend=" + backend})
	cancelStartup()
	if err != nil {
		return err
	}
	defer engine.Close()

	server := &http.Server{
		Addr:              net.JoinHostPort(host, strconv.Itoa(port)),
		Handler:           litertembedding.NewHandler(engine, modelID),
		ReadHeaderTimeout: 5 * time.Second,
	}
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case <-stopping.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
