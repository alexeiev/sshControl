package mcpruntime

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func registerTestSession(t *testing.T, profile, name string) *Session {
	t.Helper()
	session, err := Register(profile, name, "1.2.3", "build-teste", "commit-teste")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestRegistroELimiteDeLog(t *testing.T) {
	profile := t.TempDir()
	first := registerTestSession(t, profile, "editor")
	if err := first.MarkReady(); err != nil {
		t.Fatal(err)
	}
	second := registerTestSession(t, profile, "terminal")
	if _, err := fmt.Fprintln(second, "início"); err != nil {
		t.Fatal(err)
	}

	const lines = 20
	var writers sync.WaitGroup
	for i := range lines {
		writers.Go(func() {
			if _, err := fmt.Fprintf(second, "linha %d\n", i); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()
	if _, err := second.Write(bytes.Repeat([]byte{'x'}, maxLogBytes)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(second, "descartado"); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	sessions, err := List(profile)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessões: %+v, %v", sessions, err)
	}
	recent, earlier := sessions[0], sessions[1]
	if recent.Instance != "terminal" || recent.Active || recent.Ready || recent.PID != os.Getpid() ||
		recent.Version != "1.2.3" || recent.Build != "build-teste" || recent.Commit != "commit-teste" || recent.Executable == "" {
		t.Fatalf("registro encerrado: %+v", recent)
	}
	if earlier.Instance != "editor" || !earlier.Active || !earlier.Ready || recent.LogPath == earlier.LogPath {
		t.Fatalf("registro ativo: %+v", earlier)
	}
	realProfile, err := filepath.EvalSymlinks(profile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(recent.LogPath, filepath.Join(realProfile, "logs", "mcp")+string(filepath.Separator)) {
		t.Fatalf("log fora do diretório do perfil: %s", recent.LogPath)
	}
	for _, path := range []string{recent.LogPath, earlier.LogPath, filepath.Dir(recent.LogPath), filepath.Join(profile, "logs", "mcp"), filepath.Join(profile, "logs")} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("permissões de %s: %v, %v", path, info, err)
		}
	}
	log, err := recent.OpenLog()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = log.Close() }()
	data, err := io.ReadAll(log)
	if err != nil || len(data) != maxLogBytes || !bytes.HasPrefix(data, []byte("início\n")) ||
		!bytes.HasSuffix(data, []byte(logLimitNote)) || bytes.Contains(data, []byte("descartado")) {
		t.Fatalf("log inválido: %d bytes, %v", len(data), err)
	}
	for i := range lines {
		if bytes.Count(data, []byte(fmt.Sprintf("linha %d\n", i))) != 1 {
			t.Fatalf("linha %d foi sobreposta ou duplicada", i)
		}
	}
}

func TestStopAguardaSessaoDoPerfilSemAfetarOutra(t *testing.T) {
	profile, otherProfile := t.TempDir(), t.TempDir()
	first := registerTestSession(t, profile, "editor")
	other := registerTestSession(t, otherProfile, "terminal")
	// Ambos são registrados com o PID deste processo, mas isolados pelo perfil.
	serveCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	otherCtx, cancelOther := context.WithCancel(t.Context())
	defer cancelOther()
	go first.WatchStop(serveCtx, cancel)
	go other.WatchStop(otherCtx, cancelOther)

	ctx, done := context.WithTimeout(t.Context(), 5*time.Second)
	defer done()
	type outcome struct {
		info Info
		err  error
	}
	stopped := make(chan outcome, 1)
	go func() {
		info, err := Stop(ctx, profile, os.Getpid())
		stopped <- outcome{info: info, err: err}
	}()
	select {
	case <-serveCtx.Done():
	case <-ctx.Done():
		t.Fatal("marcador de parada não foi recebido")
	}
	select {
	case result := <-stopped:
		t.Fatalf("Stop retornou antes de liberar a trava: %+v", result)
	default:
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-stopped:
		if result.err != nil || result.info.Active || result.info.Instance != "editor" {
			t.Fatalf("encerramento inesperado: %+v", result)
		}
	case <-ctx.Done():
		t.Fatal("rotina Stop não retornou")
	}
	others, err := List(otherProfile)
	if err != nil || len(others) != 1 || !others[0].Active || otherCtx.Err() != nil {
		t.Fatalf("parada afetou outro perfil: %+v, %v", others, err)
	}
	if _, err := Stop(ctx, profile, os.Getpid()); err == nil {
		t.Fatal("sessão encerrada foi selecionada")
	}
}

func TestStopRecusaPIDInexistenteOuAmbiguo(t *testing.T) {
	profile := t.TempDir()
	for _, name := range []string{"editor", "terminal"} {
		registerTestSession(t, profile, name)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := Stop(ctx, profile, os.Getpid()); err == nil || !strings.Contains(err.Error(), "mais de uma sessão") {
		t.Fatalf("esperava erro de PID ambíguo: %v", err)
	}
	if _, err := Stop(ctx, profile, os.Getpid()+1); err == nil {
		t.Fatal("PID ausente do registro foi aceito")
	}
}

func TestRecusaArmazenamentoPublicoOuLinks(t *testing.T) {
	t.Run("perfil ausente", func(t *testing.T) {
		profile := filepath.Join(t.TempDir(), "ausente")
		if _, err := Register(profile, "", "", "", ""); err == nil {
			t.Fatal("criou perfil ausente")
		}
		if sessions, err := List(profile); err != nil || len(sessions) != 0 {
			t.Fatalf("perfil ausente: %+v, %v", sessions, err)
		}
	})
	t.Run("logs público", func(t *testing.T) {
		profile := t.TempDir()
		path := filepath.Join(profile, "logs")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := Register(profile, "", "", "", ""); err == nil {
			t.Fatal("aceitou diretório de logs público")
		}
	})
	t.Run("mcp com symlink interno", func(t *testing.T) {
		profile := t.TempDir()
		logs := filepath.Join(profile, "logs")
		if err := os.MkdirAll(filepath.Join(logs, "tunnels"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("tunnels", filepath.Join(logs, "mcp")); err != nil {
			t.Fatal(err)
		}
		if _, err := Register(profile, "", "", "", ""); err == nil {
			t.Fatal("aceitou symlink para o diretório de estado")
		}
	})
	for _, test := range []struct {
		name string
		link func(string, string) error
	}{{"symlink", os.Symlink}, {"hard link", os.Link}} {
		t.Run("log substituído por "+test.name, func(t *testing.T) {
			profile := t.TempDir()
			session := registerTestSession(t, profile, "")
			sessions, err := List(profile)
			if err != nil || len(sessions) != 1 {
				t.Fatalf("sessões: %+v, %v", sessions, err)
			}
			if err := session.Close(); err != nil {
				t.Fatal(err)
			}
			path := sessions[0].LogPath
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := test.link(path+".old", path); err != nil {
				t.Fatal(err)
			}
			if file, err := sessions[0].OpenLog(); err == nil {
				_ = file.Close()
				t.Fatal("abriu o log substituído por link")
			}
		})
	}
}
