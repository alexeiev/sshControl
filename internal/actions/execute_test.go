package actions

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestExecuteOrdenaResultadosParciais(t *testing.T) {
	plan := ExecutionPlan{
		ActionID: "linux.health",
		Targets: []Destination{
			{Endpoint: Endpoint{Name: "a"}},
			{Endpoint: Endpoint{Name: "b"}},
			{Endpoint: Endpoint{Name: "c"}},
		},
	}
	run := func(_ context.Context, target Destination, _ []string, out, stderr io.Writer) (*int, error) {
		switch target.Name {
		case "a":
			_, _ = io.WriteString(out, "saída\tcom\ntexto\x00")
			_, _ = io.WriteString(stderr, "stderr\x1b")
			return new(0), nil
		case "b":
			return new(2), nil
		default:
			return nil, errors.New("falhou\x07")
		}
	}
	got := Execute(t.Context(), plan, run)
	if got.ActionID != plan.ActionID || got.Status != "partial" || len(got.Results) != 3 {
		t.Fatalf("resultado inesperado: %+v", got)
	}
	first, second, third := got.Results[0], got.Results[1], got.Results[2]
	if first.Target != "a" || first.Status != "ok" || first.Stdout != "saída\tcom\ntexto" || first.Stderr != "stderr" {
		t.Errorf("primeiro alvo: %+v", first)
	}
	if second.Target != "b" || second.Status != "command_error" || second.ExitCode == nil || *second.ExitCode != 2 {
		t.Errorf("segundo alvo: %+v", second)
	}
	if third.Target != "c" || third.Status != "ssh_error" || third.Error != "falhou" {
		t.Errorf("terceiro alvo: %+v", third)
	}
}

func TestExecuteCancelaRunner(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{})
	run := func(ctx context.Context, _ Destination, _ []string, _, _ io.Writer) (*int, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done := make(chan Result, 1)
	go func() { done <- Execute(ctx, ExecutionPlan{Targets: []Destination{{}}}, run) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner não iniciou")
	}
	cancel()
	select {
	case result := <-done:
		if result.Status != "error" || result.Results[0].Status != "cancelled" {
			t.Fatalf("cancelamento: %+v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runner não foi cancelado")
	}
}

func TestExecutePrazoNaFilaEntreChamadas(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started := make(chan struct{}, maxParallelSSH)
	run := func(ctx context.Context, _ Destination, _ []string, _, _ io.Writer) (*int, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done := make(chan Result, 1)
	go func() {
		done <- Execute(ctx, ExecutionPlan{Targets: make([]Destination, maxParallelSSH)}, run)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("execução pendente após cancelamento")
		}
	})
	for range maxParallelSSH {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("slot SSH não foi ocupado")
		}
	}

	unexpected := make(chan struct{}, 1)
	result := Execute(t.Context(), ExecutionPlan{Targets: []Destination{{}}, Timeout: 20 * time.Millisecond},
		func(context.Context, Destination, []string, io.Writer, io.Writer) (*int, error) {
			unexpected <- struct{}{}
			return new(0), nil
		})
	if len(unexpected) != 0 || result.Status != "error" || result.Results[0].Status != "timeout" {
		t.Fatalf("prazo em fila: %+v, chamadas: %d", result, len(unexpected))
	}
}

func TestExecuteLimitesIndependentesDosFluxos(t *testing.T) {
	for _, test := range []struct {
		name      string
		stdoutLen int
		stderrLen int
		want      string
	}{
		{name: "limite exato", stdoutLen: maxOutputBytes, stderrLen: maxOutputBytes, want: "ok"},
		{name: "excesso de stdout", stdoutLen: maxOutputBytes + 1, stderrLen: 16, want: "output_limit"},
		{name: "excesso de stderr", stdoutLen: 16, stderrLen: maxOutputBytes + 1, want: "output_limit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := func(ctx context.Context, _ Destination, _ []string, stdout, stderr io.Writer) (*int, error) {
				_, stdoutErr := io.WriteString(stdout, strings.Repeat("x", test.stdoutLen))
				_, stderrErr := io.WriteString(stderr, strings.Repeat("y", test.stderrLen))
				if err := errors.Join(stdoutErr, stderrErr); err != nil {
					if !errors.Is(ctx.Err(), context.Canceled) {
						t.Error("excesso não cancelou o runner")
					}
					return nil, err
				}
				return new(0), nil
			}
			result := Execute(t.Context(), ExecutionPlan{Targets: []Destination{{}}}, run)
			host := result.Results[0]
			if host.Status != test.want || len(host.Stdout) != min(test.stdoutLen, maxOutputBytes) ||
				len(host.Stderr) != min(test.stderrLen, maxOutputBytes) {
				t.Fatalf("limite: status %s, stdout %d bytes, stderr %d bytes", host.Status, len(host.Stdout), len(host.Stderr))
			}
		})
	}
}

func TestExecuteRejeitaExcessoDeAlvos(t *testing.T) {
	result := Execute(t.Context(), ExecutionPlan{Targets: make([]Destination, maxTargets+1)},
		func(context.Context, Destination, []string, io.Writer, io.Writer) (*int, error) {
			t.Error("runner chamado com plano acima do limite")
			return nil, nil
		})
	if result.Status != "error" || len(result.Results) != 0 || result.Error == "" {
		t.Fatalf("plano deveria ser rejeitado: %+v", result)
	}
}
