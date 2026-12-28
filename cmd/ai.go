package cmd

import (
	"io"

	"github.com/spf13/cobra"
)

// NewAICommand reúne os comandos de integração com agentes de IA.
func NewAICommand(version, build, commit string, writeSkill func(io.Writer) error) *cobra.Command {
	command := &cobra.Command{
		Use:     "ai",
		Aliases: []string{"ia"},
		Short:   "Use o sc com seu agente de IA",
	}
	skill := &cobra.Command{
		Use:          "skill",
		Short:        "Imprime a skill para salvar como SKILL.md",
		Long:         "Imprime a skill do sshControl no stdout. Salve a saída como SKILL.md no diretório de skills do seu agente de IA.",
		Example:      "  sc ai skill > SKILL.md",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			return writeSkill(command.OutOrStdout())
		},
	}
	command.AddCommand(NewActionCommand(), NewMCPCommand(version, build, commit), newCommunityCatalogCommand(version), skill)
	return command
}
