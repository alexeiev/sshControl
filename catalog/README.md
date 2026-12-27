# Catálogo comunitário de actions

| Action | O que coleta |
| --- | --- |
| [`linux.health`](linux.health/README.md) | Tempo de atividade e carga média em hosts Linux. |
| [`openshift.node_usage`](openshift.node_usage/README.md) | CPU dos nós do OpenShift, com destaque acima de um limite ajustável. |

## Usar uma action

1. Abra a entrada e revise o executável, os argumentos e as permissões. Use `sc action validate catalog/<id>/action.yaml` para validar a definição e `--sample catalog/<id>/fixtures/stdout.txt` para testar a interpretação. Os comandos são executados da raiz do repositório, com um binário que ofereça `sc action`.
2. No perfil que você usa com o SC, copie `catalog/<id>/action.yaml` para `mcp/<id>.yaml`. Adapte o vínculo de exemplo da entrada e salve-o em `mcp_roles/<target>.yaml` no mesmo perfil. `SCCONFIG` aponta para o diretório do perfil. O padrão é `~/.sshControl/`.
3. Use `sc action run <id> --dry-run --json` com os parâmetros necessários para conferir os destinos, o salto e os argumentos sem abrir uma sessão SSH. Copiar os arquivos não concede aprovação. Quando o plano estiver correto, use `sc action enable <id>` para CLI ou `sc action enable <id> --mcp` para CLI e MCP. Para publicar a ferramenta, ative `config.mcp.enabled` no perfil e reconecte o cliente ao `sc mcp`.

## Compartilhar uma action

1. Escolha um ID `namespace.nome` livre e crie `catalog/<id>/` no seu fork. A skill [`$sshcontrol`](../.agents/skills/sshcontrol/SKILL.md) pode preparar a definição e as amostras a partir do que você precisa executar.
2. Revise o diff antes de enviar. Mantenha nomes reais de hosts, endereços, contextos de cluster, credenciais, caminhos privados e o estado de aprovação no seu perfil. Use aliases e valores fictícios no exemplo de vínculo e dados sintéticos nas amostras.
3. Valide o YAML e a saída de exemplo com o `sc`. Rode `go test ./catalog` na raiz e abra um PR para `dev` conforme o [guia de contribuição](../CONTRIBUTING.md). Descreva o caso de uso, o utilitário e a versão usados na amostra, as permissões, os efeitos do comando e a saída esperada. Se mudar uma entrada, mantenha o ID e atualize a documentação e as amostras junto com o YAML.
4. Os mantenedores revisam o executável, os argumentos configuráveis, o alcance do vínculo, os efeitos remotos e as permissões necessárias. O check `Go Test` da CI usa o mesmo validador e interpretador do `sc` para verificar o esquema, a correspondência entre ID e diretório e o resultado das amostras. Essa verificação usa arquivos locais, funciona sem credenciais e não executa os comandos das actions.

### Arquivos de uma entrada

| Arquivo | Conteúdo |
| --- | --- |
| `action.yaml` | Definição portátil no [esquema v1](../internal/actions/action-v1.schema.json). O `id` deve ser igual ao nome do diretório. |
| `README.md` | Utilitário remoto, versão ou formato de saída compatível, permissões, efeitos, vínculo fictício e comandos para reproduzir a validação. |
| `fixtures/stdout.txt` | Saída fictícia no formato real do utilitário, com dados suficientes para produzir resultado `ok` ou `partial`. |
| `fixtures/expected.json` | Envelope esperado da avaliação offline, com `action_id`, `status` e `results`. A avaliação tem um alvo `amostra`, com `duration_ms: 0` e os campos de resultado pertinentes, como `stdout`, `rows` ou `warnings`. |
| `fixtures/parameters.json` | Opcional. Objeto JSON com os inteiros fornecidos à action na avaliação. Cada parâmetro aparece uma vez. Use-o quando a amostra exige valores diferentes do padrão ou parâmetros obrigatórios. Reproduza os mesmos valores na CLI com `--param nome=valor`. |

A CI compara o conteúdo do resultado esperado, incluindo o estado parcial e os avisos quando houver. `sc action validate --sample` retorna código `1` para uma amostra parcial. Confira os dados úteis e o motivo da lacuna antes de interpretar o status.

O exemplo OpenShift também acompanha a skill. Ao atualizar a definição ou a saída de exemplo dessa entrada, sincronize a cópia nos [recursos da skill](../.agents/skills/sshcontrol/assets/).
