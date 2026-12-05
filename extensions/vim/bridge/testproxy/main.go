// Command testproxy supplies controlled transport behavior to the Vim tests.
// It is built by the test harness and excluded from distributions.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	pb "github.com/MontFerret/ferretd/gen/ferretd/daemon/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type proxy struct {
	pb.UnimplementedDaemonServiceServer
	client pb.DaemonServiceClient
	stop   context.CancelFunc
	fault  atomic.Bool
	legacy bool
	gate   string
}

func (p *proxy) GetInfo(ctx context.Context, request *pb.GetInfoRequest) (*pb.GetInfoResponse, error) {
	result, err := p.client.GetInfo(forward(ctx), request)
	if err == nil && p.legacy && result.ServerInfo != nil && result.ServerInfo.ApiVersion != nil {
		result.ServerInfo.ApiVersion.Minor = 3
	}
	return result, err
}

func (p *proxy) ListRuntimes(ctx context.Context, request *pb.ListRuntimesRequest) (*pb.ListRuntimesResponse, error) {
	if p.gate != "" {
		for {
			if _, err := os.Stat(p.gate); os.IsNotExist(err) {
				break
			} else if err != nil {
				return nil, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	if p.fault.Swap(false) {
		return nil, status.Error(codes.Unavailable, "injected one-time catalog transport failure")
	}
	return p.client.ListRuntimes(forward(ctx), request)
}

func (p *proxy) Shutdown(ctx context.Context, request *pb.ShutdownRequest) (*pb.ShutdownResponse, error) {
	result, err := p.client.Shutdown(forward(ctx), request)
	if err == nil {
		p.stop()
	}
	return result, err
}

func forward(ctx context.Context) context.Context {
	md, _ := metadata.FromIncomingContext(ctx)
	return metadata.NewOutgoingContext(ctx, md)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	if dir := os.Getenv("EDITORIUM_VIM_HELD_PAGE"); len(os.Args) == 1 && dir != "" {
		err = holdDebugReply(dir)
	} else if len(os.Args) == 2 && os.Args[1] == "block-vim" {
		// Called through Vim's synchronous system() while the peer has replies ready.
		err = os.WriteFile("editor-blocked", nil, 0o600)
		if err == nil {
			time.Sleep(8500 * time.Millisecond)
		}
	} else if len(os.Args) == 2 && os.Args[1] == "lsp" {
		err = languageFixture(os.Stdin, os.Stdout)
	} else {
		err = serve(ctx)
		if err == nil && filepath.Base(os.Args[len(os.Args)-1]) == "retire-warning.json" {
			err = errors.New("fixture could not release previous Wire runtime")
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type ready struct {
	Event    string `json:"event"`
	Endpoint string `json:"endpoint"`
	Version  string `json:"version"`
}

func serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	executable := os.Getenv("EDITORIUM_VIM_PROXY_DAEMON")
	if executable == "" {
		return errors.New("the conformance proxy requires the pinned ferretd")
	}
	cmd := exec.Command(executable, os.Args[1:]...)
	pipe, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = pipe.Close()
		return err
	}
	process := make(chan error, 1)
	readiness := make(chan ready, 1)
	go func() {
		reader := bufio.NewReader(pipe)
		for {
			line, err := reader.ReadBytes('\n')
			if len(line) > 0 {
				var record ready
				if json.Unmarshal(line, &record) == nil && record.Event == "ferretd.ready" {
					readiness <- record
				} else {
					_, _ = os.Stderr.Write(line)
				}
			}
			if err != nil {
				break
			}
		}
		process <- cmd.Wait()
		close(process)
	}()
	defer func() {
		select {
		case <-process:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-process
		}
	}()

	var event ready
	select {
	case event = <-readiness:
	case err := <-process:
		return errors.Join(errors.New("real ferretd exited before catalog proxy startup"), err)
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
		return errors.New("catalog proxy timed out waiting for real ferretd")
	}
	conn, err := grpc.NewClient(strings.TrimPrefix(event.Endpoint, "tcp://"), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pb.NewDaemonServiceClient(conn)
	defer func() {
		ctx, done := context.WithTimeout(context.Background(), time.Second)
		defer done()
		if token := os.Getenv("EDITORIUM_VIM_OWNED_TOKEN"); token != "" {
			ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
		}
		_, _ = client.Shutdown(ctx, &pb.ShutdownRequest{})
	}()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	server := grpc.NewServer()
	defer server.Stop()
	handler := &proxy{client: client, stop: cancel}
	for _, arg := range os.Args[1:] {
		switch filepath.Base(arg) {
		case "replacement.json":
			handler.fault.Store(true)
		case "legacy.json":
			handler.legacy = true
		case "held-discovery.json":
			handler.gate = arg + ".hold"
		}
	}
	pb.RegisterDaemonServiceServer(server, handler)
	event.Endpoint = "tcp://" + listener.Addr().String()
	if err := json.NewEncoder(os.Stderr).Encode(event); err != nil {
		return err
	}
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		return err
	case <-process:
		server.GracefulStop()
		return <-result
	case <-ctx.Done():
		server.GracefulStop()
		return <-result
	}
}
