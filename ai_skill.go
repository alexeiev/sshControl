package main

import (
	"embed"
	"fmt"
	"io"
	"strings"
)

//go:embed .agents/skills/sshcontrol/SKILL.md .agents/skills/sshcontrol/references/*.md .agents/skills/sshcontrol/assets
var agentSkill embed.FS

func writeAgentSkill(out io.Writer) error {
	const root = ".agents/skills/sshcontrol/"
	const repo = "https://github.com/alexeiev/sshControl/blob/dev/"
	links := strings.NewReplacer(
		"](references/cli.md)", "](#cli-do-sshcontrol)",
		"](references/actions.md)", "](#criar-e-validar-actions-yaml)",
		"](../../../../internal/actions/action-v1.schema.json)", "]("+repo+"internal/actions/action-v1.schema.json)",
		"](assets/openshift.node_usage.yaml)", "](#action-openshift-de-exemplo)",
		"](assets/mcp_roles/openshift-prod.yaml)", "](#role-local-de-exemplo)",
		"](../assets/openshift.node_usage.yaml)", "](#action-openshift-de-exemplo)",
		"](../assets/mcp_roles/openshift-prod.yaml)", "](#role-local-de-exemplo)",
		"](../assets/oc-top-nodes.txt)", "](#amostra-do-openshift)",
	)
	var document strings.Builder
	for _, path := range []string{"SKILL.md", "references/actions.md", "references/cli.md"} {
		data, err := agentSkill.ReadFile(root + path)
		if err != nil {
			return err
		}
		document.WriteString(links.Replace(strings.TrimRight(string(data), "\n")))
		document.WriteString("\n\n")
	}

	document.WriteString("# Arquivos de exemplo da skill\n\nPara testar o piloto offline, salve cada bloco no caminho indicado em um diretório de trabalho.\n\n")
	for _, example := range []struct {
		title, path, language string
	}{
		{"Action OpenShift de exemplo", "assets/openshift.node_usage.yaml", "yaml"},
		{"Role local de exemplo", "assets/mcp_roles/openshift-prod.yaml", "yaml"},
		{"Amostra do OpenShift", "assets/oc-top-nodes.txt", "text"},
	} {
		data, err := agentSkill.ReadFile(root + example.path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&document, "## %s\n\n`%s`\n\n```%s\n%s\n```\n\n", example.title, example.path, example.language, strings.TrimRight(string(data), "\n"))
	}
	_, err := io.WriteString(out, strings.TrimRight(document.String(), "\n")+"\n")
	return err
}
