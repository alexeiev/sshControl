package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/alexeiev/sshControl/internal/actions"
)

func printActionPlan(out io.Writer, profileDir string, action actions.ResolvedAction, args []string, effective map[string]int, asJSON bool) error {
	deadline := action.Definition.Timeout
	if deadline == "" {
		deadline = "30s"
	}
	if asJSON {
		return json.NewEncoder(out).Encode(struct {
			ID              string                       `json:"action_id"`
			ProfileDir      string                       `json:"profile_dir"`
			Description     string                       `json:"description"`
			Examples        []string                     `json:"examples,omitempty"`
			Args            []string                     `json:"argv"`
			Targets         []actions.Destination        `json:"targets"`
			Parameters      map[string]actions.Parameter `json:"parameters,omitempty"`
			ParameterValues map[string]int               `json:"parameter_values,omitempty"`
			Output          actions.OutputSpec           `json:"output"`
			Timeout         string                       `json:"timeout"`
			Fingerprint     string                       `json:"fingerprint"`
		}{
			ID: action.Definition.ID, ProfileDir: profileDir, Description: action.Definition.Description,
			Examples: action.Definition.Examples, Args: args, Targets: action.Targets, Parameters: action.Definition.Parameters,
			ParameterValues: effective, Output: action.Definition.Output, Timeout: deadline, Fingerprint: action.Fingerprint,
		})
	}
	var text strings.Builder
	fmt.Fprintf(&text, "Action %s — %q\nPerfil: %q\nArgumentos: %q\nPrazo: %s\n", action.Definition.ID, action.Definition.Description, profileDir, args, deadline)
	for _, example := range action.Definition.Examples {
		fmt.Fprintf(&text, "  Exemplo: %q\n", example)
	}
	for _, target := range action.Targets {
		fmt.Fprintf(&text, "  %q %q", target.Name, sshEndpoint(target.Endpoint))
		if target.Jump != nil {
			fmt.Fprintf(&text, " via %q", sshEndpoint(*target.Jump))
		}
		text.WriteByte('\n')
	}
	for _, name := range slices.Sorted(maps.Keys(action.Definition.Parameters)) {
		parameter := action.Definition.Parameters[name]
		fmt.Fprintf(&text, "  %s: %d a %d", name, parameter.Min, parameter.Max)
		if parameter.Default != nil {
			fmt.Fprintf(&text, " (padrão %d)", *parameter.Default)
		} else {
			text.WriteString(" (obrigatório)")
		}
		if value, ok := effective[name]; ok {
			fmt.Fprintf(&text, " (valor %d)", value)
		}
		fmt.Fprintf(&text, " — %q\n", parameter.Description)
	}
	output := action.Definition.Output
	fmt.Fprintf(&text, "Saída: %s\n", output.Format)
	for _, name := range slices.Sorted(maps.Keys(output.Fields)) {
		field := output.Fields[name]
		fmt.Fprintf(&text, "  %s: coluna %q (%s)", name, field.Column, field.Type)
		if len(field.Missing) != 0 {
			fmt.Fprintf(&text, ", ausente em %q", field.Missing)
		}
		text.WriteByte('\n')
	}
	if highlight := action.Definition.Output.Highlight; highlight != nil {
		fmt.Fprintf(&text, "Destaque: %s > %s\n", highlight.Field, highlight.Parameter)
	}
	_, err := io.WriteString(out, text.String())
	return err
}

func sshEndpoint(endpoint actions.Endpoint) string {
	return endpoint.User + "@" + net.JoinHostPort(endpoint.Host, strconv.Itoa(endpoint.Port))
}

func printActionResult(out io.Writer, result actions.Result, asJSON bool) error {
	var err error
	if asJSON {
		err = json.NewEncoder(out).Encode(result)
	} else {
		err = writeActionResult(out, result)
	}
	if err != nil {
		return err
	}
	if result.Status != "ok" {
		return fmt.Errorf("action %q terminou com status %s", result.ActionID, result.Status)
	}
	return nil
}

func writeActionResult(out io.Writer, result actions.Result) error {
	var text strings.Builder
	fmt.Fprintf(&text, "Action %q: %s\n", result.ActionID, result.Status)
	if result.Error != "" {
		fmt.Fprintf(&text, "  Erro: %s\n", result.Error)
	}
	for _, host := range result.Results {
		fmt.Fprintf(&text, "  %q: %s (%d ms)", host.Target, host.Status, host.DurationMS)
		if host.ExitCode != nil {
			fmt.Fprintf(&text, ", código %d", *host.ExitCode)
		}
		text.WriteByte('\n')
		if host.Error != "" {
			fmt.Fprintf(&text, "    Erro: %s\n", host.Error)
		}
		if host.Stdout != "" {
			fmt.Fprintf(&text, "%s\n", strings.TrimSuffix(host.Stdout, "\n"))
		}
		if host.Stderr != "" {
			fmt.Fprintf(&text, "    stderr: %s\n", strings.TrimSuffix(host.Stderr, "\n"))
		}
		for _, row := range host.Rows {
			data, err := json.Marshal(row)
			if err != nil {
				return err
			}
			prefix := "    "
			if row["highlighted"] == true {
				prefix = "    [destaque] "
			}
			fmt.Fprintf(&text, "%s%s\n", prefix, data)
		}
		for _, warning := range host.Warnings {
			fmt.Fprintf(&text, "    Aviso: %s\n", warning)
		}
	}
	_, err := io.WriteString(out, text.String())
	return err
}
