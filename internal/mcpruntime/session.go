package mcpruntime

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	pollInterval = 100 * time.Millisecond
	maxLogBytes  = 1024 * 1024
	logLimitNote = "\n[limite do log MCP atingido]\n"
)

// Session mantém a trava de atividade até o servidor encerrar.
type Session struct {
	dir  *os.Root
	lock *os.File
	log  *os.File
	done chan struct{}

	mu        sync.Mutex
	logSize   int
	logCapped bool
	closed    bool
}

// Register cria o registro privado de uma nova sessão no perfil existente.
func Register(profileDir, instance, version, build, commit string) (*Session, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	runtime, err := openRuntime(profileDir, true)
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir estado MCP: %w", err)
	}
	defer func() { _ = runtime.Close() }()

	name := sessionPrefix + rand.Text()
	if err := runtime.Mkdir(name, 0700); err != nil {
		return nil, err
	}
	session, err := register(runtime, name, Info{
		Instance: instance, Version: version, Build: build, Commit: commit,
		Executable: executable, PID: os.Getpid(), Started: time.Now().UTC(),
	})
	if err != nil {
		_ = runtime.RemoveAll(name)
		return nil, err
	}
	return session, nil
}

func register(runtime *os.Root, name string, info Info) (_ *Session, registrationErr error) {
	dir, err := openPrivateRoot(runtime, name)
	if err != nil {
		return nil, err
	}
	session := &Session{dir: dir, done: make(chan struct{})}
	defer func() {
		if registrationErr != nil {
			_ = session.Close()
		}
	}()
	session.lock, err = openPrivateFile(dir, lockFile, os.O_RDWR|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return nil, err
	}
	if err := flock(session.lock, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, err
	}
	session.log, err = openPrivateFile(dir, logFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return nil, err
	}
	if err := publishRecord(dir, info); err != nil {
		return nil, err
	}
	return session, nil
}

// MarkReady registra a conclusão da negociação MCP.
func (s *Session) MarkReady() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return os.ErrClosed
	}
	return writeMarker(s.dir, readyFile)
}

// Write grava diagnósticos já formatados e saneados pelo chamador.
func (s *Session) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.closed:
		return 0, os.ErrClosed
	case s.logCapped:
		return len(data), nil
	}
	available := maxLogBytes - len(logLimitNote) - s.logSize
	if len(data) <= available {
		n, err := s.log.Write(data)
		s.logSize += n
		return n, err
	}
	n, err := s.log.Write(data[:available])
	s.logSize += n
	if err != nil {
		return n, err
	}
	markerBytes, err := s.log.WriteString(logLimitNote)
	s.logSize += markerBytes
	s.logCapped = true
	if err != nil {
		return n, err
	}
	return len(data), nil
}

// WatchStop cancela o servidor quando o marcador de sua sessão aparece.
func (s *Session) WatchStop(ctx context.Context, cancel context.CancelFunc) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if requested, _ := presentMarker(s.dir, stopFile); requested {
			cancel()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			return
		case <-ticker.C:
		}
	}
}

// Close libera a trava de atividade, preservando o registro e o log.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	close(s.done)
	var logErr, lockErr error
	if s.log != nil {
		logErr = s.log.Close()
	}
	if s.lock != nil {
		lockErr = s.lock.Close()
	}
	return errors.Join(logErr, lockErr, s.dir.Close())
}
