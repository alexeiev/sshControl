package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actionmcp"
	"github.com/alexeiev/sshControl/internal/mcpruntime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// NewMCPCommand publica as actions aprovadas do perfil em um servidor stdio.
func NewMCPCommand(version, build, commit string) *cobra.Command {
	var instance string
	run := func(command *cobra.Command, _ []string) error {
		if command.Flags().Changed("ignore-host-key") {
			return errors.New("--ignore-host-key não é aceito em sc ai mcp")
		}
		return runMCP(command, instance, version, build, commit)
	}
	command := &cobra.Command{
		Use:          "mcp",
		Short:        "Publica actions aprovadas por MCP via stdio",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         run,
	}
	start := &cobra.Command{
		Use:          "start",
		Short:        "Inicia o MCP em primeiro plano para um cliente stdio",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE:         run,
	}
	status, logs := newMCPStatusCommand(&instance), newMCPLogsCommand(&instance)
	for _, subcommand := range []*cobra.Command{command, start, status, logs} {
		subcommand.Flags().StringVar(&instance, "instance", "", "Rótulo de identificação da instância MCP")
	}
	command.AddCommand(start, status, logs, newMCPStopCommand())
	return command
}

func runMCP(command *cobra.Command, instance, version, build, commit string) error {
	profileDir, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	logger := log.New(command.ErrOrStderr(), "MCP ", log.LstdFlags|log.LUTC)
	session, err := mcpruntime.Register(profileDir, instance, version, build, commit)
	var ready func()
	if err != nil {
		logger.Printf("não foi possível registrar a sessão e gravar o log: %v", err)
	} else {
		logger.SetOutput(session)
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			session.WatchStop(ctx, func() {
				logger.Print("encerramento solicitado por sc ai mcp stop")
				cancel()
			})
		}()
		defer func() {
			cancel()
			<-stopped
			_ = session.Close()
		}()
		ready = func() {
			if err := session.MarkReady(); err != nil {
				logger.Print("não foi possível atualizar o estado da sessão")
			}
		}
	}

	logger.Printf("iniciando instância %q, PID %d, versão %q, build %q, commit %q", instance, os.Getpid(), version, build, commit)
	server, err := actionmcp.NewServer(ctx, profileDir, version, instance, logger, ready, executeActionTarget)
	if err != nil {
		// NewServer retorna diagnósticos fixos e não inclui YAML nem credenciais.
		logger.Printf("falha na inicialização: %s", err)
		return err
	}

	logger.Print("aguardando cliente via stdio")
	err = server.Run(ctx, &mcp.StdioTransport{})
	switch {
	case errors.Is(err, context.Canceled):
		logger.Print("servidor encerrado")
		return nil
	case err != nil:
		// O erro do SDK pode incluir uma mensagem recebida do cliente.
		logger.Printf("transporte stdio encerrou com erro (%T)", err)
	default:
		logger.Print("cliente fechou o transporte stdio")
	}
	return err
}

func newMCPStatusCommand(instance *string) *cobra.Command {
	return &cobra.Command{
		Use:          "status",
		Short:        "Mostra as sessões MCP ativas no perfil",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			profileDir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			sessions, err := mcpruntime.List(profileDir)
			if err != nil {
				return err
			}
			var output strings.Builder
			fmt.Fprintf(&output, "Perfil MCP: %q\n", profileDir)
			found := false
			for _, session := range sessions {
				if !session.Active || (*instance != "" && session.Instance != *instance) {
					continue
				}
				found = true
				state := "aguardando negociação"
				if session.Ready {
					state = "conectada"
				}
				fmt.Fprintf(&output, "PID %d · instância %q · %s · versão %q · build %q · commit %q\n", session.PID, session.Instance, state, session.Version, session.Build, session.Commit)
				fmt.Fprintf(&output, "  Início: %s\n  Executável: %q\n  Log: %q\n", session.Started.Format(time.RFC3339), session.Executable, session.LogPath)
			}
			if !found {
				output.WriteString("Nenhuma sessão MCP ativa registrada para a seleção. Use sc ai mcp logs para ver a última sessão.\n")
			}
			_, err = io.WriteString(command.OutOrStdout(), output.String())
			return err
		},
	}
}

func newMCPLogsCommand(instance *string) *cobra.Command {
	var pid int
	command := &cobra.Command{
		Use:          "logs",
		Short:        "Mostra o log da última sessão MCP correspondente à seleção",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			if command.Flags().Changed("pid") && pid < 1 {
				return errors.New("--pid deve ser positivo")
			}
			profileDir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			sessions, err := mcpruntime.List(profileDir)
			if err != nil {
				return err
			}
			for _, session := range sessions {
				if (*instance != "" && session.Instance != *instance) || (pid != 0 && session.PID != pid) {
					continue
				}
				file, err := session.OpenLog()
				if errors.Is(err, os.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				defer func() { _ = file.Close() }()
				if _, err := fmt.Fprintf(command.OutOrStdout(), "Log do PID %d, instância %q (%q)\n", session.PID, session.Instance, session.LogPath); err != nil {
					return err
				}
				_, err = io.Copy(command.OutOrStdout(), file)
				return err
			}
			return fmt.Errorf("nenhum log MCP registrado para a seleção no perfil %q", profileDir)
		},
	}
	command.Flags().IntVar(&pid, "pid", 0, "Seleciona o log pelo PID da sessão")
	return command
}

func newMCPStopCommand() *cobra.Command {
	var pid int
	command := &cobra.Command{
		Use:          "stop",
		Short:        "Encerra uma sessão MCP registrada neste perfil",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			if pid < 1 {
				return errors.New("informe --pid com um PID positivo de sc ai mcp status")
			}
			profileDir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(command.Context(), 5*time.Second)
			defer cancel()
			session, err := mcpruntime.Stop(ctx, profileDir, pid)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "Sessão MCP do PID %d, instância %q, encerrada. Reconecte o MCP no cliente para abrir uma nova sessão.\n", pid, session.Instance)
			return err
		},
	}
	command.Flags().IntVar(&pid, "pid", 0, "PID da sessão ativa a encerrar")
	return command
}
