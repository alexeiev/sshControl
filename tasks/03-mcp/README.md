# 03. MCP local

Responsável proposto `sc_mcp`. Depende da [configuração versionada](../00-configuracao-versionada/README.md) e do [contrato YAML](../01-contrato-yaml/README.md). Integra ao [motor compartilhado](../02-motor-cli/README.md).

O contrato de recarga do vínculo evoluiu na [tarefa 06](../06-recarga-vinculos-mcp/README.md).

- [x] Implementar `sc mcp` via `stdio` com o SDK Go oficial. Usar a versão v1.9.1 do SDK, verificada com o Codex local do piloto. Reservar `stdout` ao protocolo e enviar diagnósticos sem credenciais a `stderr`. [SDK Go](https://github.com/modelcontextprotocol/go-sdk) · [Transporte MCP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports)
- [x] Ler o perfil v1 e verificar `config.mcp.enabled` antes de enumerar `mcp/`. Examinar arquivos `.yaml` e `.yml` diretamente nessa pasta, em ordem estável. Pasta ausente ou vazia produz uma lista vazia. Erro em uma action exclui aquele arquivo e gera diagnóstico. Um ID duplicado bloqueia as definições conflitantes. Erros de leitura do perfil, da pasta ou do estado local bloqueiam a publicação para aquele perfil.
- [x] Anunciar uma ferramenta por action habilitada para MCP. Usar `sc.<id>` como nome, por exemplo `sc.openshift.node_usage`. Usar a descrição e os exemplos da action para descoberta e gerar o `inputSchema` como um objeto com os parâmetros declarados, suas restrições e `additionalProperties: false`, inclusive para actions sem parâmetros. [Ferramentas MCP](https://modelcontextprotocol.io/specification/2025-11-25/server/tools)
- [x] Capturar na inicialização a revisão da definição e a identidade da aprovação, incluindo o plano vinculado. Revalidar a opção global e a aprovação a cada listagem ou chamada. Actions novas ou reaprovadas com outra definição, vínculo ou destino ficam disponíveis após reconexão. Se a opção global for desligada durante a sessão, devolver lista vazia e bloquear novas chamadas até reconectar com a opção ligada. A revisão anunciada e o plano publicado precisam coincidir com a aprovação atual, inclusive quando o cliente usa uma lista em cache.
- [x] Devolver o envelope usado pela CLI em `structuredContent`, acompanhado da representação JSON em um bloco de texto. Usar `isError: true` para `status: error`, preservando `partial` como resultado com dados úteis e avisos. Encaminhar cancelamento ao motor e tratar requisições malformadas e ferramentas desconhecidas como erros do protocolo. [Resultados e erros MCP](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#error-handling)
- [x] Admitir até quatro chamadas simultâneas por processo MCP, sem fila no servidor. Limitar a taxa a quatro chamadas por segundo com rajada de oito e usar o limite de conexões SSH do motor compartilhado. Sanear caracteres de controle na saída exposta e tratá-la como dados remotos. Testar excesso de chamadas sem abrir sessões adicionais. [Segurança de ferramentas MCP](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#security-considerations)

## Aceite

- O cliente de teste do SDK confirma negociação, listagem, parâmetros e chamada com executor simulado. O Codex local confirma descoberta e seleção das duas actions do piloto.
- Cada chamada aceita apenas os parâmetros do esquema. Opção global desligada, action desabilitada ou revisão alterada fazem zero conexões. Um YAML inválido convive com os outros válidos e um perfil desabilitado encerra antes de ler o diretório.
- A CLI e o MCP produzem os mesmos dados e destaques com os mesmos argumentos e fixtures. O transporte continua íntegro em sucesso, erro e cancelamento.

## Verificação

- O Codex local 0.180.0-alpha.5.1 descobriu `sc.linux.health` e `sc.openshift.node_usage` em um perfil temporário. As chamadas diretas do cliente chegaram ao servidor e retornaram os erros estruturados esperados para argumentos inválidos.
- Os testes com cliente SDK e executor simulado cobriram aprovação, revogação, alterações no vínculo, cancelamento e resultados parciais. A amostra OpenShift destacou 81%, deixou 80% fora dos destaques e apresentou a métrica ausente como indisponível.
