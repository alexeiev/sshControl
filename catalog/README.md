# Actions de referência do sshControl

Para publicar uma action nova e distribuí-la pelo SC, use o [catálogo público sshcontrol-mcp](https://github.com/alexeiev/sshcontrol-mcp#contribuir).

| Action | O que coleta |
| --- | --- |
| [`linux.health`](linux.health/README.md) | Tempo de atividade e carga média em hosts Linux. |
| [`openshift.node_usage`](openshift.node_usage/README.md) | CPU dos nós do OpenShift, com destaque acima de um limite ajustável. |

## Usar uma action

1. Abra a entrada e revise o executável, os argumentos e as permissões. Use `sc ai action validate catalog/<id>/action.yaml` para validar a definição e `--sample catalog/<id>/fixtures/stdout.txt` para testar a interpretação. Os comandos são executados da raiz do repositório, com um binário que ofereça `sc ai action`.
2. No perfil que você usa com o SC, copie `catalog/<id>/action.yaml` para `mcp/<id>.yaml`. Adapte o vínculo de exemplo da entrada e salve-o em `mcp_roles/<target>.yaml` no mesmo perfil. `SCCONFIG` aponta para o diretório do perfil. O padrão é `~/.sshControl/`.
3. Use `sc ai action run <id> --dry-run --json` com os parâmetros necessários para conferir os destinos, o salto e os argumentos sem abrir uma sessão SSH. Copiar os arquivos não concede aprovação. Quando o plano estiver correto, use `sc ai action enable <id>` para CLI ou `sc ai action enable <id> --mcp` para CLI e MCP. Para publicar a ferramenta, ative `config.mcp.enabled` no perfil e reconecte o cliente ao `sc ai mcp`.

## Validar os exemplos deste repositório

Rode `go test ./catalog` na raiz. O teste usa o validador e o interpretador do SC para conferir o esquema, o ID e o resultado das amostras offline.

### Arquivos de uma entrada

| Arquivo | Conteúdo |
| --- | --- |
| `action.yaml` | Definição portátil no [esquema v1](../internal/actions/action-v1.schema.json). O `id` deve ser igual ao nome do diretório. |
| `README.md` | Utilitário remoto, versão ou formato de saída compatível, permissões, efeitos, vínculo fictício e comandos para reproduzir a validação. |
| `fixtures/stdout.txt` | Saída fictícia no formato real do utilitário, com dados suficientes para produzir resultado `ok` ou `partial`. |
| `fixtures/expected.json` | Envelope esperado da avaliação offline, com `action_id`, `status` e `results`. A avaliação tem um alvo `amostra`, com `duration_ms: 0` e os campos de resultado pertinentes, como `stdout`, `rows` ou `warnings`. |
| `fixtures/parameters.json` | Opcional. Objeto JSON com os inteiros fornecidos à action na avaliação. Cada parâmetro aparece uma vez. Use-o quando a amostra exige valores diferentes do padrão ou parâmetros obrigatórios. Reproduza os mesmos valores na CLI com `--param nome=valor`. |

A CI compara o conteúdo do resultado esperado, incluindo o estado parcial e os avisos quando houver. `sc ai action validate --sample` retorna código `1` para uma amostra parcial. Confira os dados úteis e o motivo da lacuna antes de interpretar o status.

O exemplo OpenShift também acompanha a skill. Ao atualizar a definição ou a saída de exemplo dessa entrada, sincronize a cópia nos [recursos da skill](../.agents/skills/sshcontrol/assets/).
