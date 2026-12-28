package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// NewActionCommand registra os comandos de gerenciamento de actions.
func NewActionCommand() *cobra.Command {
	action := &cobra.Command{
		Use:   "action",
		Short: "Valida, habilita e executa actions do perfil local",
		PersistentPreRunE: func(command *cobra.Command, _ []string) error {
			if command.Flags().Changed("ignore-host-key") {
				return fmt.Errorf("--ignore-host-key não é aceito em sc ai action %s", command.Name())
			}
			return nil
		},
	}
	action.AddCommand(newActionValidateCommand(), newActionRunCommand(), newActionEnableCommand(), &cobra.Command{
		Use: "list", Short: "Lista as actions disponíveis no perfil", Args: cobra.NoArgs, SilenceUsage: true, RunE: listActions,
	}, &cobra.Command{
		Use: "disable <id>", Short: "Revoga a aprovação local de uma action", Args: cobra.ExactArgs(1), SilenceUsage: true,
		Long: "Revoga a aprovação da action para CLI e MCP e preserva qualquer definição YAML local.",
		RunE: func(command *cobra.Command, args []string) error {
			dir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			removed, err := actions.Disable(dir, args[0])
			if err != nil {
				return err
			}
			if !removed {
				_, err = fmt.Fprintf(command.OutOrStdout(), "Sem aprovação ativa para %s. O comando preserva o YAML local, se houver.\n", args[0])
			} else {
				_, err = fmt.Fprintf(command.OutOrStdout(), "Action desabilitada: %s\nO comando preserva o YAML local, se houver.\n", args[0])
			}
			return err
		},
	})
	return action
}

func newActionValidateCommand() *cobra.Command {
	var sample string
	var rawParameters []string
	command := &cobra.Command{
		Use:          "validate <arquivo>",
		Short:        "Valida uma definição YAML ou interpreta uma amostra offline",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			file, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("erro ao abrir a action: %w", err)
			}
			defer func() { _ = file.Close() }()
			definition, err := actions.ReadDefinition(file)
			if err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			if !command.Flags().Changed("sample") {
				if len(rawParameters) != 0 {
					return errors.New("--param em validate requer --sample")
				}
				_, err = fmt.Fprintf(command.OutOrStdout(), "Action válida: %s\n", definition.ID)
				return err
			}
			provided, err := parseActionParameters(rawParameters)
			if err != nil {
				return err
			}
			parameters, err := definition.ResolveParameters(provided)
			if err != nil {
				return err
			}
			input, err := os.Open(sample)
			if err != nil {
				return fmt.Errorf("erro ao abrir a amostra: %w", err)
			}
			defer func() { _ = input.Close() }()
			return printActionResult(command.OutOrStdout(), actions.EvaluateSample(definition.ID, definition.Output, parameters, input), false)
		},
	}
	command.Flags().StringVar(&sample, "sample", "", "Interpreta um arquivo com a saída de exemplo")
	command.Flags().StringArrayVar(&rawParameters, "param", nil, "Parâmetro no formato nome=valor (repetível)")
	return command
}

func newActionRunCommand() *cobra.Command {
	var rawParameters, hosts []string
	var dryRun, jsonOutput bool
	command := &cobra.Command{
		Use: "run <id>", Short: "Executa uma action aprovada no perfil local", Args: cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			id := args[0]
			out := command.OutOrStdout()
			fail := func(err error) error {
				if !jsonOutput {
					return err
				}
				return printActionResult(out, actions.Result{ActionID: id, Status: "error", Error: err.Error(), Results: []actions.HostResult{}}, true)
			}
			provided, err := parseActionParameters(rawParameters)
			if err != nil {
				return fail(err)
			}
			dir, resolved, err := resolveLocalAction(command, id)
			if err != nil {
				return fail(err)
			}
			plan, err := resolved.PlanForHosts(provided, hosts)
			if err != nil {
				return fail(err)
			}
			if dryRun {
				return printActionPlan(out, dir, resolved, plan.Targets, plan.Args, plan.Parameters, jsonOutput)
			}
			approvals, err := actions.ReadApprovals(dir)
			if err != nil {
				return fail(err)
			}
			if !approvals[id].Allows(resolved, false) {
				return fail(fmt.Errorf("action %q sem aprovação válida. Revise com sc ai action enable %s", id, id))
			}
			ctx, cancel := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return printActionResult(out, actions.Execute(ctx, plan, executeActionTarget), jsonOutput)
		},
	}
	command.Flags().StringArrayVar(&rawParameters, "param", nil, "Parâmetro no formato nome=valor (repetível)")
	command.Flags().StringArrayVar(&hosts, "host", nil, "Alias do plano de uma action de leitura (repetível)")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "Mostra argumentos e destinos sem conectar")
	command.Flags().BoolVar(&jsonOutput, "json", false, "Escreve o resultado em JSON")
	return command
}

func newActionEnableCommand() *cobra.Command {
	var mcp bool
	command := &cobra.Command{
		Use: "enable <id>", Short: "Revisa e aprova uma action em um terminal", Args: cobra.ExactArgs(1), SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			in, ok := command.InOrStdin().(*os.File)
			out, outputFile := command.OutOrStdout().(*os.File)
			if !ok || !outputFile || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
				return errors.New("sc ai action enable exige revisão e confirmação em um terminal")
			}
			dir, resolved, err := resolveLocalAction(command, args[0])
			if err != nil {
				return err
			}
			if err := printActionPlan(out, dir, resolved, resolved.Targets, resolved.PreviewArgs, nil, false); err != nil {
				return err
			}
			scope := "CLI"
			if mcp {
				scope = "CLI e MCP"
			}
			if _, err := fmt.Fprintf(out, "Aprovar esta revisão para %s? Digite sim para confirmar: ", scope); err != nil {
				return err
			}
			answer, err := bufio.NewReader(in).ReadString('\n')
			if err != nil || strings.TrimSpace(answer) != "sim" {
				return errors.New("aprovação cancelada")
			}
			if err := actions.Enable(dir, resolved, mcp); err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "Action %s aprovada para %s.\n", args[0], scope)
			return err
		},
	}
	command.Flags().BoolVar(&mcp, "mcp", false, "Aprova também a publicação pelo MCP")
	return command
}

func loadActionProfile(command *cobra.Command) (string, *config.ConfigFile, error) {
	path, err := config.PrepareConfigDir(command.ErrOrStderr())
	if err != nil {
		return "", nil, err
	}
	cfg, err := config.LoadConfig(path)
	return filepath.Dir(path), cfg, err
}

func resolveLocalAction(command *cobra.Command, id string) (string, actions.ResolvedAction, error) {
	dir, cfg, err := loadActionProfile(command)
	if err != nil {
		return "", actions.ResolvedAction{}, err
	}
	catalog, err := actions.Discover(dir)
	if err != nil {
		return "", actions.ResolvedAction{}, err
	}
	entry, err := catalog.Find(id)
	if err != nil {
		return "", actions.ResolvedAction{}, err
	}
	resolved, err := entry.Resolve(dir, cfg)
	return dir, resolved, err
}

func listActions(command *cobra.Command, _ []string) error {
	dir, cfg, err := loadActionProfile(command)
	if err != nil {
		return err
	}
	catalog, err := actions.Discover(dir)
	if err != nil {
		return err
	}
	approvals, err := actions.ReadApprovals(dir)
	if err != nil {
		return err
	}
	for _, warning := range catalog.Warnings {
		_, _ = fmt.Fprintf(command.ErrOrStderr(), "Aviso: %q\n", warning.Error())
	}
	var output strings.Builder
	for _, entry := range catalog.Entries {
		id := entry.Definition.ID
		approval, exists := approvals[id]
		status := "pendente de aprovação"
		resolved, err := entry.Resolve(dir, cfg)
		switch {
		case err != nil:
			status = "vínculo inválido"
			_, _ = fmt.Fprintf(command.ErrOrStderr(), "Aviso: %q: %q\n", id, err.Error())
		case approval.Allows(resolved, true):
			status = "aprovada para CLI e MCP"
		case approval.Allows(resolved, false):
			status = "aprovada para CLI"
		case exists:
			status = "revisão alterada"
		}
		fmt.Fprintf(&output, "%s\t%s\t%q\n", id, status, entry.Definition.Description)
	}
	if len(catalog.Entries) == 0 {
		fmt.Fprintf(&output, "Nenhuma action válida em %s.\n", filepath.Join(dir, config.MCPDirName))
	}
	_, err = io.WriteString(command.OutOrStdout(), output.String())
	return err
}

func parseActionParameters(arguments []string) (map[string]int, error) {
	values := make(map[string]int, len(arguments))
	for _, argument := range arguments {
		name, text, found := strings.Cut(argument, "=")
		if !found || name == "" {
			return nil, fmt.Errorf("parâmetro %q deve usar nome=valor", argument)
		}
		if _, exists := values[name]; exists {
			return nil, fmt.Errorf("parâmetro %q informado mais de uma vez", name)
		}
		value, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("parâmetro %q deve ser um inteiro de 32 bits", name)
		}
		values[name] = int(value)
	}
	return values, nil
}

func executeActionTarget(ctx context.Context, target actions.Destination, argv []string, stdout, stderr io.Writer) (*int, error) {
	connection := &SSHConnection{User: target.User, Host: target.Host, Port: target.Port, SSHKeys: target.Keys}
	if jump := target.Jump; jump != nil {
		connection.JumpHost = &config.JumpHost{Name: jump.Name, Host: jump.Host, User: jump.User, Port: jump.Port}
		connection.JumpHostSSHKeys = jump.Keys
	}
	return runActionSSH(ctx, connection, argv, stdout, stderr)
}
