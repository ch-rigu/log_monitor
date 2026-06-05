package sshconn

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/aur1/log_monitor/internal/config"
	"golang.org/x/crypto/ssh"
)

// Pool keeps one *ssh.Client per server name so multiple tails on the same
// host share a single TCP connection.
type Pool struct {
	auth    *AuthBuilder
	servers map[string]config.Server

	mu      sync.Mutex
	clients map[string]*ssh.Client
}

func NewPool(servers map[string]config.Server, auth *AuthBuilder) *Pool {
	return &Pool{
		auth:    auth,
		servers: servers,
		clients: map[string]*ssh.Client{},
	}
}

func (p *Pool) client(name string) (*ssh.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.clients[name]; ok {
		return c, nil
	}
	s, ok := p.servers[name]
	if !ok {
		return nil, fmt.Errorf("unknown server %s", name)
	}
	methods, err := p.auth.Methods(s.Key)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{
		User:            s.User,
		Auth:            methods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(s.Host, fmt.Sprintf("%d", s.Port))
	cli, err := ssh.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	p.clients[name] = cli
	return cli, nil
}

func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.clients {
		_ = c.Close()
	}
	p.clients = map[string]*ssh.Client{}
}

// Line is one line of tail output (or a status/error line).
type Line struct {
	LogIndex int
	Text     string
	Err      bool
}

// Tail opens `tail -F -n 200 <path>` on the server and pushes each line into
// out. It keeps reconnecting if the session drops, until ctx is cancelled.
func (p *Pool) Tail(ctx context.Context, logIndex int, l config.Log, out chan<- Line) {
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := p.tailOnce(ctx, logIndex, l, out)
		if ctx.Err() != nil {
			return
		}
		select {
		case out <- Line{LogIndex: logIndex, Text: fmt.Sprintf("[disconnected: %v; reconnecting in %s]", err, backoff), Err: true}:
		case <-ctx.Done():
			return
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (p *Pool) tailOnce(ctx context.Context, logIndex int, l config.Log, out chan<- Line) error {
	cli, err := p.client(l.Server)
	if err != nil {
		return err
	}
	sess, err := cli.NewSession()
	if err != nil {
		// Connection probably dead — drop it so the next call redials.
		p.mu.Lock()
		if c, ok := p.clients[l.Server]; ok && c == cli {
			delete(p.clients, l.Server)
			_ = c.Close()
		}
		p.mu.Unlock()
		return err
	}
	defer sess.Close()

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return err
	}

	cmd := fmt.Sprintf("tail -F -n 200 %s", shellQuote(l.Path))
	if err := sess.Start(cmd); err != nil {
		return err
	}

	go func() {
		<-ctx.Done()
		_ = sess.Signal(ssh.SIGTERM)
		_ = sess.Close()
	}()

	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			select {
			case out <- Line{LogIndex: logIndex, Text: sc.Text(), Err: true}:
			case <-ctx.Done():
				return
			}
		}
	}()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		select {
		case out <- Line{LogIndex: logIndex, Text: sc.Text()}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return sess.Wait()
}

func shellQuote(s string) string {
	// Single-quote the path; escape embedded single quotes.
	out := []byte{'\''}
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			out = append(out, '\'', '\\', '\'', '\'')
		} else {
			out = append(out, s[i])
		}
	}
	out = append(out, '\'')
	return string(out)
}
