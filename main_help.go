package main

import (
	"strings"

	"github.com/spf13/cobra"
)

func localizeCLIHelp(root *cobra.Command) {
	localizeDetails := strings.NewReplacer("[flags]", "[opções]", " (default ", " (padrão ")
	cobra.AddTemplateFunc("scHelpDetails", localizeDetails.Replace)
	root.SetUsageTemplate(strings.NewReplacer(
		"Usage:", "Uso:",
		"{{.UseLine}}", "{{.UseLine | scHelpDetails}}",
		"[command]", "[comando]",
		"Aliases:", "Apelidos:",
		"Examples:", "Exemplos:",
		"Available Commands:", "Comandos disponíveis:",
		"Additional Commands:", "Comandos adicionais:",
		"Global Flags:", "Opções globais:",
		"Flags:", "Opções:",
		".FlagUsages |", ".FlagUsages | scHelpDetails |",
		"Additional help topics:", "Tópicos de ajuda adicionais:",
		"for more information about a command.", "para mais informações sobre um comando.",
	).Replace(root.UsageTemplate()))

	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, command := range root.Commands() {
		switch command.Name() {
		case "help":
			command.Use = "help [comando]"
			command.Short = "Exibe a ajuda de um comando"
			command.Long = "Exibe a ajuda do sshControl ou de um comando específico. Use sc help [comando]."
		case "completion":
			localizeCompletionHelp(command)
		}
	}
	localizeHelpFlags(root)
}

func localizeHelpFlags(command *cobra.Command) {
	command.InitDefaultHelpFlag()
	if flag := command.Flags().Lookup("help"); flag != nil {
		if _, generated := flag.Annotations[cobra.FlagSetByCobraAnnotation]; generated {
			flag.Usage = "Exibe a ajuda deste comando"
		}
	}
	for _, child := range command.Commands() {
		localizeHelpFlags(child)
	}
}

func localizeCompletionHelp(command *cobra.Command) {
	command.Short = "Gera o script de autocompletar para o shell escolhido"
	command.Long = command.Short + ". Consulte a ajuda de cada shell para saber como carregar o script."
	for _, shell := range command.Commands() {
		shell.Short = "Gera o script de autocompletar para " + shell.Name()
		shell.Long = shell.Short + ".\n\n" + completionInstructions[shell.Name()]
		if flag := shell.Flags().Lookup("no-descriptions"); flag != nil {
			flag.Usage = "Omite as descrições das sugestões"
		}
	}
}

var completionInstructions = map[string]string{
	"bash": `O script depende do pacote bash-completion.

Para carregar o script na sessão atual, execute

	source <(sc completion bash)

Para carregar o script em novas sessões, salve-o no diretório de autocompletar do Bash.

No Linux

	sc completion bash > /etc/bash_completion.d/sc

No macOS com Homebrew

	sc completion bash > "$(brew --prefix)/etc/bash_completion.d/sc"

Abra uma nova sessão do Bash para aplicar a configuração.`,
	"zsh": `Se o autocompletar ainda estiver desabilitado, adicione esta linha ao ~/.zshrc

	autoload -U compinit; compinit

Para carregar o script na sessão atual, execute

	source <(sc completion zsh)

Para carregar o script em novas sessões, salve-o em um diretório de funções do Zsh.

No Linux

	sc completion zsh > "${fpath[1]}/_sc"

No macOS com Homebrew

	sc completion zsh > "$(brew --prefix)/share/zsh/site-functions/_sc"

Abra uma nova sessão do Zsh para aplicar a configuração.`,
	"fish": `Para carregar o script na sessão atual, execute

	sc completion fish | source

Para carregar o script em novas sessões, execute

	mkdir -p ~/.config/fish/completions
	sc completion fish > ~/.config/fish/completions/sc.fish`,
	"powershell": `Para carregar o script na sessão atual, execute

	sc completion powershell | Out-String | Invoke-Expression

Para carregar o script em novas sessões, adicione o comando ao perfil do PowerShell.`,
}
