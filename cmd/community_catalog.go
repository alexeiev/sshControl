package cmd

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/alexeiev/sshControl/internal/communitycatalog"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newCommunityCatalogCommand(version string) *cobra.Command {
	client := communitycatalog.NewClient()
	command := &cobra.Command{
		Use:          "catalog",
		Short:        "Abre o catálogo público de actions",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			in, hasInput := command.InOrStdin().(*os.File)
			out, hasOutput := command.OutOrStdout().(*os.File)
			if !hasInput || !hasOutput || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
				return command.Help()
			}
			profileDir, err := config.GetConfigDir()
			if err != nil {
				return err
			}
			return runCatalogMenu(command.Context(), in, out, client, profileDir, version)
		},
	}
	var refresh bool
	list := &cobra.Command{
		Use:          "list",
		Short:        "Lista as actions disponíveis no catálogo",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(command *cobra.Command, _ []string) error {
			entries, stale, err := client.ListCached(command.Context(), refresh)
			if err != nil {
				return err
			}
			if stale {
				_, _ = fmt.Fprintln(command.ErrOrStderr(), "Catálogo indisponível. Exibindo a última lista válida do cache.")
			}
			var text strings.Builder
			for _, entry := range entries {
				fmt.Fprintf(&text, "%s\t%s\t%s\t%q\t%s\n", entry.ID, entry.Version, entry.Effect, entry.Description, catalogAuthor(entry.Author))
			}
			_, err = io.WriteString(command.OutOrStdout(), text.String())
			return err
		},
	}
	list.Flags().BoolVar(&refresh, "refresh", false, "Consulta a publicação atual e atualiza o cache")
	command.AddCommand(list, &cobra.Command{
		Use:          "show <id>",
		Short:        "Mostra a definição, os requisitos e o vínculo de exemplo",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			item, err := client.Show(command.Context(), args[0])
			if err != nil {
				return err
			}
			_, err = io.WriteString(command.OutOrStdout(), catalogItemText(item))
			return err
		},
	}, &cobra.Command{
		Use:          "install <id>",
		Short:        "Instala a definição no perfil selecionado",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			item, err := client.Show(command.Context(), args[0])
			if err != nil {
				return err
			}
			path, err := installCatalogItem(item)
			if err != nil {
				return err
			}
			_, err = io.WriteString(command.OutOrStdout(), catalogInstallText(item, path))
			return err
		},
	}, newCatalogUpdateCommand(client))
	return command
}

func newCatalogUpdateCommand(client *communitycatalog.Client) *cobra.Command {
	return &cobra.Command{
		Use:          "update <id>",
		Short:        "Revisa e atualiza uma action instalada, com backup",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			in, inputFile := command.InOrStdin().(*os.File)
			out, outputFile := command.OutOrStdout().(*os.File)
			if !inputFile || !outputFile || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
				return errors.New("sc ai catalog update exige revisão e confirmação em um terminal")
			}
			return reviewCatalogUpdate(command.Context(), in, out, client, args[0])
		},
	}
}

func reviewCatalogUpdate(ctx context.Context, in io.Reader, out io.Writer, client *communitycatalog.Client, id string) error {
	profileDir, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	item, err := client.Show(ctx, id)
	if err != nil {
		return err
	}
	definitions, inventoryErr := catalogInstalledDefinitions(profileDir)
	local, installed := definitions[id]
	if !installed {
		if inventoryErr != nil {
			return inventoryErr
		}
		return fmt.Errorf("a action %q ainda precisa ser instalada com sc ai catalog install %s", id, id)
	}
	if !local.needsUpdate(item.Entry) {
		return fmt.Errorf("a action %q já está na revisão publicada", id)
	}
	if _, err := fmt.Fprintf(out, "%s\n%s\nO SC guardará o YAML anterior em mcp_backups/ e pedirá nova aprovação.\nDigite sim para atualizar: ", catalogLocalVersionText(local), catalogItemText(item)); err != nil {
		return err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil || strings.TrimSpace(answer) != "sim" {
		return errors.New("atualização cancelada")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, backup, err := updateCatalogItemInProfile(profileDir, item, local)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, catalogUpdateText(item, path, backup))
	return err
}

func catalogAuthor(author string) string {
	quoted := strconv.Quote("@" + strings.TrimLeft(strings.TrimSpace(author), "@"))
	return quoted[1 : len(quoted)-1]
}

func catalogPermission(effect string) string {
	if effect == "write" {
		return "Escrita"
	}
	return "Leitura"
}

type catalogLocalDefinition struct {
	revision string
	version  string
}

func (local catalogLocalDefinition) needsUpdate(entry communitycatalog.Entry) bool {
	return local.revision != entry.ActionSHA256 || actions.IsNewerCatalogVersion(entry.Version, local.version)
}

func catalogInstalledDefinitions(profileDir string) (map[string]catalogLocalDefinition, error) {
	catalog, err := actions.Discover(profileDir)
	if err != nil {
		return nil, err
	}
	definitions := make(map[string]catalogLocalDefinition, len(catalog.Entries))
	var inventoryErr error
	for _, entry := range catalog.Entries {
		revision := entry.DefinitionRevision()
		version, err := actions.InstalledDefinitionVersion(profileDir, revision)
		if err != nil && inventoryErr == nil {
			inventoryErr = err
		}
		definitions[entry.Definition.ID] = catalogLocalDefinition{revision: hex.EncodeToString(revision[:]), version: version}
	}
	if len(catalog.Warnings) != 0 {
		return definitions, fmt.Errorf("inventário local incompleto: %w", catalog.Warnings[0])
	}
	return definitions, inventoryErr
}

func installCatalogItem(item communitycatalog.Item) (string, error) {
	profileDir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return installCatalogItemInProfile(profileDir, item)
}

func installCatalogItemInProfile(profileDir string, item communitycatalog.Item) (string, error) {
	currentDir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	if currentDir != profileDir {
		return "", fmt.Errorf("o perfil ativo mudou. Abra o catálogo novamente para instalar no novo perfil")
	}
	for _, name := range []string{config.MCPDirName, config.MCPRolesDirName} {
		if err := os.MkdirAll(filepath.Join(profileDir, name), 0700); err != nil {
			return "", fmt.Errorf("erro ao preparar o diretório %q no perfil: %w", name, err)
		}
	}
	return actions.InstallVersionedDefinition(profileDir, item.ActionYAML, item.Entry.Version)
}

func updateCatalogItemInProfile(profileDir string, item communitycatalog.Item, local catalogLocalDefinition) (string, string, error) {
	currentDir, err := config.GetConfigDir()
	if err != nil {
		return "", "", err
	}
	if currentDir != profileDir {
		return "", "", errors.New("o perfil ativo mudou. Abra o catálogo novamente para atualizar no novo perfil")
	}
	var expected [sha256.Size]byte
	if len(local.revision) != hex.EncodedLen(len(expected)) {
		return "", "", errors.New("revisão local inválida. Atualize a lista e inspecione a action novamente")
	}
	if _, err := hex.Decode(expected[:], []byte(local.revision)); err != nil {
		return "", "", errors.New("revisão local inválida. Atualize a lista e inspecione a action novamente")
	}
	path, backup, err := actions.UpdateDefinition(profileDir, item.ActionYAML, expected, item.Entry.Version)
	if err != nil && backup != "" {
		err = fmt.Errorf("%w. Backup guardado em %q", err, backup)
	}
	return path, backup, err
}

func catalogItemText(item communitycatalog.Item) string {
	entry := item.Entry
	var text strings.Builder
	fmt.Fprintf(&text, "Action: %s\nVersão: %s\nPermissão: %s\nDescrição: %q\n", entry.ID, entry.Version, catalogPermission(entry.Effect), entry.Description)
	fmt.Fprintf(&text, "Autor: %s\nRequisitos: %q\nPublicação: %s\n", catalogAuthor(entry.Author), entry.Requirements, item.Release)
	if item.Changes != "" {
		fmt.Fprintf(&text, "\nNovidades da action\n%s\n", catalogYAML([]byte(item.Changes)))
	} else {
		text.WriteString("\nEsta publicação não traz notas da action.\n")
	}
	fmt.Fprintf(&text, "\nDefinição YAML\n%s\n", catalogYAML(item.ActionYAML))
	writeCatalogRole(&text, item)
	return text.String()
}

func catalogLocalVersionText(local catalogLocalDefinition) string {
	if local.version == "" {
		return "Versão local: desconhecida (YAML local ou personalizado)"
	}
	return "Versão local: " + local.version
}

func catalogUpdateText(item communitycatalog.Item, path, backup string) string {
	var text strings.Builder
	fmt.Fprintf(&text, "Action %s (%s) atualizada. Pendente de nova aprovação.\nDestino: %q\n", item.Entry.ID, item.Entry.Version, path)
	fmt.Fprintf(&text, "Backup: %q\nPasta do backup: %q\n", filepath.Base(backup), filepath.Dir(backup))
	writeCatalogRole(&text, item)
	fmt.Fprintf(&text, "\nConfira o vínculo com sc ai action run %s --dry-run e aprove a nova definição com sc ai action enable %s.\n", item.Entry.ID, item.Entry.ID)
	fmt.Fprintf(&text, "Para voltar a usar esta action no MCP, use sc ai action enable %s --mcp e reconecte o cliente.\n", item.Entry.ID)
	return text.String()
}

func catalogInstallText(item communitycatalog.Item, path string) string {
	var text strings.Builder
	fmt.Fprintf(&text, "Action %s (%s) instalada em %q. Pendente de aprovação.\n", item.Entry.ID, item.Entry.Version, path)
	writeCatalogRole(&text, item)
	fmt.Fprintf(&text, "\nDepois de adaptar o vínculo, revise os destinos com sc ai action run %s --dry-run.\n", item.Entry.ID)
	return text.String()
}

func writeCatalogRole(text *strings.Builder, item communitycatalog.Item) {
	fmt.Fprintf(text, "\nVínculo de exemplo para adaptar em %s/%s.yaml\n%s\n",
		config.MCPRolesDirName, item.Definition.Target, catalogYAML(item.RoleYAML))
}

func catalogYAML(data []byte) string {
	var text strings.Builder
	for _, r := range string(data) {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			escaped := strconv.QuoteRuneToASCII(r)
			text.WriteString(escaped[1 : len(escaped)-1])
		} else {
			text.WriteRune(r)
		}
	}
	return strings.TrimRight(text.String(), "\n")
}
