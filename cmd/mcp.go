package cmd

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actionmcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// NewMCPCommand publica as actions aprovadas do perfil em um servidor stdio.
func NewMCPCommand(version string) *cobra.Command {
	return &cobra.Command{
		Use:          "mcp",
		Short:        "Publica actions aprovadas por MCP via stdio",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			if command.Flags().Changed("ignore-host-key") {
				return errors.New("--ignore-host-key não é aceito em sc mcp")
			}
			profileDir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			ctx, cancel := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			server, err := actionmcp.NewServer(ctx, profileDir, version, command.ErrOrStderr(), executeActionTarget)
			if err != nil {
				return err
			}

			err = server.Run(ctx, &mcp.StdioTransport{})
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
}
