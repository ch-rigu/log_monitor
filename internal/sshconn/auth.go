package sshconn

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type AuthBuilder struct {
	mu         sync.Mutex
	cached     map[string][]ssh.AuthMethod
	agentConn  agent.ExtendedAgent
	triedAgent bool
}

func NewAuthBuilder() *AuthBuilder {
	return &AuthBuilder{cached: map[string][]ssh.AuthMethod{}}
}

func (a *AuthBuilder) dialAgent() agent.ExtendedAgent {
	if a.triedAgent {
		return a.agentConn
	}
	a.triedAgent = true
	sock := os.Getenv("SSH_AUTH_SOCK")
	if sock == "" {
		return nil
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return nil
	}
	a.agentConn = agent.NewClient(conn)
	return a.agentConn
}

// PreloadKey ensures keyPath is loaded into the ssh-agent.
// If the key is already there, ssh-add exits immediately without prompting.
// If not, ssh-add prompts for the passphrase via the terminal.
// Must be called BEFORE starting the TUI (needs a real stdin/stderr).
func (a *AuthBuilder) PreloadKey(keyPath string) error {
	ag := a.dialAgent()
	if ag != nil && agentHasKey(ag, keyPath) {
		return nil
	}

	if os.Getenv("SSH_AUTH_SOCK") != "" {
		// Delegate passphrase prompting to ssh-add — handles all key formats
		// and terminal interactions correctly.
		cmd := exec.Command("ssh-add", keyPath)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("ssh-add %s: %w", keyPath, err)
		}
		// Reset so dialAgent re-checks the now-populated agent.
		a.triedAgent = false
		a.agentConn = nil
		return nil
	}

	// No agent — fall back to in-memory signer.
	return a.loadKeyInMemory(keyPath)
}

func (a *AuthBuilder) loadKeyInMemory(keyPath string) error {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return fmt.Errorf("read key %s: %w", keyPath, err)
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err == nil {
		a.mu.Lock()
		a.cached[keyPath] = []ssh.AuthMethod{ssh.PublicKeys(signer)}
		a.mu.Unlock()
		return nil
	}
	// Encrypted key without agent: prompt manually.
	for attempt := 0; attempt < 3; attempt++ {
		fmt.Fprintf(os.Stderr, "Enter passphrase for %s: ", keyPath)
		var pass string
		if _, err := fmt.Fscanln(os.Stdin, &pass); err != nil {
			return fmt.Errorf("read passphrase: %w", err)
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(pass))
		if err == nil {
			a.mu.Lock()
			a.cached[keyPath] = []ssh.AuthMethod{ssh.PublicKeys(signer)}
			a.mu.Unlock()
			return nil
		}
		fmt.Fprintln(os.Stderr, "wrong passphrase, try again")
	}
	return fmt.Errorf("could not decrypt %s after 3 attempts", keyPath)
}

// Methods returns the ssh.AuthMethod list for keyPath.
// Always tries the agent first (signers resolved at connection time),
// then falls back to any in-memory signer loaded by loadKeyInMemory.
func (a *AuthBuilder) Methods(keyPath string) ([]ssh.AuthMethod, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var methods []ssh.AuthMethod
	if ag := a.dialAgent(); ag != nil {
		methods = append(methods, ssh.PublicKeysCallback(ag.Signers))
	}
	if m, ok := a.cached[keyPath]; ok {
		methods = append(methods, m...)
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("no auth method available for %s", keyPath)
	}
	return methods, nil
}

// agentHasKey checks whether any key loaded in the agent corresponds to
// keyPath, by matching against the comment or the base filename of the key.
func agentHasKey(ag agent.ExtendedAgent, keyPath string) bool {
	keys, err := ag.List()
	if err != nil || len(keys) == 0 {
		return false
	}
	base := strings.TrimSuffix(filepath.Base(keyPath), filepath.Ext(keyPath))
	for _, k := range keys {
		if strings.Contains(k.Comment, base) || strings.Contains(k.Comment, keyPath) {
			return true
		}
	}
	return false
}
