# Tarefas da integração com IA

Uma action é um arquivo YAML que descreve o que rodar e como interpretar o resultado. O perfil usa um diretório próprio e a CLI já valida, habilita e executa actions com seus vínculos locais. O servidor MCP publica as actions aprovadas nesse perfil. A skill no repositório ensina os fluxos da CLI e a autoria de actions. O catálogo de referência reúne as primeiras actions e documenta o fluxo de contribuição.

| Ordem | Tarefa | Responsável | Depende de |
| --- | --- | --- | --- |
| 00 | [Configuração versionada e opção global do MCP](00-configuracao-versionada/README.md) | `sc_go_ssh`, com revisão `sc_reviewer` | Diretório do perfil, versão e migração entregues |
| 01 | [Contrato YAML das actions](01-contrato-yaml/README.md) | Coordenação, com revisão `sc_reviewer` | Validação portátil independente do perfil. Vínculos locais dependem da tarefa 00 |
| 02 | [Motor de execução e CLI](02-motor-cli/README.md) | `sc_go_ssh` | 00 e 01 |
| 03 | [MCP local](03-mcp/README.md) | `sc_mcp` | 01 para desenvolver com executor simulado, 00 e 02 para integrar |
| 04 | [Skill de uso e criação](04-skill/README.md) | `sc_skill_catalog` | 01 para os exemplos, 02 e 03 para validar o fluxo completo |
| 05 | [Actions de referência e catálogo](05-catalogo/README.md) | `sc_skill_catalog` e coordenação | 01 para as definições, 02 para as fixtures |
| 06 | [Recarga de vínculos aprovados no MCP](06-recarga-vinculos-mcp/README.md) | `sc_mcp`, com revisão `sc_reviewer` | 02 e 03 |
| 07 | [Exclusões de hosts nas roles](07-exclusoes-de-hosts-nas-roles/README.md) | `sc_go_ssh`, coordenação e revisão `sc_reviewer` | 02 e 06 |
| 08 | [Permissões e lista de hosts nas roles](08-permissoes-e-lista-de-hosts/README.md) | `sc_go_ssh`, `sc_mcp`, coordenação e revisão `sc_reviewer` | 02, 06 e 07 |
| 09 | [Ciclo de vida e diagnóstico do MCP](09-diagnostico-mcp/README.md) | `sc_mcp`, coordenação e revisão `sc_reviewer` | 06 |
| 10 | [Seleção de hosts por chamada de leitura](10-selecao-de-hosts/README.md) | `sc_go_ssh`, `sc_mcp`, coordenação e revisão `sc_reviewer` | 02, 06 e 08 |
| 11 | [Menu de IA e exportação da skill](11-menu-ia-e-exportacao-da-skill/README.md) | `sc_go_ssh`, `sc_skill_catalog`, coordenação e revisão `sc_reviewer` | 03 e 04 |
| 12 | [Catálogo público de actions](12-catalogo-publico/README.md) | `sc_go_ssh`, `sc_skill_catalog`, coordenação e revisão `sc_reviewer` | 05 e 11 |
| 13 | [Cache, novidades e contribuidores do catálogo](13-cache-e-contribuidores/README.md) | `sc_go_ssh`, coordenação e revisão `sc_reviewer` | 12 |
| 14 | [Consulta de versão, autoria e TUI do catálogo](14-versao-do-catalogo-e-tui/README.md) | `sc_go_ssh`, `sc_mcp`, coordenação e revisão `sc_reviewer` | 13 |
| 15 | [Atualização de actions do catálogo](15-atualizacao-de-actions/README.md) | `sc_go_ssh`, `sc_skill_catalog`, coordenação e revisão `sc_reviewer` | 14 |

## Aceite do piloto

- Um `config.yaml` legado é migrado automaticamente para v1, com preservação do inventário e MCP desligado por padrão. O servidor só descobre as actions em `mcp/` quando `config.mcp.enabled` está ativo para aquele perfil. `SCCONFIG` seleciona a raiz que contém `config.yaml`, `mcp/` e `mcp_roles/`.
- A frase “Valida o uso nos nós do OpenShift de produção” orienta a skill a criar um YAML válido ou escolher a action existente. O vínculo local identifica o host que tem o `oc`, o contexto explícito do cluster e o jump host quando necessário.
- A CLI e o MCP devolvem os mesmos resultados por alvo. A action OpenShift destaca `81%`, deixa `80%` fora dos destaques e marca uma métrica ausente como indisponível. A action Linux retorna a saída de `uptime` por host de uma seleção por tags e preserva resultados quando um host falha.
- Uma segunda configuração reutiliza os mesmos YAMLs com aliases e contexto diferentes. A execução com fixtures e SSH em loopback demonstra conexão direta, via jump host, falha parcial e cancelamento. Integração e revisão fecham com `go build ./...` e `go test ./...`.

O catálogo entra no piloto como formato de contribuição e dois exemplos no repositório. A publicação do catálogo comunitário e os comandos de busca e instalação ficam para a próxima entrega.
