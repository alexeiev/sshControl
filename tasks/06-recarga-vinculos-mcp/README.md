# 06. Recarga de vínculos aprovados no MCP

## Contrato

- A instância MCP mantém o conjunto de ferramentas e a revisão exata de cada YAML publicados na inicialização. O nome e o esquema dos parâmetros continuam disponíveis na mesma conexão.
- Cada listagem e chamada revalida o perfil, a definição e a aprovação do plano efetivo. Se o YAML da action continuar idêntico, uma alteração no vínculo ou nos alvos passa a valer na próxima chamada assim que o novo plano for aprovado com `sc action enable <id> --mcp`.
- Um vínculo alterado sem aprovação MCP, uma aprovação revogada ou um perfil desabilitado bloqueiam a chamada antes de qualquer SSH. Definições alteradas ou actions novas ficam disponíveis após reconexão.
- A flag opcional `sc mcp --instance <nome>` identifica o cliente na listagem de processos. O erro de definição aprovada em uma conexão antiga informa o PID e a instância a reconectar. A aprovação apenas grava o estado local.

## Aceite

- Na mesma conexão MCP, uma chamada feita antes da reaprovação fica bloqueada. Após a confirmação de `--mcp`, o mesmo nome e os mesmos parâmetros executam o novo plano aprovado, inclusive com uma lista de ferramentas em cache.
- Uma aprovação só para CLI mantém o bloqueio no MCP. Um YAML alterado e reaprovado só fica disponível em nova conexão. A revogação e o desligamento global continuam bloqueando novas chamadas.
- Os testes cobrem a resolução dos alvos com executor simulado. O teste com o binário e o cliente do Codex usa um perfil fictício e uma chamada rejeitada antes do SSH para comprovar a recarga na mesma conversa.

## Verificação

- A suíte Go com detector de corridas, o lint, o vet e os builds para macOS arm64 e Linux amd64 passaram.
- Na mesma conversa de teste do Codex, a chamada reconheceu a aprovação MCP imediatamente após a troca de um alias por dois hosts com a tag `prod`. A sonda usou um argumento desconhecido para parar antes do SSH. O teste com executor simulado confirmou os novos argumentos e o novo destino.
- A revisão independente verificou escopo de aprovação, estabilidade da definição, redirecionamento de perfil e os bloqueios de revogação e desligamento.
- Dois clientes via stdio com o mesmo perfil mantiveram conexões separadas. A ferramenta identificou o rótulo, cliente e PID da revisão antiga. Reconectar um cliente carregou sua nova definição, e o outro conservou a conexão anterior.
