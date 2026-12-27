package cmd

import (
	"errors"
	"fmt"
	"os"

	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/spf13/cobra"
)

// NewActionCommand registra os comandos de gerenciamento de actions.
func NewActionCommand() *cobra.Command {
	action := &cobra.Command{
		Use:   "action",
		Short: "Gerencia as definições YAML de actions",
	}
	action.AddCommand(&cobra.Command{
		Use:          "validate <arquivo>",
		Short:        "Valida uma definição YAML de action sem conectar a um host",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			if command.Flags().Changed("ignore-host-key") {
				return errors.New("--ignore-host-key não é aceito em action validate")
			}
			file, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("erro ao abrir a action: %w", err)
			}
			defer file.Close()

			id, err := actions.Validate(file)
			if err != nil {
				return fmt.Errorf("%s: %w", args[0], err)
			}
			_, err = fmt.Fprintf(command.OutOrStdout(), "Action válida: %s\n", id)
			return err
		},
	})
	return action
}
