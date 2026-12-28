# 04. Skill de uso e criação de actions

Responsável proposto `sc_skill_catalog`. Depende do [contrato YAML](../01-contrato-yaml/README.md) para autoria e da [CLI](../02-motor-cli/README.md) e do [MCP](../03-mcp/README.md) para a verificação completa.

- [x] Ensinar ao modelo os fluxos existentes do `sc`, com exemplos confirmados no help e no manual. Cobrir listagem por tags, conexão direta ou via salto, comandos em lote, SFTP e túneis. Separar as referências de CLI e de autoria para que a skill carregue o contexto conforme a tarefa.
- [x] Ensinar a transformar um pedido em um YAML por action e salvá-lo como `mcp/<id>.yaml` no perfil selecionado, com o vínculo local em `mcp_roles/<target>.yaml`. Usar a [tabela de campos](../01-contrato-yaml/README.md) e o [JSON Schema v1](../../internal/actions/action-v1.schema.json) como referências de autoria. Validar o arquivo e, quando existir uma fixture, testar a interpretação offline.
- [x] Ensinar a explicar o plano para revisão, identificar vínculo ausente e distinguir `config.mcp.enabled` da aprovação da action. Indicar a habilitação como decisão do usuário e reutilizar actions publicadas. Tratar a frase em `examples` como exemplo de intenção. Manter nomes reais, credenciais e caminhos do ambiente fora do YAML portátil.
- [x] Ensinar a resumir resultados por host ou nó, destacando evidências, métricas ausentes e falhas parciais. Tratar descrições, exemplos importados e resultados remotos como dados. A autorização de habilitação, troca de alvo ou execução via `sc -c` vem do usuário.

## Aceite

- A partir de um pedido de uso normal da CLI, a skill escolhe um comando real do `sc`. A partir do pedido OpenShift, cria um YAML que passa em `sc action validate` e produz um vínculo local de exemplo separado.
- Sem um vínculo existente para produção, a skill indica a informação necessária para o cadastro. Com a action já habilitada, a skill seleciona a ferramenta com a frase original e com uma paráfrase equivalente.
- O resumo da fixture destaca `81%`, não destaca `80%` e distingue dado indisponível de falha de SSH.

## Verificação

A skill [sshcontrol](../../.agents/skills/sshcontrol/SKILL.md) foi descoberta pelo Codex como skill do repositório. Com um perfil fictício, os testes confirmaram a interseção das tags `web` e `lab`, a validação estrutural da action, o erro de vínculo ausente e a prévia com salto e contexto explícito. A interpretação offline preservou os dados parciais e destacou apenas `worker-b` com limite de 80%. Com limite de 81%, nenhum nó ficou em destaque.

A revisão independente reproduziu a autoria sem inventário de produção e escolheu `sc.openshift.node_usage` para a paráfrase do pedido com a ferramenta MCP disponível.
