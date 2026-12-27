package actions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"
)

const (
	maxTargets              = 20
	maxParallelSSH          = 4
	maxOutputBytes          = 64 * 1024
	defaultExecutionTimeout = 30 * time.Second
	maxExecutionTimeout     = 120 * time.Second
)

var sshSlots = make(chan struct{}, maxParallelSSH)
var errOutputLimit = errors.New("limite de 64 KiB por fluxo excedido")

type Endpoint struct {
	Name string   `json:"name"`
	Host string   `json:"host"`
	User string   `json:"user"`
	Port int      `json:"port"`
	Keys []string `json:"-"`
}

type Destination struct {
	Endpoint
	Jump *Endpoint `json:"jump,omitempty"`
}

type ExecutionPlan struct {
	ActionID   string
	Targets    []Destination
	Args       []string
	Parameters map[string]int
	Output     OutputSpec
	Timeout    time.Duration
}

// SSHRunner encerra o trabalho quando o contexto termina. O código de saída
// representa um processo remoto concluído. Os fluxos são gravados antes de retornar.
type SSHRunner func(context.Context, Destination, []string, io.Writer, io.Writer) (*int, error)

type Result struct {
	ActionID string       `json:"action_id"`
	Status   string       `json:"status"`
	Results  []HostResult `json:"results"`
	Error    string       `json:"error,omitempty"`
}

type HostResult struct {
	Target     string           `json:"target"`
	Status     string           `json:"status"`
	Error      string           `json:"error,omitempty"`
	Stdout     string           `json:"stdout,omitempty"`
	Stderr     string           `json:"stderr,omitempty"`
	DurationMS int64            `json:"duration_ms"`
	ExitCode   *int             `json:"exit_code,omitempty"`
	Rows       []map[string]any `json:"rows,omitempty"`
	Warnings   []string         `json:"warnings,omitempty"`
}

// Execute executa o plano com um prazo compartilhado, inclusive na fila por SSH.
func Execute(ctx context.Context, plan ExecutionPlan, run SSHRunner) Result {
	switch {
	case len(plan.Targets) == 0:
		return rejectedResult(plan.ActionID, "o plano não contém alvos")
	case len(plan.Targets) > maxTargets:
		return rejectedResult(plan.ActionID, fmt.Sprintf("o plano excede o limite de %d alvos", maxTargets))
	case run == nil:
		return rejectedResult(plan.ActionID, "executor SSH indisponível")
	case plan.Timeout < 0 || plan.Timeout > maxExecutionTimeout:
		return rejectedResult(plan.ActionID, "prazo da action inválido")
	}
	timeout := plan.Timeout
	if timeout == 0 {
		timeout = defaultExecutionTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	results := make([]HostResult, len(plan.Targets))
	var pending sync.WaitGroup
	for i, target := range plan.Targets {
		pending.Go(func() {
			results[i] = executeTarget(ctx, target, plan, run)
		})
	}
	pending.Wait()
	return collectResults(plan.ActionID, results)
}

func executeTarget(ctx context.Context, target Destination, plan ExecutionPlan, run SSHRunner) (result HostResult) {
	start := time.Now()
	result.Target = sanitizeOutput(target.Name)
	defer func() { result.DurationMS = time.Since(start).Milliseconds() }()

	select {
	case <-ctx.Done():
		setContextError(&result, ctx.Err())
		return result
	case sshSlots <- struct{}{}:
		defer func() { <-sshSlots }()
	}

	// Tanto o slot quanto o cancelamento podem estar disponíveis no select.
	if err := ctx.Err(); err != nil {
		setContextError(&result, err)
		return result
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	stdout := limitedOutput{cancel: cancel}
	stderr := limitedOutput{cancel: cancel}
	exitCode, err := run(runCtx, target, plan.Args, &stdout, &stderr)
	result.ExitCode = exitCode
	result.Stderr = sanitizeOutput(stderr.buffer.String())
	if plan.Output.Format != "table" {
		result.Stdout = sanitizeOutput(stdout.buffer.String())
	}
	switch {
	case stdout.exceeded || stderr.exceeded:
		result.Status, result.Error = "output_limit", errOutputLimit.Error()
	case ctx.Err() != nil:
		setContextError(&result, ctx.Err())
	case exitCode != nil && *exitCode != 0:
		result.Status, result.Error = "command_error", fmt.Sprintf("comando encerrou com código %d", *exitCode)
	case err != nil:
		result.Status, result.Error = "ssh_error", sanitizeOutput(err.Error())
	case exitCode == nil:
		result.Status, result.Error = "ssh_error", "o servidor não devolveu o código de saída"
	default:
		interpretOutput(&result, plan.Output, plan.Parameters, stdout.buffer.String())
	}
	return result
}

func setContextError(result *HostResult, err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		result.Status, result.Error = "timeout", "prazo da action excedido"
	} else {
		result.Status, result.Error = "cancelled", "execução cancelada"
	}
}

func rejectedResult(actionID, message string) Result {
	return Result{ActionID: actionID, Status: "error", Results: []HostResult{}, Error: message}
}

func collectResults(actionID string, results []HostResult) Result {
	complete, useful := 0, 0
	for _, result := range results {
		switch result.Status {
		case "ok":
			complete++
			useful++
		case "partial":
			useful++
		}
	}
	status := "error"
	switch {
	case complete == len(results):
		status = "ok"
	case useful > 0:
		status = "partial"
	}
	return Result{ActionID: actionID, Status: status, Results: results}
}

type limitedOutput struct {
	mu       sync.Mutex
	buffer   bytes.Buffer
	exceeded bool
	cancel   context.CancelFunc
}

func (output *limitedOutput) Write(data []byte) (int, error) {
	output.mu.Lock()
	defer output.mu.Unlock()

	if len(data) <= maxOutputBytes-output.buffer.Len() {
		return output.buffer.Write(data)
	}
	n, _ := output.buffer.Write(data[:maxOutputBytes-output.buffer.Len()])
	output.exceeded = true
	output.cancel()
	return n, errOutputLimit
}
